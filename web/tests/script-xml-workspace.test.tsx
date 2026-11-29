// @vitest-environment jsdom
import { act, type ReactNode } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, expect, it, vi } from "vitest";
import ScriptWorkspace from "../src/features/visual-workshop/creative/ScriptWorkspace";
import { saveScript, scriptKey, projectCardsKey, type Script } from "../src/features/visual-workshop/creative/api";
import { newBlock } from "../src/features/visual-workshop/creative/scriptBlocks";
import { visualWorkshopQueryKeys } from "../src/features/visual-workshop/queryKeys";
import { ProtectionContext, type Guard } from "../src/shared/ui/navigationGuards";

vi.mock("../src/features/visual-workshop/creative/api", async importOriginal => ({
  ...await importOriginal<typeof import("../src/features/visual-workshop/creative/api")>(),
  saveScript: vi.fn(),
}));
vi.mock("../src/features/visual-workshop/WorkspaceSidebar", () => ({ WorkspaceSidebar: ({ children }: { children: ReactNode }) => <>{children}</> }));
vi.mock("../src/features/visual-workshop/creative/ScriptShotInspector", () => ({ ScriptShotInspector: () => null }));
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
Object.defineProperty(HTMLElement.prototype, "scrollIntoView", { configurable: true, value: vi.fn() });
let root: Root | undefined;
let container: HTMLDivElement;
afterEach(() => { act(() => root?.unmount()); root = undefined; container?.remove(); vi.clearAllMocks(); });
const first = { id: crypto.randomUUID(), title: "镜头一", heading: "", blocks: [newBlock("narrative", "原始正文")], text: "原始正文\n\n" };
const second = { ...first, id: crypto.randomUUID(), title: "镜头二", blocks: [newBlock("narrative", "另一个镜头")] };
const initial = { revision: 2, episodes: [{ id: crypto.randomUUID(), title: "第一集", scenes: [{ id: crypto.randomUUID(), title: "场景", shots: [first, second] }] }] } as Script;
function mount(script = initial) {
  container = document.createElement("div"); document.body.append(container);
  const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity, retry: false } } });
  client.setQueryData(scriptKey("fixture"), script);
  client.setQueryData(projectCardsKey("fixture"), []);
  client.setQueryData(visualWorkshopQueryKeys.storyboard("fixture"), { revision: 1, shots: [] });
  const guards = new Set<Guard>();
  root = createRoot(container);
  act(() => root!.render(<QueryClientProvider client={client}><ProtectionContext.Provider value={{
    register: guard => { guards.add(guard); return () => { guards.delete(guard); }; }, protect: () => false, allowsUnload: () => false,
  }}><ScriptWorkspace project="fixture" initialSceneId={first.id} /></ProtectionContext.Provider></QueryClientProvider>));
  return { client, guards };
}
function button(text: string) { return [...container.querySelectorAll<HTMLButtonElement>('button')].find(button => button.textContent?.trim() === text)!; }
function source() { return container.querySelector<HTMLTextAreaElement>('[aria-label="当前镜头 XML 源码"]')!; }
function edit(value: string) {
  act(() => {
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")!.set!.call(source(), value);
    source().dispatchEvent(new Event("input", { bubbles: true }));
  });
}
it("retains invalid source across shot switches and blocks save and navigation until corrected", async () => {
  const { guards } = mount();
  act(() => button("XML 源码").click());
  const valid = source().value;
  edit("<shot><narrative>");
  act(() => button("保存剧本").click());
  expect(saveScript).not.toHaveBeenCalled();
  expect(container.textContent).toContain("XML 尚未同步");
  const resume = vi.fn();
  act(() => { expect([...guards][0](resume)).toBe(true); });
  expect(resume).not.toHaveBeenCalled();
  act(() => button("镜头二").click());
  act(() => button("镜头一").click());
  expect(source().value).toBe("<shot><narrative>");
  edit(valid.replace("原始正文", "XML 修改后的正文"));
  vi.mocked(saveScript).mockImplementationOnce(async (_project, value) => ({ ...value, revision: 3 }));
  await act(async () => { button("保存剧本").click(); });
  expect(vi.mocked(saveScript).mock.calls[0][1].revision).toBe(2);
  expect(vi.mocked(saveScript).mock.calls[0][1].episodes[0].scenes[0].shots[0].text).toContain("XML 修改后的正文");
  expect(container.textContent).toContain("已保存");
});
it("keeps the exact XML draft and existing revision after a failed CAS save", async () => {
  mount();
  act(() => button("XML 源码").click());
  const raw = source().value.replace("原始正文", "未保存的新正文").replace("<shot>", "<shot>\n");
  edit(raw);
  vi.mocked(saveScript).mockRejectedValueOnce(new Error("剧本已在其他窗口更新"));
  await act(async () => { button("保存剧本").click(); });
  expect(source().value).toBe(raw);
  expect(container.textContent).toContain("剧本已在其他窗口更新");
  expect(container.textContent).toContain("有未保存修改");
  expect(vi.mocked(saveScript).mock.calls[0][1].revision).toBe(2);
});
it("retains short ID mappings across shot switches and a failed save", async () => {
  const extra = { ...newBlock("sound", "雨声"), separator: "\t\n" };
  const script = structuredClone(initial);
  script.episodes[0].scenes[0].shots[0].blocks.push(extra);
  mount(script);
  act(() => button("XML 源码").click());
  expect(source().value).not.toMatch(/\b(?:prefix|separator)=/);
  const reordered = '<shot><sound id="b2">细雨</sound><narrative id="b1">原始正文</narrative></shot>';
  edit(reordered);
  act(() => button("镜头二").click());
  act(() => button("镜头一").click());
  edit(reordered.replace("细雨", "大雨"));
  vi.mocked(saveScript).mockRejectedValueOnce(new Error("剧本已在其他窗口更新"));
  await act(async () => { button("保存剧本").click(); });
  edit(source().value.replace("大雨", "雨停"));
  vi.mocked(saveScript).mockImplementationOnce(async (_project, value) => ({ ...value, revision: 3 }));
  await act(async () => { button("保存剧本").click(); });
  const blocks = vi.mocked(saveScript).mock.calls.at(-1)![1].episodes[0].scenes[0].shots[0].blocks;
  expect(blocks.map(block => block.id)).toEqual([extra.id, first.blocks[0].id]);
  expect(blocks[0].text).toBe("雨停");
  expect(blocks[0].separator).toBe("\t\n");
});

it("creates a shot from the scene overview and preserves it through save", async () => {
  mount();
  act(() => container.querySelector<HTMLButtonElement>('[aria-label="返回场景"]')!.click());
  const add = container.querySelector<HTMLButtonElement>(".script-overview-add")!;
  expect(add).toBeTruthy();
  act(() => add.click());
  expect(container.querySelector<HTMLInputElement>('[aria-label="镜头名称"]')?.value).toBe("镜头 03");
  vi.mocked(saveScript).mockImplementationOnce(async (_project, value) => ({ ...value, revision: 3 }));
  await act(async () => button("保存剧本").click());
  const saved = vi.mocked(saveScript).mock.calls.at(-1)![1];
  expect(saved.revision).toBe(2);
  expect(saved.episodes[0].scenes[0].shots.map(shot => shot.title)).toEqual(["镜头一", "镜头二", "镜头 03"]);
});
