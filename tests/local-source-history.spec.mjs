import {createRequire} from 'node:module';
import {readFile} from 'node:fs/promises';
import {resolve} from 'node:path';
import {fileURLToPath} from 'node:url';
import {createHash} from 'node:crypto';
const {test,expect}=createRequire(new URL('../web/package.json',import.meta.url))('@playwright/test');
const repo=fileURLToPath(new URL('../',import.meta.url));
const sha=b=>createHash('sha256').update(b).digest('hex');

test('original navigation and historical creative details without writes or service restart',async({page,context},info)=>{
 info.annotations.push({type:'twp',description:'local-source.history'});
 const q=JSON.parse(await readFile(process.env.FPL_VISUAL_SOURCE_RUNTIME||resolve(repo,'.runtime/local-source.json'),'utf8'));
 const base=`http://127.0.0.1:${q.visual_port}`,api=base+'/v1/visual-workshop';
 const publication=JSON.parse(await readFile(resolve(q.visual_root,'source-publication.json'),'utf8'));
 const baseline=JSON.parse(await readFile(resolve(repo,'.local/image-read-debug/account-before-coverage.json'),'utf8'));
 const report={checks:[],pageErrors:[],badResponses:[],businessWrites:[],projects:0,cards:0,scenes:0,outputNodes:0,outputs:0};
 page.on('pageerror',e=>report.pageErrors.push(e.message));
 page.on('response',r=>{const path=new URL(r.url()).pathname;if(path.startsWith('/v1/')&&r.status()>=400)report.badResponses.push({status:r.status(),path:path.replace(/[a-f0-9-]{20,}/g,'<id>')})});
 page.on('request',r=>{const path=new URL(r.url()).pathname;if(path.startsWith('/v1/visual-workshop/')&&!['GET','HEAD','OPTIONS'].includes(r.method()))report.businessWrites.push({method:r.method(),path})});
 const get=async url=>{const r=await context.request.get(url);expect(r.status(),new URL(url).pathname).toBe(200);return r.json()};
 const shot=async name=>info.attach(name,{body:await page.screenshot({fullPage:true}),contentType:'image/png'});
 try{
  await test.step('Use existing local identity and navigate from Creative to Projects',async()=>{
   await page.goto(base+'/__desktop/entry');await page.getByRole('button',{name:'本地进入',exact:true}).click();
   await expect(page.getByRole('heading',{name:'我的创作项目',exact:true})).toBeVisible();
   expect((await get(base+'/v1/auth/me')).user.id).toBe(publication.account_id);
   await page.getByRole('button',{name:'返回首页',exact:true}).click();
   await expect(page.getByRole('heading',{name:'视觉创作工坊',exact:true})).toBeVisible();
   await expect(page.locator('img[src="/brand/visual-workshop-mark.png"]')).toBeVisible();
   await page.getByRole('button',{name:'创意工坊',exact:true}).click();
   await expect(page.getByRole('button',{name:/^方案包 视觉创作官方基础套装/})).toBeVisible({timeout:60000});await shot('creative-catalogue');
   await page.getByRole('button',{name:'项目',exact:true}).click();
   await page.waitForURL(base+'/apps/visual-workshop');await expect(page.getByRole('heading',{name:'我的创作项目',exact:true})).toBeVisible();
   await shot('creative-to-projects');report.checks.push('original local account, original brand, real catalogue, Creative → Projects');
  });
  await test.step('Read original card details and stored project documents through public APIs',async()=>{
   const projects=(await get(api+'/projects')).items;report.projects=projects.length;expect(projects.map(p=>p.id).sort()).toEqual(baseline.projects.map(p=>p.id).sort());
   const cards=await get(api+'/asset-cards');report.cards=cards.length;
   for(const card of cards){const detail=await get(api+'/asset-cards/'+card.id);expect(detail).toEqual(card)}
   for(const project of projects){
    const root=api+'/projects/'+project.id,canvas=await get(root+'/canvas');
    const before=sha(Buffer.from(JSON.stringify(canvas)));
    const links=await get(root+'/creation-links');expect(links.revision).toBeGreaterThanOrEqual(0);expect(Array.isArray(links.scenes)&&Array.isArray(links.objects)).toBe(true);
    const scenes=await get(root+'/previs-scenes');report.scenes+=scenes.length;
    for(const scene of scenes){const detail=await get(root+'/previs-scenes/'+scene.id);expect(detail.id).toBe(scene.id);expect(detail.revision).toBe(scene.revision);expect(detail.document.version).toBe(1)}
    const selected=canvas.nodes.find(n=>n.final_output_id)||canvas.nodes.find(n=>['image','video','audio','text'].includes(n.kind));
    if(selected){
     const url=root+'/nodes/'+encodeURIComponent(selected.id)+'/outputs';
     const history=await get(url+'?page=1&page_size=100');report.outputNodes++;report.outputs+=history.total;
     expect(history.total).toBeGreaterThanOrEqual(history.items.length);
     for(const output of history.items){expect(output.node_id).toBe(selected.id);expect(typeof output.is_final).toBe('boolean');if(output.input_revision)expect(output.input_revision.kind).toBe(output.kind)}
     if(history.items.length){const newest=history.items[0];expect(await get(url+'/'+newest.id)).toEqual(newest)}
    }
    expect(sha(Buffer.from(JSON.stringify(await get(root+'/canvas'))))).toBe(before);
   }
   expect(report.cards).toBeGreaterThan(0);expect(report.outputs).toBeGreaterThan(0);
   report.checks.push('all owned card details, every original project’s creation links and previs scenes, representative node output histories, unchanged original canvases');
  });
  expect(report.pageErrors).toEqual([]);expect(report.badResponses).toEqual([]);expect(report.businessWrites).toEqual([]);
 }finally{
  await page.evaluate(async()=>{
   const r=await fetch('/v1/auth/me');if(!r.ok)return;const me=await r.json();
   const request={scope:JSON.stringify(['dsh-visual-workshop',me.user.id]),pending:[]};
   window.dispatchEvent(new CustomEvent('fpl:close-editor-session',{detail:request}));await Promise.all(request.pending);
  }).catch(()=>{});
  await info.attach('history-summary',{body:Buffer.from(JSON.stringify(report,null,2)),contentType:'application/json'});
 }
});
