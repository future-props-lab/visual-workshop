// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { expect, it, vi } from "vitest";
import { OutputInputRecoveryDialog } from "../src/features/visual-workshop/board/OutputInputRecoveryDialog";
import type { BoardController } from "../src/features/visual-workshop/board/boardTypes";
import type { VisualNodeOutput } from "../src/features/visual-workshop/api";

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
const fixture = vi.hoisted(() => ({ candidates: vi.fn(), bind: vi.fn(), get: vi.fn() }));
vi.mock("../src/features/visual-workshop/api", async original => ({ ...(await original<object>()),
  getOutputInputCandidates: fixture.candidates, bindOutputInput: fixture.bind, getNodeOutput: fixture.get,
}));
vi.mock("../src/features/visual-workshop/board/OutputPreview", () => ({ OutputPreview: () => <span>原任务素材</span> }));

it("requires an explicit original-task choice and binds that task after saving the working draft", async () => {
  const input = { id: "legacy:original", kind: "video", status: "recovered", draft: { prompt: "original prompt" }, references: { reference_asset_ids: ["actor"], video_asset_ids: ["source-video"] } };
  fixture.candidates.mockResolvedValue({ items: [{ generation_task_id: "original-task", created_at: "2026-11-28T18:08:17Z", input_revision: input }] });
  const output = { id: "uploaded", node_id: "shot", version: 3, source: "uploaded", kind: "video" } as VisualNodeOutput;
  const updated = { project_id: "project", nodes: [], edges: [], revision: 8 };
  const bound = { ...output, input_revision: input };
  fixture.bind.mockResolvedValue(updated); fixture.get.mockResolvedValue(bound);
  const prepare = vi.fn(async () => 7), onBound = vi.fn(async () => {}), onClose = vi.fn();
  const controller = { projectId: "project", prepareCanvasForAgent: prepare } as unknown as BoardController;
  const host = document.createElement("div"); document.body.append(host);
  const root = createRoot(host), client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  try {
    await act(async () => { root.render(<QueryClientProvider client={client}><OutputInputRecoveryDialog controller={controller} output={output} onClose={onClose} onBound={onBound} /></QueryClientProvider>); });
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 20)); });
    const confirm = [...document.querySelectorAll<HTMLButtonElement>("button")].find(button => button.textContent?.includes("绑定并切换输入"))!;
    expect(confirm.disabled).toBe(true);
    expect(fixture.bind).not.toHaveBeenCalled();
    act(() => document.querySelector<HTMLInputElement>('input[type="radio"]')!.click());
    expect(document.querySelector('[aria-label="原任务提示词"]')?.textContent).toBe("original prompt");
    expect(confirm.disabled).toBe(false);
    await act(async () => confirm.click());
    expect(prepare).toHaveBeenCalledOnce();
    expect(fixture.bind).toHaveBeenCalledWith("project", "shot", "uploaded", "original-task", 7);
    expect(onBound).toHaveBeenCalledWith(updated, bound);
    expect(onClose).toHaveBeenCalledOnce();
  } finally { act(() => root.unmount()); client.clear(); host.remove(); }
});
