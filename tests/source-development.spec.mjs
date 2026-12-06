import {createRequire} from 'node:module';import {readFile,writeFile,mkdir,unlink} from 'node:fs/promises';import {fileURLToPath} from 'node:url';import {resolve} from 'node:path';import {execFile} from 'node:child_process';import {promisify} from 'node:util';
import {startSourceDevelopment} from '../scripts/source-development.mjs';
const repo=fileURLToPath(new URL('../',import.meta.url)),workspace=resolve(repo,'../..'),{test,expect}=createRequire(resolve(repo,'web/package.json'))('@playwright/test'),execute=promisify(execFile);
test('CSS hot updates preserve an open draft and backend reload waits for the real save barrier',async({page,context},info)=>{
 info.annotations.push({type:'twp',description:'development.hot'});
 const source=JSON.parse(await readFile(resolve(repo,'.runtime/local-source.json'),'utf8')),build=JSON.parse(await readFile(resolve(workspace,'repos/fpl-core/.local/login-ui/handover-build.json'),'utf8'));
 const dir=resolve(repo,'.local/source-development-proof',`${Date.now()}-${process.pid}`);await mkdir(dir,{recursive:true,mode:0o700});
 const q={...source,version:2,visual_binary:resolve(build.path,'bin/fpl-visual'),visual_root:resolve(dir,'visual'),visual_port:18581};for(const k of ['core_binary','core_root','core_port'])delete q[k];
 const manifest=resolve(dir,'runtime.json');await writeFile(manifest,JSON.stringify(q),{mode:0o600});
 const env={...process.env,FPL_MEDIA_ENGINE_PYTHON:q.media_python,FPL_MEDIA_ENGINE_SCRIPT:q.media_script,FPL_MEDIA_ENGINE_TOOL_DIRECTORY:q.media_tools};
 await execute(q.visual_binary,['init','--data-root',q.visual_root,'--port',String(q.visual_port)],{env});
 const logs=[],models=[],errors=[],consoleErrors=[],failedResponses=[];let dev;const goFixture=resolve(repo,'cmd/fpl-visual',`hot_proof_${process.pid}.go`),fixture=resolve(repo,'web/src/app',`hot-proof-${process.pid}.css`),url=`http://127.0.0.1:19861`;
 const status=async()=>{const runtime=JSON.parse(await readFile(manifest,'utf8'));return JSON.parse((await execute(runtime.visual_binary,['status','--data-root',runtime.visual_root])).stdout)};
 page.on('response',r=>{if(new URL(r.url()).pathname.startsWith('/v1/')&&r.status()>=400)failedResponses.push({status:r.status(),path:new URL(r.url()).pathname})});page.on('console',m=>{if(m.type()==='error')consoleErrors.push(m.text())});page.on('pageerror',e=>errors.push(e.message));page.on('request',r=>{if(r.method()==='POST'&&/generation-batches|image-generations|video-generations/.test(r.url()))models.push(r.url())});
 await writeFile(fixture,':root{--fpl-hot-proof: first}');
 try{
  await test.step('Launch a real independent Go instance and its source frontend with the normal local entry',async()=>{
   dev=await startSourceDevelopment({manifest,port:19861,go:resolve(workspace,'.runtime/toolchains/go1.27.4/go/bin/go'),goEnv:{GOPROXY:'off',GOTOOLCHAIN:'local',GOMODCACHE:resolve(workspace,'.runtime/go-mod-cache'),GOCACHE:resolve(workspace,'.runtime/go-build-cache')},log:t=>logs.push(t)});
   await page.goto(url+'/__desktop/entry');await page.getByRole('button',{name:'本地进入',exact:true}).click();await expect(page.getByRole('heading',{name:'我的创作项目',exact:true})).toBeVisible({timeout:60000});
   const created=page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname==='/v1/visual-workshop/projects');await page.getByRole('button',{name:'新建项目',exact:true}).click();expect((await created).status()).toBe(200);await expect(page.locator('.visual-canvas')).toBeVisible({timeout:60000});
  });
  let before;
  await test.step('Apply a real CSS update while the rename dialog contains unsaved text; retain both the page and input',async()=>{
   await page.locator('.project-header-title').click();const name=page.getByRole('textbox',{name:'项目名称',exact:true});await name.fill('热更新验收 · 保留当前输入');
   await page.evaluate(async path=>{window.__hotProof=crypto.randomUUID();await import(path)},'/src/app/'+fixture.split('/').at(-1));
   const marker=await page.evaluate(()=>window.__hotProof);await writeFile(fixture,':root{--fpl-hot-proof: second}');
   await expect.poll(()=>page.evaluate(()=>getComputedStyle(document.documentElement).getPropertyValue('--fpl-hot-proof').trim()),{timeout:30000}).toBe('second');expect(await page.evaluate(()=>window.__hotProof)).toBe(marker);await expect(name).toHaveValue('热更新验收 · 保留当前输入');
   const renamed=page.waitForResponse(r=>r.request().method()==='PATCH'&&new URL(r.url()).pathname.includes('/projects/'));await name.press('Enter');expect((await renamed).status()).toBe(200);
   await execute(resolve(q.media_tools,'ffmpeg'),['-nostdin','-v','error','-f','lavfi','-i','color=c=blue:size=64x64','-frames:v','1','-y',resolve(dir,'待保存素材.png')]);
   await page.getByRole('button',{name:'上传素材',exact:true}).click();await page.getByLabel('上传项目素材文件',{exact:true}).setInputFiles(resolve(dir,'待保存素材.png'));await expect(page.getByLabel('待上传文件',{exact:true})).toContainText('待保存素材.png');
   before=await status();await info.attach('hmr-preserved-draft',{body:await page.screenshot({fullPage:true}),contentType:'image/png'});
  });
  await test.step('A real unsaved dialog refuses backend replacement and leaves the old boot running',async()=>{
   await writeFile(goFixture,'package main\nconst hotProofRevision = "native-source-watch"\n');await expect.poll(()=>logs.some(s=>s.includes('waiting')),{timeout:180000}).toBe(true);expect((await status()).boot_id).toBe(before.boot_id);await expect(page.getByRole('dialog',{name:'上传素材',exact:true})).toBeVisible();await expect(page.getByLabel('待上传文件',{exact:true})).toContainText('待保存素材.png');
   await info.attach('blocked-update-preserves-draft',{body:await page.screenshot({fullPage:true}),contentType:'image/png'});
  });
  await test.step('Save through the actual UI, then let the queued update restart only this backend and preserve identity/content',async()=>{
   const saved=page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname.endsWith('/node-uploads'));await page.getByRole('button',{name:'上传到项目',exact:true}).click();expect((await saved).status()).toBe(200);await expect(page.getByRole('dialog',{name:'上传素材',exact:true})).toBeHidden();
   await expect.poll(async()=>{const s=await status();return s.ready&&s.boot_id!==before.boot_id},{timeout:180000}).toBe(true);
   await expect(page.locator('.project-header-title')).toContainText('热更新验收 · 保留当前输入');
   const ready=await context.request.get(url+'/ready');expect((await ready.json()).capabilities).toContain('embedded-core');
   await expect.poll(()=>page.locator('.canvas-node img').evaluateAll(images=>images.length>0&&images.every(i=>i.complete&&i.naturalWidth>0)),{timeout:30000}).toBe(true);await expect(page.getByText('图片暂时无法读取',{exact:true})).toHaveCount(0);
   expect((await context.request.get(url+'/v1/auth/me')).status()).toBe(200);await info.attach('saved-reloaded-project',{body:await page.screenshot({fullPage:true}),contentType:'image/png'});
  });
  expect(models).toEqual([]);expect(errors).toEqual([]);expect(failedResponses.filter(r=>r.status!==503||r.path!=='/v1/app/editor-session')).toEqual([]);
 }catch(e){await info.attach('development-failure-page',{body:await page.screenshot({fullPage:true}),contentType:'image/png'});throw e}finally{
  await page.evaluate(async()=>{const r=await fetch('/v1/auth/me');if(!r.ok)return;const me=await r.json(),q={scope:JSON.stringify(['dsh-visual-workshop',me.user.id]),pending:[]};window.dispatchEvent(new CustomEvent('fpl:close-editor-session',{detail:q}));if(!q.pending.length)throw Error('No close handler');await Promise.all(q.pending)}).catch(e=>logs.push('cleanup: '+e.message));await page.goto('about:blank');
  let closeError;try{if(dev)await dev.close({stopBackend:true})}catch(e){closeError=e;logs.push('close error: '+e.message)}await unlink(fixture).catch(()=>{});await unlink(goFixture).catch(()=>{});await info.attach('source-development-summary',{body:Buffer.from(JSON.stringify({logs,modelsCalled:models.length,pageErrors:errors,consoleErrors,failedResponses},null,2)),contentType:'application/json'});if(closeError)throw closeError;
 }
});
