import {createRequire} from 'node:module';
import {readFile} from 'node:fs/promises';
import {resolve} from 'node:path';
import {fileURLToPath} from 'node:url';
const repo=fileURLToPath(new URL('../',import.meta.url));
const require=createRequire(resolve(repo,'web/package.json'));
const {test,expect,_electron}=require('@playwright/test');

test('Go source desktop enters original account and closes only after editor save',async({},info)=>{
 info.annotations.push({type:'twp',description:'local-source.desktop'});
 const q=JSON.parse(await readFile(process.env.FPL_VISUAL_SOURCE_RUNTIME||resolve(repo,'.runtime/local-source.json'),'utf8'));
 const publication=JSON.parse(await readFile(resolve(q.visual_root,'source-publication.json'),'utf8'));
 const origin=process.env.FPL_VISUAL_SOURCE_ORIGIN??`http://127.0.0.1:${q.visual_port}`;
 const env={...process.env,FPL_VISUAL_LOCAL_URL:origin+'/__desktop/entry',FPL_VISUAL_LOCAL_STATE:info.outputPath('private-profile')};delete env.ELECTRON_RUN_AS_NODE;
 const app=await _electron.launch({executablePath:createRequire(resolve(repo,'desktop/package.json'))('electron'),args:[resolve(repo,'desktop/local-source.mjs')],cwd:repo,env,timeout:30000});
 let closed=false;
 try{
  const page=await app.firstWindow();
  let modelsCalled=0;const pageErrors=[];
  page.on('pageerror',e=>pageErrors.push(e.message));
  page.on('request',r=>{if(r.method()==='POST'&&/\/(generation-batches|image-generations|video-generations|audio-generations)/.test(new URL(r.url()).pathname))modelsCalled++});
  await test.step('Open the existing source shell directly at local entry',async()=>{
   await expect(page.getByRole('button',{name:'本地进入',exact:true})).toBeVisible();await page.getByRole('button',{name:'本地进入',exact:true}).click();await expect(page.getByRole('heading',{name:'我的创作项目',exact:true})).toBeVisible();
   const account=await page.evaluate(async()=>{const r=await fetch('/v1/auth/me');return(await r.json()).user.id});expect(account).toBe(publication.account_id);
   await expect(page.locator('.workshop-project-grid')).toBeVisible();
   await expect(page.getByText('正在读取项目',{exact:true})).toHaveCount(0);
   await expect.poll(()=>page.locator('.project-cover-preview[data-kind="image"]').evaluateAll(covers=>{
    const visible=covers.filter(c=>{const r=c.getBoundingClientRect();return r.bottom>0&&r.top<innerHeight});
    return visible.length>0&&visible.every(c=>{const image=c.querySelector('img');return image?.complete&&image.naturalWidth>0});
   }),{timeout:120000}).toBe(true);
   await info.attach('desktop-original-projects',{body:await page.screenshot(),contentType:'image/png'});
  });
  await test.step('Close through the native window save protocol',async()=>{
   const done=app.waitForEvent('close');await app.evaluate(({BrowserWindow})=>BrowserWindow.getAllWindows()[0].close());await done;closed=true;
  });
  expect(pageErrors).toEqual([]);expect(modelsCalled).toBe(0);
  await info.attach('desktop-result',{body:Buffer.from(JSON.stringify({originalAccount:true,nativeWindowClosedAfterSave:closed,modelsCalled,pageErrors})),contentType:'application/json'});
 }finally{if(!closed)await app.close()}
});
