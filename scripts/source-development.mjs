/** Go source development: one owned backend, Vite HMR, and the real save barrier. */
import {execFile, spawn} from 'node:child_process';
import {promisify} from 'node:util';
import {createHash,randomUUID} from 'node:crypto';
import {createRequire} from 'node:module';
import {lstat,readFile,writeFile,mkdir,open,rename,unlink,readdir,rm} from 'node:fs/promises';
import {dirname,resolve,relative,isAbsolute} from 'node:path';
import {fileURLToPath,pathToFileURL} from 'node:url';
const execute=promisify(execFile),repo=fileURLToPath(new URL('../',import.meta.url));
const hash=raw=>createHash('sha256').update(raw).digest('hex');
const excluded=/(^|\/)(node_modules|\.git|\.runtime|\.local|\.testwithproof)(\/|$)/;
export const desktopProcessRunning=child=>Boolean(child&&child.exitCode===null&&child.signalCode===null);
export const goSourceFile=path=>!excluded.test(path)&&((/\.(go|sql)$/.test(path)||/\/(internal|apphost|packages\/go)\/.*\.json$/.test(path))||/(^|\/)go\.(mod|sum|work)$/.test(path)||/apphost\/desktop_login\.html$/.test(path));
export const trustedDevelopmentRequest=(req,origin)=>req.headers.host===new URL(origin).host&&(!req.headers.origin||req.headers.origin===origin)&&req.headers['sec-fetch-site']!=='cross-site';
export function developmentProxy(backend,origin){return {target:backend,changeOrigin:true,ws:false,configure(proxy){
 proxy.prependListener('error',(_error,_request,response)=>{if(response&&!response.headersSent&&!response.writableEnded){response.writeHead(503,{'Content-Type':'application/problem+json','Retry-After':'1'});response.end(JSON.stringify({type:'about:blank',status:503,title:'application_updating',detail:'应用正在更新，请保留当前内容并稍后重试'}))}});
 proxy.on('proxyReq',(out,req)=>{if(req.headers.origin===origin)out.setHeader('Origin',backend)});
 proxy.on('proxyRes',response=>{const location=response.headers.location;if(!location)return;const url=new URL(location,backend);if(url.origin===backend)response.headers.location=origin+url.pathname+url.search+url.hash});
}}}
/** A failed compile or refused save never activates a candidate. Unknown results are errors. */
export async function applySavedDevelopmentUpdate({build,stop,resume,activate,current=()=>true}){
 const candidate=await build();if(!current())return 'superseded';
 let stopped;
 try{stopped=await stop()}catch(error){await resume().catch(()=>{});throw error}
 if(stopped?.running!==false){await resume().catch(()=>{});throw Error('后端停止结果尚未确认，更新未切换')}
 if(!current())return 'superseded';
 await activate(candidate);return 'updated';
}
async function privateRuntime(path){
 const stat=await lstat(path);if(!stat.isFile()||stat.isSymbolicLink()||(stat.mode&0o077))throw Error('运行配置必须是私有常规文件');
 const raw=await readFile(path),q=JSON.parse(raw);if(q.version!==2)throw Error('先显式完成原账号单进程迁入，再启用 Go 热开发');return {raw,q};
}
async function captureSources(roots){
 const digest=createHash('sha256'),files=[];
 async function visit(component,root,path){for(const entry of (await readdir(path,{withFileTypes:true})).sort((a,b)=>a.name.localeCompare(b.name))){const file=resolve(path,entry.name);if(excluded.test(file))continue;if(entry.isDirectory())await visit(component,root,file);else if(entry.isFile()&&goSourceFile(file)){const name=component+'/'+relative(root,file),raw=await readFile(file);digest.update(name);digest.update(raw);files.push({name,raw})}}}
 for(const [component,root] of Object.entries(roots))await visit(component,root,root);return {fingerprint:digest.digest('hex'),files};
}
export async function sourceBuildMatches(binary,fingerprint){
 try{const record=JSON.parse(await readFile(resolve(dirname(binary),'source.json'),'utf8'));return record.fingerprint===fingerprint&&record.binarySHA256===hash(await readFile(binary))}catch{return false}
}
// Each data root has one controller. Only hash-named compiler output lives in builds/.
export async function pruneSourceBuilds(runtime, activeBinary){
 const builds=resolve(runtime,'builds');
 for(const item of await readdir(builds,{withFileTypes:true}).catch(error=>{if(error.code==='ENOENT')return [];throw error})){
  if(!item.isDirectory()||!/^[a-f0-9]{64}$/.test(item.name))continue;
  const folder=resolve(builds,item.name);
  if(folder!==dirname(activeBinary))await rm(folder,{recursive:true,force:true});
 }
}
async function freezeSources(folder,snapshot){
 const source=resolve(folder,'source');await mkdir(source,{recursive:true,mode:0o700});
 for(const f of snapshot.files){const file=resolve(source,f.name);await mkdir(dirname(file),{recursive:true,mode:0o700});await writeFile(file,f.raw,{mode:0o600})}
 const core=await readFile(resolve(source,'core/go.mod'),'utf8'),version=core.match(/^go ([0-9.]+)$/m)?.[1];if(!version)throw Error('Core Go版本缺失');
 const replacements=new Set();for(const f of snapshot.files.filter(f=>f.name.endsWith('/go.mod'))){for(const match of f.raw.toString().matchAll(/(github\.com\/future-props-lab\/fpl-core(?:\/packages\/go\/toolkit)?)\s+(v[^\s]+)/g)){const path=match[1].endsWith('/toolkit')?'./source/core/packages/go/toolkit':'./source/core';replacements.add('replace '+match[1]+' '+match[2]+' => '+path)}}
 const work=resolve(folder,'go.work');await writeFile(work,'go '+version+'\nuse (\n./source/core\n./source/core/packages/go/toolkit\n./source/visual\n)\n'+[...replacements].join('\n')+'\n',{mode:0o600});return {work,visual:resolve(source,'visual')};
}
/** Source mode reads installed assets, independently of the backend's last build. */
export function localBrandAssets(core, product=repo){
 return async(req,res,next)=>{
  const path=(req.url||'').split('?')[0];
  const prefix=path.startsWith('/core-assets/brand/')?'/core-assets/brand/':path.startsWith('/brand/')?'/brand/':null;
  if(!prefix)return next();
  const name=path.slice(prefix.length);
  if(!/^[a-zA-Z0-9_./-]+$/.test(name)||name.split('/').some(part=>part==='..'||part==='')){res.statusCode=400;res.end();return}
  const root=prefix.startsWith('/core-assets/')?core:product;
  try{
   const data=await readFile(resolve(root,'.runtime/assets/brand',name));
   const type={png:'image/png',webp:'image/webp',webm:'video/webm',svg:'image/svg+xml',json:'application/json'}[name.split('.').pop()]||'application/octet-stream';
   res.setHeader('Content-Type',type);res.setHeader('Content-Length',data.length);res.setHeader('Cache-Control','no-cache');
   res.end(req.method==='HEAD'?undefined:data);
  }catch(error){if(error.code!=='ENOENT'&&error.code!=='ENOTDIR')return next(error);res.statusCode=404;res.end('Brand asset not installed')}
 };
}
export async function startSourceDevelopment(options={}){
 const manifest=resolve(options.manifest||process.env.FPL_VISUAL_SOURCE_RUNTIME||resolve(repo,'.runtime/local-source.json'));
 const core=resolve(options.coreRoot||process.env.FPL_CORE_SOURCE_ROOT||resolve(repo,'../fpl-core'));
 const {claimDevelopmentRecord}=await import(pathToFileURL(resolve(core,'packages/js/runtime/desktop/development-controller.mjs')).href);
 const {q:initial}=await privateRuntime(manifest),port=options.port||19760,origin=`http://127.0.0.1:${port}`,backend=`http://127.0.0.1:${initial.visual_port}`;
 if(port===initial.visual_port||port<1024||port>65535)throw Error('热开发端口无效');
 const runtime=resolve(repo,'.runtime/source-development',hash(initial.visual_root).slice(0,16));await mkdir(runtime,{recursive:true,mode:0o700});
 const lease=await claimDevelopmentRecord(resolve(runtime,'controller.json'),{id:randomUUID(),origin,manifest});
 const environment=q=>({...process.env,FPL_IDENTITY_ISSUER:q.identity_issuer||process.env.FPL_IDENTITY_ISSUER||'',FPL_DEVELOPMENT_CONTROLLER_PID:String(process.pid),FPL_RESOURCE_LIBRARY_ROOT:q.resource_root||'',FPL_MEDIA_ENGINE_PYTHON:q.media_python,FPL_MEDIA_ENGINE_SCRIPT:q.media_script,FPL_MEDIA_ENGINE_TOOL_DIRECTORY:q.media_tools});
 const cli=async(q,action,...extra)=>{const args=[action,'--data-root',q.visual_root,...extra];if(action==='start')args.push('--port',String(q.visual_port),'--web-root',q.web_root,'--desktop-entry');const result=await execute(q.visual_binary,args,{env:environment(q),timeout:180000,maxBuffer:1<<20});return JSON.parse(result.stdout)};
 const log=options.log||console.log;let server,closed=false,closeRequested=false,working=false,requested=0,timer,desktop,backendState='unchanged',lastError='',startupUnconfirmed=false;
 const publish=(state,error='')=>{backendState=state;lastError=error;server?.ws.send({type:'custom',event:'fpl:backend-update',data:{state}});log(`视觉工坊：${state}${error?'；'+error:''}`)};
 const normalStart=()=>execute(process.execPath,[resolve(repo,'scripts/local-source.mjs'),'start','--runtime',manifest],{env:{...process.env,FPL_DEVELOPMENT_CONTROLLER_PID:String(process.pid)},timeout:240000,maxBuffer:1<<20});
 async function activate(candidate){
  if(!candidate)return;
  if(!(await readFile(manifest)).equals(candidate.raw))throw Error('运行配置已由其他操作修改，未替换');
  const before=await privateRuntime(manifest);if(before.q.visual_root!==initial.visual_root)throw Error('应用数据目录变化');
  const next={...before.q,visual_binary:candidate.binary},temporary=manifest+'.source-dev-'+randomUUID();
  const file=await open(temporary,'wx',0o600);try{await file.writeFile(JSON.stringify(next,null,2)+'\n');await file.sync()}finally{await file.close()}
  await rename(temporary,manifest);startupUnconfirmed=true;
  await normalStart();startupUnconfirmed=false;
 }
 async function reload(){
  if(closed||closeRequested||working)return;working=true;const generation=requested;let phase='build';
  try{
   if(startupUnconfirmed){await normalStart();startupUnconfirmed=false;publish('updated');return}
   const {q,raw}=await privateRuntime(manifest);publish('building');
   const outcome=await applySavedDevelopmentUpdate({current:()=>!closed&&!closeRequested&&generation===requested,
    build:async()=>{const roots={visual:repo,core},snapshot=await captureSources(roots),{fingerprint}=snapshot,folder=resolve(runtime,'builds',fingerprint);await mkdir(folder,{recursive:true,mode:0o700});const binary=resolve(folder,'fpl-visual');
     const frozen=await freezeSources(folder,snapshot),tool=options.go||process.env.FPL_GO_BINARY||'go',temp=binary+'.incoming';
     await execute(tool,['build','-o',temp,'./cmd/fpl-visual'],{cwd:frozen.visual,env:{...process.env,...options.goEnv,GOWORK:frozen.work},timeout:180000,maxBuffer:2<<20});
     if((await captureSources(roots)).fingerprint!==fingerprint){requested++;throw Error('构建期间源码变化，等待完整新版本')}
     await rename(temp,binary);await writeFile(resolve(folder,'source.json'),JSON.stringify({fingerprint,files:snapshot.files.length,binarySHA256:hash(await readFile(binary))}),{mode:0o600});return {binary,raw};},
    stop:async()=>{phase='save';publish('saving');return cli(q,'stop')},
    resume:async()=>{const status=await cli(q,'status');if(status.running===true)await cli(q,'resume')},activate,
   });if(outcome==='updated')publish('updated');
  }catch(error){publish(startupUnconfirmed?'start-unconfirmed':phase==='build'?'build-failed':'waiting',String(error.stderr||error.message).trim())}
  // A refused save/stop requires new evidence or an explicit operator retry.
  // Repeatedly fencing ordinary writes cannot resolve an unknown remote task.
  finally{
   // On failure the manifest still identifies the binary needed for recovery.
   try{if(!startupUnconfirmed)await pruneSourceBuilds(runtime,(await privateRuntime(manifest)).q.visual_binary)}catch(e){log('旧构建清理失败：'+e.message)}
   working=false;if(!closed&&!closeRequested&&(requested!==generation||startupUnconfirmed))timer=setTimeout(reload,requested!==generation?400:5000)}
 }
 async function openDesktop(){
  if(desktopProcessRunning(desktop))return;
  const {developmentDesktopExecutable}=await import(pathToFileURL(resolve(core,'packages/js/runtime/desktop/development-app.mjs')).href);
  const electron=await developmentDesktopExecutable({root:repo,id:'visual-workshop',title:'视觉创作工坊'}),state=resolve((await privateRuntime(manifest)).q.visual_root,'desktop');await mkdir(state,{recursive:true,mode:0o700});
  const env={...environment((await privateRuntime(manifest)).q),FPL_VISUAL_LOCAL_URL:origin+'/__desktop/entry',FPL_VISUAL_LOCAL_STATE:state,FPL_VISUAL_NORMAL_APP:'0',FPL_VISUAL_SOURCE_RUNTIME:manifest};delete env.ELECTRON_RUN_AS_NODE;
  const output=await open(resolve(runtime,'desktop.log'),'a',0o600);desktop=spawn(electron,[resolve(repo,'desktop/local-source.mjs')],{cwd:repo,env,stdio:['ignore',output.fd,output.fd,'ipc']});await output.close();desktop.on('error',e=>publish('desktop-error',e.message));
 }
 let closeFlight,forceFlight;
 function close(options={}){if(closed)return Promise.resolve();if(options.force)return forceFlight ||= forceCloseNow().finally(()=>{forceFlight=undefined});return closeFlight ||= closeNow(options).finally(()=>{closeFlight=undefined})}
 async function forceCloseNow(){
  closeRequested=true;clearTimeout(timer);
  try{
   const {forceCloseDesktop,forceStopService,recordForcedStop}=await import(pathToFileURL(resolve(core,'packages/js/runtime/desktop/forced-stop.mjs')).href);
   await forceCloseDesktop(desktop);
   const {q}=await privateRuntime(manifest);
   const {controlSourceService}=await import(pathToFileURL(resolve(core,'packages/js/runtime/desktop/native-source.mjs')).href);
   await forceStopService(action=>controlSourceService(repo,action,{runtime:manifest,isolated:true}),{record:state=>recordForcedStop(q.visual_root,state)});
   closed=true;await server?.close();await lease.release();
  }catch(error){closeRequested=false;throw error}
 }
 async function closeNow({stopBackend=true,discard=false}={}){
  closeRequested=true;clearTimeout(timer);while(working)await new Promise(r=>setTimeout(r,100));
  try{
   if(stopBackend&&desktopProcessRunning(desktop)){const {requestDesktopClose}=await import(pathToFileURL(resolve(core,'packages/js/runtime/desktop/native-source.mjs')).href);await requestDesktopClose(desktop,300000,{discard})}
   if(stopBackend){const {q}=await privateRuntime(manifest);const {stopService}=await import(pathToFileURL(resolve(core,'packages/js/runtime/desktop/close-window.mjs')).href);await stopService((action,...extra)=>cli(q,action,...extra),discard)}
   closed=true;await server?.close();await lease.release();
  }catch(e){closeRequested=false;throw e}
 }

 try{
  // A watcher baseline describes today's sources, not the running binary.
  // Reconcile before serving the UI, including edits made before startup.
  const startup=await captureSources({visual:repo,core});
  if(options.watchBackend!==false&&!await sourceBuildMatches(initial.visual_binary,startup.fingerprint)){
   await reload();
   const {q}=await privateRuntime(manifest);
   if(startupUnconfirmed||!await sourceBuildMatches(q.visual_binary,(await captureSources({visual:repo,core})).fingerprint))throw Error(lastError||'源码构建尚未切换，请核对保存或构建错误后重试');
  }else await normalStart();
  const require=createRequire(resolve(repo,'web/package.json')),vite=await import(pathToFileURL(require.resolve('vite')).href);
  const proxy=developmentProxy(backend,origin);
  const {coreUISource}=await import(pathToFileURL(resolve(core,"packages/js/core-ui/dist/application-build.mjs")).href);
  server=await vite.createServer({root:resolve(repo,'web'),configFile:resolve(repo,'web/vite.config.ts'),
   define:{'import.meta.env.VITE_FPL_LOCAL_BRAND':JSON.stringify('1')},
   resolve:{dedupe:['react','react-dom','@tanstack/react-query']},
   plugins:[coreUISource({root:core}),
    {name:'saved-development',configureServer(v){
     v.middlewares.use((req,res,next)=>{if(!trustedDevelopmentRequest(req,origin)){res.statusCode=403;res.end('Development origin rejected');return}if(req.url==='/__source_dev/state'){res.setHeader('Content-Type','application/json');res.end(JSON.stringify({state:backendState,working,pending:requested,startupUnconfirmed}));return}next()});
     v.middlewares.use(localBrandAssets(core));
     const send=v.ws.send.bind(v.ws);v.ws.send=(payload,...rest)=>{if(payload?.type==='full-reload')return send({type:'custom',event:'fpl:saved-reload',data:{}});return send(payload,...rest)};
    },transformIndexHtml(){return [{tag:'script',attrs:{type:'module',src:'/__source_dev/client.mjs'},injectTo:'head'}]},
    resolveId(id){if(id==='/__source_dev/client.mjs')return '\0fpl-source-dev'},load(id){if(id==='\0fpl-source-dev')return developmentClient()},
   }],server:{host:'127.0.0.1',port,strictPort:true,cors:{origin},fs:{allow:[repo,core]},watch:{usePolling:true,interval:600,ignored:['**/.git/**','**/.runtime/**','**/.local/**','**/.testwithproof/**']},
    proxy:Object.fromEntries(['/v1','/__desktop','/ready','/health','/app-icon.svg','/brand','/core-assets','/providers'].map(p=>[p,proxy]))},
  });
  await server.listen();server.watcher.add([resolve(core,'web/src'),resolve(core,'packages/js'),resolve(core,'internal'),resolve(core,'packages/go'),resolve(repo,'cmd'),resolve(repo,'internal'),resolve(repo,'go.mod'),resolve(core,'go.mod')]);
  if(options.watchBackend!==false){
   // Initial subscriptions discover existing files. Only new or changed bytes
   // request an update; opening development never restarts an unchanged app.
   const seed=await captureSources({visual:repo,core});
   const known=new Map(seed.files.map(f=>{const [component,...parts]=f.name.split('/');return [resolve(component==='visual'?repo:core,...parts),hash(f.raw)]}));
   server.watcher.on('all',(event,file)=>{if(!goSourceFile(file))return;void(async()=>{
    const previous=known.get(file);if(event==='unlink')known.delete(file);else{const current=hash(await readFile(file));known.set(file,current);if(current===previous)return}
    if(closed||closeRequested)return;requested++;clearTimeout(timer);timer=setTimeout(reload,600);
   })().catch(e=>publish('watch-error',e.message))});
  }
  if(options.desktop)await openDesktop();log(`视觉创作工坊热开发：${origin}/__desktop/entry`);
  return {url:origin+'/__desktop/entry',close,openDesktop,reload:()=>{requested++;return reload()},get closed(){return closed},get backendRunning(){return !startupUnconfirmed},get desktopRunning(){return desktopProcessRunning(desktop)},canClose:async()=>working?'busy':'idle',ensureStarted:async next=>{await normalStart();if(next.desktop)await openDesktop()}};
 }catch(error){await close().catch(()=>{});throw error}
}
function developmentClient(){return `
let reloading=false;
const message=text=>{let p=document.getElementById('fpl-source-update');if(!p){p=document.createElement('p');p.id='fpl-source-update';p.setAttribute('role','status');Object.assign(p.style,{position:'fixed',bottom:'16px',left:'16px',zIndex:'100000',padding:'12px 16px',borderRadius:'12px',background:'var(--surface,#fff)',color:'var(--text,#333)',boxShadow:'0 4px 24px #0002'});document.body.append(p)}p.textContent=text;};
import.meta.hot?.on('fpl:backend-update',s=>{
 if(s.state==='updated'){
  document.getElementById('fpl-source-update')?.remove();
  window.dispatchEvent(new Event('fpl:media-source-ready'));
 }else if(s.state==='start-unconfirmed')message('工坊正在重新连接，请稍后再保存。');
});
import.meta.hot?.on('fpl:saved-reload',async()=>{if(reloading)return;reloading=true;try{const r=await fetch('/v1/auth/me');if(r.status===401){location.reload();return}if(!r.ok)throw Error('账号暂不可核对');const me=await r.json(),q={scope:JSON.stringify(['dsh-visual-workshop',me.user.id]),pending:[]};window.dispatchEvent(new CustomEvent('fpl:close-editor-session',{detail:q}));if(!q.pending.length)throw Error('没有可确认的保存入口');await Promise.all(q.pending);location.reload()}catch{reloading=false;message('请先保存手头的修改，再刷新页面。')}});
`}
if(process.argv[1]&&resolve(process.argv[1])===fileURLToPath(import.meta.url)){
 const args=process.argv.slice(2),options={};for(let i=0;i<args.length;i++){if(args[i]==='--desktop')options.desktop=true;else if(args[i]==='--runtime')options.manifest=args[++i];else if(args[i]==='--port')options.port=Number(args[++i]);else if(args[i]==='--core-root')options.coreRoot=args[++i];else throw Error('用法: node scripts/source-development.mjs [--desktop] [--runtime <私有配置>] [--port <热开发端口>] [--core-root <Core源码>]')}
 const core=resolve(options.coreRoot||process.env.FPL_CORE_SOURCE_ROOT||resolve(repo,'../fpl-core'));
 const {installDevelopmentShutdown}=await import(pathToFileURL(resolve(core,'packages/js/runtime/desktop/development-controller.mjs')).href);
 let starting;
 const dispose=installDevelopmentShutdown(async()=>{await (await starting).close({stopBackend:true})},{force:async()=>{await (await starting).close({force:true})},stopped:()=>process.exit(0)});
 try{starting=startSourceDevelopment(options);await starting}catch(error){dispose();throw error}
}
