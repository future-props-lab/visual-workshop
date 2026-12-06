import {createRequire} from 'node:module';import {readFile} from 'node:fs/promises';import {fileURLToPath} from 'node:url';import {resolve} from 'node:path';import {createHash} from 'node:crypto';import {execFile} from 'node:child_process';import {promisify} from 'node:util';
const repo=fileURLToPath(new URL('../',import.meta.url)),{test,expect}=createRequire(resolve(repo,'web/package.json'))('@playwright/test'),execute=promisify(execFile),sha=x=>createHash('sha256').update(JSON.stringify(x)).digest('hex');
test('live original reference editor, playback and deletion preview remain usable without audit writes',async({page,context},info)=>{
 info.annotations.push({type:'twp',description:'originals.live-ui'});const q=JSON.parse(await readFile(resolve(repo,'.runtime/local-source.json'),'utf8')),before=JSON.parse(await readFile(resolve(repo,'.local/image-read-debug/account-before-coverage.json'),'utf8')),origin=process.env.FPL_SOURCE_UI_ORIGIN??`http://127.0.0.1:${q.visual_port}`;
 const report={checks:[],mediaFailures:[],otherResponses:[],pageErrors:[],modelsCalled:0,businessWrites:[],concurrentSaves:[]};const get=async path=>{const r=await context.request.get(origin+path);expect(r.status()).toBe(200);return r.json()};
 const screenshot=async name=>info.attach(name,{body:await page.screenshot({fullPage:true}),contentType:'image/png'});
 // This is a read-only inspection of real content. Fail and block any
 // unexpected editor write rather than allowing a regression to alter it.
 await page.route('**/v1/visual-workshop/**',route=>{const r=route.request(),p=new URL(r.url()).pathname;return !['GET','HEAD','OPTIONS'].includes(r.method())&&!(r.method()==='POST'&&p==='/v1/visual-workshop/asset-card-links')?route.abort('blockedbyclient'):route.continue()});
 page.on('pageerror',e=>report.pageErrors.push(e.message));page.on('response',r=>{if(r.status()>=400&&new URL(r.url()).pathname.startsWith('/v1/')){const record={status:r.status(),path:new URL(r.url()).pathname};(record.path.startsWith('/v1/files/')?report.mediaFailures:report.otherResponses).push(record)}});page.on('request',r=>{if(r.method()==='POST'&&/generation-batches|image-generations|video-generations/.test(r.url()))report.modelsCalled++;const p=new URL(r.url()).pathname;if(p.startsWith('/v1/visual-workshop/')&&!['GET','HEAD','OPTIONS'].includes(r.method())&&!(r.method()==='POST'&&p==='/v1/visual-workshop/asset-card-links'))report.businessWrites.push({method:r.method(),path:p})});
 try{
  await test.step('Enter the original machine account and inspect all three previously broken card families',async()=>{
   await page.goto(origin+'/__desktop/entry');await page.getByRole('button',{name:'本地进入',exact:true}).click();await expect(page.getByRole('heading',{name:'我的创作项目',exact:true})).toBeVisible();expect(sha((await get('/v1/auth/me')).user.id)).toBe(before.accountSHA256);
   await page.goto(origin+'/apps/visual-workshop/card-library');await expect(page.getByRole('heading',{name:'设定库',exact:true})).toBeVisible();
   for(const keyword of ['Kimi','椎名真由理','APT.']){await page.locator('.card-library-actions input').fill(keyword);await expect(page.locator('.card-family-title').filter({hasText:keyword}).first()).toBeVisible();await expect.poll(()=>page.locator('.card-library-family .fpl-image-preview').evaluateAll(previews=>{const visible=previews.filter(p=>{const r=p.getBoundingClientRect();let left=Math.max(0,r.left),right=Math.min(innerWidth,r.right),top=Math.max(0,r.top),bottom=Math.min(innerHeight,r.bottom);for(let a=p.parentElement;a;a=a.parentElement){const css=getComputedStyle(a),b=a.getBoundingClientRect();if(css.overflowX!=='visible'){left=Math.max(left,b.left);right=Math.min(right,b.right)}if(css.overflowY!=='visible'){top=Math.max(top,b.top);bottom=Math.min(bottom,b.bottom)}}return right>left&&bottom>top});return visible.length>0&&visible.every(p=>{const i=p.querySelector('img');return i?.complete&&i.naturalWidth>0})}),{timeout:120000}).toBe(true);await expect(page.getByText('图片暂时无法读取',{exact:true})).toHaveCount(0);await screenshot('original-card-'+keyword);report.checks.push(keyword+' adopted cover decoded')}
  });
  await test.step('Open the original project and its latest saved nodes, inspect G001 reference thumbnails, and retain its complete document SHA',async()=>{
   const id=before.projects.find(p=>p.document?.nodes.some(n=>n.kind==='video'&&/^G001/.test(n.title)))?.id;expect(id).toBeTruthy();const canvas=await get('/v1/visual-workshop/projects/'+id+'/canvas'),g001=canvas.nodes.find(n=>n.kind==='video'&&/^G001/.test(n.title));expect(g001).toBeTruthy();
   await page.goto(origin+'/apps/visual-workshop/projects/'+id+'/canvas');await expect(page.locator('.visual-canvas')).toBeVisible({timeout:30000});await page.getByLabel('搜索文件',{exact:true}).fill('G001');await page.locator('button.board-material[data-amadeus-id="'+g001.id+'"]').click();
   await page.getByRole('button',{name:'看板',exact:true}).click();
   const editor=page.locator('.board-workbench[data-amadeus-id="'+g001.id+'"] .board-bound-input-editor');await expect(editor).toBeVisible();
   await expect.poll(()=>editor.locator('img').evaluateAll(images=>images.length>=4&&images.every(i=>i.complete&&i.naturalWidth>0)),{timeout:120000}).toBe(true);await expect(editor.getByText('图片暂时无法读取',{exact:true})).toHaveCount(0);
   const video=page.locator('.board-workbench[data-amadeus-id="'+g001.id+'"] video').first();await expect.poll(()=>video.evaluate(v=>v.readyState>=2&&v.videoWidth>0&&v.videoHeight>0&&v.duration>0),{timeout:120000}).toBe(true);
   await video.evaluate(async v=>{v.muted=true;await v.play()});await expect.poll(()=>video.evaluate(v=>v.currentTime),{timeout:10000}).toBeGreaterThan(0.1);await video.evaluate(v=>v.pause());
   await screenshot('original-g001-reference-editor-decoded');
   const after=await get('/v1/visual-workshop/projects/'+id+'/canvas');expect(after.revision).toBeGreaterThanOrEqual(canvas.revision);if(after.revision===canvas.revision)expect(sha(after)).toBe(sha(canvas));else report.concurrentSaves.push({project:id,from:canvas.revision,to:after.revision});report.checks.push('original G001 reference editor, decoded images and actual video playback');
  });
  await test.step('Read the real project deletion impact and cancel without deleting any original content',async()=>{
   const projects=await get('/v1/visual-workshop/projects');
   await page.goto(origin+'/apps/visual-workshop');await expect(page.locator('.workshop-project-grid')).toBeVisible();
   await page.locator('.workshop-project-card').first().getByRole('button',{name:'删除',exact:true}).click();
   const dialog=page.locator('.project-deletion-dialog');await expect(dialog).toBeVisible();
   await expect(dialog.getByRole('button',{name:'确认删除',exact:true})).toBeEnabled({timeout:120000});
   await expect(dialog.getByText('关联内容读取失败，请重试后再确认删除。',{exact:true})).toHaveCount(0);
   await screenshot('original-project-deletion-preview');await dialog.getByRole('button',{name:'取消',exact:true}).click();
   await expect(dialog).toBeHidden();const after=await get('/v1/visual-workshop/projects');for(const p of projects.items)expect(after.items.some(a=>a.id===p.id)).toBe(true);
   report.checks.push('project deletion impact available; cancelled without deleting content');
  });
  await test.step('Confirm the real process only owns its business listener and has no connection to the shared Core',async()=>{
   const status=JSON.parse((await execute(q.visual_binary,['status','--data-root',q.visual_root])).stdout);const network=(await execute('lsof',['-nP','-a','-p',String(status.pid),'-iTCP'])).stdout;const listens=network.split('\n').filter(l=>l.includes('(LISTEN)'));expect(listens).toHaveLength(1);expect(listens[0]).toContain('127.0.0.1:'+q.visual_port);expect(network).not.toContain(':19310');report.checks.push('one business listener, no shared Core connection');
  });
  expect(report.mediaFailures).toEqual([]);expect(report.pageErrors).toEqual([]);expect(report.modelsCalled).toBe(0);
 }catch(e){await screenshot('original-ui-failure');throw e}finally{
  await page.evaluate(async()=>{const r=await fetch('/v1/auth/me');if(!r.ok)return;const me=await r.json(),q={scope:JSON.stringify(['dsh-visual-workshop',me.user.id]),pending:[]};window.dispatchEvent(new CustomEvent('fpl:close-editor-session',{detail:q}));if(!q.pending.length)throw Error('Missing close handler');await Promise.all(q.pending)}).catch(()=>{});await page.goto('about:blank');await info.attach('original-ui-summary',{body:Buffer.from(JSON.stringify(report,null,2)),contentType:'application/json'});expect(report.businessWrites).toEqual([]);expect(report.modelsCalled).toBe(0);
 }
});
