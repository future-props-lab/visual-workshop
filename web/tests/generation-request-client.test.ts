import { expect, it, vi } from "vitest";
import { createGenerationTask, createGenerationBatch } from "../src/features/visual-workshop/api";
import { getGenerationRequest } from "../src/features/visual-workshop/generation/generationRequestClient";
const transport=vi.hoisted(()=>({post:vi.fn(async()=>({data:{id:"accepted"}})),get:vi.fn(async()=>({state:"preparing"}))}));
vi.mock("../src/platform/api/client",()=>({api:{POST:transport.post},unwrap:(r:{data:unknown})=>r.data,fetchApiJson:transport.get}));
it("adds only the operation header and preserves Source task/batch body field sets",async()=>{
 const task={kind:"image" as const,model_id:"model",prompt:"prompt",seed:null,reference_asset_ids:[]};
 await createGenerationTask("project",task,"a3a1a1a1-1111-4111-8111-111111111111");
 expect(transport.post.mock.calls[0]).toEqual(["/v1/visual-workshop/projects/{project_id}/generation-tasks",{params:{path:{project_id:"project"}},headers:{"X-FPL-Operation-ID":"a3a1a1a1-1111-4111-8111-111111111111"},body:task}]);
 const batch={model_id:"model",prompt:"prompt",grid_size:4 as const,grid_output:"nodes" as const};
 await createGenerationBatch("project",batch,"second-intent");
 expect(transport.post.mock.calls[1][1]).toEqual({params:{path:{project_id:"project"}},headers:{"X-FPL-Operation-ID":"second-intent"},body:batch});
 await expect(createGenerationTask("project",task,"")).rejects.toThrow();
 await expect(createGenerationTask("project",task,undefined as unknown as string)).rejects.toThrow();expect(transport.post).toHaveBeenCalledTimes(2);
});
it("uses only the owner-scoped read route for receipt recovery",async()=>{
 await getGenerationRequest("known-intent");expect(transport.get).toHaveBeenCalledExactlyOnceWith("/v1/visual-workshop/generation-requests/known-intent");
 await expect(getGenerationRequest("../other")).rejects.toThrow();expect(transport.get).toHaveBeenCalledTimes(1);
});
