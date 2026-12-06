import {createRequire} from 'node:module';
import {readFile} from 'node:fs/promises';
import {execFile} from 'node:child_process';
import {promisify} from 'node:util';
import {resolve} from 'node:path';
import {fileURLToPath} from 'node:url';
import {createHash} from 'node:crypto';

const repo=fileURLToPath(new URL('../',import.meta.url));
const {test,expect}=createRequire(resolve(repo,'web/package.json'))('@playwright/test');
const execute=promisify(execFile),sha=b=>createHash('sha256').update(b).digest('hex');

test('original Visual public history remains read-only while independent new content survives normal restart',async({page,context},info)=>{
  info.annotations.push({type:'twp',description:'public-history.visual-restart'});
  const q=JSON.parse(await readFile(resolve(repo,'.runtime/local-source.json'),'utf8'));
  const baseline=JSON.parse(await readFile(resolve(repo,'.local/image-read-debug/account-before-embedded.json'),'utf8'));
  const origin='http://127.0.0.1:'+q.visual_port;
  const report={checks:[],externalRequests:[],modelsCalled:0,pageErrors:[],workFiles:0};
  page.on('pageerror',e=>report.pageErrors.push(e.message));
  page.on('request',r=>{const u=new URL(r.url());if(/^https?:/.test(u.protocol)&&u.origin!==origin)report.externalRequests.push(u.origin);if(r.method()==='POST'&&/generation-batches|image-generations|video-generations|audio-generations|model-turn/.test(u.pathname))report.modelsCalled++});
  const get=async path=>{const r=await context.request.get(origin+path);expect(r.status(),path).toBe(200);return r.json()};
  let headers={},summary,old,current,message,owner;
  async function close(){if(!page.url().startsWith(origin+'/'))return;await page.evaluate(async()=>{const r=await fetch('/v1/auth/me');if(!r.ok)return;const me=await r.json(),d={scope:JSON.stringify(['dsh-visual-workshop',me.user.id]),pending:[]};window.dispatchEvent(new CustomEvent('fpl:close-editor-session',{detail:d}));if(!d.pending.length)throw Error('Missing save handler');await Promise.all(d.pending)});await page.goto('about:blank');await page.waitForLoadState('networkidle')}
  const cli=async action=>JSON.parse((await execute(process.execPath,[resolve(repo,'scripts/application.mjs'),action],{cwd:repo,timeout:180000})).stdout);
  try{
    await test.step('Enter the original local account and verify preserved conversations, runs, events and attachments',async()=>{
      await page.goto(origin+'/__desktop/entry');await page.getByRole('button',{name:'本地进入',exact:true}).click();await expect(page.getByRole('heading',{name:'我的创作项目',exact:true})).toBeVisible();
      owner=(await get('/v1/auth/me')).user.id;expect(sha(JSON.stringify(owner))).toBe(baseline.accountSHA256);
      const csrf=(await context.cookies(origin)).find(c=>c.name.endsWith('_csrf')&&c.name!=='core_csrf');expect(csrf).toBeTruthy();headers={Origin:origin,'X-CSRF-Token':csrf.value};
      summary=await get('/v1/amadeus/source-history');expect(summary.State).toBe('committed_observation_only');expect(summary.UnknownJobs).toBe(1);expect(summary.Files).toBe(9);expect(summary.Rows.amadeus_native_jobs).toBe(20);
      old=(await get('/v1/amadeus/conversations')).items.filter(c=>c.observation_only);expect(old).toHaveLength(3);
      let messages=0,runs=0,events=0;
      for(const item of old){
        expect(item.executor_kind).toBe('code-agent');expect(item.agent_id).toBe('codex');
        item.detail=await get('/v1/amadeus/conversations/'+item.id);item.history=await get('/v1/amadeus/conversations/'+item.id+'/runs');messages+=item.detail.messages.length;runs+=item.history.length;events+=item.history.reduce((n,r)=>n+r.events.length,0);
        for(const f of (await get('/v1/amadeus/conversations/'+item.id+'/files')).items){const r=await context.request.get(origin+'/v1/amadeus/conversations/'+item.id+'/files/'+encodeURIComponent(f.kind)+'/'+encodeURIComponent(f.name));expect(r.status()).toBe(200);const bytes=await r.body();expect(bytes.length).toBe(f.bytes);expect(sha(bytes)).toBe(f.sha256);report.workFiles++}
      }
      expect({messages,runs,events}).toEqual({messages:12,runs:7,events:117});expect(report.workFiles).toBe(5);Object.assign(report,{messages,runs,events,unknownJobs:summary.UnknownJobs});report.checks.push('same original account; three code-agent conversations, all messages/runs/events and five ordinary attachment bytes retained');
    });
    await test.step('Inspect historical UI and refuse old mutations without running an agent',async()=>{
      await page.goto(origin+'/amadeus?conversation='+encodeURIComponent(old[0].id));await expect(page.locator('.amadeus-window')).toBeVisible();await expect(page.getByText('迁入历史只读，原状态与未知任务保留。',{exact:true})).toBeVisible();await expect(page.getByRole('textbox',{name:'向 Amadeus 提问',exact:true})).toHaveCount(0);await expect(page.locator('.amadeus-message').first()).toBeVisible();await expect(page.getByRole('button',{name:/^(继续对话|批准并执行|执行已批准操作|执行计划)$/})).toHaveCount(0);
      await info.attach('original-visual-readonly-history',{body:await page.screenshot(),contentType:'image/png'});
      await page.getByRole('button',{name:'会话文件',exact:true}).click();await expect(page.getByRole('dialog',{name:'会话文件',exact:true})).toBeVisible();await expect(page.locator('.amadeus-file-row').first()).toBeVisible();await info.attach('original-visual-history-files',{body:await page.screenshot(),contentType:'image/png'});await page.locator('.amadeus-file-row').first().getByRole('button',{name:'预览',exact:true}).click();const preview=page.getByRole('complementary',{name:'文件预览',exact:true});await expect(preview).toBeVisible();await info.attach('original-visual-attachment-preview',{body:await page.screenshot(),contentType:'image/png'});await expect.poll(()=>preview.locator('img').evaluateAll(images=>images.some(image=>image.complete&&image.naturalWidth>0))).toBe(true);await info.attach('original-visual-attachment-decoded',{body:await page.screenshot(),contentType:'image/png'});const previewUrl=await preview.locator('img').first().getAttribute('src');expect(previewUrl.startsWith('blob:')).toBe(true);await page.getByRole('button',{name:'关闭文件预览',exact:true}).click();await expect.poll(()=>page.evaluate(async url=>{try{await fetch(url);return false}catch{return true}},previewUrl)).toBe(true);
      for(const [method,suffix,data] of [
        ['POST','/messages',{expected_revision:old[0].detail.conversation.revision,role:'user',content:'must remain rejected'}],
        ['POST','/runs',{agent_id:'codex',agent_model:'unused-history-check',model_id:'unused-history-check',mode:'agent'}],
        ['PUT','/files/imports/must-remain-rejected.txt',{content:'must remain rejected'}],
      ]){const r=await context.request.fetch(origin+'/v1/amadeus/conversations/'+old[0].id+suffix,{method,headers,data});expect(r.status()).toBe(409);expect((await r.json()).code).toBe('historical_readonly')}
      expect(await get('/v1/amadeus/conversations/'+old[0].id)).toEqual(old[0].detail);report.checks.push('old UI has no composer or execution controls; old message, run and file mutations rejected before execution without modifying history');
    });
    await test.step('Create independent current content and preserve it through normal application-only restart',async()=>{
      const created=page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname==='/v1/amadeus/conversations');await page.getByRole('button',{name:'带入历史，新建对话',exact:true}).click();current=await(await created).json();expect(old.some(c=>c.id===current.id)).toBe(false);await expect(page.getByRole('textbox',{name:'向 Amadeus 提问',exact:true})).toContainText('历史参考');
      const detail=await get('/v1/amadeus/conversations/'+current.id);message='视觉历史迁入验收：独立保存，不执行模型。';let r=await context.request.post(origin+'/v1/amadeus/conversations/'+current.id+'/messages',{headers,data:{expected_revision:detail.conversation.revision,role:'user',content:message,references:[]}});expect(r.status()).toBe(200);
      r=await context.request.put(origin+'/v1/amadeus/conversations/'+current.id+'/files/imports/history-check-visual.txt',{headers,data:{content:message+'\n'}});expect(r.status()).toBe(200);
      await close();expect((await cli('stop')).visual.running).toBe(false);expect((await cli('start')).ready).toBe(true);
      expect((await get('/v1/auth/me')).user.id).toBe(owner);
      expect((await get('/v1/amadeus/conversations/'+current.id)).messages.some(m=>m.content===message)).toBe(true);r=await context.request.get(origin+'/v1/amadeus/conversations/'+current.id+'/files/imports/history-check-visual.txt');expect(r.status()).toBe(200);expect((await r.body()).toString()).toBe(message+'\n');
      for(const item of old){expect(await get('/v1/amadeus/conversations/'+item.id)).toEqual(item.detail);expect(await get('/v1/amadeus/conversations/'+item.id+'/runs')).toEqual(item.history)}expect(await get('/v1/amadeus/source-history')).toEqual(summary);
      await page.goto(origin+'/amadeus?conversation='+encodeURIComponent(current.id));await expect(page.getByRole('article',{name:'你的消息',exact:true}).getByText(message,{exact:true})).toBeVisible();await info.attach('independent-visual-history-content-after-restart',{body:await page.screenshot(),contentType:'image/png'});report.checks.push('independent new message and file survive same-root normal restart; all sealed old details/events and unknown count remain unchanged');
    });
    expect(report.modelsCalled).toBe(0);expect(report.externalRequests).toEqual([]);expect(report.pageErrors).toEqual([]);
  }finally{await close();await info.attach('visual-public-history-result',{body:Buffer.from(JSON.stringify(report,null,2)),contentType:'application/json'})}
});
