/** Existing Electron source shell for the verified Go local workspace. */
import {app,BrowserWindow,dialog,Menu,nativeImage,shell} from 'electron';
import {mkdirSync,existsSync} from 'node:fs';
import {execFile} from 'node:child_process';
import {promisify} from 'node:util';
import {isAbsolute,resolve} from 'node:path';
import {configureDesktopPermissions} from '@fpl/desktop-runtime/permissions';
const target=new URL(process.env.FPL_VISUAL_LOCAL_URL||'');
const state=process.env.FPL_VISUAL_LOCAL_STATE;
if(!/^http:\/\/127\.0\.0\.1:\d+$/.test(target.origin)||target.pathname!=='/__desktop/entry'||!state||!isAbsolute(state))throw Error('需要已核验的 Go 本机入口和独立运行目录');
const normalApp=process.env.FPL_VISUAL_NORMAL_APP==='1';
const runtime=process.env.FPL_VISUAL_SOURCE_RUNTIME;
async function service(action){if(!runtime||!isAbsolute(runtime))throw Error('需要本工坊私有运行配置');const {stdout}=await promisify(execFile)(process.execPath,[resolve(import.meta.dirname,'../scripts/local-source.mjs'),action,'--runtime',runtime],{env:{...process.env,ELECTRON_RUN_AS_NODE:'1'},timeout:240000,maxBuffer:1<<20});return JSON.parse(stdout).visual;}
mkdirSync(state,{recursive:true,mode:0o700});
app.setName('视觉创作工坊');app.setPath('userData',state);
if(!app.requestSingleInstanceLock())app.quit();
else{
 let window,closing=false,allowed=false;
 app.on('second-instance',()=>{window?.show();window?.focus()});
 app.on('window-all-closed',()=>app.quit());
 void app.whenReady().then(async()=>{
  const brand=resolve(import.meta.dirname,'../.runtime/assets/brand/visual-workshop-mark.png');
  const icon=existsSync(brand)?nativeImage.createFromPath(brand):undefined;
  if(process.platform==='darwin'&&icon&&!icon.isEmpty())app.dock.setIcon(icon);
  Menu.setApplicationMenu(Menu.buildFromTemplate([{label:app.name,submenu:[{role:'quit'}]},{role:'editMenu'},{role:'viewMenu'},{role:'windowMenu'}]));
  window=new BrowserWindow({title:app.name,icon,width:1440,height:960,minWidth:390,minHeight:540,webPreferences:{nodeIntegration:false,contextIsolation:true,sandbox:true}});
  configureDesktopPermissions(window.webContents.session,target.origin);
  window.webContents.on('will-navigate',(event,url)=>{if(new URL(url).origin!==target.origin)event.preventDefault()});
  window.webContents.setWindowOpenHandler(({url})=>{
   const u=new URL(url);if(u.origin===target.origin)void window.loadURL(url);else if(u.protocol==='https:')void shell.openExternal(url);return{action:'deny'};
  });
  process.on('message',message=>{if(message?.type==='fpl:close')window.close()});
  window.on('close',event=>{
   if(allowed)return;
   event.preventDefault();if(closing)return;closing=true;
   void window.webContents.executeJavaScript(`(async()=>{
    if(location.pathname.startsWith('/__desktop/'))return;
    const response=await fetch('/v1/auth/me');if(response.status===401)return;if(!response.ok)throw Error('无法核对当前账号');
    const me=await response.json(),request={scope:JSON.stringify(['dsh-visual-workshop',me.user.id]),pending:[]};
    window.dispatchEvent(new CustomEvent('fpl:close-editor-session',{detail:request}));
    if(!request.pending.length)throw Error('页面保存入口尚未就绪');
    const resumes=await Promise.all(request.pending);window.__fplNativeResumeEditorSession=async()=>{for(const resume of resumes)await resume()};
   })()`).then(async()=>{if(normalApp){const stopped=await service('stop');if(stopped.running)throw Error('本工坊后端尚未停止')}allowed=true;window.close()}).catch(async error=>{
    if(normalApp)try{await service('resume');await window.webContents.executeJavaScript('window.__fplNativeResumeEditorSession?.()')}catch{}
    console.error('保存与公开停机尚未确认:',error.message);
    closing=false;void dialog.showMessageBox(window,{type:'error',message:'保存尚未确认，窗口继续保留',detail:String(error.message),buttons:['继续编辑']});
   });
  });
  await window.loadURL(target.href);
 }).catch(error=>{console.error(error.message);app.exit(1)});
}
