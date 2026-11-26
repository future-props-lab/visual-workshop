import { describe, expect, it } from "vitest";
import { promptDiff, referenceDiff, referenceChangeLabel } from "../src/features/visual-workshop/generation/inputDiffModel";
import { captureReferences, emptyReferences, attachActiveReferences } from "../src/features/visual-workshop/generation/inputVersions";
import { reorderPictureReferences } from "../src/features/visual-workshop/generation/referenceOrder";
import { cloneCanvasSelection } from "../src/features/visual-workshop/canvas/canvasClipboard";

describe("lossless paired prompt diff", () => {
  it.each([
    ["", ""], ["", "新增😀"], ["删除", ""],
    ["镜头：手持原木\r\n<Picture 1> 保留\n", "镜头：手持蓝图\r\n<Picture 1> 保留\n"],
    ["a  b\n\n最后", "a b\n最后\n"],
    ["a".repeat(20000), "b".repeat(20000)],
  ])("reconstructs both exact source texts", (before, after) => {
    const rows = promptDiff(before, after);
    expect(rows.map(row => row.before ?? "").join("")).toBe(before);
    expect(rows.map(row => row.after ?? "").join("")).toBe(after);
    expect(rows.map(row => row.beforeTokens.map(token => token.text).join("")).join("")).toBe(before);
    expect(rows.map(row => row.afterTokens.map(token => token.text).join("")).join("")).toBe(after);
  });
  it("highlights the changed words without marking every unchanged token", () => {
    const [row] = promptDiff("Kurisu holds a WOOD BLOCK.", "Kurisu holds a BLUEPRINT.");
    expect(row.beforeTokens.filter(item => item.changed).map(item => item.text).join("")).toContain("WOOD");
    expect(row.afterTokens.filter(item => item.changed).map(item => item.text).join("")).toContain("BLUEPRINT");
    expect(row.beforeTokens.some(item => !item.changed && item.text.includes("Kurisu"))).toBe(true);
  });
  it("numbers each source independently across additions and deletions", () => {
    const rows = promptDiff("开头\n删除\n保留\n结尾", "开头\n保留\n新增\n另一行\n结尾");
    expect(rows.map(row => [row.beforeLine, row.afterLine])).toEqual([
      [1, 1], [2, undefined], [3, 2], [undefined, 3], [undefined, 4], [4, 5],
    ]);
  });
  it("keeps blank lines and identical multiline prompts numbered without adding a trailing phantom line", () => {
    const text = "第一行\r\n\r\n第三行\n";
    expect(promptDiff(text, text).map(row => [row.beforeLine, row.afterLine])).toEqual([[1, 1], [2, 2], [3, 3]]);
    expect(promptDiff("", "")).toEqual([]);
    expect(promptDiff("", "新增\n")[0]).toMatchObject({ beforeLine: undefined, afterLine: 1 });
  });
});

describe("reference configuration diff", () => {
  it("reports moves, additions and removals without guessing replacement identity", () => {
    const before = { ...emptyReferences(), reference_asset_ids: ["a", "b", "old"] };
    const after = { ...emptyReferences(), reference_asset_ids: ["b", "a", "new"] };
    const rows = referenceDiff(before, after);
    expect(rows.find(item => item.before?.assetId === "a")?.moved).toBe(true);
    expect(rows.find(item => item.before?.assetId === "old")?.after).toBeUndefined();
    expect(rows.find(item => item.after?.assetId === "new")?.before).toBeUndefined();
  });
  it("exposes exact old and new slots and retains simultaneous configuration edits", () => {
    const before = { ...emptyReferences(), reference_asset_ids: ["a", "b"], reference_order: ["asset:a", "asset:b"] };
    const after = { ...before, reference_order: ["asset:b", "asset:a"], reference_subjects: { "asset:a": "主角" } };
    const moved = referenceDiff(before, after).find(row => row.before?.assetId === "a")!;
    expect(moved.before?.position).toBe(1);
    expect(moved.after?.position).toBe(2);
    expect(referenceChangeLabel(moved)).toBe("图片 1 → 图片 2 · 配置已调整");
    expect(referenceChangeLabel(referenceDiff(after, before).find(row => row.before?.assetId === "a")!)).toContain("图片 2 → 图片 1");
  });
  it("matches frame identity across slot swaps and keeps frame roles with design cards", () => {
    const before = { ...emptyReferences("frames"), first_frame_asset_id: "a", last_frame_asset_id: "b",
      design_references: [{ card_id: "card-a", asset_id: "a", title: "场景", kind: "scene" as const }] };
    const after = { ...before, first_frame_asset_id: "b", last_frame_asset_id: "a" };
    const moved = referenceDiff(before, after).find(row => row.before?.assetId === "a")!;
    expect(moved.after?.assetId).toBe("a");
    expect(referenceChangeLabel(moved)).toBe("首帧 → 尾帧");
    expect(referenceDiff(before, before).every(row => !row.changed)).toBe(true);
  });
  it("shows global position moves even when the media-specific slot stays unchanged", () => {
    const before = { ...emptyReferences(), reference_asset_ids: ["a"], audio_asset_ids: ["sound"], reference_order: ["asset:a", "asset:sound"] };
    const after = { ...before, reference_order: ["asset:sound", "asset:a"] };
    const row = referenceDiff(before, after).find(row => row.before?.assetId === "sound")!;
    expect(row.before?.slot).toBe("音频 1");
    expect(referenceChangeLabel(row)).toBe("位置 2 → 位置 1");
  });
  it("includes linked references in the correct media numbering without resolving mutable outputs", () => {
    const refs = { ...emptyReferences(), reference_asset_ids: ["a"], reference_order: ["edge:e", "asset:a"], incoming_edges: [{ id: "e", source_node_id: "source", target_node_id: "target", binding: "final" as const }] };
    const rows = referenceDiff(refs, refs, { source: "image" });
    expect(rows.map(row => row.before?.slot)).toEqual(["图片 1", "图片 2"]);
    expect(rows.every(row => !row.changed)).toBe(true);
  });
  it("compares binding policy, not a mutable upstream final asset", () => {
    const refs = { ...emptyReferences(), incoming_edges: [{ id: "edge", source_node_id: "a", target_node_id: "b", binding: "final" as const }] };
    expect(referenceDiff(refs, structuredClone(refs))[0].changed).toBe(false);
    const fixed = { ...refs, incoming_edges: [{ ...refs.incoming_edges[0], binding: "fixed" as const, output_id: "output" }] };
    expect(referenceDiff(refs, fixed)[0].changed).toBe(true);
  });
  it("keeps previous versions independent when the active reference changes", () => {
    const draft = { prompt: "<Picture 1>", active_prompt_version_id: "a", prompt_versions: [
      { id: "a", name: "a", prompt: "<Picture 1>" },
      { id: "b", name: "b", prompt: "<Picture 1>", references: { ...emptyReferences(), reference_asset_ids: ["old"] } },
    ] };
    const next = attachActiveReferences(draft, { ...emptyReferences(), reference_asset_ids: ["new"] });
    expect(next.prompt_versions[1].references?.reference_asset_ids).toEqual(["old"]);
    expect(next.prompt_versions[0].references?.reference_asset_ids).toEqual(["new"]);
    expect(reorderPictureReferences("<Picture 1> <Picture 2>", ["a", "b"], ["b", "a"])).toBe("<Picture 2> <Picture 1>");
  });
  it("remaps historical references when copying a selection", () => {
    const edge = { id: "old-edge", source_node_id: "source", target_node_id: "target", binding: "final" as const };
    const draft = { prompt: "a", active_prompt_version_id: "v1", prompt_versions: [{ id: "v1", name: "v1", prompt: "a", references: {
      ...emptyReferences(), incoming_edges: [edge], reference_order: ["edge:old-edge"],
    } }] };
    const source = { id: "source", kind: "image" as const, title: "source", position: { x: 0, y: 0 } };
    const target = { id: "target", kind: "video" as const, title: "target", position: { x: 1, y: 1 }, generation_draft: draft };
    const copied = cloneCanvasSelection({ nodes: [source, target], edges: [edge], origin: { x: 0, y: 0 } }, { x: 2, y: 2 });
    const output = copied.nodes[1];
    if (output.kind === "text") throw new Error("unexpected text node");
    const refs = output.generation_draft!.prompt_versions![0].references!;
    expect(refs.incoming_edges![0].target_node_id).toBe(output.id);
    expect(refs.incoming_edges![0].source_node_id).toBe(copied.nodes[0].id);
    expect(refs.reference_order).toEqual([`edge:${copied.edges[0].id}`]);
  });
});
