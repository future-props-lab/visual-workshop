// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, expect, it, vi } from "vitest";
import { forkOutputInput, outputInputDraft, useOutputInputEditor } from "../src/features/visual-workshop/board/useOutputInputEditor";
import { emptyReferences } from "../src/features/visual-workshop/generation/inputVersions";
import type { BoardController } from "../src/features/visual-workshop/board/boardTypes";
import type { VisualCanvasNode, VisualCanvasGenerationDraft, VisualCanvasEdge, VisualNodeOutput } from "../src/features/visual-workshop/api";

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let root: Root | undefined;
afterEach(() => { act(() => root?.unmount()); root = undefined; });
function fixtures() {
  const references = { ...emptyReferences("reference"), reference_asset_ids: ["old-image"], reference_order: ["asset:old-image"], reference_subjects: { "asset:old-image": "actor" }, incoming_edges: [
    { id: "old-edge", source_node_id: "source", target_node_id: "target", binding: "fixed" as const, output_id: "old-source", purpose: "reference" as const },
  ] };
  const node = { id: "target", kind: "video", title: "shot", position: { x: 0, y: 0 }, generation_draft: {
    prompt: "current draft", reference_asset_ids: ["current-image"], active_prompt_version_id: "work", prompt_versions: [
      { id: "work", name: "工作输入", prompt: "current draft", references: { ...emptyReferences(), reference_asset_ids: ["current-image"] } },
    ], mode: "reference", duration: 5, resolution: "720p", ratio: "16:9", watermark: false, generate_audio: false,
  } } as VisualCanvasNode;
  const output = { id: "output", node_id: node.id, kind: "video", version: 4, source: "generated", asset_id: "video", text: null,
    generation_task_id: "task", input_snapshot: [], is_final: true, created_at: "2026-11-30T00:00:00Z",
    input_revision: { id: "revision", kind: "video", status: "complete", prompt_version_id: "past", prompt_version_name: "旧输入",
      draft: { prompt: "historical prompt", mode: "reference", duration: 5, resolution: "720p", ratio: "16:9", watermark: false, generate_audio: false }, references,
      submitted_prompt: "historical prompt", resolved_inputs: [],
    } } as VisualNodeOutput;
  return { node, output };
}

it("shows an immutable historical input without writing or losing the current draft", () => {
  const { node, output } = fixtures();
  const draft = outputInputDraft(node, output)!;
  expect(draft.prompt).toBe("historical prompt");
  expect(draft.prompt_versions?.at(-1)?.references?.reference_asset_ids).toEqual(["old-image"]);
  expect(node.kind !== "text" && node.generation_draft?.prompt).toBe("current draft");
  expect(output.input_revision?.references.incoming_edges?.[0].binding).toBe("fixed");
  expect(outputInputDraft(node, { ...output, input_revision: { ...output.input_revision!, status: "partial" } })).toBeUndefined();
  expect(outputInputDraft(node, { ...output, input_revision: { ...output.input_revision!, status: "recovered" } })?.prompt).toBe("historical prompt");
});

it("forks on the first edit, preserves the old working version, and restores the snapshot on reselect", async () => {
  const data = fixtures();
  let node = data.node;
  let preview = data.output;
  let edges: VisualCanvasEdge[] = [];
  const replace = vi.fn(async (_id: string, draft: VisualCanvasGenerationDraft, incoming: VisualCanvasEdge[]) => {
    node = { ...node, generation_draft: draft } as VisualCanvasNode;
    edges = incoming;
  });
  const patch = vi.fn((_id: string, value: Partial<VisualCanvasNode>) => { node = { ...node, ...value } as VisualCanvasNode; });
  const c = { readCanvas: () => ({ nodes: [node] }), replaceNodeInput: replace, patchNode: patch, prepareCanvasForAgent: vi.fn(async () => 7) } as unknown as BoardController;
  let editor!: ReturnType<typeof useOutputInputEditor>;
  function Harness() { c.edges = edges; editor = useOutputInputEditor(c, node, preview); return null; }
  root = createRoot(document.createElement("div"));
  act(() => root!.render(<Harness />));
  expect(replace).not.toHaveBeenCalled();
  const displayed = (editor.node as Exclude<VisualCanvasNode, { kind: "text" }>).generation_draft!;
  // Blurring an unchanged prompt does not create a working copy.
  await act(async () => { editor.patch(node.id, { generation_draft: displayed } as Partial<VisualCanvasNode>); });
  expect(replace).not.toHaveBeenCalled();
  const changed = { ...displayed, prompt: "new take", prompt_versions: displayed.prompt_versions?.map(item => item.id === displayed.active_prompt_version_id ? { ...item, prompt: "new take" } : item) };
  await act(async () => { editor.patch(node.id, { generation_draft: changed } as Partial<VisualCanvasNode>); });
  expect(replace).toHaveBeenCalledOnce();
  const derived = (node as Exclude<VisualCanvasNode, { kind: "text" }>).generation_draft!;
  expect(derived.prompt_versions).toHaveLength(2);
  expect(derived.prompt_versions?.[0].prompt).toBe("current draft");
  expect(derived.prompt_versions?.[1].derived_from_output_id).toBe(preview.id);
  expect(derived.prompt_versions?.[1].references?.incoming_edges?.[0].output_id).toBe("old-source");
  // A second publication before/after React receives the new ID keeps one derived version.
  await act(async () => { editor.patch(node.id, { generation_draft: { ...changed, prompt: "second edit" } } as Partial<VisualCanvasNode>); });
  expect((node as Exclude<VisualCanvasNode, { kind: "text" }>).generation_draft?.prompt_versions).toHaveLength(2);
  expect(patch).toHaveBeenCalledOnce();
  preview = structuredClone(preview);
  act(() => root!.render(<Harness />));
  expect((editor.node as Exclude<VisualCanvasNode, { kind: "text" }>).generation_draft?.prompt).toBe("historical prompt");
  expect(preview.input_revision?.draft.prompt).toBe("historical prompt");
});

it("allows browsing snapshots at the working-version limit and refuses a lossy fork", () => {
  const { node, output } = fixtures();
  if (node.kind === "text" || !node.generation_draft) throw new Error("fixture");
  node.generation_draft.prompt_versions = Array.from({ length: 20 }, (_, i) => ({ id: `v${i}`, name: `v${i}`, prompt: "kept" }));
  const before = structuredClone(node);
  const historical = outputInputDraft(node, output)!;
  expect(historical.prompt_versions).toHaveLength(21);
  expect(() => forkOutputInput(node, output, historical, [])).toThrow("20 个可编辑输入版本");
  expect(node).toEqual(before);
});

it("removes historical linked references and their mappings while preserving normal edge removal", async () => {
  const { node, output } = fixtures();
  output.input_revision!.references.reference_subjects = { "edge:old-edge": "actor" };
  output.input_revision!.references.reference_order = ["edge:old-edge"];
  output.input_revision!.resolved_inputs = [{ node_id: "source", asset_id: "old-image" }];
  const source = { id: "source", kind: "image", asset_id: "new-upstream-image", title: "actor", position: { x: 0, y: 0 } } as VisualCanvasNode;
  const replace = vi.fn(async () => {}), remove = vi.fn();
  const c = { nodes: [node, source], edges: [], readCanvas: () => ({ nodes: [node, source] }),
    replaceNodeInput: replace, removeEdge: remove } as unknown as BoardController;
  let editor!: ReturnType<typeof useOutputInputEditor>;
  function Harness() { editor = useOutputInputEditor(c, node, output); return null; }
  root = createRoot(document.createElement("div"));
  act(() => root!.render(<Harness />));
  await act(async () => { editor.removeEdge("old-edge"); });
  const [, draft, incoming] = replace.mock.calls[0] as unknown as [string, VisualCanvasGenerationDraft, VisualCanvasEdge[]];
  expect(incoming).toEqual([]);
  expect(draft.reference_asset_ids).toEqual([]);
  const references = draft.prompt_versions?.at(-1)?.references;
  expect(references?.reference_subjects).toEqual({});
  expect(references?.reference_order).toEqual([]);
  act(() => { editor.removeEdge("another-edge"); });
  expect(remove).toHaveBeenCalledWith("another-edge");
  expect(output.input_revision!.references.incoming_edges).toHaveLength(1);
});
