// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import { QueryClient,QueryClientProvider } from "@tanstack/react-query";
import { expect,it,vi } from "vitest";
import { SessionContext,type SessionContextValue } from "../src/app/StudioSession";
import { useGenerationDrawerController } from "../src/features/visual-workshop/generation/useGenerationDrawerController";
import type { VisualCanvasImageGenerationDraft } from "../src/features/visual-workshop/api";
const ports=vi.hoisted(()=>({post:vi.fn(),options:vi.fn(),get:vi.fn()}));
vi.mock("../src/features/visual-workshop/api",async original=>({...await original<object>(),createGenerationTask:ports.post,getGenerationOptions:ports.options}));
vi.mock("../src/features/visual-workshop/generation/generationRequestClient",()=>({getGenerationRequest:ports.get}));
Object.assign(globalThis,{IS_REACT_ACT_ENVIRONMENT:true});
it("the actual drawer saves draft and CAS before the first intent, then unknown submit only queries",async()=>{
 const sequence:string[]=[];
 ports.options.mockResolvedValue({models:[{id:"model",kind:"image",slug:"model",label:"Model",sizes:["1024x1024"],max_reference_images:14,supports_seed:true,max_prompt_length:2000}]});
 ports.post.mockImplementation(async()=>{sequence.push("post");throw new Error("lost")});
 ports.get.mockRejectedValue(new Error("404"));
 function Harness(){const c=useGenerationDrawerController({projectId:"project",canvasNodeId:"node",lockedKind:"image",draft:{prompt:"synthetic image",prompt_versions:[],model_id:"model",size:"1024x1024",seed:null,reference_asset_ids:[]} as unknown as VisualCanvasImageGenerationDraft,onDraftChange:()=>sequence.push("draft"),onBeforeSubmit:async()=>{sequence.push("cas");return 7},onClose:vi.fn()});return <form onSubmit={c.submit}><button type="submit">生成</button><output>{c.notice}</output></form>}
 const host=document.createElement("div");document.body.append(host);const root=createRoot(host);const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 const session={me:{user:{id:"owner"}},refresh:vi.fn(),logout:vi.fn()} as unknown as SessionContextValue;
 try{
 await act(async()=>{root.render(<QueryClientProvider client={client}><SessionContext value={session}><Harness/></SessionContext></QueryClientProvider>);await new Promise(r=>setTimeout(r,20));});
 await act(async()=>{await new Promise(r=>setTimeout(r,20));});sequence.length=0;
 await act(async()=>{host.querySelector("button")!.click();await new Promise(r=>setTimeout(r,20));});
 expect(ports.post).toHaveBeenCalledTimes(1);expect(sequence.indexOf("draft")).toBeLessThan(sequence.indexOf("cas"));expect(sequence.indexOf("cas")).toBeLessThan(sequence.indexOf("post"));
 expect(ports.post.mock.calls[0][1]).toMatchObject({kind:"image",model_id:"model",canvas_node_id:"node",expected_canvas_revision:7});const id=ports.post.mock.calls[0][2];expect(id).toMatch(/^[a-f0-9-]{36}$/);
 sequence.length=0;await act(async()=>{host.querySelector("button")!.click();await new Promise(r=>setTimeout(r,20));});
 expect(ports.post).toHaveBeenCalledTimes(1);expect(ports.get).toHaveBeenCalledTimes(2);expect(ports.get).toHaveBeenNthCalledWith(1,id);expect(ports.get).toHaveBeenNthCalledWith(2,id);expect(sequence).toEqual([]);
 }finally{act(()=>root.unmount());client.clear();host.remove();}
});
