import {createRequire} from 'node:module';
/** Operate only this application's explicit workspace; never start a Core daemon. */
import {readFile, lstat, mkdir, open} from 'node:fs/promises';
import {execFile,spawn} from 'node:child_process';
import {promisify} from 'node:util';
import {fileURLToPath} from 'node:url';
import {isAbsolute,resolve} from 'node:path';
const execute=promisify(execFile);
const repo=fileURLToPath(new URL('../',import.meta.url));
const args=process.argv.slice(2),action=args.shift()||'status';
let manifest=resolve(repo,'.runtime/local-source.json');
const discardIndex=args.indexOf('--discard');
const discard=discardIndex!==-1;
if(discard){
 if(action!=='stop')throw Error('--discard 只适用于 stop');
 args.splice(discardIndex,1);
}
if(args.length){
 if(args.length!==2||args[0]!=='--runtime'||!args[1]||args[1].startsWith('--'))throw Error('用法: start|open|status|stop|resume [--runtime <私有配置>] [--discard]');
 manifest=resolve(args[1]);
}
if(!['start','open','status','stop','resume'].includes(action))throw Error('不支持的本地源码操作');
const st=await lstat(manifest);
if(!st.isFile()||st.isSymbolicLink()||(st.mode&0o077))throw Error('本地源码运行配置必须是私有常规文件');
const configText=await readFile(manifest,'utf8');
const q=JSON.parse(configText);
const fields=['version','visual_binary','visual_root','visual_port','web_root','media_python','media_script','media_tools'];
if(q.version!==2||Object.keys(q).some(k=>!fields.includes(k)&&k!=='resource_root'&&k!=='identity_issuer')||fields.some(k=>!(k in q)))throw Error('本地源码配置字段不匹配');
for(const k of fields.filter(k=>!['version','visual_port'].includes(k)))if(typeof q[k]!=='string'||!isAbsolute(q[k]))throw Error('本地源码配置需要明确的绝对路径');
if(!Number.isInteger(q.visual_port)||q.visual_port<1024||q.visual_port>65535)throw Error('本地端口无效');
const path=resolve(q.visual_root,'go-owner.json'),ownerFile=await lstat(path);
if(!ownerFile.isFile()||ownerFile.isSymbolicLink())throw Error('嵌入式工作空间归属不可核验');
const owner=JSON.parse(await readFile(path,'utf8'));
if(owner.application_id!=='dsh-visual-workshop'||owner.runtime!=='go'||owner.embedded_core!==true)throw Error('当前数据仍为历史兼容根，须先显式完成嵌入式迁入');
if(q.resource_root!==undefined&&(!isAbsolute(q.resource_root)||typeof q.resource_root!=='string'))throw Error('资源库镜像需要明确的绝对路径');
const env={...process.env,FPL_IDENTITY_ISSUER:q.identity_issuer||process.env.FPL_IDENTITY_ISSUER||'',FPL_RESOURCE_LIBRARY_ROOT:q.resource_root||'',FPL_MEDIA_ENGINE_PYTHON:q.media_python,FPL_MEDIA_ENGINE_SCRIPT:q.media_script,FPL_MEDIA_ENGINE_TOOL_DIRECTORY:q.media_tools};
async function cli(operation){
 const a=[operation,'--data-root',q.visual_root];
 if(operation==='start')a.push('--port',String(q.visual_port),'--web-root',q.web_root,'--desktop-entry');
 if(operation==='stop'&&discard)a.push('--discard');
 try{const out=await execute(q.visual_binary,a,{env,timeout:180000,maxBuffer:1<<20});return JSON.parse(out.stdout)}
 catch(e){throw Error((e.stderr||e.message).trim())}
}
async function startReady(guard){
 let state;
 try{state=await cli('start')}catch(e){
  // An unknown launch may still be verifying migrated data. Poll, never restart.
  if(!e.message.includes('启动结果未确认'))throw e;
 }
 if(state!==undefined&&guard.ready(state))return;
 const deadline=Date.now()+150000;
 while(Date.now()<deadline){
  await new Promise(resolve=>setTimeout(resolve,500));
  if(guard.ready(await cli('status')))return;
 }
 throw Error('迁入数据仍在验证，服务启动结果尚未确认；请查询现有状态');
}
if(action==='stop'||action==='resume'){
 const visual=await cli(action);
 console.log(JSON.stringify({visual}));
}else if(action==='status'){
 const visual=await cli('status');
 console.log(JSON.stringify({visual,mode:'embedded'}));
}else{
 // A non-desktop setup also supports start. Load only the selected Core's
 // standalone source guard, keeping status/stop independent of any JS install.
 const {createLocalSourceGuard}=await import('../.runtime/core-source/packages/js/runtime/desktop/local-source.mjs');
 const guard=createLocalSourceGuard({applicationId:'dsh-visual-workshop',instance:owner.instance,port:q.visual_port,manifest,configText});
 await startReady(guard);
 let electron;
 if(action==='open'){
  const runtime=createRequire(resolve(repo,'desktop/package.json'));
  const {developmentDesktopExecutable}=await import(runtime.resolve('@fpl/desktop-runtime/development-app'));
  electron=await developmentDesktopExecutable({root:repo,id:'visual-workshop',title:'视觉创作工坊'});
 }
 const url=await guard.confirm(cli);
 if(action==='open'){
  const state=resolve(q.visual_root,'desktop');
  await mkdir(state,{recursive:true,mode:0o700});
  const log=await open(resolve(state,'desktop.log'),'a',0o600);
  const desktopEnv={...env,FPL_VISUAL_LOCAL_URL:url,FPL_VISUAL_LOCAL_STATE:state,FPL_VISUAL_SOURCE_RUNTIME:manifest,FPL_VISUAL_NORMAL_APP:'1'};
  delete desktopEnv.ELECTRON_RUN_AS_NODE;
  try{
   const child=spawn(electron,[resolve(repo,'desktop/local-source.mjs')],{cwd:repo,env:desktopEnv,detached:true,stdio:['ignore',log.fd,log.fd]});
   await new Promise((resolve,reject)=>{child.once('spawn',resolve);child.once('error',reject)});
   child.unref();
  }finally{await log.close()}
 }
 console.log(JSON.stringify({ready:true,url}));
}
