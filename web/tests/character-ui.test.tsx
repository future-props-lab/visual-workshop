import { archiveCards } from "../src/features/visual-workshop/creative/cardManagementApi";
// @vitest-environment jsdom
import { act, createRef, useState, type ReactNode } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { AccountAccessProvider } from "../src/platform/auth/AccountAccess";
import { CardVoice } from "../src/features/visual-workshop/creative/CardVoice";
import { AssetCards } from "../src/features/visual-workshop/creative/AssetCards";
import { ProjectSettingEditor, ProjectSettingsDirectory, type SettingEditorHandle } from "../src/features/visual-workshop/creative/ProjectSettings";
import { ScriptResourceTabs, type ScriptResourceTab } from "../src/features/visual-workshop/creative/ScriptResourceTabs";
import { ScriptDirectory } from "../src/features/visual-workshop/creative/ScriptDirectory";
import { cardsKey, getScript, listCards, saveCard, createCard, type Card, type Script } from "../src/features/visual-workshop/creative/api";
import { listSettings, settingsKey, updateSetting, associateSetting, cardSettingImpact, type ProjectSetting } from "../src/features/visual-workshop/creative/projectSettingsApi";
import { uploadManagedFile } from "../src/features/files";

vi.mock("../src/features/visual-workshop/creative/cardManagementApi", async original => ({ ...await original<object>(), archiveCards: vi.fn(), pendingCleanups: vi.fn(async () => []) }));
vi.mock("../src/features/visual-workshop/creative/api", async original => ({ ...await original<object>(), listCards: vi.fn(), getScript: vi.fn(), saveCard: vi.fn(), createCard: vi.fn() }));
vi.mock("../src/features/visual-workshop/creative/projectSettingsApi", async original => ({ ...await original<object>(), listSettings: vi.fn(), updateSetting: vi.fn(), associateSetting: vi.fn(), cardSettingImpact: vi.fn() }));
vi.mock("../src/features/visual-workshop/api", async original => ({ ...await original<object>(), getVisualWorkshopProjects: vi.fn(async () => ({ items: [] })), getGenerationOptions: vi.fn(async () => ({ models: [] })) }));
vi.mock("../src/features/files", async original => ({ ...await original<object>(), uploadManagedFile: vi.fn(), invalidateFileScope: vi.fn(async () => {}) }));
const audioState = vi.hoisted(() => ({ url: "blob:test-audio", loading: false, error: null as Error | null, reads: 0 }));
vi.mock("../src/platform/api/useApiBlobUrl", () => ({ useApiBlobUrl: () => { audioState.reads++; return audioState; } }));
vi.mock("../src/shared/ui/ImagePreview", () => ({ ImagePreview: ({ src, alt }: { src: string; alt: string }) => <img src={src} alt={alt} /> }));
// Picker integration tests exercise each callback; real file-source behavior is covered by the existing picker/API suites.
vi.mock("../src/features/visual-workshop/creative/CardAssetPicker", () => ({ CardAssetPicker: ({ kind, onChoose, onClose }: { kind: string; onChoose: (value: { id: string; label: string } | null) => void; onClose: () => void }) => <div role="dialog" aria-label={`picker-${kind}`}>
  <button onClick={() => { onChoose({ id: `${kind}-replacement`, label: "替换素材" }); onClose(); }}>选取素材</button>
  <button onClick={() => { onChoose(null); onClose(); }}>清除素材</button>
</div> }));

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
Object.defineProperties(HTMLDialogElement.prototype, {
  showModal: { configurable: true, value() { this.setAttribute("open", ""); } },
  close: { configurable: true, value() { this.removeAttribute("open"); } },
});
let root: Root | undefined;
let client: QueryClient;
let library: Card[];
let definitions: ProjectSetting[];
const card = { id: "card", kind: "character", title: "林舟", design: "角色的外观与性格", revision: 2, archived: false, adopted_asset_id: "image", voice_asset_id: "voice", model_asset_key: "model", candidate_asset_ids: ["image", "candidate"], candidate_task_ids: [] } as Card;
const setting = { id: "role", project_id: "p", kind: "character", title: "林舟", design: "细心的旅人", card_id: "card", revision: 1 } as ProjectSetting;
const script = { revision: 1, episodes: [{ id: "ep", title: "第一集", scenes: [{ id: "scene", title: "雨夜", characters: "林舟", shots: [{ id: "shot", title: "递出雨伞", text: "", blocks: [{ id: "block", kind: "dialogue", text: "给你。", speaker_name: "林舟", speaker_setting_id: "role" }] }] }] }] } as Script;
async function settle() { await act(async () => { await new Promise(resolve => setTimeout(resolve, 15)); }); }
function findButton(name: string, scope: ParentNode = document) {
  const found = [...scope.querySelectorAll<HTMLButtonElement>("button")].find(node => (node.getAttribute("aria-label") ?? node.textContent?.trim()) === name);
  expect(found, name).toBeTruthy(); return found!;
}
async function press(name: string, scope: ParentNode = document) { await act(async () => findButton(name, scope).click()); await settle(); }
async function tab(name: string) {
  const found = [...document.querySelectorAll<HTMLButtonElement>('[role="tab"]')].find(node => node.textContent === name)!;
  expect(found, name).toBeTruthy();
  await act(async () => { found.dispatchEvent(new MouseEvent("mousedown", { bubbles: true, button: 0 })); found.click(); }); await settle();
}
async function type(input: HTMLInputElement | HTMLTextAreaElement, value: string) {
  await act(async () => {
    Object.getOwnPropertyDescriptor(input instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype, "value")!.set!.call(input, value);
    input.dispatchEvent(new Event("input", { bubbles: true }));
  });
}
async function mount(ui: ReactNode) {
  const host = document.createElement("div"); document.body.append(host); root = createRoot(host);
  await act(async () => root!.render(<QueryClientProvider client={client}><AccountAccessProvider userId="fixture" permissions={["models.use", "content.write"]}>{ui}</AccountAccessProvider></QueryClientProvider>));
  await settle(); return host;
}
async function mountCard(props: Partial<React.ComponentProps<typeof AssetCards>> = {}) { return mount(<AssetCards project="p" initialCardId="card" {...props} />); }
function activePanel() { return document.querySelector('.card-editor-panel[data-state="active"]')!; }
beforeEach(() => {
  Object.assign(audioState, { url: "blob:test-audio", loading: false, error: null, reads: 0 });
  library = [{ ...card }]; definitions = [{ ...setting }];
  client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity, gcTime: 0 } } });
  client.setQueryData(cardsKey, library); client.setQueryData(settingsKey("p"), definitions);
  vi.mocked(listCards).mockImplementation(async () => library);
  vi.mocked(listSettings).mockImplementation(async () => definitions);
  vi.mocked(getScript).mockResolvedValue(script);
  vi.mocked(saveCard).mockImplementation(async value => { const saved = { ...value, revision: value.revision + 1 }; library = [saved]; return saved; });
  vi.mocked(archiveCards).mockImplementation(async (cards, archived) => { const saved = cards.map(card => ({ ...card, archived, revision: card.revision + 1 })); library = saved; return saved; });
  vi.mocked(createCard).mockImplementation(async (_project, value) => ({ ...card, ...value, id: "variant" } as Card));
  vi.mocked(cardSettingImpact).mockResolvedValue({ affected: [] } as never);
  vi.mocked(updateSetting).mockImplementation(async value => { const saved = { ...value, revision: value.revision + 1 }; definitions = [saved]; return saved; });
  vi.mocked(associateSetting).mockImplementation(async (value, body) => { const saved = { ...value, card_id: body.action === "unlink" ? null : "card" }; definitions = [saved]; return { setting: saved, card: library[0] }; });
});
afterEach(() => { act(() => root?.unmount()); client.clear(); document.body.replaceChildren(); vi.clearAllMocks(); root = undefined; });

it("places name description and all voice actions in settings and keeps drafts across tabs", async () => {
  await mountCard();
  expect(activePanel().textContent).toContain("名称"); expect(activePanel().textContent).toContain("描述");
  expect(activePanel().textContent).toContain("角色语音"); expect(activePanel().textContent).not.toContain("项目角色");
  expect(document.querySelector("audio")?.controls).toBe(true);
  for (const action of ["选择角色语音", "上传语音", "解除语音绑定"]) expect(findButton(action, activePanel()).disabled).toBe(false);
  await type(activePanel().querySelector("input")!, "未保存角色名");
  await tab("关联"); expect(activePanel().textContent).toMatch(/项目角色.*采用图.*3D 模型.*剧本绑定/s);
  await tab("设定"); expect(activePanel().querySelector("input")?.value).toBe("未保存角色名");
  await press("保存设定卡"); expect(saveCard).toHaveBeenCalledWith(expect.objectContaining({ title: "未保存角色名", voice_asset_id: "voice" }), undefined, expect.any(AbortSignal), expect.any(String));
});

it("replaces and clears images and models through the existing pickers", async () => {
  await mountCard(); await tab("关联");
  await press("选择采用图"); await press("选取素材");
  await press("关联 3D 模型"); await press("清除素材");
  await press("保存设定卡");
  expect(saveCard).toHaveBeenCalledWith(expect.objectContaining({ adopted_asset_id: "image-replacement", model_asset_key: null }), undefined, expect.any(AbortSignal), expect.any(String));
  await press("选择采用图"); await press("清除素材"); await press("保存设定卡");
  expect(vi.mocked(saveCard).mock.calls.at(-1)?.[0].adopted_asset_id).toBeNull();
});

it("selects uploads and unbinds role voice without losing other card data", async () => {
  await mountCard(); await press("选择角色语音"); await press("选取素材"); await press("保存设定卡");
  expect(vi.mocked(saveCard).mock.calls.at(-1)?.[0].voice_asset_id).toBe("audio-replacement");
  vi.mocked(uploadManagedFile).mockResolvedValue({ id: "uploaded-voice" } as never);
  const file = new File(["audio"], "voice.wav", { type: "audio/wav" });
  const input = document.querySelector<HTMLInputElement>('input[type="file"]')!;
  Object.defineProperty(input, "files", { configurable: true, value: [file] });
  await act(async () => input.dispatchEvent(new Event("change", { bubbles: true }))); await settle();
  await press("保存设定卡"); expect(uploadManagedFile).toHaveBeenCalledWith(file);
  expect(vi.mocked(saveCard).mock.calls.at(-1)?.[0].voice_asset_id).toBe("uploaded-voice");
  await press("解除语音绑定"); await press("保存设定卡");
  expect(vi.mocked(saveCard).mock.calls.at(-1)?.[0]).toMatchObject({ voice_asset_id: null, adopted_asset_id: "image" });
});

it("retains candidate adoption generation archive restore and variant creation", async () => {
  await mountCard(); await press("采用候选图 2"); await press("保存设定卡");
  expect(vi.mocked(saveCard).mock.calls.at(-1)?.[0].adopted_asset_id).toBe("candidate");
  await tab("生成"); expect(activePanel().textContent).toContain("生成候选图");
  await press("归档"); expect(archiveCards).toHaveBeenCalledWith([expect.objectContaining({ adopted_asset_id: "candidate" })], true);
  expect([...document.querySelectorAll('[role="tab"]')].map(node => node.textContent)).not.toContain("生成");
  await press("恢复卡片"); await press("创建变体");
  expect(createCard).toHaveBeenCalledWith(undefined, expect.objectContaining({ parent_id: "card", parent_asset_id: "candidate" }), expect.any(String));
});

it("keeps unsaved card edits when closing is cancelled or saving conflicts", async () => {
  const close = vi.fn(); await mountCard({ onCloseCard: close });
  await type(activePanel().querySelector("input")!, "草稿"); await press("关闭"); await press("继续编辑");
  expect(close).not.toHaveBeenCalled(); expect(activePanel().querySelector("input")?.value).toBe("草稿");
  vi.mocked(saveCard).mockRejectedValueOnce(new Error("版本冲突")); await press("保存设定卡");
  expect(document.querySelector('[role="alert"]')?.textContent).toContain("版本冲突");
  expect(activePanel().querySelector("input")?.value).toBe("草稿"); expect(findButton("保存设定卡").disabled).toBe(false);
});

it("keeps association information and audio readable in read-only mode", async () => {
  await mountCard({ readOnly: true }); expect(activePanel().textContent).toContain("林舟"); expect(document.querySelector("audio")).toBeTruthy();
  expect([...document.querySelectorAll("button")].some(node => node.textContent === "上传语音")).toBe(false);
  await tab("关联"); expect(activePanel().textContent).toContain("林舟"); expect(activePanel().textContent).toContain("已关联 3D 模型");
  expect(activePanel().querySelector("button")).toBeNull();
});

it("shows a compact project-context message when opened from the global library", async () => {
  await mountCard({ project: undefined }); await tab("关联"); expect(activePanel().textContent).toContain("在项目中打开此卡以关联角色");
  expect([...activePanel().querySelectorAll("button")].some(node => node.textContent === "关联角色")).toBe(false);
});

it("edits description and locates shots from the project role context rail", async () => {
  const locate = vi.fn(); const editorRef = createRef<SettingEditorHandle>();
  await mount(<ProjectSettingEditor project="p" id="role" readOnly={false} onClose={vi.fn()} onCreated={vi.fn()} onLocate={locate} editorRef={editorRef} />);
  const textarea = document.querySelector("textarea")!;
  expect(textarea.parentElement?.firstChild?.textContent).toBe("描述");
  expect(document.querySelector('.setting-editor-context input')).toBeNull(); expect(document.querySelector("audio")).toBeNull();
  await press("递出雨伞第一集 · 雨夜"); expect(locate).toHaveBeenCalledWith("ep", "scene", "shot");
  await type(textarea, "更新后的描述");
  expect(findButton("打开设定卡").disabled).toBe(true);
  let leaving!: Promise<boolean>; act(() => { leaving = editorRef.current!.beforeLeave(); }); await settle(); await press("继续编辑"); await expect(leaving).resolves.toBe(false);
  expect(textarea.value).toBe("更新后的描述");
});

it("keeps changing and unlinking cards available in the association menu", async () => {
  await mount(<ProjectSettingEditor project="p" id="role" readOnly={false} onClose={vi.fn()} onCreated={vi.fn()} onLocate={vi.fn()} editorRef={createRef()} />);
  await press("设定卡关联操作"); expect(findButton("更换关联")).toBeTruthy(); await press("解除关联");
  const dialog = document.querySelector('[role="alertdialog"]')!; await press("解除关联", dialog);
  expect(associateSetting).toHaveBeenCalledWith(expect.objectContaining({ id: "role" }), { action: "unlink" });
  expect(findButton("创建并关联角色卡")).toBeTruthy(); expect(findButton("关联已有角色卡")).toBeTruthy();
});

it("preserves directory search and expansion across resource-tab switches", async () => {
  const select = vi.fn();
  function Harness() {
    const [tab, setTab] = useState<ScriptResourceTab>("script");
    return <ScriptResourceTabs value={tab} onChange={setTab} directory={<ScriptDirectory episodes={script.episodes} busy={false} readOnly={false} onSelect={select} onNewEpisode={vi.fn()} onNewGroup={vi.fn()} onNewScene={vi.fn()} onDelete={vi.fn()} />} settings={<ProjectSettingsDirectory project="p" selected="role" disabled={false} readOnly={false} onOpen={select} />} />;
  }
  await mount(<Harness />);
  await type(document.querySelector<HTMLInputElement>('[aria-label="搜索集、场景与镜头"]')!, "雨伞");
  await tab("项目设定"); await type(document.querySelector<HTMLInputElement>('[aria-label="搜索项目设定"]')!, "细心");
  expect(document.querySelector('.project-settings-directory [aria-current="page"]')?.textContent).toBe("林舟");
  await tab("剧本目录"); expect(document.querySelector<HTMLInputElement>('[aria-label="搜索集、场景与镜头"]')!.value).toBe("雨伞");
  await press("递出雨伞"); expect(select).toHaveBeenCalledWith("ep", "scene", "shot");
  await tab("项目设定"); expect(document.querySelector<HTMLInputElement>('[aria-label="搜索项目设定"]')!.value).toBe("细心");
});


it("keeps voice loading and retry states available", async () => {
  audioState.loading = true;
  const props = { assetId: "voice", title: "林舟", readOnly: false, busy: false, onChoose: vi.fn(), onUpload: vi.fn(), onRemove: vi.fn() };
  await mount(<CardVoice {...props} />);
  expect(document.querySelector('[role="status"]')?.textContent).toContain("正在加载角色语音");
  audioState.loading = false; audioState.error = new Error("读取失败");
  await act(async () => root!.render(<CardVoice {...props} />));
  expect(document.querySelector('[role="alert"]')?.textContent).toContain("语音无法读取");
  const before = audioState.reads; await press("重试语音"); expect(audioState.reads).toBeGreaterThan(before);
});

it.each(["scene", "prop"] as const)("does not add character-only voice to %s cards", async kind => {
  library = [{ ...card, kind }]; client.setQueryData(cardsKey, library);
  await mountCard({ project: undefined, readOnly: true });
  expect(activePanel().textContent).not.toContain("角色语音");
  await tab("关联"); expect(activePanel().textContent).toContain(kind === "scene" ? "项目场景" : "项目道具");
});
