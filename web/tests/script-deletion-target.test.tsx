// @vitest-environment jsdom
import { act, type ReactNode } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, expect, it, vi } from "vitest";
import ScriptWorkspace from "../src/features/visual-workshop/creative/ScriptWorkspace";
import { saveScript, scriptKey, projectCardsKey, type Script } from "../src/features/visual-workshop/creative/api";
import { newBlock } from "../src/features/visual-workshop/creative/scriptBlocks";
import { visualWorkshopQueryKeys } from "../src/features/visual-workshop/queryKeys";
import { ProtectionContext, type Guard } from "@fpl/navigation";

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
const initial = { revision: 2, episodes: [{ id: crypto.randomUUID(), title: "第一集", scenes: [{ id: crypto.randomUUID(), title: "场景", shots: [first, second] }, { id: crypto.randomUUID(), title: "保留场景", shots: [] }] }] } as Script;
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
function openDelete(label: string) {
 const trigger=container.querySelector<HTMLButtonElement>(`[aria-label="${label}"]`);
 expect(trigger).toBeTruthy(); act(()=>trigger!.click()); return dialog();
}
function dialog() { const value=document.querySelector<HTMLElement>('[role="dialog"], [role="alertdialog"]');expect(value).toBeTruthy();return value!; }
function confirm() { const value=[...dialog().querySelectorAll<HTMLButtonElement>('button')].find(b=>b.textContent?.trim()==="删除");expect(value).toBeTruthy();return value!; }
async function replaceServer(client: QueryClient, newer: Script) {
 await act(async()=>{client.setQueryData(scriptKey("fixture"),newer);await new Promise(r=>setTimeout(r,10));});
}
async function saveDraft() {
 vi.mocked(saveScript).mockImplementationOnce(async(_project,value)=>({...value,revision:4}));
 await act(async()=>{button("保存剧本").click();});return vi.mocked(saveScript).mock.calls.at(-1)![1];
}
it.each([
 ["删除场景 场景", "group"],
 ["删除镜头 镜头一", "shot"],
 ["删除镜头 镜头一", "group"],
])("invalidates %s when its %s disappears without deleting the parent",async(label,missing)=>{
 const {client}=mount();openDelete(label);
 const newer=structuredClone(initial);newer.revision=3;
 if(missing==="group")newer.episodes[0].scenes=newer.episodes[0].scenes.slice(1);
 else newer.episodes[0].scenes[0].shots=newer.episodes[0].scenes[0].shots.slice(1);
 await replaceServer(client,newer);
 expect(dialog().textContent).toContain("删除目标已变化");expect(confirm().disabled).toBe(true);
 act(()=>confirm().click());
 expect(client.getQueryData(scriptKey("fixture"))).toEqual(newer);
 expect(saveScript).not.toHaveBeenCalled();expect(container.textContent).not.toContain("有未保存修改");
});
it("closes a deletion when its parent episode disappears",async()=>{
 const {client}=mount();openDelete("删除场景 场景");
 const newer=structuredClone(initial);newer.revision=3;newer.episodes=[];await replaceServer(client,newer);
 expect(document.querySelector('[role="dialog"], [role="alertdialog"]')).toBeNull();expect(saveScript).not.toHaveBeenCalled();
});
it("still deletes only the requested valid shot",async()=>{
 mount();openDelete("删除镜头 镜头一");expect(confirm().disabled).toBe(false);act(()=>confirm().click());const saved=await saveDraft();
 expect(saved.episodes.map(e=>e.id)).toEqual(initial.episodes.map(e=>e.id));
 expect(saved.episodes[0].scenes[0].shots.map(s=>s.id)).toEqual([second.id]);
 expect(saved.episodes[0].scenes[1]).toEqual(initial.episodes[0].scenes[1]);
});
it("still migrates shots to the chosen group before deleting a valid group",async()=>{
 mount();openDelete("删除场景 场景");expect(confirm().disabled).toBe(true);
 const combo=dialog().querySelector<HTMLButtonElement>('[role="combobox"]')!;act(()=>combo.click());
 const option=[...document.querySelectorAll<HTMLButtonElement>('[role="option"]')].find(b=>b.textContent?.trim()==="保留场景")!;expect(option).toBeTruthy();act(()=>option.click());
 expect(confirm().disabled).toBe(false);act(()=>confirm().click());const saved=await saveDraft();
 expect(saved.episodes[0].scenes.map(g=>g.id)).toEqual([initial.episodes[0].scenes[1].id]);
 expect(saved.episodes[0].scenes[0].shots).toEqual([first,second]);
});
it("still deletes an explicitly requested episode",async()=>{
 mount();openDelete("删除整集 第一集");expect(confirm().disabled).toBe(false);act(()=>confirm().click());
 expect((await saveDraft()).episodes).toEqual([]);
});
