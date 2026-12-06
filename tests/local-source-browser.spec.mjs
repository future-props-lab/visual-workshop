import {createRequire} from 'node:module';
import {readFile,writeFile,mkdir} from 'node:fs/promises';
import {resolve} from 'node:path';
import {fileURLToPath} from 'node:url';
import {execFile} from 'node:child_process';
import {promisify} from 'node:util';
import {createHash} from 'node:crypto';
const {test,expect}=createRequire(new URL('../web/package.json',import.meta.url))('@playwright/test');
const repo=fileURLToPath(new URL('../',import.meta.url)),execute=promisify(execFile);
const runtime=process.env.FPL_VISUAL_SOURCE_RUNTIME||resolve(repo,'.runtime/local-source.json');
const sha=b=>createHash('sha256').update(b).digest('hex');

test('original local entry, migrated originals, UI video upload and same-root restart',async({page,context},info)=>{
 info.annotations.push({type:'twp',description:'local-source.usable'});
 const q=JSON.parse(await readFile(runtime,'utf8'));
 const base=`http://127.0.0.1:${q.visual_port}`;
 const completed=JSON.parse(await readFile(resolve(q.visual_root,'source-publication.json'),'utf8'));
 const provider=JSON.parse(await readFile(resolve(q.visual_root,'visual-source-publication.json'),'utf8'));
 const report={checks:[],modelsCalled:0,pageErrors:[],badResponses:[],playback:[]};
 const coreRevision=await execute('git',['-C',resolve(repo,'../fpl-core'),'rev-parse','HEAD']);
 const visualRevision=await execute('git',['-C',repo,'rev-parse','HEAD']);
 report.versions={coreHead:coreRevision.stdout.trim(),visualHead:visualRevision.stdout.trim(),coreBinarySHA256:sha(await readFile(q.core_binary)),visualBinarySHA256:sha(await readFile(q.visual_binary)),webManifestSHA256:sha(await readFile(resolve(q.web_root,'.vite/manifest.json'))),sourceManifestSHA256:completed.manifest_sha256,workingTree:true};
 let active=true;
 let project,node,sampleSHA;
 page.on('pageerror',e=>report.pageErrors.push(e.message));
 page.on('response',r=>{const u=new URL(r.url());if(active&&r.status()>=400&&u.pathname.startsWith('/v1/'))report.badResponses.push({status:r.status(),path:u.pathname.replace(/[a-f0-9-]{20,}/g,'<id>')})});
 page.on('request',r=>{if(r.method()==='POST'&&/\/(generation-batches|image-generations|video-generations|audio-generations)/.test(new URL(r.url()).pathname))report.modelsCalled++});
 const shot=async name=>{await info.attach(name,{body:await page.screenshot({fullPage:true}),contentType:'image/png'})};
 const closeEditor=async()=>{
  await page.evaluate(async()=>{
   const r=await fetch('/v1/auth/me');if(!r.ok)throw Error('Cannot close unauthenticated editor');
   const me=await r.json(),request={scope:JSON.stringify(['dsh-visual-workshop',me.user.id]),pending:[]};
   window.dispatchEvent(new CustomEvent('fpl:close-editor-session',{detail:request}));
   if(!request.pending.length)throw Error('No application editor close handler');
   await Promise.all(request.pending);
  });
 };
 try{
  await test.step('Enter the original local account directly without an authorization page',async()=>{
   await page.goto(base+'/__desktop/entry');await expect(page.getByRole('button',{name:'本地进入',exact:true})).toBeVisible();await shot('local-entry');
   await page.getByRole('button',{name:'本地进入',exact:true}).click();await expect(page.getByRole('heading',{name:'我的创作项目',exact:true})).toBeVisible();
   const me=await (await context.request.get(base+'/v1/auth/me')).json();expect(me.user.id).toBe(completed.account_id);
   const projects=(await (await context.request.get(base+'/v1/visual-workshop/projects')).json()).items;expect(projects.length).toBeGreaterThanOrEqual(provider.Projects);
   const models=await context.request.get(base+'/v1/core/model-providers');expect(models.status()).toBe(200);
   report.projects=projects.length;report.checks.push('original account, migrated projects and original model catalogue');await shot('historical-projects');
  });
  await test.step('Restore original home branding and load actual resource catalogue and fixed-version detail',async()=>{
   await page.goto(base+'/core/');await expect(page.getByRole('heading',{name:'视觉创作工坊',exact:true})).toBeVisible();
   await expect(page.locator('img[src="/brand/visual-workshop-mark.png"]')).toBeVisible();
   await expect(page.locator('link[rel="icon"]')).toHaveAttribute('href','/brand/visual-workshop-mark.png');await shot('original-home-brand');
   await page.getByRole('button',{name:'创意工坊',exact:true}).click();
   const bundle=page.getByRole('button',{name:/^方案包 视觉创作官方基础套装/});await expect(bundle).toBeVisible();await shot('real-resource-catalogue');
   await bundle.click();await expect(page.getByRole('button',{name:'返回资源列表',exact:true})).toBeVisible();await expect(page.getByRole('heading',{name:'选择入口',exact:true})).toBeVisible();await shot('fixed-version-resource-detail');
   await page.getByRole('button',{name:'已导入',exact:true}).click();
   const skills=await context.request.get(base+'/v1/core/integrations/skills');expect(skills.status()).toBe(200);const catalogue=await skills.json();expect(catalogue.items).toHaveLength(43);
   await expect(page.getByText('此公共能力的历史数据尚未发布，原始记录已保留',{exact:true})).toHaveCount(0);await shot('imported-original-skills');
   await page.goto(base+'/core/files');await expect(page.getByText(/文件库读取失败/)).toHaveCount(0);await expect(page.getByRole('button',{name:'新建文件夹',exact:true})).toBeVisible();await shot('original-file-library');
   await page.getByRole('button',{name:'项目',exact:true}).click();await page.waitForURL(base+'/apps/visual-workshop');await expect(page.getByRole('heading',{name:'我的创作项目',exact:true})).toBeVisible();await shot('sidebar-projects-navigation');
   report.checks.push('original home icon and favicon; real resource catalogue and detail; original 43 Skills; combined file library; sidebar Projects navigation');
  });
  await test.step('Open an unchanged historical canvas and verify original bytes and video playback',async()=>{
   const projects=(await (await context.request.get(base+'/v1/visual-workshop/projects')).json()).items;
   let project,canvas;const sourceIDs=new Set(provider.Originals.map(x=>x.AssetID));
   for(const candidate of projects){const c=await (await context.request.get(`${base}/v1/visual-workshop/projects/${candidate.id}/canvas`)).json();if(c.nodes.some(n=>n.kind==='video'&&sourceIDs.has(n.asset_id))){project=candidate;canvas=c;break}}
   expect(project).toBeTruthy();const historical=canvas.nodes.find(n=>n.kind==='video'&&sourceIDs.has(n.asset_id));
   const expected=provider.Originals.find(x=>x.AssetID===historical.asset_id);expect(expected).toBeTruthy();
   const bytes=await context.request.get(`${base}/v1/files/${historical.asset_id}/content`,{timeout:120000});expect(bytes.status()).toBe(200);expect(sha(await bytes.body())).toBe(expected.ContentSHA256);
   const before=sha(Buffer.from(JSON.stringify(canvas)));
   await page.goto(`${base}/apps/visual-workshop/projects/${project.id}/canvas`);await expect(page.locator('.visual-canvas')).toBeVisible();
   await expect(page.locator('.canvas-node')).toHaveCount(canvas.nodes.length);
   await page.getByRole('textbox',{name:'搜索文件',exact:true}).fill(historical.title);
   await page.locator(`button.board-material[data-amadeus-id="${historical.id}"]`).click();
   const node=page.locator(`.canvas-node[data-node-id="${historical.id}"]`);await node.hover();await node.locator('.canvas-node-media').dblclick();
   const dialog=page.getByRole('dialog'),video=dialog.locator('video[controls]');await expect(video).toHaveCount(1);
   await expect.poll(()=>video.evaluate(v=>v.videoWidth),{timeout:90000}).toBeGreaterThan(0);
   await video.evaluate(async v=>{v.muted=true;await v.play()});await expect.poll(()=>video.evaluate(v=>v.currentTime)).toBeGreaterThan(.1);
   report.playback.push(await video.evaluate(v=>({width:v.videoWidth,height:v.videoHeight,time:v.currentTime,duration:v.duration})));await shot('historical-video-playing');
   await dialog.getByRole('button',{name:'关闭媒体预览',exact:true}).click();
   const after=await (await context.request.get(`${base}/v1/visual-workshop/projects/${project.id}/canvas`)).json();expect(sha(Buffer.from(JSON.stringify(after)))).toBe(before);
   report.historicalNodes=canvas.nodes.length;report.checks.push('historical original digest, playable video, unchanged original canvas');
  });
  await test.step('Create a separate test project, upload video through the UI and save the canvas',async()=>{
   const directory=resolve(repo,'.local/local-source-sample');await mkdir(directory,{recursive:true});const source=resolve(directory,'本地播放验收.mp4');
   await execute(resolve(q.media_tools,'ffmpeg'),['-nostdin','-v','error','-f','lavfi','-i','testsrc2=size=640x480:rate=30','-t','4','-c:v','libx264','-crf','8','-pix_fmt','yuv420p','-y',source]);sampleSHA=sha(await readFile(source));
   await page.goto(base+'/apps/visual-workshop');const created=page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname==='/v1/visual-workshop/projects');
   await page.getByRole('button',{name:'新建项目',exact:true}).click();const response=await created;expect(response.status()).toBe(200);project=await response.json();
   await expect(page.locator('.visual-canvas')).toBeVisible();
   await page.locator('.project-header-title').click();await page.getByRole('textbox',{name:'项目名称',exact:true}).fill('本地验收 · 视频保存与重启');
   const renamed=page.waitForResponse(r=>r.request().method()==='PATCH'&&new URL(r.url()).pathname.endsWith('/projects/'+project.id));await page.getByRole('textbox',{name:'项目名称',exact:true}).press('Enter');expect((await renamed).status()).toBe(200);
   await page.getByRole('button',{name:'上传素材',exact:true}).click();await page.getByLabel('上传项目素材文件',{exact:true}).setInputFiles(source);
   const saved=page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname.endsWith('/node-uploads'));
   await page.getByRole('button',{name:'上传到项目',exact:true}).click();const result=await saved;expect(result.status()).toBe(200);const canvas=await result.json();node=canvas.nodes.find(n=>n.kind==='video'&&n.asset_id);expect(node).toBeTruthy();
   const original=await context.request.get(`${base}/v1/files/${node.asset_id}/content`);expect(original.status()).toBe(200);expect(sha(await original.body())).toBe(sampleSHA);
   await expect(page.getByRole('dialog',{name:'上传素材',exact:true})).toBeHidden();await page.getByRole('region',{name:'节点画布',exact:true}).click({position:{x:20,y:20}});
   await page.locator(`.canvas-node[data-node-id="${node.id}"] .canvas-node-media`).dblclick();const dialog=page.getByRole('dialog'),video=dialog.locator('video[controls]');
   await expect.poll(()=>video.evaluate(v=>v.videoWidth)).toBe(640);await video.evaluate(async v=>{v.muted=true;await v.play()});await expect.poll(()=>video.evaluate(v=>v.currentTime)).toBeGreaterThan(.1);await shot('new-video-playing');await dialog.getByRole('button',{name:'关闭媒体预览',exact:true}).click();
   await page.reload();await expect(page.locator(`.canvas-node[data-node-id="${node.id}"]`)).toBeVisible();
   await page.getByRole('button',{name:'切换深色',exact:true}).click();await expect(page.locator('html')).toHaveAttribute('data-theme','dark');await shot('wide-dark');
   await page.setViewportSize({width:390,height:844});
   await page.getByRole('tab',{name:/^文件/}).click();await page.locator(`button.board-material[data-amadeus-id="${node.id}"]`).click();
   await expect(page.locator(`.canvas-node[data-node-id="${node.id}"]`)).toBeInViewport();await shot('narrow-dark');
   await page.getByRole('button',{name:'项目更多操作',exact:true}).click();await page.getByRole('menuitem',{name:'浅色',exact:true}).click();await expect(page.locator('html')).toHaveAttribute('data-theme','light');await shot('narrow-light');
   report.checks.push('UI upload, exact new original, playable video, saved across reload, light/dark wide/narrow');
  });
  await test.step('Close the saved editor and restart both Go services on the same roots',async()=>{
   await closeEditor();await page.goto('about:blank');active=false;
   await execute(process.execPath,[resolve(repo,'scripts/local-source.mjs'),'stop','--runtime',runtime],{timeout:60000});
   await execute(process.execPath,[resolve(repo,'scripts/local-source.mjs'),'start','--runtime',runtime],{timeout:180000});active=true;
   await page.setViewportSize({width:1440,height:1000});await page.goto(`${base}/apps/visual-workshop/projects/${project.id}/canvas`);await expect(page.locator(`.canvas-node[data-node-id="${node.id}"]`)).toBeVisible({timeout:30000});
   const original=await context.request.get(`${base}/v1/files/${node.asset_id}/content`);expect(original.status()).toBe(200);expect(sha(await original.body())).toBe(sampleSHA);await shot('same-root-restart');
   report.checks.push('graceful same-root Core and Visual restart retained account, video and canvas');
  });
  await test.step('Delete only the project created by this run through the public confirmation flow',async()=>{
   await page.goto(base+'/apps/visual-workshop');
   const csrf=(await context.cookies()).find(c=>c.name==='dsh_visual_workshop_csrf')?.value;
   const impact=await context.request.get(`${base}/v1/visual-workshop/projects/${project.id}/deletion-impact`);expect(impact.status()).toBe(200);const preview=await impact.json();
   expect(preview.cards).toEqual([]);
   const removed=await context.request.delete(`${base}/v1/visual-workshop/projects/${project.id}?expected_revision=${preview.project_revision}`,{headers:{Origin:base,'X-CSRF-Token':csrf},data:{confirmation:preview.confirmation,delete_card_ids:[],main_card_replacements:{}}});
   expect(removed.status()).toBe(200);
   const remaining=(await (await context.request.get(base+'/v1/visual-workshop/projects')).json()).items;
   expect(remaining.some(p=>p.id===project.id)).toBe(false);report.cleanedProject=project.id;project=null;
   await page.reload();await shot('test-project-cleaned');report.checks.push('run-owned test project and private video removed through preview and versioned deletion');
  });
  expect(report.pageErrors).toEqual([]);expect(report.badResponses).toEqual([]);expect(report.modelsCalled).toBe(0);
 }finally{
  if(project){
   try{const csrf=(await context.cookies()).find(c=>c.name==='dsh_visual_workshop_csrf')?.value;
    const impact=await context.request.get(`${base}/v1/visual-workshop/projects/${project.id}/deletion-impact`);
    if(impact.ok()){const p=await impact.json();const r=await context.request.delete(`${base}/v1/visual-workshop/projects/${project.id}?expected_revision=${p.project_revision}`,{headers:{Origin:base,'X-CSRF-Token':csrf},data:{confirmation:p.confirmation,delete_card_ids:[],main_card_replacements:{}}});report.cleanupStatus=r.status()}
   }catch(e){report.cleanupError=e.message}
  }
  await closeEditor().catch(()=>{});
  await info.attach('acceptance-summary',{body:Buffer.from(JSON.stringify(report,null,2)),contentType:'application/json'});
 }
});
