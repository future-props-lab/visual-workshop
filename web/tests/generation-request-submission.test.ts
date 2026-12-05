import { expect, it, vi } from "vitest";
import { GenerationSubmission } from "../src/features/visual-workshop/generation/generationSubmission";
import { GenerationRequestScope } from "../src/features/visual-workshop/generation/generationRequest";
import type { GenerationTask } from "../src/features/visual-workshop/api";
const ports = vi.hoisted(() => ({ post: vi.fn(), get: vi.fn() }));
vi.mock("../src/features/visual-workshop/api", () => ({ createGenerationTask: ports.post }));
vi.mock("../src/features/visual-workshop/generation/generationRequestClient", () => ({ getGenerationRequest: ports.get }));
it("recovers only the uncertain serial child and never repeats accepted callbacks or remaining POSTs", async () => {
  ports.post.mockReset(); ports.get.mockReset();
  const task = (id: string) => ({ id, project_id: "project" }) as GenerationTask;
  ports.post.mockResolvedValueOnce(task("one")).mockRejectedValueOnce(new Error("lost"));
  const accepted = vi.fn(); const before = vi.fn(async () => 7);
  const run = new GenerationSubmission(new GenerationRequestScope("owner", "service", "dsh-visual-workshop"), "project", {
    body: { kind: "image", model_id: "model", prompt: "prompt", seed: null }, count: 4,
  }, { canvasNodeId: "node", onBeforeSubmit: before, onTaskCreated: accepted });
  await expect(run.run()).rejects.toThrow("结果尚未确认");
  expect(ports.post).toHaveBeenCalledTimes(2); expect(run.requestIds).toHaveLength(2);
  expect(new Set(run.requestIds).size).toBe(2);
  expect(accepted).toHaveBeenCalledExactlyOnceWith(task("one"));
  expect(ports.post.mock.calls[1][1]).toEqual({ kind: "image", model_id: "model", prompt: "prompt", seed: null, canvas_node_id: "node", expected_canvas_revision: 7 });
  ports.get.mockResolvedValue({ request_id: run.requestIds[1], state: "active", result_kind: "task", result: task("two") });
  await expect(run.run()).resolves.toEqual([task("one"), task("two")]);
  await expect(run.run()).resolves.toEqual([task("one"), task("two")]);
  expect(ports.post).toHaveBeenCalledTimes(2); expect(ports.get).toHaveBeenCalledExactlyOnceWith(run.requestIds[1]);
  expect(accepted.mock.calls.map(([t]) => t.id)).toEqual(["one", "two"]);
  expect(before).toHaveBeenCalledTimes(1); expect(run.remaining).toBe(2);
});
it("does not repeat a callback whose own acknowledgement was lost", async () => {
  ports.post.mockReset(); ports.get.mockReset();
  ports.post.mockResolvedValue({ id: "one", project_id: "project" });
  const accepted = vi.fn().mockRejectedValue(new Error("canvas ack lost"));
  const run = new GenerationSubmission(new GenerationRequestScope("owner", "service", "dsh-visual-workshop"), "project", {
    body: { kind: "image", model_id: "model", prompt: "prompt" },
  }, { onTaskCreated: accepted });
  await expect(run.run()).rejects.toThrow("节点关联保存未确认");
  await expect(run.run()).resolves.toEqual([{ id: "one", project_id: "project" }]);
  expect(run.deliveryUnconfirmed).toBe(true);
  expect(accepted).toHaveBeenCalledTimes(1); expect(ports.post).toHaveBeenCalledTimes(1); expect(ports.get).not.toHaveBeenCalled();
});
