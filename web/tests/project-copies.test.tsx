// @vitest-environment jsdom
import { visualWorkshopQueryKeys } from "../src/features/visual-workshop/queryKeys";
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { VisualWorkshopProjectsPage } from "../src/features/visual-workshop/projects/VisualWorkshopProjectsPage";
import { AccountAccessProvider } from "../src/platform/auth/AccountAccess";

const api = vi.hoisted(() => ({ list: vi.fn(), copy: vi.fn() }));
vi.mock("../src/features/visual-workshop/api", () => ({
  getVisualWorkshopProjects: api.list,
  copyVisualWorkshopProject: api.copy,
  createVisualWorkshopProject: vi.fn(),
  deleteVisualWorkshopProject: vi.fn(),
  patchVisualWorkshopProject: vi.fn(),
  exportVisualWorkshopProjectSnapshot: vi.fn(),
  importVisualWorkshopProjectSnapshot: vi.fn(),
}));
vi.mock("../src/features/accounts", () => ({ ProjectCertification: () => null }));
vi.mock("../src/shared/ui/LoadingScene", () => ({ LoadingScene: () => <span data-loading /> }));

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
const source = { id: "original", title: "原项目", revision: 0, kind: "canvas" as const,
  status: "draft" as const, is_official: false, created_at: "2026-11-29", updated_at: "2026-11-29" };
const copied = { ...source, id: "copied", title: "原项目（副本）" };
let root: Root, host: HTMLDivElement, client: QueryClient;
let items = [source];
let onOpen: ReturnType<typeof vi.fn>;
beforeEach(() => {
  vi.clearAllMocks();
  sessionStorage.clear();
  items = [source];
  api.list.mockImplementation(async () => ({ items }));
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
  client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  onOpen = vi.fn();
});
afterEach(() => {
  act(() => root.unmount());
  client.clear();
  host.remove();
});
async function flush() {
  await act(async () => { await new Promise((resolve) => setTimeout(resolve, 30)); });
}
async function mount() {
  await act(async () => root.render(
    <AccountAccessProvider userId="copy-owner" permissions={["content.write"]}>
      <QueryClientProvider client={client}>
        <VisualWorkshopProjectsPage onOpenProject={onOpen} />
      </QueryClientProvider>
    </AccountAccessProvider>,
  ));
  await flush();
}
function button(label: string) {
  return host.querySelector<HTMLButtonElement>(`button[aria-label='${label}']`)!;
}

it("replaces the folder shortcut, locks pending copies, prepends the copy without navigating", async () => {
  let resolve!: (value: unknown) => void;
  api.copy.mockImplementation(() => new Promise((done) => { resolve = done; }));
  await mount();
  expect(host.querySelector('[title="打开项目文件夹"]')).toBeNull();
  expect(button("素材库")).not.toBeNull();
  await act(async () => button("复制“原项目”项目设计").click());
  await flush();
  expect(button("正在复制“原项目”的设计").disabled).toBe(true);
  expect(api.copy).toHaveBeenCalledTimes(1);
  expect(api.copy.mock.calls[0][1]).toMatch(/^[a-f0-9-]{36}$/);
  items = [copied, source];
  await act(async () => resolve({ project: copied, warnings: [] }));
  await flush();
  expect([...host.querySelectorAll("h2")].map((node) => node.textContent)).toEqual([copied.title, source.title]);
  expect(onOpen).not.toHaveBeenCalled();
  expect(host.textContent).toContain("已复制为“原项目（副本）”，未携带产出。");
  expect(sessionStorage.getItem("project-copy:copy-owner:original")).toBeNull();
});

it("retains an unknown copy request through remount and retries the same receipt", async () => {
  api.copy.mockRejectedValueOnce(new Error("连接中断，请重试"));
  await mount();
  await act(async () => button("复制“原项目”项目设计").click());
  await flush();
  const requestId = api.copy.mock.calls[0][1];
  expect(host.textContent).toContain("连接中断，请重试");
  expect(onOpen).not.toHaveBeenCalled();
  act(() => root.unmount());
  root = createRoot(host);
  api.copy.mockImplementation(async () => {
    items = [copied, source];
    return { project: copied, warnings: [] };
  });
  await mount();
  await act(async () => button("复制“原项目”项目设计").click());
  await flush();
  expect(api.copy.mock.calls[1][1]).toBe(requestId);
  expect(host.querySelectorAll("h2")).toHaveLength(2);
});

it("keeps the old receipt and isolates late copies after switching accounts on the same client", async () => {
  let resolve!: (value: unknown) => void;
  api.copy.mockImplementationOnce(() => new Promise(done => { resolve = done; }));
  await mount();
  const copy = button("复制“原项目”项目设计");
  act(() => { copy.click(); copy.click(); });
  expect(api.copy).toHaveBeenCalledTimes(1);
  const requestId = api.copy.mock.calls[0][1];
  const other = { ...source, title: "新账号项目" };
  act(() => root.render(null));
  client.clear();
  items = [other];
  await act(async () => root.render(
    <AccountAccessProvider userId="second-owner" permissions={["content.write"]}>
      <QueryClientProvider client={client}>
        <VisualWorkshopProjectsPage onOpenProject={onOpen} />
      </QueryClientProvider>
    </AccountAccessProvider>,
  ));
  await flush();
  await act(async () => resolve({ project: copied, copy_scope: "full", warnings: [] }));
  expect(client.getQueryData(visualWorkshopQueryKeys.projects)).toEqual({ items: [other] });
  expect(sessionStorage.getItem("project-copy:copy-owner:original")).toBe(requestId);
  expect(host.textContent).not.toContain("完整副本");
  expect(onOpen).not.toHaveBeenCalled();
});

it("keeps a newer ticket and reports a recovered legacy full copy with its warnings", async () => {
  const key = "project-copy:copy-owner:original";
  api.copy.mockImplementationOnce(async () => {
    sessionStorage.setItem(key, "newer-operation");
    items = [copied, source];
    return { project: copied, copy_scope: "full", warnings: [{ message: "检查输出" }] };
  });
  await mount();
  await act(async () => button("复制“原项目”项目设计").click());
  await flush();
  expect(host.textContent).toContain("已恢复此前完成的完整副本");
  expect(host.textContent).toContain("检查输出");
  expect(sessionStorage.getItem(key)).toBe("newer-operation");
});
