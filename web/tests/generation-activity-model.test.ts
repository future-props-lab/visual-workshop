import { expect, it } from "vitest";
import { taskActivity } from "../src/features/visual-workshop/generation/generationActivityModel";
import type { GenerationTask } from "../src/features/visual-workshop/api";
const task = (overrides: Partial<GenerationTask> = {}) => ({ id: "owned-task", kind: "video", status: "processing", progress: 40, created_at: "2026-12-07T00:00:00Z", execution_info: null, error_message: null, ...overrides } as GenerationTask);
it("shows an unconfirmed receipt as waiting without claiming generation progress", () => {
  const activity = taskActivity(task({ error_message: "生成回执尚未确认；保留原任务，不自动重新提交" }));
  expect(activity?.label).toBe("等待任务回执");
  expect(activity?.progress).toBeUndefined();
});
it("retains truthful queued, running and materializing states", () => {
  expect(taskActivity(task({ status: "queued", progress: 0 }))?.label).toBe("排队中");
  expect(taskActivity(task())?.label).toBe("正在生成视频");
  expect(taskActivity(task({ progress: 100 }))?.label).toBe("正在保存输出");
  expect(taskActivity(task({ status: "failed" }))).toBeUndefined();
});
it("prefers a fresh execution phase over an old receipt warning", () => {
  expect(taskActivity(task({ error_message: "旧回执未确认", execution_info: { phase: "queued", updated_at: "2026-12-07T00:00:00Z", live_status: "connected" } }))?.label).toBe("上游排队中");
});
it("keeps a replaced unknown attempt in task history without covering an uploaded output", async () => {
  const { nodeGenerationActivity, latestNodeGenerationTask } = await import("../src/features/visual-workshop/generation/generationActivityModel");
  const node = { id: "shot", kind: "video", final_output_id: "uploaded-output", asset_id: "uploaded-video", generation_task_id: null } as Parameters<typeof nodeGenerationActivity>[0];
  const old = task({ canvas_node_id: "shot", error_message: "生成回执尚未确认" });
  expect(taskActivity(old)?.label).toBe("等待任务回执");
  expect(nodeGenerationActivity(node, [old])).toBeUndefined();
  expect(latestNodeGenerationTask(node, [old])).toBeUndefined();
  expect(nodeGenerationActivity({ ...node, generation_task_id: old.id }, [old])?.label).toBe("等待任务回执");
});
it("does not describe a zero-progress submission with no live feedback as GPU generation", () => {
  expect(taskActivity(task({ progress: 0 }))?.label).toBe("已提交，等待执行反馈");
  expect(taskActivity(task({ status: "submitting", progress: 0 }))?.label).toBe("正在提交");
});
it("does not report an old failed attempt as the current task after its result was explicitly replaced", async () => {
  const { latestNodeGenerationTask } = await import("../src/features/visual-workshop/generation/generationActivityModel");
  const node = { id: "shot", kind: "video", final_output_id: "replacement", generation_task_id: null } as Parameters<typeof latestNodeGenerationTask>[0];
  const failed = task({ canvas_node_id: "shot", status: "failed", error_message: "Core 已确认生成失败" });
  expect(latestNodeGenerationTask(node, [failed])).toBeUndefined();
  expect(latestNodeGenerationTask({ ...node, generation_task_id: failed.id }, [failed])).toBe(failed);
});
