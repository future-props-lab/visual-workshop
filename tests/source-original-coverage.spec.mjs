import {createRequire} from 'node:module';import {readFile,writeFile} from 'node:fs/promises';import {resolve} from 'node:path';import {fileURLToPath} from 'node:url';import {createHash} from 'node:crypto';import {execFile} from 'node:child_process';import {promisify} from 'node:util';
const repo=fileURLToPath(new URL('../',import.meta.url)),{test,expect}=createRequire(resolve(repo,'web/package.json'))('@playwright/test'),execute=promisify(execFile),sha=x=>createHash('sha256').update(JSON.stringify(x)).digest('hex');
test('every published original and current project asset is readable with unchanged original account and project documents',async({page,context},info)=>{
 info.annotations.push({type:'twp',description:'originals.all-projects'});
 const q=JSON.parse(await readFile(resolve(repo,'.runtime/local-source.json'),'utf8')),before=JSON.parse(await readFile(resolve(repo,'.local/image-read-debug/account-before-coverage.json'),'utf8')),originalBefore=JSON.parse(await readFile(resolve(repo,'.local/image-read-debug/account-before-embedded.json'),'utf8')),handover=JSON.parse(await readFile(resolve(repo,'.local/image-read-debug/original-handover.json'),'utf8')),origin=`http://127.0.0.1:${q.visual_port}`;
 const report={state:'running',projects:0,cards:0,contentChecked:0,previewsDecoded:0,videoInfoRead:0,bytes:0,assets:[],failures:[],reconnections:[],pageErrors:[],modelsCalled:0};
 const referenced=new Set();const collect=v=>{if(!v||typeof v!=='object')return;if(Array.isArray(v)){for(const x of v)collect(x);return}for(const [k,value] of Object.entries(v)){if(/(?:^|_)(asset|file|image|video|audio)s?(?:_|$)/.test(k)&&!/(?:card|task|project)_ids?$/.test(k)){for(const x of Array.isArray(value)?value:[value])if(typeof x==='string'&&/^[a-f0-9-]{36}$/.test(x))referenced.add(x)}collect(value)}};
 const progress=resolve(repo,'.local/image-read-debug/all-original-progress.json');const persist=()=>writeFile(progress,JSON.stringify(report,null,2),{mode:0o600});
 const get=async path=>{const r=await context.request.get(origin+path,{timeout:120000});expect(r.status(),path).toBe(200);return r.json()};
 page.on('pageerror',e=>report.pageErrors.push(e.message));page.on('request',r=>{if(r.method()==='POST'&&/generation-batches|image-generations|video-generations/.test(r.url()))report.modelsCalled++});
 try{
  await test.step('Verify the committed embedded handover, original local identity, and every unchanged project document',async()=>{
   expect(handover.businessUnchanged).toBe(true);expect(handover.before).toEqual(handover.after);report.businessDatabaseDigestsPreserved=Object.keys(handover.before).length;expect(before.accountSHA256).toBe(originalBefore.accountSHA256);expect(before.originals).toEqual(originalBefore.originals);expect(before.projects.map(p=>p.id).sort()).toEqual(originalBefore.projects.map(p=>p.id).sort());report.postHandoverChanges={cardsBefore:originalBefore.cards,cardsNow:before.cards,projects:before.projects.filter(p=>p.canvasSHA256!==originalBefore.projects.find(o=>o.id===p.id)?.canvasSHA256).map(p=>({id:p.id,revision:p.revision,updated_at:p.updated_at,nodes:p.nodes}))};
   expect(q.version).toBe(2);const owner=JSON.parse(await readFile(q.visual_root+'/go-owner.json','utf8'));expect(owner.embedded_core).toBe(true);
   const journal=JSON.parse(await readFile(q.visual_root+'/.embedded-source-switch.json','utf8'));expect(journal.State).toBe('committed');
   await page.goto(origin+'/__desktop/entry');await expect(page.getByText('使用本机账号',{exact:true})).toBeVisible();await info.attach('original-account-local-entry',{body:await page.screenshot({fullPage:true}),contentType:'image/png'});await page.getByRole('button',{name:'本地进入',exact:true}).click();await expect(page.getByRole('heading',{name:'我的创作项目',exact:true})).toBeVisible();
   expect(sha((await get('/v1/auth/me')).user.id)).toBe(before.accountSHA256);const projects=(await get('/v1/visual-workshop/projects')).items;expect(projects.map(p=>p.id).sort()).toEqual(before.projects.map(p=>p.id).sort());report.projects=projects.length;
   for(const p of before.projects){const canvas=await get('/v1/visual-workshop/projects/'+p.id+'/canvas');expect(sha(canvas),p.id).toBe(p.canvasSHA256);collect(canvas)}
   const cards=await get('/v1/visual-workshop/asset-cards');expect(sha(cards)).toBe(before.cardsSHA256);report.cards=cards.length;collect(cards);
   expect(before.modelsSHA256).toBe(originalBefore.modelsSHA256);expect(sha(await get('/v1/core/model-providers'))).toBe(originalBefore.modelsSHA256);expect((await get('/v1/core/integrations/skills')).items).toHaveLength(before.skills);
   expect((await get('/ready')).capabilities).toContain('embedded-core');await persist();
  });
  await test.step('Stream every original through the application API and compare full SHA; decode every image and video thumbnail',async()=>{
   const originals=new Map(before.originals.map(o=>[o.id,o])),all=new Map(before.assets.map(a=>[a.id,a]));for(const o of before.originals)all.set(o.id,{...all.get(o.id),...o});for(const id of referenced)if(!all.has(id))all.set(id,{id});report.referencedAssets=referenced.size;report.referencesOutsidePublishedOrCurrentIndex=[...referenced].filter(id=>!originals.has(id)&&!before.assets.some(a=>a.id===id));
   const pending=[...all.values()];report.expectedAssets=pending.length;const cookie=(await context.cookies(origin)).map(c=>c.name+'='+c.value).join(';');const decoder=await context.newPage();
   let next=0;
   const check=async(asset,attempt=0)=>{
    const record={id:asset.id};
    try{
     const r=await fetch(origin+'/v1/files/'+asset.id+'/content',{headers:{Cookie:cookie},redirect:'error',signal:AbortSignal.timeout(180000)});record.status=r.status;record.mime=r.headers.get('content-type');record.kind=r.headers.get('x-fpl-file-kind');
     if(!r.ok){const problem=await r.json();throw Error(`${r.status}: ${problem.code||problem.title}`)}
     const digest=createHash('sha256');let bytes=0;for await(const chunk of r.body){digest.update(chunk);bytes+=chunk.length}record.sha256=digest.digest('hex');record.bytes=bytes;
     const original=originals.get(asset.id);if(original&&record.sha256!==original.sha256)throw Error('Original full SHA mismatch');if(typeof asset.bytes==='number'&&asset.bytes!==bytes)throw Error('Original length mismatch');
     if(['image','video'].includes(record.kind)||/^(image|video)\//.test(record.mime)){
      const preview=await fetch(origin+'/v1/files/'+asset.id+'/thumbnail?size=320',{headers:{Cookie:cookie},redirect:'error',signal:AbortSignal.timeout(180000)});
      if(!preview.ok){const p=await preview.json();throw Error(`thumbnail ${preview.status}: ${p.code||p.title}`)}
      const data=Buffer.from(await preview.arrayBuffer()),mime=preview.headers.get('content-type');
      record.preview=await decoder.evaluate(async({encoded,mime})=>{const binary=atob(encoded),bytes=Uint8Array.from(binary,c=>c.charCodeAt(0)),url=URL.createObjectURL(new Blob([bytes],{type:mime}));try{const image=new Image();image.src=url;await image.decode();if(!image.naturalWidth||!image.naturalHeight)throw Error('Empty preview');return {width:image.naturalWidth,height:image.naturalHeight}}finally{URL.revokeObjectURL(url)}},{encoded:data.toString('base64'),mime});
     }
     if(record.kind==='video'||record.mime.startsWith('video/')){
      const r=await fetch(origin+'/v1/files/'+asset.id+'/media-info',{headers:{Cookie:cookie},redirect:'error',signal:AbortSignal.timeout(60000)});if(!r.ok){const p=await r.json();throw Error('video info '+r.status+': '+(p.code||p.title))}
      const info=await r.json();expect(Object.keys(info).sort()).toEqual(['alpha_channel','codec','container','pixel_format']);expect(['present','absent','unknown']).toContain(info.alpha_channel);expect(typeof info.codec).toBe('string');expect(typeof info.container).toBe('string');record.videoInfo=info;
     }
     report.contentChecked++;report.bytes+=bytes;if(record.preview)report.previewsDecoded++;if(record.videoInfo)report.videoInfoRead++;
    }catch(e){
     const code=e.cause?.code||e.code;
     if(attempt<2&&['ECONNREFUSED','ECONNRESET','EPIPE','UND_ERR_SOCKET'].includes(code)){
      report.reconnections.push({id:asset.id,attempt:attempt+1,code,at:new Date().toISOString()});await persist();
      let ready=false;const deadline=Date.now()+60000;
      while(Date.now()<deadline){try{const r=await fetch(origin+'/ready',{signal:AbortSignal.timeout(2000)});const s=await r.json();if(r.ok&&s.application==='dsh-visual-workshop'&&s.ready===true){ready=true;break}}catch{}await new Promise(r=>setTimeout(r,1000))}
      if(ready)return check(asset,attempt+1);
     }
     record.error=e.message+(code?' ('+code+')':'');report.failures.push({id:asset.id,error:record.error});
    }
    report.assets.push(record);if(report.assets.length%25===0)await persist();
   };
   await Promise.all(Array.from({length:3},async()=>{while(next<pending.length)await check(pending[next++])}));await decoder.close();await persist();expect(report.assets).toHaveLength(pending.length);expect(report.failures).toEqual([]);
  });
  await test.step('Confirm no project documents or cards changed during this read-only audit',async()=>{
   for(const p of before.projects)expect(sha(await get('/v1/visual-workshop/projects/'+p.id+'/canvas')),p.id).toBe(p.canvasSHA256);
   expect(sha(await get('/v1/visual-workshop/asset-cards'))).toBe(before.cardsSHA256);
  });
  expect(report.modelsCalled).toBe(0);expect(report.pageErrors).toEqual([]);report.state='passed';
 }catch(e){report.state='failed';await info.attach('original-coverage-failure',{body:await page.screenshot({fullPage:true}),contentType:'image/png'});throw e}finally{
  await persist();await info.attach('all-original-coverage',{body:Buffer.from(JSON.stringify(report,null,2)),contentType:'application/json'});
  await page.evaluate(async()=>{const r=await fetch('/v1/auth/me');if(!r.ok)return;const me=await r.json(),q={scope:JSON.stringify(['dsh-visual-workshop',me.user.id]),pending:[]};window.dispatchEvent(new CustomEvent('fpl:close-editor-session',{detail:q}));if(!q.pending.length)throw Error('Missing close handler');await Promise.all(q.pending)}).catch(()=>{});await page.goto('about:blank');
 }
});
