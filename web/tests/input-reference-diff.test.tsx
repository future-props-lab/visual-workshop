// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, expect, it, vi } from "vitest";
import { fileQueryKeys } from "../src/features/files/queryKeys";
import { InputReferenceDiff } from "../src/features/visual-workshop/generation/InputDiff";
import { emptyReferences, type InputReferences } from "../src/features/visual-workshop/generation/inputVersions";
import type { usePromptVersions } from "../src/features/visual-workshop/generation/usePromptVersions";

vi.mock("@features/files/api", async (original) => ({
  ...await original<object>(),
  getFiles: async () => ({ items: [] }),
  getFolders: async () => ({ items: [] }),
}));
vi.mock("@shared/ui/ImagePreview", () => ({ ImagePreview: ({ alt }: { alt: string }) => <span>{alt}</span> }));
vi.mock("../src/features/visual-workshop/generation/PromptVersionControls", () => ({ PromptVersionControls: () => null }));
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let root: Root | undefined;
afterEach(() => { act(() => root?.unmount()); root = undefined; });

const before = { ...emptyReferences(), reference_asset_ids: ["a", "b", "c", "old"], audio_asset_ids: ["voice1", "voice2"] };
const after = { ...before, reference_asset_ids: ["a", "b", "c", "new"] };
function mount(left: InputReferences, right: InputReferences, nested = false) {
  const container = document.createElement("div");
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client.setQueryData(fileQueryKeys.folders("fixture"), { items: nested ? [{id:"folder"}] : [] });
  client.setQueryData(fileQueryKeys.list({projectId:"fixture", includeReferences:true}), {items:[]});
  if (nested) client.setQueryData(fileQueryKeys.list({projectId:"fixture", folderId:"folder", includeReferences:true}), {
    items: [{id:"moved", display_name:"分镜新版.png", media_kind:"image"}],
  });
  const versions = { baseline: { id: "left", references: left }, comparison: { id: "right", references: right }, active_prompt_version_id: "other" } as ReturnType<typeof usePromptVersions>;
  root = createRoot(container);
  act(() => root!.render(<QueryClientProvider client={client}><InputReferenceDiff versions={versions} current={left} projectId="fixture" /></QueryClientProvider>));
  return container;
}
function fullRows(container: HTMLDivElement) {
  act(() => container.querySelector<HTMLInputElement>('[aria-label="仅显示素材变化"]')!.click());
  return [...container.querySelectorAll('.input-diff-reference-list > .input-diff-row')];
}

it.each([[before, after], [after, before]])("keeps a replaced fourth picture before audio in both comparison directions", (left, right) => {
  const rows = fullRows(mount(left, right));
  expect(rows).toHaveLength(6);
  expect(rows.map(row => [...row.querySelectorAll('.input-diff-slot')].map(node => node.textContent))).toEqual([
    ["图片 1 · 第 1 位", "图片 1 · 第 1 位"], ["图片 2 · 第 2 位", "图片 2 · 第 2 位"],
    ["图片 3 · 第 3 位", "图片 3 · 第 3 位"], ["图片 4 · 第 4 位", "图片 4 · 第 4 位"],
    ["音频 1 · 第 5 位", "音频 1 · 第 5 位"], ["音频 2 · 第 6 位", "音频 2 · 第 6 位"],
  ]);
  expect(rows[3].textContent).toContain("已移除");
  expect(rows[3].textContent).toContain("已新增");
});

it("preserves both versions' actual order for inserted references and retains movement badges", () => {
  const left = { ...emptyReferences(), reference_asset_ids: ["a", "b"] };
  const right = { ...left, reference_asset_ids: ["new", "a", "b"] };
  const rows = fullRows(mount(left, right));
  expect(rows).toHaveLength(3);
  expect(rows[0].textContent).toContain("图片 1 → 图片 2");
  expect(rows[0].textContent).toContain("已新增");
  expect([...rows[1].querySelectorAll('.input-diff-slot')].map(node => node.textContent)).toEqual(["图片 2 · 第 2 位", "图片 2 · 第 2 位"]);
  expect(rows[2].querySelector('.input-diff-placeholder')).not.toBeNull();
  expect(rows[2].querySelector('.input-diff-slot')?.textContent).toBe("图片 3 · 第 3 位");
});

it("resolves a reference moved into a project folder without changing its comparison slot", () => {
  const left = { ...emptyReferences(), reference_asset_ids: ["moved"] };
  const view = mount(left, emptyReferences(), true);
  expect(view.textContent).toContain("分镜新版.png");
  expect(view.textContent).not.toContain("原引用不可用");
  expect(view.textContent).toContain("图片 1 · 第 1 位");
});
