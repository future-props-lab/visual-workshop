import {createRequire} from 'node:module';import {execFile} from 'node:child_process';import {promisify} from 'node:util';import {readFile,mkdir,writeFile} from 'node:fs/promises';import {resolve} from 'node:path';import {fileURLToPath} from 'node:url';import {createHash} from 'node:crypto';
const repo=fileURLToPath(new URL('../',import.meta.url)),workspace=resolve(repo,'../..'),{test,expect}=createRequire(resolve(repo,'web/package.json'))('@playwright/test'),execute=promisify(execFile),sha=b=>createHash('sha256').update(b).digest('hex');
test('normal Go entry carries preview engines and decodes the originals that failed in production',async({page,context},info)=>{
 info.annotations.push({type:'twp',description:'previews.runtime'});
 const source=JSON.parse(await readFile(resolve(repo,'.runtime/local-source.json'),'utf8')),probeRoot=resolve(repo,'.local/image-read-debug'),probe=JSON.parse(await readFile(process.env.FPL_VISUAL_PREVIEW_PROBE||resolve(probeRoot,'probe.json'),'utf8'));
 const originals=probe.requests.filter(r=>r.route==='content'&&r.status===200);expect(originals.length).toBeGreaterThanOrEqual(3);
 const folder=resolve(repo,'.local/preview-runtime',`${Date.now()}-${process.pid}`);await mkdir(folder,{recursive:true,mode:0o700});
 const root=resolve(folder,'visual'),binary=source.visual_binary,port=18571,base=`http://127.0.0.1:${port}`;
 const q={version:2,visual_binary:binary,visual_root:root,visual_port:port,web_root:process.env.FPL_VISUAL_PREVIEW_WEB_ROOT||source.web_root,media_python:source.media_python,media_script:source.media_script,media_tools:source.media_tools,resource_root:source.resource_root};const manifest=resolve(folder,'runtime.json');await writeFile(manifest,JSON.stringify(q),{mode:0o600});
 const cli=async action=>JSON.parse((await execute(process.execPath,[resolve(repo,'scripts/application.mjs'),action,'--runtime',manifest],{timeout:120000,maxBuffer:1<<20})).stdout);
 const report={scope:'actual failed original bytes in an isolated candidate; production project unchanged',binarySHA256:sha(await readFile(binary)),checks:[],assets:[],modelsCalled:0};let active=false;
 const close=async()=>{if(new URL(page.url()).origin!==base)return;await page.evaluate(async()=>{const r=await fetch('/v1/auth/me');if(!r.ok)return;const me=await r.json(),q={scope:JSON.stringify(['dsh-visual-workshop',me.user.id]),pending:[]};window.dispatchEvent(new CustomEvent('fpl:close-editor-session',{detail:q}));await Promise.all(q.pending)});await page.goto('about:blank')};
 page.on('request',r=>{if(r.method()==='POST'&&/generation-batches|image-generations|video-generations|audio-generations/.test(r.url()))report.modelsCalled++});
 try{
  await test.step('An incomplete direct launch fails; normal application entry loads its explicit Go and engine configuration',async()=>{
   await execute(binary,['init','--data-root',root,'--port',String(port)]);
   const bare={...process.env};for(const key of ['FPL_MEDIA_ENGINE_PYTHON','FPL_MEDIA_ENGINE_SCRIPT','FPL_MEDIA_ENGINE_TOOL_DIRECTORY'])delete bare[key];
   await expect(execute(binary,['start','--data-root',root,'--port',String(port),'--web-root',q.web_root],{env:bare,timeout:45000})).rejects.toThrow();
   const stopped=JSON.parse((await execute(binary,['status','--data-root',root])).stdout);expect(stopped.running).toBe(false);
   expect((await cli('start')).ready).toBe(true);active=true;await page.goto(base+'/__desktop/entry');await page.getByRole('button',{name:'本地进入',exact:true}).click();await expect(page.getByRole('heading',{name:'我的创作项目',exact:true})).toBeVisible();report.checks.push('normal application entry selects Go and explicit preview dependencies; incomplete launch cannot claim ready');
  });
  let project;
  await test.step('Upload only the captured bytes into a new isolated project and decode all image and video covers',async()=>{
   const creating=page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname==='/v1/visual-workshop/projects');await page.getByRole('button',{name:'新建项目',exact:true}).click();const created=await creating;expect(created.status()).toBe(200);project=await created.json();await expect(page.locator('.visual-canvas')).toBeVisible();
   for(const original of originals){const path=resolve(probeRoot,'original-'+original.id+(original.type.startsWith('image/')?'.png':'.mp4'));expect(sha(await readFile(path))).toBe(original.sha256);
    await page.getByRole('button',{name:'上传素材',exact:true}).click();await page.getByLabel('上传项目素材文件',{exact:true}).setInputFiles(path);const writing=page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname.endsWith('/node-uploads'));await page.getByRole('button',{name:'上传到项目',exact:true}).click();const response=await writing;expect(response.status()).toBe(200);const canvas=await response.json();const known=new Set(report.assets.map(r=>r.id));const node=canvas.nodes.find(n=>n.asset_id&&!known.has(n.asset_id));expect(node).toBeTruthy();
    const originalResponse=await context.request.get(base+'/v1/files/'+node.asset_id+'/content');expect(originalResponse.status()).toBe(200);expect(sha(await originalResponse.body())).toBe(original.sha256);
    const preview=await context.request.get(base+'/v1/files/'+node.asset_id+'/thumbnail?size=640');expect(preview.status()).toBe(200);expect(preview.headers()['content-type']).toBe('image/webp');const webp=await preview.body();expect(webp.subarray(0,4).toString()).toBe('RIFF');expect(webp.subarray(8,12).toString()).toBe('WEBP');
    const image=page.locator(`.canvas-node[data-node-id="${node.id}"] img`).first();await expect.poll(()=>image.evaluate(img=>img.complete&&img.naturalWidth>0),{timeout:45000}).toBe(true);report.assets.push({id:node.asset_id,node:node.id,originalSHA256:original.sha256,thumbnailSHA256:sha(webp),thumbnailBytes:webp.length,decoded:true});
   }
   await info.attach('actual-reference-images-and-video-cover',{body:await page.screenshot({fullPage:true}),contentType:'image/png'});report.checks.push('two real failed reference PNGs and real video bytes retain original SHA and produce decoded WebP through actual UI upload/preview');
  });
  await test.step('Restart only the isolated Visual backend through the normal entry and verify preview configuration remains present',async()=>{
   await close();expect((await cli('stop')).visual.running).toBe(false);active=false;expect((await cli('start')).ready).toBe(true);active=true;await page.goto(base+'/__desktop/entry');await page.getByRole('button',{name:'本地进入',exact:true}).click();await expect(page.getByRole('heading',{name:'我的创作项目',exact:true})).toBeVisible();
   for(const asset of report.assets){const r=await context.request.get(base+'/v1/files/'+asset.id+'/thumbnail?size=640');expect(r.status()).toBe(200);expect(sha(await r.body())).toBe(asset.thumbnailSHA256)}report.checks.push('normal source-only restart retains preview engines and exact original/thumbnail bindings');
  });
  expect(report.modelsCalled).toBe(0);
 }finally{if(active){await close();expect((await cli('stop')).visual.running).toBe(false)}await info.attach('preview-runtime-proof',{body:Buffer.from(JSON.stringify(report,null,2)),contentType:'application/json'})}
});
