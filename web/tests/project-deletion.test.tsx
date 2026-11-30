// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { ProjectDeletionDialog } from "../src/features/visual-workshop/projects/ProjectDeletionDialog";
import { ApiError } from "../src/platform/api/client";

const api = vi.hoisted(() => ({ impact: vi.fn(), remove: vi.fn() }));
vi.mock("../src/features/visual-workshop/api", () => ({
  getProjectDeletionImpact: api.impact, deleteVisualWorkshopProject: api.remove,
}));
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
const project = { id: "project", title: "测试项目", revision: 0, kind: "canvas" as const,
  status: "draft" as const, is_official: false, created_at: "2026-11-29", updated_at: "2026-11-29" };
const definition = (id: string, extra = {}) => ({ card: { id, title: id, kind: "character", revision: 0,
  design: "", parent_id: null, adopted_asset_id: "image", archived: false, ...extra },
  in_scope: true, used_by: [] as { id: string; title: string }[], originals: [{ id: "image", available: true,
    media_kind: "image", mime_type: "image/png", content_url: "/v1/files/image/content" }] });
let root: Root, host: HTMLDivElement, query: QueryClient;
let onDeleted: ReturnType<typeof vi.fn>, onCancel: ReturnType<typeof vi.fn>;
let data: { confirmation: string; project_revision: number; cards: ReturnType<typeof definition>[] };
beforeEach(() => {
  vi.clearAllMocks();
  data = { confirmation: "token", project_revision: 3, cards: [definition("可删除卡"), {
    ...definition("共享卡"), used_by: [{ id: "other", title: "其他项目" }],
  }] };
  api.impact.mockImplementation(async () => data);
  api.remove.mockResolvedValue({ deleted: true });
  host = document.createElement("div"); document.body.append(host); root = createRoot(host);
  query = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  onDeleted = vi.fn(); onCancel = vi.fn();
});
afterEach(() => { act(() => root.unmount()); query.clear(); host.remove(); });
async function flush() { await act(async () => { await new Promise(done => setTimeout(done, 15)); }); }
async function mount() {
  await act(async () => root.render(<QueryClientProvider client={query}>
    <ProjectDeletionDialog project={project} onCancel={onCancel} onDeleted={onDeleted} />
  </QueryClientProvider>));
  await flush();
}
function button(text: string) { return [...host.querySelectorAll("button")].find(item => item.textContent === text)!; }
function checkboxes() { return [...host.querySelectorAll<HTMLInputElement>('input[type="checkbox"]')]; }

it("defaults to keeping all and batch deletion skips cards used in another project", async () => {
  await mount();
  expect(checkboxes().every(item => item.checked)).toBe(true);
  expect(checkboxes()[1].disabled).toBe(true);
  expect(host.textContent).toContain("必须保留：被“其他项目”使用");
  expect(host.querySelectorAll("img")).toHaveLength(2);
  await act(async () => button("全部不保留").click());
  expect(checkboxes().map(item => item.checked)).toEqual([false, true]);
  expect(host.textContent).toContain("保留 1 张 · 删除 1 张");
  await act(async () => button("确认删除").click()); await flush();
  expect(api.remove).toHaveBeenCalledWith({ ...project, revision: 3 }, {
    confirmation: "token", delete_card_ids: ["可删除卡"], main_card_replacements: {},
  });
  expect(onDeleted).toHaveBeenCalledTimes(1);
});

it("requires an eligible kept successor and clears it when that variant is deleted", async () => {
  data.cards = [definition("主卡"), definition("变体甲", { parent_id: "主卡" }),
    definition("变体乙", { parent_id: "主卡", adopted_asset_id: null }),
    { ...definition("上下文变体", { parent_id: "主卡" }), in_scope: false, originals: [] }];
  await mount();
  await act(async () => checkboxes()[0].click());
  expect(button("确认删除").disabled).toBe(true);
  const select = host.querySelector<HTMLButtonElement>('[role="combobox"]')!;
  await act(async () => select.click());
  const options = () => [...host.querySelectorAll<HTMLButtonElement>('[role="option"]')];
  expect(options().map(item => item.textContent)).toEqual(["请选择保留变体", "变体甲", "上下文变体"]);
  await act(async () => options().find(item => item.textContent === "变体甲")!.click());
  expect(button("确认删除").disabled).toBe(false);
  await act(async () => checkboxes()[1].click());
  expect(select.textContent).toContain("请选择保留变体"); expect(button("确认删除").disabled).toBe(true);
  await act(async () => select.click());
  await act(async () => options().find(item => item.textContent === "上下文变体")!.click());
  await act(async () => button("确认删除").click()); await flush();
  expect(api.remove.mock.calls[0][1].main_card_replacements).toEqual({ 主卡: "上下文变体" });
});

it("blocks failed previews, retries loading and cancels without a write", async () => {
  api.impact.mockRejectedValueOnce(new Error("offline"));
  await mount(); expect(button("确认删除").disabled).toBe(true);
  await act(async () => button("重新加载").click()); await flush();
  expect(button("确认删除").disabled).toBe(false);
  await act(async () => button("取消").click());
  expect(onCancel).toHaveBeenCalledOnce(); expect(api.remove).not.toHaveBeenCalled();
});

it("Escape closes the successor menu before the deletion dialog", async () => {
  data.cards = [definition("主卡"), definition("变体", { parent_id: "主卡" })];
  await mount();
  await act(async () => checkboxes()[0].click());
  const select = host.querySelector<HTMLButtonElement>('[role="combobox"]')!;
  await act(async () => select.click());
  await act(async () => {
    document.activeElement!.dispatchEvent(new KeyboardEvent("keydown", {
      key: "Escape", bubbles: true, cancelable: true,
    }));
  });
  expect(host.querySelector('[role="listbox"]')).toBeNull();
  expect(onCancel).not.toHaveBeenCalled();
  await act(async () => document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" })));
  expect(onCancel).toHaveBeenCalledOnce();
});

it("refreshes changed impact and resets choices after a concurrent-reference conflict", async () => {
  await mount();
  await act(async () => checkboxes()[0].click());
  data = { ...data, confirmation: "new-token" };
  api.remove.mockRejectedValueOnce(new ApiError("引用已变化，请重新核对", { code: "project_deletion_changed" }, 409));
  await act(async () => button("确认删除").click()); await flush();
  expect(host.textContent).toContain("引用已变化");
  expect(checkboxes().every(item => item.checked)).toBe(true);
  expect(onDeleted).not.toHaveBeenCalled();
});

it("prevents double submission and Escape while pending", async () => {
  api.remove.mockImplementation(() => new Promise(() => {}));
  await mount();
  await act(async () => button("确认删除").click());
  expect(button("正在删除…").disabled).toBe(true);
  expect(button("取消").disabled).toBe(true);
  act(() => document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" })));
  expect(onCancel).not.toHaveBeenCalled(); expect(api.remove).toHaveBeenCalledOnce();
});

it("handles an empty preview with the existing concise confirmation", async () => {
  data.cards = []; await mount();
  expect(host.querySelectorAll("input")).toHaveLength(0);
  expect(host.textContent).toContain("项目私有素材和文件夹");
  expect(button("确认删除").disabled).toBe(false);
});
