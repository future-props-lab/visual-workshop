// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";
import { usePromptVersions, type PromptVersionState } from "../src/features/visual-workshop/generation/usePromptVersions";
import { emptyReferences } from "../src/features/visual-workshop/generation/inputVersions";

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let root: Root | undefined;
afterEach(() => { act(() => root?.unmount()); root = undefined; });
function mount() {
  let versions!: ReturnType<typeof usePromptVersions>;
  const current = { ...emptyReferences(), reference_asset_ids: ["a"] };
  const restore = vi.fn(async (_next: PromptVersionState) => {});
  const change = vi.fn();
  const draft = { prompt: "old", active_prompt_version_id: "v1", prompt_versions: [
    { id: "v1", name: "v1", prompt: "old", references: current },
    { id: "v2", name: "v2", prompt: "new", references: { ...emptyReferences(), reference_asset_ids: ["b"] } },
    { id: "v3", name: "legacy", prompt: "legacy" },
  ] };
  function Harness() { versions = usePromptVersions(draft, change, { references: () => current, restore }); return null; }
  root = createRoot(document.createElement("div"));
  act(() => root!.render(<Harness />));
  return { read: () => versions, current, restore, change };
}
describe("unified input variants", () => {
  it("compares any two historical versions without switching or publishing the current input", () => {
    const h = mount();
    act(() => h.read().edit("unsaved current prompt"));
    h.change.mockClear();
    act(() => h.read().startComparison("v2", "v3"));
    expect(h.read().baseline?.prompt).toBe("new");
    expect(h.read().comparison?.prompt).toBe("legacy");
    expect(h.read().comparison?.references).toBeUndefined();
    expect(h.read().active_prompt_version_id).toBe("v1");
    expect(h.read().prompt).toBe("unsaved current prompt");
    act(() => h.read().selectComparison("before", "v3"));
    expect([h.read().baseline?.id, h.read().comparison?.id]).toEqual(["v3", "v2"]);
    act(() => h.read().setComparing(false));
    expect(h.read().prompt).toBe("unsaved current prompt");
    expect(h.restore).not.toHaveBeenCalled();
    expect(h.change).not.toHaveBeenCalled();
  });
  it("rejects identical or missing comparison selections", () => {
    const h = mount();
    act(() => h.read().startComparison("v1", "v1"));
    expect(h.read().comparing).toBe(false);
    act(() => h.read().startComparison("v1", "deleted"));
    expect(h.read().comparing).toBe(false);
    expect(h.restore).not.toHaveBeenCalled();
    expect(h.change).not.toHaveBeenCalled();
  });
  it("selects prompt and references together and closes read-only comparison", async () => {
    const h = mount();
    act(() => h.read().setComparing(true));
    await act(async () => { h.read().select("v2"); });
    expect(h.restore).toHaveBeenCalledOnce();
    expect(h.restore.mock.calls[0][0].prompt).toBe("new");
    expect(h.read().active_prompt_version_id).toBe("v2");
    expect(h.read().prompt_versions[1].references?.reference_asset_ids).toEqual(["b"]);
    expect(h.read().comparing).toBe(false);
  });
  it("inherits unrecorded legacy references and reports that limitation", async () => {
    const h = mount();
    await act(async () => { h.read().select("v3"); });
    expect(h.read().message).toContain("旧版引用历史未记录");
    expect(h.read().prompt_versions[2].references?.reference_asset_ids).toEqual(["a"]);
  });
  it("copies the current input and creates empty new input on request", async () => {
    const h = mount();
    await act(async () => { h.read().add(true); });
    expect(h.read().prompt).toBe("old");
    expect(h.read().prompt_versions.at(-1)?.references?.reference_asset_ids).toEqual(["a"]);
    await act(async () => { h.read().add(false); });
    expect(h.read().prompt).toBe("");
    expect(h.read().prompt_versions.at(-1)?.references?.reference_asset_ids).toEqual([]);
  });
  it("does not switch after a preflight restore error", async () => {
    const h = mount();
    h.restore.mockRejectedValueOnce(new Error("上游节点不存在"));
    await act(async () => { h.read().select("v2"); });
    expect(h.read().active_prompt_version_id).toBe("v1");
    expect(h.read().message).toContain("上游节点不存在");
  });
});
