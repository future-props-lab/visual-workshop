// @vitest-environment jsdom
import { act, useState } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, expect, it, vi } from "vitest";
import { GenerationIdentityContext } from "../src/features/visual-workshop/generation/generationIdentity";
import { useGenerationSubmission } from "../src/features/visual-workshop/generation/useGenerationSubmission";
import { GenerationRequestControls } from "../src/features/visual-workshop/generation/generationRequestControls";
import { ApiError } from "../src/platform/api/errors";
const ports = vi.hoisted(() => ({ post: vi.fn(), batch: vi.fn(), get: vi.fn(), accepted: vi.fn() }));
vi.mock("../src/features/visual-workshop/api", () => ({ createGenerationTask: ports.post, createGenerationBatch: ports.batch }));
vi.mock("../src/features/visual-workshop/generation/generationRequestClient", () => ({ getGenerationRequest: ports.get }));
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let root: Root | undefined, host: HTMLDivElement, client: QueryClient;
afterEach(() => { if(root)act(() => root!.unmount()); root=undefined;client?.clear();host?.remove();vi.clearAllMocks(); });
let latest: ReturnType<typeof useGenerationSubmission>;
function Harness({ batch = false, projectId }: { batch?: boolean; projectId: string }) {
  const [notice,setNotice]=useState("");
  const state=useGenerationSubmission({projectId,onTaskCreated:ports.accepted,onBatchCreated:ports.accepted,layout:"canvas",setNotice});
  latest = state;
  return <><button onClick={()=>{
    if(state.requestPending){state.recoverPending();return;}
    if(batch)state.createBatchMutation.mutate({model_id:"model",prompt:"prompt",grid_size:4,grid_output:"nodes"});
    else state.createMutation.mutate({body:{kind:"image",model_id:"model",prompt:"prompt"}});
  }}>生成</button><GenerationRequestControls pending={state.requestPending} busy={state.createMutation.isPending||state.createBatchMutation.isPending} recover={state.recoverPending} allowNew={state.allowNewGeneration}/><output>{notice}</output></>;
}
async function render(owner="owner",batch=false,projectId="project",service="https://visual.test/"){
 if(!root){host=document.createElement("div");document.body.append(host);root=createRoot(host);client=new QueryClient({defaultOptions:{mutations:{retry:3}}});}
 await act(async()=>{root!.render(<QueryClientProvider client={client}><GenerationIdentityContext value={{owner,service}}><Harness batch={batch} projectId={projectId}/></GenerationIdentityContext></QueryClientProvider>);});
}
async function click(label:string){await act(async()=>{const button=[...host.querySelectorAll("button")].find(b=>b.textContent===label);if(!button)throw new Error("missing "+label);button.click();await new Promise(r=>setTimeout(r,15));});}
it.each([false, true])("releases a rejected request without offering unsafe duplicate controls (batch=%s)", async batch => {
 const post=batch?ports.batch:ports.post;
 post.mockRejectedValue(new ApiError("应用正在停止",{code:"application_stopping"},409));
 await render("owner",batch);await click("生成");
 expect(host.textContent).toContain("本次生成请求未被接收");
 expect(host.querySelector('[aria-label="核对原生成请求"]')).toBeNull();
 expect(post).toHaveBeenCalledTimes(1);expect(ports.get).not.toHaveBeenCalled();
 post.mockResolvedValue({id:"accepted",project_id:"project",grid_size:4,grid_output:"nodes"});
 await click("生成");expect(post).toHaveBeenCalledTimes(2);
 expect(post.mock.calls[1][2]).not.toBe(post.mock.calls[0][2]);
 expect(ports.accepted).toHaveBeenCalledTimes(1);
});
it.each([false, true])("releases a request the server proved was never admitted (batch=%s)", async batch => {
 const post=batch?ports.batch:ports.post;
 post.mockRejectedValue(new ApiError("画布已变化，请刷新后重试",{code:"generation_request_not_admitted"},409));
 await render("owner",batch);await click("生成");
 expect(host.textContent).toContain("画布已变化，请刷新后重试");
 expect(host.querySelector('[aria-label="核对原生成请求"]')).toBeNull();
 expect(ports.get).not.toHaveBeenCalled();
 post.mockResolvedValue(batch?{id:"accepted",project_id:"project",grid_size:4,grid_output:"nodes"}:{id:"accepted",project_id:"project"});
 await click("生成");expect(post).toHaveBeenCalledTimes(2);
 expect(post.mock.calls[1][2]).not.toBe(post.mock.calls[0][2]);
});
it("reads an unknown acknowledgement back once without asking the user",async()=>{
 ports.post.mockReset();ports.get.mockReset();ports.accepted.mockReset();
 ports.post.mockRejectedValue(new Error("network"));
 ports.get.mockImplementation(async(id:string)=>({request_id:id,state:"active" as const,result_kind:"task" as const,result:{id:"original-task",project_id:"project"}}));
 await render();await click("生成");
 expect(ports.get).toHaveBeenCalledTimes(1);
 expect(ports.accepted).toHaveBeenCalledExactlyOnceWith({id:"original-task",project_id:"project"});
 expect(ports.post).toHaveBeenCalledTimes(1);
 expect(host.querySelector('[aria-label="核对原生成请求"]')).toBeNull();
});
it("retains an unknown ID through 404/preparing and only an explicit new intent permits another POST",async()=>{
 ports.post.mockRejectedValue(new Error("network"));ports.get.mockRejectedValue(Object.assign(new Error("404"),{status:404}));
 await render();await click("生成");const id=ports.post.mock.calls[0][2];
 expect(host.textContent).toContain(id);expect(ports.post).toHaveBeenCalledTimes(1);
 await click("生成");expect(ports.get).toHaveBeenLastCalledWith(id);expect(ports.post).toHaveBeenCalledTimes(1);
 ports.get.mockResolvedValue({request_id:id,state:"preparing",result_kind:"task"});await click("核对原请求");expect(host.textContent).toContain("仍在准备");
 await click("允许另发新生成（旧请求可能仍执行）");expect(ports.post).toHaveBeenCalledTimes(1);
 await click("生成");expect(ports.post).toHaveBeenCalledTimes(2);expect(ports.post.mock.calls[1][2]).not.toBe(id);
});
it("recovers the active original task with one callback and no second POST",async()=>{
 ports.post.mockRejectedValue(new Error("lost"));await render();await click("生成");const id=ports.post.mock.calls[0][2];
 ports.get.mockResolvedValue({request_id:id,state:"active",result_kind:"task",result:{id:"original-task",project_id:"project"}});
 await click("核对原请求");expect(ports.accepted).toHaveBeenCalledExactlyOnceWith({id:"original-task",project_id:"project"});expect(ports.post).toHaveBeenCalledTimes(1);
 expect(host.querySelector('[aria-label="核对原生成请求"]')).toBeNull();
});
it("releases an aborted batch without another POST",async()=>{
 ports.batch.mockRejectedValue(new Error("lost"));ports.get.mockReset();
 ports.get.mockImplementation(async(id:string)=>({request_id:id,state:"aborted" as const,result_kind:"batch" as const}));
 await render("owner",true);await click("生成");
 expect(host.textContent).toContain("准备已中止");
 expect(host.querySelector('[aria-label="核对原生成请求"]')).toBeNull();
 expect(ports.batch).toHaveBeenCalledTimes(1);expect(ports.accepted).not.toHaveBeenCalled();
});
it("does not query or publish an old account's late response after the account switches",async()=>{
 let finish!:(value:unknown)=>void;ports.post.mockImplementation(()=>new Promise(resolve=>{finish=resolve;}));
 await render();await click("生成");const original=ports.post.mock.calls[0][2];await render("other");
 await act(async()=>{finish({id:"old-task",project_id:"project"});await new Promise(r=>setTimeout(r,15));});
 expect(ports.accepted).not.toHaveBeenCalled();expect(ports.get).not.toHaveBeenCalled();expect(host.textContent).not.toContain(original);
 ports.post.mockResolvedValue({id:"other-task",project_id:"project"});await click("生成");expect(ports.post.mock.calls[1][2]).not.toBe(original);expect(ports.accepted).toHaveBeenCalledExactlyOnceWith({id:"other-task",project_id:"project"});
});
it("does not POST without actual account scope",async()=>{await render("");await click("生成");expect(ports.post).not.toHaveBeenCalled();expect(host.textContent).toContain("当前账号");});

it("retains a lost canvas callback warning after receipt recovery without replaying the callback",async()=>{
 ports.post.mockResolvedValue({id:"accepted",project_id:"project"});ports.accepted.mockRejectedValue(new Error("canvas ack lost"));
 await render();await click("生成");expect(host.textContent).toContain("节点关联保存未确认");
 await click("核对原请求");expect(host.textContent).toContain("节点关联保存仍未确认");expect(ports.accepted).toHaveBeenCalledTimes(1);expect(ports.post).toHaveBeenCalledTimes(1);expect(ports.get).not.toHaveBeenCalled();
 ports.accepted.mockReset();
});
it.each([false, true])("shows structured field validation details without resubmitting (batch=%s)",async batch=>{
 const post=batch?ports.batch:ports.post;
 post.mockRejectedValue(new ApiError("请求失败，请稍后重试",{code:"generation_request_not_admitted",detail:[{loc:["body","duration"],msg:"必须在4至15秒之间",input:"private-value"}]},422));
 await render("owner",batch);await click("生成");
 expect(host.textContent).toContain("duration：必须在4至15秒之间");
 expect(host.textContent).not.toContain("private-value");
 expect(post).toHaveBeenCalledTimes(1);expect(ports.get).not.toHaveBeenCalled();
 expect(host.querySelector('[aria-label="核对原生成请求"]')).toBeNull();
});

it.each([
  ["project", "owner", "other-project", "https://visual.test/"],
  ["owner", "other-owner", "project", "https://visual.test/"],
  ["service", "owner", "project", "https://other.test/"],
])("never revives a pending batch or deferred submit after leaving and returning to the same %s", async (_, owner, project, service) => {
  let finish!: (result: unknown) => void;
  ports.batch.mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
  await render("owner", true);
  const deferred = latest.createMutation.mutate;
  await click("生成");
  const invalidate = vi.spyOn(client, "invalidateQueries");
  await render(owner, true, project, service);
  await render("owner", true);
  await act(async () => {
    deferred({ body: { kind: "image", model_id: "model", prompt: "old" } });
    finish({ id: "old-batch", project_id: "project", grid_size: 4, grid_output: "nodes" });
  });
  expect(ports.post).not.toHaveBeenCalled();
  expect(ports.batch).toHaveBeenCalledTimes(1);
  expect(ports.accepted).not.toHaveBeenCalled();
  expect(ports.get).not.toHaveBeenCalled();
  expect(invalidate).not.toHaveBeenCalled();
  expect(host.querySelector("output")?.textContent).toBe("");
  expect(latest.requestPending).toBe(false);
});

it("does not send a batch without a service identity", async () => {
  await render("owner", true, "project", "");
  await click("生成");
  expect(ports.batch).not.toHaveBeenCalled();
  expect(ports.get).not.toHaveBeenCalled();
  expect(host.textContent).toContain("生成服务");
});
