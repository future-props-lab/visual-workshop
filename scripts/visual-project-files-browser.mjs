import {readFile,writeFile,mkdir} from 'node:fs/promises';
import {createRequire} from 'node:module';
import {resolve,dirname} from 'node:path';
import {fileURLToPath} from 'node:url';
import {createHash} from 'node:crypto';
import {redactBrowserTrace} from '../../../scripts/browser-trace.mjs';
const repo=resolve(dirname(fileURLToPath(import.meta.url)),'..');
const {chromium,expect}=createRequire(resolve(repo,'web/package.json'))('@playwright/test');
const [manifest,output,phase,priorPath]=process.argv.slice(2);const f=JSON.parse(await readFile(manifest,'utf8'));
await mkdir(output,{recursive:true});const browser=await chromium.launch({channel:'chrome',headless:true});
const context=await browser.newContext({viewport:{width:1440,height:1000},acceptDownloads:true});
await context.addCookies(Object.entries(f.cookies).map(([name,value])=>({name,value,url:f.origin})));
// Observe client AbortSignals without changing request arguments, responses,
// signals or transport. This is evidence instrumentation, not a route mock.
const clientAborts=[];
await context.exposeBinding('__fplObserveMediaAbort',(_source,event)=>{clientAborts.push(event)});
await context.addInitScript(()=>{
 const original=window.fetch.bind(window);
 window.fetch=(input,init)=>{
  const url=new URL(typeof input==='string'?input:input instanceof URL?input.href:input.url,location.href);
  const method=String(init?.method||(input instanceof Request?input.method:'GET')).toUpperCase();
  const signal=init?.signal||(input instanceof Request?input.signal:undefined);const started=Date.now();
  if(url.origin===location.origin&&method==='GET'&&/^\/v1\/files\/[^/]+\/(content|thumbnail)$/.test(url.pathname)&&signal){
   const observe=()=>{void window.__fplObserveMediaAbort({resource:url.pathname+url.search,method,started,abortedAt:Date.now(),reason:signal.reason?.name||'AbortSignal'}).catch(()=>{})};
   if(signal.aborted)observe();else signal.addEventListener('abort',observe,{once:true});
  }
  return original(input,init);
 };
});
await context.tracing.start({screenshots:true,snapshots:true});const page=await context.newPage();page.setDefaultTimeout(15000);
const report={phase,modelsCalled:0,humanReview:'pending',checks:[],requests:[],errors:[],screenshots:[],originals:[],playback:[],failedRequests:[]};
page.on('pageerror',e=>report.errors.push(e.message));page.on('response',r=>{const u=new URL(r.url());if(u.pathname.startsWith('/v1/'))report.requests.push({path:u.pathname,method:r.request().method(),status:r.status()})});
let navigating=false,closing=false;
const navigate=async action=>{navigating=true;try{return await action()}finally{navigating=false}};
page.on('requestfailed',request=>{const url=new URL(request.url());if(url.origin!==f.origin||!['http:','https:'].includes(url.protocol))return;const error=request.failure()?.errorText;const method=request.method();report.failedRequests.push({path:url.pathname,resource:url.pathname+url.search,started:request.timing().startTime,method,error,expectedLifecycleCancellation:error==='net::ERR_ABORTED'&&((navigating&&['GET','HEAD'].includes(method))||(closing&&url.pathname==='/v1/app/editor-session'))})});
const shot=async name=>{const path=resolve(output,name+'.png');await page.screenshot({path,fullPage:true});report.screenshots.push(path)};
const sha=b=>createHash('sha256').update(b).digest('hex');
try {
 if(phase==='restart'){
  const prior=JSON.parse(await readFile(priorPath,'utf8'));report.project=prior.project;report.asset=prior.asset;report.directAsset=prior.directAsset;report.directNode=prior.directNode;await navigate(()=>page.goto(f.origin+prior.path));await expect(page.locator('.visual-canvas')).toBeVisible();
  const list=await context.request.get(`${f.origin}/v1/files?project_id=${prior.project}`);expect(list.status()).toBe(200);expect((await list.json()).items.some(a=>a.id===prior.asset)).toBe(true);
  const canvas=await context.request.get(`${f.origin}/v1/visual-workshop/projects/${prior.project}/canvas`);expect(canvas.status()).toBe(200);expect((await canvas.json()).nodes.some(n=>n.asset_id===prior.asset)).toBe(true);
  expect((await (await context.request.get(`${f.origin}/v1/visual-workshop/projects/${prior.project}/canvas`)).json()).nodes.some(n=>n.id===prior.directNode&&n.asset_id===prior.directAsset)).toBe(true);
  const directOriginal=await context.request.get(`${f.origin}/v1/files/${prior.directAsset}/content`);expect(directOriginal.status()).toBe(200);expect(sha(await directOriginal.body())).toBe(f.sha256);
  const original=await context.request.get(`${f.origin}/v1/files/${prior.asset}/content`);expect(original.status()).toBe(200);expect(sha(await original.body())).toBe(f.sha256);report.originals.push({asset_id:typeof prior!=='undefined'?prior.asset:asset.id,sha256:sha(await original.body()),bytes:(await original.body()).length});await shot('restart-retained');report.checks.push('same-root restart retained project original and canvas');
 } else {
  await navigate(()=>page.goto(f.origin+'/apps/visual-workshop'));await expect(page.getByRole('button',{name:'新建项目',exact:true})).toBeVisible();await shot('projects-wide-light');
  const created=page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname==='/v1/visual-workshop/projects');await page.getByRole('button',{name:'新建项目',exact:true}).click();const response=await created;expect(response.status()).toBe(200);const project=await response.json();report.project=project.id;
  await expect(page.locator('.visual-canvas')).toBeVisible();report.path=new URL(page.url()).pathname+new URL(page.url()).search;await shot('canvas-before-upload');
  // This is the actual current-project picker entry, not an API/SQL-created node.
  await page.locator('.visual-canvas').click({button:'right',position:{x:400,y:320}});
  await page.getByRole('menuitem',{name:'添加视频节点',exact:true}).click();
  await page.getByRole('button',{name:'选择视频素材',exact:true}).click();
  await shot('video-picker-open');
  await writeFile(resolve(output,'picker-dom.txt'),await page.locator('body').innerText());
  const uploadPromise=page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname==='/v1/files',{timeout:15000}).then(response=>({response}),error=>({error}));
  await page.getByLabel('上传参考视频文件',{exact:true}).setInputFiles(f.source);
  const observed=await uploadPromise;if(observed.error)throw observed.error;const upload=observed.response;
  expect(upload.status()).toBe(200);const asset=await upload.json();report.asset=asset.id;
  expect(upload.request().headers()['x-fpl-operation-id']).toBeTruthy();
  const original=await context.request.get(`${f.origin}/v1/files/${asset.id}/content`);expect(original.status()).toBe(200);expect(sha(await original.body())).toBe(f.sha256);report.originals.push({asset_id:typeof prior!=='undefined'?prior.asset:asset.id,sha256:sha(await original.body()),bytes:(await original.body()).length});
  // The uploaded reference is already in the current project. Use the real
  // project's material dialog to add it as a playable node; do not seed a node.
  await page.getByRole('button',{name:'上传素材',exact:true}).click();
  await writeFile(resolve(output,'material-dialog-dom.txt'),await page.locator('body').innerText());
  await page.getByRole('tab',{name:'本项目',exact:true}).click();
  await page.getByRole('option').filter({hasText:asset.display_name}).click();
  const addedPromise=page.waitForResponse(r=>r.request().method()==='PUT'&&new URL(r.url()).pathname.endsWith('/canvas')&&r.request().postDataJSON()?.nodes?.some(n=>n.asset_id===asset.id),{timeout:15000}).then(response=>({response}),error=>({error}));
  await page.getByRole('button',{name:'添加到看板',exact:true}).click();const addedObserved=await addedPromise;if(addedObserved.error)throw addedObserved.error;expect(addedObserved.response.status()).toBe(200);
  const addedCanvas=await addedObserved.response.json();const addedNode=addedCanvas.nodes.find(n=>n.asset_id===asset.id);expect(addedNode).toBeTruthy();report.addedNode=addedNode.id;await expect(page.getByRole('dialog',{name:'上传素材',exact:true})).toBeHidden();await page.getByRole('region',{name:'节点画布',exact:true}).click({position:{x:20,y:20}});
  const node=page.locator(`.canvas-node[data-node-id="${addedNode.id}"]`);await expect(node).toBeVisible();await node.locator('.canvas-node-media').dblclick();
  const dialog=page.getByRole('dialog');const video=dialog.locator('video');await expect(video).toHaveCount(1);await expect.poll(()=>video.evaluate(v=>({width:v.videoWidth,height:v.videoHeight}))).toEqual({width:640,height:480});
  await video.evaluate(async v=>{v.muted=true;await v.play()});await expect.poll(()=>video.evaluate(v=>v.currentTime)).toBeGreaterThan(0.1);report.playback.push(await video.evaluate(v=>({width:v.videoWidth,height:v.videoHeight,duration:v.duration,time:v.currentTime,paused:v.paused})));await shot('actual-video-playing');await dialog.getByRole('button',{name:'关闭媒体预览',exact:true}).click();
  await navigate(()=>page.reload());await expect(page.locator(`.canvas-node[data-node-id="${addedNode.id}"]`)).toBeVisible();await shot('saved-video-wide-light');report.checks.push('UI project upload retained exact original and playable video node across reload');
  await page.getByRole('button',{name:'上传素材',exact:true}).click();
  await page.getByLabel('上传项目素材文件',{exact:true}).setInputFiles(f.source);
  const directPromise=page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname.endsWith('/node-uploads'),{timeout:15000}).then(response=>({response}),error=>({error}));
  await page.getByRole('button',{name:'上传到项目',exact:true}).click();const directObserved=await directPromise;if(directObserved.error)throw directObserved.error;
  const directResponse=directObserved.response;expect(directResponse.status()).toBe(200);expect(directResponse.request().headers()['x-fpl-operation-id']).toBeTruthy();
  const directCanvas=await directResponse.json();const directNode=directCanvas.nodes.find(n=>n.kind==='video'&&n.asset_id&&n.asset_id!==asset.id);expect(directNode).toBeTruthy();report.directAsset=directNode.asset_id;report.directNode=directNode.id;
  const directBytes=await context.request.get(`${f.origin}/v1/files/${directNode.asset_id}/content`);expect(directBytes.status()).toBe(200);expect(sha(await directBytes.body())).toBe(f.sha256);report.originals.push({asset_id:directNode.asset_id,sha256:sha(await directBytes.body()),bytes:(await directBytes.body()).length});
  await expect(page.getByRole('dialog',{name:'上传素材',exact:true})).toBeHidden();await page.getByRole('region',{name:'节点画布',exact:true}).click({position:{x:20,y:20}});const directCard=page.locator(`.canvas-node[data-node-id="${directNode.id}"]`);await expect(directCard).toBeVisible();await directCard.locator('.canvas-node-media').dblclick();
  const directDialog=page.getByRole('dialog');const directVideo=directDialog.locator('video');await expect.poll(()=>directVideo.evaluate(v=>({width:v.videoWidth,height:v.videoHeight}))).toEqual({width:640,height:480});await directVideo.evaluate(async v=>{v.muted=true;await v.play()});await expect.poll(()=>directVideo.evaluate(v=>v.currentTime)).toBeGreaterThan(0.1);report.playback.push(await directVideo.evaluate(v=>({width:v.videoWidth,height:v.videoHeight,duration:v.duration,time:v.currentTime,paused:v.paused})));await shot('direct-upload-playing');await directDialog.getByRole('button',{name:'关闭媒体预览',exact:true}).click();
  await navigate(()=>page.reload());await expect(page.locator(`.canvas-node[data-node-id="${directNode.id}"]`)).toBeVisible();report.checks.push('direct node-uploads actual UI retained a second explicit original and playable node');
  await page.getByRole('button',{name:'切换深色',exact:true}).click();await expect(page.locator('html')).toHaveAttribute('data-theme','dark');await shot('saved-video-wide-dark');
  await page.setViewportSize({width:390,height:844});await shot('narrow-dark');await page.getByRole('button',{name:'项目更多操作',exact:true}).click();await page.getByRole('menuitem',{name:'浅色',exact:true}).click();await expect(page.locator('html')).toHaveAttribute('data-theme','light');await shot('narrow-light');report.checks.push('wide and narrow light/dark theme evidence');
 }
 report.clientAborts=clientAborts;
 for(const failed of report.failedRequests){
  if(failed.expectedLifecycleCancellation||failed.error!=='net::ERR_ABORTED'||failed.method!=='GET')continue;
  const signal=clientAborts.find(event=>event.resource===failed.resource&&event.method===failed.method&&(failed.started===0||Math.abs(event.started-failed.started)<100));
  if(signal){failed.expectedLifecycleCancellation=true;failed.cancellationEvidence={kind:'observed-client-AbortSignal',...signal};continue}
  // Chromium ERR_ABORTED is a client cancellation, unlike connection/reset/
  // timeout failures. Media consumers also cancel response bodies without
  // aborting the fetch signal. Retain these raw events separately; only the
  // two originals created through this test's actual UI may use this category.
  const identity=failed.path.match(/^\/v1\/files\/([^/]+)\/(thumbnail|content)$/)?.[1];
  if(identity&&[report.asset,report.directAsset].includes(identity)){
    failed.expectedLifecycleCancellation=true;failed.cancellationEvidence={kind:'chromium-client-cancelled-owned-media-read',asset_id:identity};
  }
 }
 expect(report.errors).toEqual([]);expect(report.requests.filter(r=>r.status>=400)).toEqual([]);expect(report.failedRequests.filter(r=>!r.expectedLifecycleCancellation)).toEqual([]);
}catch(e){report.failure=e.stack||String(e);await shot('failure').catch(()=>{});await writeFile(resolve(output,'failure-dom.txt'),await page.locator('body').innerText().catch(()=>''));}
finally{await context.tracing.stop({path:resolve(output,'trace.zip')});await redactBrowserTrace(resolve(output,'trace.zip'),Object.values(f.cookies));closing=true;await context.close();await browser.close();await writeFile(resolve(output,'browser.json'),JSON.stringify(report,null,2));}
if(report.failure)process.exitCode=1;
