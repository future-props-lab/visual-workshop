// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { OutputHistory } from "../src/features/visual-workshop/board/OutputHistory";
import type { BoardController } from "../src/features/visual-workshop/board/boardTypes";
import type { GenerationTask, VisualCanvasNode } from "../src/features/visual-workshop/api";

const fixture = vi.hoisted(() => ({ outputs: vi.fn(), output: vi.fn() }));
vi.mock("../src/features/visual-workshop/api", async (original) => ({
  ...(await original<object>()),
  getNodeOutputs: fixture.outputs,
  getNodeOutput: fixture.output,
}));
vi.mock("../src/features/visual-workshop/board/VideoOutputPreview", () => ({
  VideoOutputPreview: ({ assetId }: { assetId: string }) => <div data-testid="video-preview">{assetId}</div>,
}));
vi.mock("../src/features/visual-workshop/board/OutputPreview", () => ({
  OutputPreview: () => <span>已有输出缩略图</span>,
}));
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let root: Root, host: HTMLDivElement, client: QueryClient;
const node = { id: "shot-one", kind: "video", asset_id: "old-video", final_output_id: "old-output", final_version: 2, generation_task_id: "failed-task" } as VisualCanvasNode;
const oldOutput = { id: "old-output", node_id: node.id, kind: "video", asset_id: "old-video", version: 2, source: "generated", generation_task_id: "old-task", input_snapshot: [] };
const failed = { id: "failed-task", canvas_node_id: node.id, kind: "video", status: "failed", created_at: "2026-11-28T05:37:25Z", error_message: "ZEALMAN 参考素材上传失败（HTTP 404）", can_cancel: false } as GenerationTask;
beforeEach(() => {
  fixture.outputs.mockResolvedValue({ items: [oldOutput], total: 1 });
  fixture.output.mockResolvedValue(oldOutput);
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
});
afterEach(() => {
  act(() => root.unmount());
  client.clear();
  host.remove();
});
async function render(tasks: GenerationTask[]) {
  const controller = { nodes: [node], edges: [], client, projectId: "isolated-project" } as unknown as BoardController;
  await act(async () => {
    root.render(<QueryClientProvider client={client}><OutputHistory controller={controller} nodeId={node.id} onPreview={vi.fn()} tasks={tasks} /></QueryClientProvider>);
  });
  await act(async () => { await new Promise((resolve) => setTimeout(resolve, 20)); });
}
it("shows failed submission beside the preserved old video instead of implying a new output", async () => {
  await render([failed]);
  expect(host.querySelector('[role="alert"]')?.textContent).toContain("参考素材上传失败（HTTP 404）");
  expect(host.querySelector('[role="alert"]')?.textContent).toContain("下方仍在预览已有版本 v2");
  expect(host.querySelector('[data-testid="video-preview"]')?.textContent).toBe("old-video");
  expect(host.querySelector('a[href="/apps/visual-workshop/tasks"]')).not.toBeNull();
});
it("does not show an earlier failure after a newer attempt, or a failure from another node", async () => {
  await render([failed, { ...failed, id: "newer-task", status: "completed", created_at: "2026-11-28T06:00:00Z" }]);
  expect(host.querySelector('[role="alert"]')).toBeNull();
  await render([{ ...failed, id: "other-task", canvas_node_id: "another-node" }]);
  expect(host.querySelector('[role="alert"]')).toBeNull();
});
it("shows an actionable fallback when the failed task has no error details", async () => {
  fixture.output.mockResolvedValue({ ...oldOutput, version: undefined });
  await render([{ ...failed, error_message: null }]);
  expect(host.querySelector('[role="alert"]')?.textContent).toContain("生成未完成，请查看任务详情");
  expect(host.querySelector('[role="alert"]')?.textContent).toContain("本次未产生新输出");
});
