import {test} from 'node:test';import assert from 'node:assert/strict';
import {applySavedDevelopmentUpdate,goSourceFile,trustedDevelopmentRequest,desktopProcessRunning,localBrandAssets,sourceBuildMatches,pruneSourceBuilds} from '../scripts/source-development.mjs';
import {createHash} from 'node:crypto';
import {mkdtemp,mkdir,writeFile,rm,readdir} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
test('startup rejects stale, unrecorded and modified binaries even with unchanged watcher bytes',async()=>{
 const folder=await mkdtemp(join(tmpdir(),'fpl-source-build-')),binary=join(folder,'fpl-visual');
 try{
  await writeFile(binary,'built source');
  assert.equal(await sourceBuildMatches(binary,'current'),false);
  await writeFile(join(folder,'source.json'),JSON.stringify({fingerprint:'current',binarySHA256:createHash('sha256').update('built source').digest('hex')}));
  assert.equal(await sourceBuildMatches(binary,'current'),true);
  assert.equal(await sourceBuildMatches(binary,'changed before startup'),false);
  await writeFile(binary,'replaced binary');assert.equal(await sourceBuildMatches(binary,'current'),false);
 }finally{await rm(folder,{recursive:true,force:true})}
});
test('build finishes before saved stop and activation; no candidate before a confirmed stop',async()=>{
 const calls=[];assert.equal(await applySavedDevelopmentUpdate({build:async()=>{calls.push('build');return 'candidate'},stop:async()=>{calls.push('stop');return{running:false}},resume:async()=>calls.push('resume'),activate:async c=>calls.push(c)}),'updated');assert.deepEqual(calls,['build','stop','candidate']);
});
test('compile errors preserve the running backend',async()=>{let called=false;await assert.rejects(applySavedDevelopmentUpdate({build:async()=>{throw Error('compile')},stop:async()=>{called=true},activate:async()=>{called=true}}),/compile/);assert.equal(called,false)});
test('refused save resumes the existing backend and never activates',async()=>{const calls=[];await assert.rejects(applySavedDevelopmentUpdate({build:async()=>1,stop:async()=>{throw Error('unsaved')},resume:async()=>calls.push('resume'),activate:async()=>calls.push('activate')}),/unsaved/);assert.deepEqual(calls,['resume'])});
test('unknown stop results never activate, even if the CLI returned without an exception',async()=>{let activated=false;await assert.rejects(applySavedDevelopmentUpdate({build:async()=>1,stop:async()=>({running:true}),resume:async()=>{},activate:async()=>{activated=true}}),/尚未确认/);assert.equal(activated,false)});
test('superseded builds do not stop the application',async()=>{let stopped=false;assert.equal(await applySavedDevelopmentUpdate({build:async()=>1,current:()=>false,stop:async()=>{stopped=true},activate:async()=>{throw Error('unexpected')}}),'superseded');assert.equal(stopped,false)});
test('force close during a saved stop cannot activate a late candidate or restart the backend',async()=>{
 let current=true,activated=false;
 assert.equal(await applySavedDevelopmentUpdate({build:async()=>1,current:()=>current,stop:async()=>{current=false;return {running:false}},activate:async()=>{activated=true}}),'superseded');
 assert.equal(activated,false);
});
test('failed activation is retained as an error and is never retried implicitly',async()=>{let activated=0;await assert.rejects(applySavedDevelopmentUpdate({build:async()=>1,stop:async()=>({running:false}),activate:async()=>{activated++;throw Error('unknown startup')}}),/unknown startup/);assert.equal(activated,1)});
test('source updates exclude runtime, private data and frontend-only files',()=>{assert.equal(goSourceFile('/repo/internal/store.go'),true);assert.equal(goSourceFile('/core/apphost/desktop_login.html'),true);assert.equal(goSourceFile('/repo/.runtime/cache.go'),false);assert.equal(goSourceFile('/repo/web/src/editor.tsx'),false)});
test('the development proxy rejects other origins, hosts and cross-site clients',()=>{const origin='http://127.0.0.1:19760';assert.equal(trustedDevelopmentRequest({headers:{host:'127.0.0.1:19760',origin}},origin),true);for(const headers of [{host:'evil.example:19760'},{host:'127.0.0.1:19760',origin:'https://evil.example'},{host:'127.0.0.1:19760','sec-fetch-site':'cross-site'}])assert.equal(trustedDevelopmentRequest({headers},origin),false)});

test('a force-quit desktop can reopen even though exitCode is null',()=>{assert.equal(desktopProcessRunning({exitCode:null,signalCode:'SIGKILL'}),false);assert.equal(desktopProcessRunning({exitCode:null,signalCode:null}),true);assert.equal(desktopProcessRunning({exitCode:0,signalCode:null}),false);assert.equal(desktopProcessRunning(undefined),false)});

test('source branding serves installed product marks and Core characters without a built backend',async()=>{
 const root=await mkdtemp(join(tmpdir(),'fpl-brand-'));
 try{
  for(const owner of ['core','product'])await mkdir(join(root,owner,'.runtime/assets/brand/home'),{recursive:true});
  await writeFile(join(root,'product/.runtime/assets/brand/visual-workshop-mark.png'),'product mark');
  await writeFile(join(root,'core/.runtime/assets/brand/home/kurisu-idle.png'),'Core character');
  const middleware=localBrandAssets(join(root,'core'),join(root,'product'));
  async function request(url,method='GET'){
   const response={statusCode:200,headers:{},setHeader(k,v){this.headers[k]=v},end(body){this.body=body}};
   await middleware({url,method},response,error=>{if(error)throw error;response.next=true});return response;
  }
  const mark=await request('/brand/visual-workshop-mark.png?v=1');
  assert.equal(mark.body.toString(),'product mark');assert.equal(mark.headers['Content-Type'],'image/png');
  const character=await request('/core-assets/brand/home/kurisu-idle.png');
  assert.equal(character.body.toString(),'Core character');assert.equal(character.headers['Content-Type'],'image/png');
  assert.equal((await request('/core-assets/brand/home/kurisu-idle.png','HEAD')).body,undefined);
  const missing=await request('/core-assets/brand/missing.png');assert.equal(missing.statusCode,404);assert.equal(missing.next,undefined);
  assert.equal((await request('/brand/../private.json')).statusCode,400);
  assert.equal((await request('/brand/%2e%2e/private.json')).statusCode,400);
  assert.equal((await request('/v1/auth/me')).next,true);
 }finally{await rm(root,{recursive:true,force:true})}
});

test('build cleanup keeps the active binary and unrelated directories',async()=>{
 const root=await mkdtemp(join(tmpdir(),'visual-prune-')),builds=join(root,'builds');
 const active='a'.repeat(64),old='b'.repeat(64);
 try{
  for(const entry of [active,old,'notes'])await mkdir(join(builds,entry),{recursive:true});
  await pruneSourceBuilds(root,join(builds,active,'fpl-visual'));
  assert.deepEqual((await readdir(builds)).sort(),[active,'notes']);
 }finally{await rm(root,{recursive:true,force:true})}
});
