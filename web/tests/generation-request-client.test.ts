import { afterEach, expect, it, vi } from "vitest";
import { createGenerationTask, createGenerationBatch } from "../src/features/visual-workshop/api";
import { getGenerationRequest } from "../src/features/visual-workshop/generation/generationRequestClient";
const transport = vi.hoisted(() => ({ request: vi.fn(async () => ({ id: "accepted" })), post: vi.fn(async () => ({data:{id:"accepted"}})) }));
vi.mock("../src/platform/api/client", () => ({
  api: { POST: transport.post },
  unwrap: (value: { data: unknown }) => value.data,
  fetchApiJson: transport.request,
  createUploadTransfer() {
    throw new Error("Generation request and receipt tests must not initiate uploads");
  },
}));
afterEach(() => vi.clearAllMocks());
it("preserves task and batch fields with the operation identity", async () => {
  const task = { kind: "image" as const, model_id: "model", prompt: "prompt", seed: null, reference_asset_ids: [], omitted_asset_ids: ["excluded"] };
  const requestId = "a3a1a1a1-1111-4111-8111-111111111111";
  await createGenerationTask("project", task, requestId);
  expect(transport.request.mock.calls[0]).toEqual(["/v1/visual-workshop/projects/project/generation-tasks", {
    method: "POST", headers: { "Content-Type": "application/json", "X-FPL-Operation-ID": requestId }, body: JSON.stringify(task),
  }]);
  const batch = { model_id: "model", prompt: "prompt", grid_size: 4 as const, grid_output: "nodes" as const, omitted_asset_ids: ["excluded"] };
  await createGenerationBatch("project", batch, "second-intent");
  expect(transport.request.mock.calls[1]).toEqual(["/v1/visual-workshop/projects/project/generation-batches", {
    method: "POST", headers: {"Content-Type": "application/json", "X-FPL-Operation-ID": "second-intent"}, body: JSON.stringify(batch),
  }]);
  await expect(createGenerationTask("project", task, "")).rejects.toThrow();
  await expect(createGenerationTask("project", task, undefined as unknown as string)).rejects.toThrow();
  expect(transport.request).toHaveBeenCalledTimes(2);
  expect(transport.post).not.toHaveBeenCalled();
});
it("recovers receipts through the owner-scoped read route", async () => {
  await getGenerationRequest("known-intent");
  expect(transport.request).toHaveBeenCalledExactlyOnceWith("/v1/visual-workshop/generation-requests/known-intent");
  await expect(getGenerationRequest("../other")).rejects.toThrow();
  expect(transport.request).toHaveBeenCalledTimes(1);
});
