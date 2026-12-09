import {closeWindow, stopService} from '@fpl/desktop-runtime/close-window';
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
async function service(action,...extra){if(!runtime||!isAbsolute(runtime))throw Error('需要本工坊私有运行配置');const {stdout}=await promisify(execFile)(process.execPath,[resolve(import.meta.dirname,'../scripts/local-source.mjs'),action,'--runtime',runtime,...extra],{env:{...process.env,ELECTRON_RUN_AS_NODE:'1'},timeout:240000,maxBuffer:1<<20});return JSON.parse(stdout).visual;}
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
  let stoppingService = false, discardRequested = false;
  process.on('message',message=>{if(message?.type==='fpl:close'){stoppingService = true;discardRequested = message.discard === true;window.close()}});
  const saveEditors=()=>window.webContents.executeJavaScript(`(async()=>{
    if(location.pathname.startsWith('/__desktop/'))return;
    const request={application:'dsh-visual-workshop',pending:[]};
    window.dispatchEvent(new CustomEvent('fpl:close-editor-session',{detail:request}));
    if(!request.pending.length){
      // Compatibility with pages built before application-scoped native close.
      const response=await fetch('/v1/auth/me');if(response.status===401)return;if(!response.ok)throw Error('无法核对当前账号');
      const me=await response.json();request.scope=JSON.stringify([request.application,me.user.id]);
      window.dispatchEvent(new CustomEvent('fpl:close-editor-session',{detail:request}));
      if(!request.pending.length)throw Error('页面保存入口尚未就绪');
    }
    const results=await Promise.allSettled(request.pending);
    const resumes=results.filter(result=>result.status==='fulfilled').map(result=>result.value);
    let resumed=false;
    window.__fplNativeResumeEditorSession=async()=>{if(resumed)return;resumed=true;await Promise.allSettled(resumes.map(resume=>Promise.resolve().then(resume)))};
    const failed=results.find(result=>result.status==='rejected');
    if(failed){await window.__fplNativeResumeEditorSession();throw new Error(results.filter(result=>result.status==='rejected').map(result=>String(result.reason?.message || result.reason)).join('\\n'))}
   })()`);
  const ownsBackend = normalApp;
  // A confirmed save or an explicit discard has already handled beforeunload.
  window.webContents.on('will-prevent-unload', event => {
    if (allowed) event.preventDefault();
  });
  const finishClose = () => {
    allowed = true;
    window.close();
  };
  const closeNow = async () => {
    if (closing) return;
    closing = true;
    try {
      const stop = ownsBackend || stoppingService;
      await closeWindow({
        save: saveEditors,
        stop: stop ? discard => stopService(service, discard) : undefined,
        resume: async () => {
          if (stop) await service('resume').catch(error => console.error(error.message));
          await window.webContents.executeJavaScript('window.__fplNativeResumeEditorSession?.()');
          stoppingService = false;
          process.send?.({type:'fpl:close-cancelled'});
        },
        confirm: async error => {
          if (discardRequested) return true;
          const result = await dialog.showMessageBox(window, {
            type: 'warning', message: stop ? '部分编辑尚未保存，仍然停止服务？' : '当前窗口尚未保存，仍然关闭？',
            detail: String(error.message) + '\n继续会丢失尚未保存的编辑。',
            buttons: ['返回编辑', stop ? '仍然停止' : '仍然关闭'], defaultId: 0, cancelId: 0, noLink: true,
          });
          return result.response === 1;
        },
        finish: finishClose,
      });
    } catch (error) {
      console.error(error.message);
      process.send?.({type:'fpl:close-cancelled',error:String(error.message)});
    } finally { closing = false; }
  };
  window.on('close',event=>{
   if(allowed)return;
   event.preventDefault();
   if(closing)return;
   void closeNow().catch(error => console.error(error.message));
  });
  await window.loadURL(target.href);
 }).catch(error=>{console.error(error.message);app.exit(1)});
}
