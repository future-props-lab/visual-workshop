// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { OutputHistory } from "../src/features/visual-workshop/board/OutputHistory";
import type { BoardController } from "../src/features/visual-workshop/board/boardTypes";
import type { GenerationTask, VisualCanvasNode } from "../src/features/visual-workshop/api";

const fixture = vi.hoisted(() => ({ outputs: vi.fn(), output: vi.fn(), file: vi.fn() }));
vi.mock("../src/features/files/api", () => ({ getFilePreview: fixture.file }));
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
  fixture.file.mockResolvedValue({});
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

it("keeps the selected output when saving the current draft fails", async () => {
  const onPreview = vi.fn();
  const prepare = vi.fn(async () => { throw new Error("画布存在保存冲突"); });
  const controller = { nodes: [node], edges: [], client, projectId: "isolated-project", prepareCanvasForAgent: prepare } as unknown as BoardController;
  await act(async () => { root.render(<QueryClientProvider client={client}><OutputHistory controller={controller} nodeId={node.id} onPreview={onPreview} /></QueryClientProvider>); });
  await act(async () => { await new Promise(resolve => setTimeout(resolve, 20)); });
  await act(async () => { (host.querySelector(".board-version-select") as HTMLButtonElement).click(); });
  expect(onPreview).not.toHaveBeenCalled();
  expect(host.textContent).toContain("画布存在保存冲突");
});

it("checks historical material availability and serializes rapid output switching", async () => {
  const input = { id: "revision", kind: "video", status: "complete", draft: { prompt: "old" }, references: { reference_asset_ids: ["missing-file"], incoming_edges: [] }, resolved_inputs: [] };
  fixture.outputs.mockResolvedValue({ items: [{ ...oldOutput, input_revision: input }], total: 1 });
  const onPreview = vi.fn();
  const prepare = vi.fn(async () => 7);
  const controller = { nodes: [node], edges: [], client, projectId: "isolated-project", prepareCanvasForAgent: prepare, readCanvas: () => ({ nodes: [node] }) } as unknown as BoardController;
  await act(async () => { root.render(<QueryClientProvider client={client}><OutputHistory controller={controller} nodeId={node.id} onPreview={onPreview} /></QueryClientProvider>); });
  await act(async () => { await new Promise(resolve => setTimeout(resolve, 20)); });
  fixture.file.mockRejectedValueOnce(new Error("missing"));
  await act(async () => { (host.querySelector(".board-version-select") as HTMLButtonElement).click(); (host.querySelector(".board-version-select") as HTMLButtonElement).click(); });
  expect(prepare).toHaveBeenCalledOnce();
  expect(onPreview).not.toHaveBeenCalled();
  expect(host.textContent).toContain("历史输入中的素材或输出版本不可用");
  await act(async () => { (host.querySelector(".board-version-select") as HTMLButtonElement).click(); });
  expect(onPreview).toHaveBeenCalledOnce();
  expect(onPreview.mock.calls[0][0].input_revision.draft.prompt).toBe("old");
});

it("re-reads cached old cards and switches their recovered task inputs without a page refresh", async () => {
  fixture.outputs.mockResolvedValue({ items: [{ ...oldOutput, input_revision: { id: "legacy:task", status: "partial" } }], total: 1 });
  fixture.output.mockResolvedValue({ ...oldOutput, input_revision: {
    id: "legacy:task", kind: "video", status: "recovered", draft: { prompt: "original task prompt" },
    references: { reference_asset_ids: ["old-actor"], video_asset_ids: ["original-video"], incoming_edges: [] }, resolved_inputs: [],
  } });
  const onPreview = vi.fn();
  const controller = { nodes: [node], edges: [], client, projectId: "isolated-project", prepareCanvasForAgent: vi.fn(async () => 7), readCanvas: () => ({ nodes: [node], edges: [] }) } as unknown as BoardController;
  await act(async () => { root.render(<QueryClientProvider client={client}><OutputHistory controller={controller} nodeId={node.id} onPreview={onPreview} /></QueryClientProvider>); });
  await act(async () => { await new Promise(resolve => setTimeout(resolve, 20)); });
  await act(async () => { (host.querySelector(".board-version-select") as HTMLButtonElement).click(); });
  expect(onPreview).toHaveBeenCalledOnce();
  expect(onPreview.mock.calls[0][0].input_revision.status).toBe("recovered");
  expect(onPreview.mock.calls[0][0].input_revision.draft.prompt).toBe("original task prompt");
  expect(fixture.file).toHaveBeenCalledWith("old-actor");
  expect(fixture.file).toHaveBeenCalledWith("original-video");
});
