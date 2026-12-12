import { useEffect } from 'react';
import { requestApi } from '@platform/api/client';
import { useAmadeusBridge } from './PageContext';
import type { Reference } from '@fpl/core-ui/assistant-model';

const endpoint='/v1/visual-workshop/interaction';
/** Connect the existing object picker to a single desktop request; no assistant panel. */
export function DshSourceBridge(){
  const bridge=useAmadeusBridge();
  useEffect(()=>{
    if(!navigator.userAgent.includes('FPLDesktop/visual-workshop'))return;
    const windowId=crypto.randomUUID();
    let disposed=false, timer:ReturnType<typeof setTimeout>, current:string|undefined, completing=false, picking=false;
    const controller=new AbortController();
    const tip=document.createElement('div');
    tip.className='amadeus-picker-tip';tip.hidden=true;document.body.append(tip);
    const post=async(body:object)=> (await requestApi(endpoint+'/window',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({window:windowId,...body}),signal:controller.signal})).json();
    async function finish(reference?:Reference){
      if(!current || completing)return;
      completing=true;
      const id=current;current=undefined;picking=false;tip.hidden=true;
      try{await post({request:id,...(reference?{reference}:{cancelled:true})});}
      catch{/* A disconnected/expired request cannot attach to a different conversation. */}
      finally{completing=false;}
    }
    const offReference=bridge.onAmadeusReference(ref=>{if(current)void finish(ref);});
    const offFinish=bridge.onAmadeusPickFinished(()=>{if(current)void finish();});
    const escape=(event:KeyboardEvent)=>{if(event.key==='Escape'&&current)void finish();};
    window.addEventListener('keydown',escape);
    async function poll(){
      try{
        if(completing)return;
        const command=await post({});
        if(disposed)return;
        if(command.status!=='ready'){
          if(current){current=undefined;picking=false;tip.hidden=true;await bridge.setAmadeusPickMode(false);}
          return;
        }
        if(current===command.id&&picking)return;
        current=command.id;
        const source=bridge.currentElementSource();
        if(!source || (command.project_id&&source.projectId!==command.project_id)){
          tip.textContent='DSH 正在等待选取：请先打开目标项目';tip.hidden=false;
          return;
        }
        tip.hidden=true;picking=true;
        await bridge.setAmadeusPickMode(true);
      }catch{/* Session expiry or backend reload: never fabricate a selection. */}
      finally{if(!disposed)timer=setTimeout(poll,750);}
    }
    void poll();
    return()=>{disposed=true;controller.abort();clearTimeout(timer);offReference();offFinish();window.removeEventListener('keydown',escape);tip.remove();void bridge.setAmadeusPickMode(false);};
  },[bridge]);
  return null;
}
