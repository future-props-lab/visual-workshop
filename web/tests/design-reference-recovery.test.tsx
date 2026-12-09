// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { useCanvasPersistence } from "../src/features/visual-workshop/canvas/useCanvasPersistence";
import { CanvasSaveError } from "../src/features/visual-workshop/canvas/CanvasSaveError";
import { outdatedDesignReferences, replaceOutdatedDesignReferences } from "../src/features/visual-workshop/canvas/designReferenceRecovery";
import { ApiError } from "../src/platform/api/errors";
import type { VisualCanvasDocument, VisualCanvasNode } from "../src/features/visual-workshop/api";
import type { Card } from "../src/features/visual-workshop/creative/api";

const api = vi.hoisted(() => ({ save: vi.fn(), cards: vi.fn(), image: vi.fn() }));
vi.mock("../src/features/visual-workshop/api", () => ({ putVisualCanvas: api.save }));
vi.mock("../src/features/visual-workshop/creative/cardMedia", () => ({ resolveDesignImage: api.image }));
vi.mock("../src/features/visual-workshop/creative/api", () => ({
  projectCardsKey: (id: string) => ["cards", id], listProjectCards: api.cards,
}));
vi.mock("../src/features/visual-workshop/creative/DesignCardPicker", () => ({ DesignCardPicker: () => null }));
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
const card = { id: "girl", title: "角色", revision: 4, adopted_asset_id: "new", archived: false } as Card;
const reference = { card_id: "girl", card_revision: 1, asset_id: "old", title: "角色" };
function node(): VisualCanvasNode {
  return { id: "shot", kind: "video", title: "镜头03", position: { x: 12, y: 30 },
    generation_draft: { prompt: "user's unsaved prompt", reference_asset_ids: ["old", "scene"],
      design_references: [reference], reference_order: ["asset:old", "asset:scene", "asset:voice"],
      audio_asset_ids: ["voice"], video_asset_ids: [], reference_subjects: { "asset:old": "subject1" },
      prompt_reference_names: { old: "original name", scene: "environment" },
      active_prompt_version_id: "active", prompt_versions: [
        { id: "history", prompt: "history", references: { design_references: [reference] } },
        { id: "active", prompt: "user's unsaved prompt" },
      ] } } as unknown as VisualCanvasNode;
}
const loaded = { revision: 7, nodes: [node()], edges: [], groups: [], project_card_ids: ["girl"] } as unknown as VisualCanvasDocument;
let root: Root, host: HTMLDivElement, client: QueryClient, persistence: ReturnType<typeof useCanvasPersistence>;
function Harness() {
  persistence = useCanvasPersistence("project", loaded);
  return <CanvasSaveError controller={{ ...persistence, client, projectId: "project" }} />;
}
beforeEach(() => {
  vi.clearAllMocks(); api.cards.mockResolvedValue([card]); api.image.mockResolvedValue("new");
  api.save.mockImplementation(async (_project, nodes, revision, edges) => ({ ...loaded, nodes, edges, revision: revision + 1 }));
  host = document.createElement("div"); document.body.append(host); root = createRoot(host);
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
});
afterEach(() => { act(() => root.unmount()); client.clear(); host.remove(); });
async function flush() { await act(async () => { await new Promise(resolve => setTimeout(resolve, 20)); }); }
function button(label: string) { return [...host.querySelectorAll("button")].find(button => button.textContent === label)!; }
async function blockedDraft() {
  await act(async () => root.render(<QueryClientProvider client={client}><Harness /></QueryClientProvider>));
  api.save.mockRejectedValueOnce(new ApiError("设定卡已更新，请重新选择采用图", { code: "design_card_changed" }, 400));
  await act(async () => { persistence.replaceNodes(nodes => nodes.map(n => ({ ...n, title: "my unsaved title" })), true); });
  await flush();
  expect(persistence.saveState).toBe("error");
  await expect(persistence.prepareCanvasForAgent()).rejects.toThrow("画布尚未保存");
}

it("recovers the rejected pending draft without saving it first or discarding edits/history", async () => {
  await blockedDraft();
  await act(async () => button("重新选择采用图").click()); await flush();
  expect(button("应用选择并保存").disabled).toBe(true);
  await act(async () => button("使用当前采用图").click());
  await act(async () => button("应用选择并保存").click()); await flush();
  expect(persistence.saveState).toBe("saved"); expect(api.save).toHaveBeenCalledTimes(2);
  expect(api.save.mock.calls[1][2]).toBe(7); // Original CAS remains in force.
  const updated = persistence.readCanvas().nodes[0];
  expect(updated.title).toBe("my unsaved title");
  if (updated.kind !== "video") throw new Error("wrong fixture");
  expect(updated.generation_draft?.prompt).toBe("user's unsaved prompt");
  expect(updated.generation_draft?.reference_asset_ids).toEqual(["new", "scene"]);
  expect(updated.generation_draft?.audio_asset_ids).toEqual(["voice"]);
  expect(updated.generation_draft?.prompt_versions?.[0].references?.design_references).toEqual([reference]);
  expect(updated.generation_draft?.prompt_versions?.[1].references?.design_references?.[0].card_revision).toBe(4);
  expect(host.textContent).not.toContain("重新选择采用图");
});

it("keeps the repaired local draft when another writer causes a real canvas CAS conflict", async () => {
  await blockedDraft();
  await act(async () => button("重新选择采用图").click()); await flush();
  await act(async () => button("使用当前采用图").click());
  api.save.mockRejectedValueOnce(new ApiError("并发更新", { code: "canvas_revision_conflict", current: { ...loaded, revision: 9 } }, 409));
  await act(async () => button("应用选择并保存").click()); await flush();
  expect(persistence.saveState).toBe("conflict"); expect(persistence.conflict?.revision).toBe(9);
  expect(persistence.readCanvas().nodes[0].title).toBe("my unsaved title");
  expect(api.save).toHaveBeenCalledTimes(2);
});

it("lets another input version repair a rejected draft without flushing the invalid input first", async () => {
  await blockedDraft();
  const source = node();
  if (source.kind !== "video" || !source.generation_draft) throw new Error("wrong fixture");
  const valid = { ...source.generation_draft, prompt: "selected valid input", design_references: [], reference_asset_ids: ["scene"] };
  await act(async () => { await persistence.replaceNodeInput("shot", valid, []); });
  expect(persistence.saveState).toBe("saved");
  expect(api.save).toHaveBeenCalledTimes(2);
  const saved = persistence.readCanvas().nodes[0];
  expect(saved.title).toBe("my unsaved title");
  if (saved.kind !== "video") throw new Error("wrong fixture");
  expect(saved.generation_draft?.prompt).toBe("selected valid input");
});

it("refuses a selection when the shared card changes again while the chooser is open", async () => {
  await blockedDraft();
  await act(async () => button("重新选择采用图").click()); await flush();
  await act(async () => button("使用当前采用图").click());
  api.cards.mockResolvedValue([{ ...card, revision: 5, adopted_asset_id: "newer" }]);
  await act(async () => button("应用选择并保存").click()); await flush();
  expect(host.textContent).toContain("设定卡再次更新"); expect(api.save).toHaveBeenCalledTimes(1);
  expect(persistence.readCanvas().nodes[0].title).toBe("my unsaved title");
});

it("removes an unavailable card reference while preserving other inputs and refuses stale repairs", () => {
  const nodes = [node()]; const [issue] = outdatedDesignReferences(nodes, []);
  const updated = replaceOutdatedDesignReferences(nodes, [], [{ ...issue, replacement: null }])[0];
  if (updated.kind !== "video") throw new Error("wrong fixture");
  expect(updated.generation_draft?.reference_asset_ids).toEqual(["scene"]);
  expect(updated.generation_draft?.reference_order).toEqual(["asset:scene", "asset:voice"]);
  expect(updated.generation_draft?.reference_subjects).toEqual({});
  expect(nodes[0]).toEqual(node());
  expect(() => replaceOutdatedDesignReferences([], [], [{ ...issue, replacement: null }])).toThrow("镜头引用已改变");
});


it("retries a transport failure from the visible save action with the same draft and CAS", async () => {
  await act(async () => root.render(<QueryClientProvider client={client}><Harness /></QueryClientProvider>));
  api.save.mockRejectedValueOnce(new TypeError("Failed to fetch"));
  await act(async () => { persistence.replaceNodes(nodes => nodes.map(n => ({ ...n, title: "pending draft" })), true); });
  await flush();
  expect(persistence.saveState).toBe("error");
  await act(async () => button("重试保存").click()); await flush();
  expect(api.save).toHaveBeenCalledTimes(2);
  expect(api.save.mock.calls[1][2]).toBe(7);
  expect(persistence.saveState).toBe("saved");
  expect(persistence.readCanvas().nodes[0].title).toBe("pending draft");
});

it("retains an unknown transport result as a CAS conflict instead of overwriting a newer server canvas", async () => {
  await act(async () => root.render(<QueryClientProvider client={client}><Harness /></QueryClientProvider>));
  api.save.mockRejectedValueOnce(new TypeError("Failed to fetch"));
  await act(async () => { persistence.replaceNodes(nodes => nodes.map(n => ({ ...n, title: "pending draft" })), true); });
  await flush();
  api.save.mockRejectedValueOnce(new ApiError("并发更新", { code: "canvas_revision_conflict", current: { ...loaded, revision: 9 } }, 409));
  await act(async () => { await expect(persistence.prepareCanvasForAgent()).rejects.toThrow("保存冲突"); });
  expect(api.save).toHaveBeenCalledTimes(2);
  expect(api.save.mock.calls[1][2]).toBe(7);
  expect(persistence.conflict?.revision).toBe(9);
  expect(persistence.readCanvas().nodes[0].title).toBe("pending draft");
});
