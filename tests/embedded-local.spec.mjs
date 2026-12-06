import {createRequire} from 'node:module';
import {execFile} from 'node:child_process';
import {promisify} from 'node:util';
import {readFile,mkdir} from 'node:fs/promises';
import {fileURLToPath} from 'node:url';
import {resolve} from 'node:path';
import {createHash} from 'node:crypto';
const {test,expect}=createRequire(new URL('../web/package.json',import.meta.url))('@playwright/test');
const execute=promisify(execFile),repo=fileURLToPath(new URL('../',import.meta.url));

test('normal Visual CLI starts one backend with local identity, projects and configuration exchange',async({page,context},info)=>{
 info.annotations.push({type:'twp',description:'embedded.local'});
 const binary=resolve(repo,process.env.FPL_EMBEDDED_VISUAL_BINARY||'.runtime/fpl-visual-embedded');
 const current=JSON.parse(await readFile(resolve(repo,'.runtime/local-source.json'),'utf8'));
 const parent=resolve(repo,'.local/embedded-local-browser',`${Date.now()}-${process.pid}`);await mkdir(parent,{recursive:true,mode:0o700});
 const root=resolve(parent,'visual'),port=18482,base=`http://127.0.0.1:${port}`;
 const report={mode:'embedded',modelsCalled:0,pageErrors:[],businessOrigins:[],checks:[],binarySHA256:createHash('sha256').update(await readFile(binary)).digest('hex')};
 const env={...process.env,FPL_RESOURCE_LIBRARY_ROOT:current.resource_root||'',FPL_MEDIA_ENGINE_PYTHON:current.media_python,FPL_MEDIA_ENGINE_SCRIPT:current.media_script,FPL_MEDIA_ENGINE_TOOL_DIRECTORY:current.media_tools};
 const cli=async(action,args=[])=>{const r=await execute(binary,[action,'--data-root',root,...args],{env,timeout:120000,maxBuffer:1<<20});return r.stdout.trim()?JSON.parse(r.stdout):null};
 page.on('pageerror',e=>report.pageErrors.push(e.message));
 page.on('request',r=>{const u=new URL(r.url());if(u.pathname.startsWith('/v1/')){report.businessOrigins.push(u.origin);if(r.method()==='POST'&&/\/(generation-batches|image-generations|video-generations|audio-generations)/.test(u.pathname))report.modelsCalled++}});
 const shot=async name=>info.attach(name,{body:await page.screenshot({fullPage:true}),contentType:'image/png'});
 const closeEditor=async()=>page.evaluate(async()=>{const me=await (await fetch('/v1/auth/me')).json();const q={scope:JSON.stringify(['dsh-visual-workshop',me.user.id]),pending:[]};window.dispatchEvent(new CustomEvent('fpl:close-editor-session',{detail:q}));await Promise.all(q.pending)});
 let started=false,project;
 try{
  await test.step('Initialize and start only the normal Visual executable',async()=>{
   await cli('init',['--port',String(port)]);
   const state=await cli('start',['--port',String(port),'--web-root',current.web_root]);started=true;expect(state.ready).toBe(true);expect(state.service).toBe('dsh-visual-workshop');
   const ready=await (await context.request.get(base+'/ready')).json();expect(ready.capabilities).toContain('embedded-core');report.checks.push('normal init/start; only Visual executable and application port');
  });
  await test.step('Use local entry and save a project with the original UI',async()=>{
   await page.goto(base+'/__desktop/entry');await expect(page.getByRole('button',{name:'本地进入',exact:true})).toBeVisible();await shot('embedded-local-entry');
   await page.getByRole('button',{name:'本地进入',exact:true}).click();await page.waitForURL(base+'/apps/visual-workshop');await expect(page.getByRole('heading',{name:'我的创作项目',exact:true})).toBeVisible();
   const creation=page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname==='/v1/visual-workshop/projects');await page.getByRole('button',{name:'新建项目',exact:true}).click();const created=await creation;expect(created.status()).toBe(200);project=await created.json();await expect(page.locator('.visual-canvas')).toBeVisible();await shot('embedded-project');
   report.checks.push('local machine identity without separate authorization; direct application home; UI project creation');
  });
  await test.step('Exchange model config through public application APIs without plaintext keys',async()=>{
   const csrf=(await context.cookies()).find(c=>c.name==='dsh_visual_workshop_csrf').value;
   const headers={Origin:base,'X-CSRF-Token':csrf};
   const created=await context.request.post(base+'/v1/core/model-providers',{headers,data:{expected_catalog_revision:0,name:'Isolated exchange',kind:'openai',api_key:'synthetic-only-not-a-real-key'}});expect(created.status()).toBe(200);
   const exported=await context.request.get(base+'/v1/core/model-config/export');expect(exported.status()).toBe(200);const raw=await exported.text();expect(raw).not.toContain('synthetic-only-not-a-real-key');const document=JSON.parse(raw);expect(document.credentials_included).toBe(false);
   const imported=await context.request.post(base+'/v1/core/model-config/imports',{headers,data:{expected_catalog_revision:1,mode:'merge',document}});expect(imported.status()).toBe(200);const result=await imported.json();expect(Object.keys(result.mapping.providers)).toHaveLength(1);expect(result.catalog.providers.filter(p=>p.has_api_key)).toHaveLength(1);
   report.checks.push('public config export/import; imported providers get separate IDs and no existing key; no model execution');
  });
  await test.step('Gracefully restart the single backend and retain the project and account',async()=>{
   await closeEditor();await page.goto('about:blank');expect((await cli('stop')).running).toBe(false);started=false;
   expect((await cli('start',['--port',String(port),'--web-root',current.web_root])).ready).toBe(true);started=true;
   await page.goto(`${base}/apps/visual-workshop/projects/${project.id}/canvas`);await expect(page.locator('.visual-canvas')).toBeVisible();
   const saved=await context.request.get(base+'/v1/visual-workshop/projects/'+project.id);expect(saved.status()).toBe(200);expect((await saved.json()).id).toBe(project.id);await shot('embedded-restarted');
   report.checks.push('same-root application-only restart retains identity, project and independent model catalogue');
  });
  expect([...new Set(report.businessOrigins)]).toEqual([base]);expect(report.pageErrors).toEqual([]);expect(report.modelsCalled).toBe(0);
 }finally{
  if(started){await closeEditor().catch(()=>{});await page.goto('about:blank').catch(()=>{});try{report.stop=await cli('stop')}catch(e){report.stopError=e.message}}
  await info.attach('embedded-summary',{body:Buffer.from(JSON.stringify(report,null,2)),contentType:'application/json'});
 }
});
