// @vitest-environment jsdom
import { act, type ReactNode } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { AssetCards } from "../src/features/visual-workshop/creative/AssetCards";
import { CardCleanupDialog } from "../src/features/visual-workshop/creative/CardCleanupDialog";
import { AccountAccessProvider } from "../src/platform/auth/AccountAccess";
import { cardsKey, type Card } from "../src/features/visual-workshop/creative/api";
import { ApiError } from "../src/platform/api/client";
import { readPendingDeletions } from "../src/features/visual-workshop/creative/pendingCardDeletions";
import { libraryFamilies } from "../src/features/visual-workshop/creative/cardFamilies";
const api = vi.hoisted(() => ({ archive: vi.fn(), preview: vi.fn(), remove: vi.fn(), pending: vi.fn(), retry: vi.fn(), get: vi.fn() }));
vi.mock("../src/features/visual-workshop/creative/cardManagementApi", async original => ({ ...await original<object>(), archiveCards: api.archive, deletionImpact: api.preview, deleteCards: api.remove, pendingCleanups: api.pending, retryCleanup: api.retry, getCleanup: api.get }));
vi.mock("../src/features/visual-workshop/creative/api", async original => ({ ...await original<object>(), listCards: vi.fn(async () => library) }));
vi.mock("../src/features/visual-workshop/creative/useCardFamilyImages", () => ({ useCardFamilyImages: () => ({ count: 0, groups: [], incompleteCards: new Set() }) }));
vi.mock("../src/features/visual-workshop/api", async original => ({ ...await original<object>(), getVisualWorkshopProjects: vi.fn(async () => ({ items: [] })) }));
vi.mock("../src/features/files", async original => ({ ...await original<object>(), invalidateFileScope: vi.fn(async () => {}) }));
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
Object.defineProperties(HTMLDialogElement.prototype, { showModal: { configurable: true, value() { this.setAttribute("open", ""); } }, close: { configurable: true, value() { this.removeAttribute("open"); } } });
const card = (id: string, extra = {}) => ({ id, kind: "character", title: id, design: "", revision: 2, archived: false, parent_id: null, adopted_asset_id: null, candidate_task_ids: [], candidate_asset_ids: [], media_projects: {}, ...extra } as Card);
let root: Root, host: HTMLDivElement, query: QueryClient, library: Card[];
const close = vi.fn(), deleted = vi.fn();
const result = { request_id: "request", deleted_card_ids: ["old"], changed_cards: [], files: [] };
const item = (value: Card, extra = {}) => ({ card: value, in_scope: true, uses: [], blocked_reason: "", ...extra });
beforeEach(() => {
  vi.clearAllMocks(); localStorage.clear(); library = [card("active"), card("old", { archived: true }), card("scene", { kind: "scene", archived: true })];
  api.pending.mockResolvedValue([]); api.preview.mockResolvedValue({ confirmation: "token", cards: [item(library[1])], files: [], files_error: "" });
  api.remove.mockImplementation(async input => ({ ...result, request_id: input.request_id })); api.archive.mockImplementation(async (cards, archived) => cards.map(value => ({ ...value, archived, revision: value.revision + 1 })));
  host = document.createElement("div"); document.body.append(host); root = createRoot(host);
  query = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity }, mutations: { retry: false } } }); query.setQueryData(cardsKey, library);
});
afterEach(() => { act(() => root.unmount()); query.clear(); host.remove(); document.body.replaceChildren(); });
async function flush() { await act(async () => { await new Promise(done => setTimeout(done, 12)); }); }
async function mount(ui: ReactNode) { await act(async () => root.render(<QueryClientProvider client={query}><AccountAccessProvider userId="test-owner" permissions={[]}>{ui}</AccountAccessProvider></QueryClientProvider>)); await flush(); }
function button(name: string) { const value = [...document.querySelectorAll<HTMLButtonElement>("button")].find(node => (node.getAttribute("aria-label") ?? node.textContent?.trim()) === name); expect(value, name).toBeTruthy(); return value!; }
async function press(name: string) { await act(async () => button(name).click()); await flush(); }
async function filter(name: string) { await press("卡片归档状态"); const option = [...document.querySelectorAll<HTMLButtonElement>('[role="option"]')].find(node => node.textContent === name)!; await act(async () => option.click()); await flush(); }

it("filters archived-only cards without implicitly including active family members", () => {
  const all = [card("parent"), card("child", { archived: true, parent_id: "parent" })];
  const groups = libraryFamilies(all, "character", "archived", "", false);
  expect(groups[0].root.id).toBe("parent"); expect(groups[0].items.map(value => value.id)).toEqual(["child"]);
  expect(libraryFamilies(all, "character", "active", "", false)[0].items.map(value => value.id)).toEqual(["parent"]);
});
it("offers three status views and selects only visible results, clearing selection on changes", async () => {
  await mount(<AssetCards />);
  expect(host.querySelector('[aria-label="编辑active"]')).toBeTruthy(); expect(host.querySelector('[aria-label="编辑old"]')).toBeNull();
  await filter("已归档"); expect(host.querySelector('[aria-label="编辑active"]')).toBeNull(); expect(host.querySelector('[aria-label="编辑old"]')).toBeTruthy();
  await press("批量管理"); await press("全选当前结果"); expect(host.textContent).toContain("已选 1 张卡片");
  await filter("全部"); expect(host.textContent).toContain("已选 0 张卡片");
  await press("全选当前结果"); await press("归档所选"); expect(api.archive).toHaveBeenCalledWith([expect.objectContaining({ id: "active" })], true);
  await press("场景卡"); expect(host.textContent).toContain("已选 0 张卡片");
});
it("omits management actions in read-only mode", async () => {
  await mount(<AssetCards readOnly />); expect(host.textContent).not.toContain("批量管理"); expect(host.querySelector('[aria-label="归档active"]')).toBeNull();
});
it("shows a failed cleanup queue read and retries without discarding its pending records", async () => {
  api.pending.mockRejectedValueOnce(new Error("unavailable"));
  await mount(<AssetCards />);
  expect(host.textContent).toContain("清理进度暂时无法读取，未完成记录仍保留。");
  api.pending.mockResolvedValue([{request_id:"retained-request",deleted_count:1,pending_files:2,pending_reference_updates:1}]);
  await press("重新读取清理进度");
  expect(host.textContent).not.toContain("清理进度暂时无法读取");
  expect(host.textContent).toContain("2 份文件 · 1 项引用同步");
  expect(api.remove).not.toHaveBeenCalled();
  expect(api.retry).not.toHaveBeenCalled();
});
it("blocks referenced cards and defaults to retaining files", async () => {
  api.preview.mockResolvedValue({ confirmation: "token", cards: [item(library[1]), item(card("blocked", { archived: true }), { blocked_reason: "仍被项目使用", uses: [{ project_id: "p", project_title: "项目甲", location: "剧本" }] })], files: [], files_error: "" });
  await mount(<CardCleanupDialog cards={[library[1], card("blocked")]} onClose={close} onDeleted={deleted} />);
  const checks = [...host.querySelectorAll<HTMLInputElement>('input[type="checkbox"]')];
  expect(checks.map(input => input.checked)).toEqual([false, true, false, false]); expect(checks[2].disabled).toBe(true); expect(host.textContent).toContain("项目甲");
  await press("确认彻底删除"); expect(api.remove.mock.calls[0][0]).toMatchObject({ card_ids: ["old"], delete_files: false }); expect(deleted).toHaveBeenCalledOnce();
});
it("requires an explicit eligible successor before deleting a main card", async () => {
  const main = card("old", { archived: true }), child = card("child", { parent_id: "old", adopted_asset_id: "image", media_projects: { image: null } });
  api.preview.mockResolvedValue({ confirmation: "token", cards: [item(main), item(child, { in_scope: false })], files: [], files_error: "" });
  await mount(<CardCleanupDialog cards={[main]} onClose={close} onDeleted={deleted} />);
  expect(button("确认彻底删除").disabled).toBe(true);
  await press("为old选择新主卡"); const option = document.querySelector<HTMLButtonElement>('[role="option"]:last-child')!;
  await act(async () => option.click()); await flush(); expect(button("确认彻底删除").disabled).toBe(false);
  await press("确认彻底删除"); expect(api.remove.mock.calls[0][0].main_card_replacements).toEqual({ old: "child" });
});
it("preserves the exact request through uncertain failures and persists it for reopening", async () => {
  api.remove.mockRejectedValueOnce(new Error("offline"));
  await mount(<CardCleanupDialog cards={[library[1]]} onClose={close} onDeleted={deleted} />);
  await press("确认彻底删除"); const first = api.remove.mock.calls[0][0];
  expect(readPendingDeletions("test-owner")[0]).toEqual(first);
  await press("核对并重试"); expect(api.remove.mock.calls[1][0]).toEqual(first); expect(readPendingDeletions("test-owner")).toEqual([]);
});
it("refreshes a rejected preview and never retries its stale deletion request", async () => {
  api.remove.mockRejectedValueOnce(new ApiError("引用已变化", { code: "visual_card_cleanup_changed" }, 409));
  await mount(<CardCleanupDialog cards={[library[1]]} onClose={close} onDeleted={deleted} />);
  await press("确认彻底删除"); expect(api.preview).toHaveBeenCalledTimes(2); expect(readPendingDeletions("test-owner")).toEqual([]); expect(host.textContent).toContain("引用已变化");
});
it("shows persistent pending files and retries the same cleanup operation", async () => {
  api.get.mockResolvedValue({ ...result, files: [{ id: "image", status: "pending", title: "角色参考", reason: "", revision: 0 }] });
  api.retry.mockResolvedValue({ ...result, files: [{ id: "image", status: "deleted", title: "角色参考", reason: "", revision: 0 }] });
  await mount(<CardCleanupDialog requestId="request" onClose={close} onDeleted={deleted} />);
  expect(host.textContent).toContain("待重试 1 份"); await press("重试文件清理"); expect(api.retry).toHaveBeenCalledWith("request"); expect(host.textContent).toContain("已删除 1 份");
});

async function forceMode() {
  const label = [...host.querySelectorAll("label")].find(node => node.textContent === "强制清理：自动解除项目引用")!;
  await act(async () => label.querySelector<HTMLInputElement>("input")!.click()); await flush();
}
it("requires explicit force mode and a separate card selection, preserving existing choices", async () => {
  const blocked = card("blocked", { archived: true });
  api.preview.mockImplementation(async (_ids, force) => ({ confirmation: force ? "force-token" : "normal-token", cards: [item(library[1]), item(blocked, { can_force_unlink: true, blocked_reason: force ? "" : "仍被项目使用", uses: [{ project_id: "p", project_title: "项目甲", location: "剧本" }] })], files: [], files_error: "" }));
  await mount(<CardCleanupDialog cards={[library[1], blocked]} onClose={close} onDeleted={deleted} />);
  expect(host.textContent).toContain("被引用，可强制清理");
  const choices = () => [...host.querySelectorAll<HTMLInputElement>('.card-cleanup-list input[type="checkbox"]')];
  expect(choices().map(input => input.checked)).toEqual([true, false]);
  await forceMode();
  expect(api.preview).toHaveBeenLastCalledWith(["old", "blocked"], true);
  expect(choices().map(input => input.checked)).toEqual([true, false]);
  expect(choices()[1].disabled).toBe(false);
  await act(async () => choices()[1].click()); await flush();
  await press("解除引用并彻底删除");
  expect(api.remove.mock.calls[0][0]).toMatchObject({ force_unlink: true, card_ids: ["old", "blocked"], confirmation: "force-token", delete_files: false });
});
it("leaves running-task blockers disabled even with force mode", async () => {
  api.preview.mockResolvedValue({ confirmation: "token", cards: [item(library[1], { blocked_reason: "关联项目仍有运行中的生成任务", can_force_unlink: false })], files: [], files_error: "" });
  await mount(<CardCleanupDialog cards={[library[1]]} onClose={close} onDeleted={deleted} />);
  await forceMode();
  expect(host.querySelector<HTMLInputElement>('.card-cleanup-list input')!.disabled).toBe(true);
  expect(button("解除引用并彻底删除").disabled).toBe(true);
});
it("shows detached projects and resumes pending reference synchronization", async () => {
  api.get.mockResolvedValue({ ...result, detached_documents: [{ project_id: "p", project_title: "项目甲", document_id: "p", kind: "画布", detached_references: 2, revision: 3 }], pending_reference_updates: 1 });
  api.retry.mockResolvedValue({ ...result, detached_documents: [], pending_reference_updates: 0 });
  await mount(<CardCleanupDialog requestId="request" onClose={close} onDeleted={deleted} />);
  expect(host.textContent).toContain("已解除 1 个项目中的卡片关联");
  expect(host.textContent).toContain("项目修改已保存");
  await press("重试引用同步"); expect(api.retry).toHaveBeenCalledWith("request");
});

it("retains the exact deletion request when authority expires after a possible commit", async () => {
  api.remove.mockRejectedValueOnce(new ApiError("登录已过期", { code: "session_expired" }, 401));
  await mount(<CardCleanupDialog cards={[library[1]]} onClose={close} onDeleted={deleted} />);
  await press("确认彻底删除"); const first = api.remove.mock.calls[0][0];
  expect(readPendingDeletions("test-owner")).toEqual([first]);
  await press("核对并重试"); expect(api.remove.mock.calls[1][0]).toEqual(first);
  expect(readPendingDeletions("test-owner")).toEqual([]);
});

it("clears the uncertainty warning once an existing durable receipt has been read", async () => {
 const pending={request_id:"request",confirmation:"token",card_ids:["old"],preview_card_ids:["old"],force_unlink:false,delete_files:false,file_revisions:{},main_card_replacements:{}};
 api.get.mockResolvedValue(result);
 await mount(<CardCleanupDialog requestId="request" pendingInput={pending} onClose={close} onDeleted={deleted} />);
 expect(host.textContent).toContain("已删除 1 张卡片");
 expect(host.textContent).not.toContain("删除结果尚未确认");
 expect(readPendingDeletions("test-owner")).toEqual([]);
 expect(api.remove).not.toHaveBeenCalled();
});
