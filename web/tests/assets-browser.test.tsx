// @vitest-environment jsdom
import { AccountAccessProvider } from "@platform/auth/AccountAccess";
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { VisualWorkshopAssetsPage } from "@features/visual-workshop/assets/VisualWorkshopAssetsPage";

const io = vi.hoisted(() => ({
  import: vi.fn(),
  read: vi.fn(),
  createFolder: vi.fn(),
  upload: vi.fn(),
  projects: vi.fn(),
}));
vi.mock("@features/visual-workshop/api", () => ({
  getVisualWorkshopProjects: io.projects,
}));
vi.mock("@features/files/FileThumbnail", () => ({ FileThumbnail: () => null }));
vi.mock("@features/files/api", async (original) => ({
  ...(await original<object>()),
  createFolder: io.createFolder,
  getFolders: async () => ({ items: [] }),
  getFiles: async (options: { projectId: string }, signal?: AbortSignal) =>
    io.read(options, signal) ?? {
      items:
        options.projectId === "source"
          ? [
              {
                id: "photo",
                project_id: "source",
                display_name: "summer.png",
                original_filename: "summer.png",
                media_kind: "image",
                byte_size: 3,
                updated_at: "2025-08-01T00:00:00Z",
              },
            ]
          : [],
    },
  importManagedFiles: io.import,
  uploadManagedFile: io.upload,
}));
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let root: Root;
let client: QueryClient;
beforeEach(() => {
  vi.resetAllMocks();
  io.projects.mockResolvedValue({
    items: [{ id: "source", title: "另一个项目" }],
  });
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  root = createRoot(document.body.appendChild(document.createElement("div")));
});
afterEach(() => {
  act(() => root.unmount());
  client.clear();
  document.body.replaceChildren();
});
function render(readOnly = false) {
  act(() =>
    root.render(
      <QueryClientProvider client={client}>
        <AccountAccessProvider
          userId="owner"
          permissions={readOnly ? [] : ["content.write"]}
        >
          <VisualWorkshopAssetsPage
            projectId="target"
            readOnly={readOnly}
            onProjects={vi.fn()}
            onCanvas={vi.fn()}
          />
        </AccountAccessProvider>
      </QueryClientProvider>,
    ),
  );
}
const button = (name: string) =>
  Array.from(document.querySelectorAll("button")).find(
    (item) => item.textContent?.trim() === name,
  );
async function waitForRender(ready: () => boolean) {
  for (let i = 0; i < 100 && !ready(); i++) {
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 5));
    });
  }
  expect(ready()).toBe(true);
}
const waitButton = (name: string) => waitForRender(() => !!button(name));
async function click(name: string) {
  await waitButton(name);
  await act(async () => {
    button(name)!.click();
  });
}
const selected = () =>
  document.querySelector('[role="tab"][aria-selected="true"]')?.textContent;
it("removes cross-project writes immediately on permission loss", async () => {
  render();
  await click("跨项目");
  await waitButton("导入");
  render(true);
  expect(button("导入")).toBeUndefined();
  expect(selected()).toBe("文件");
  expect(document.querySelector('input[type="file"]')).toBeNull();
  render();
  expect(selected()).toBe("文件");
});
it("does not change the current tab after an old import resolves", async () => {
  const task = Promise.withResolvers<void>();
  io.import.mockReturnValue(task.promise);
  render();
  await click("跨项目");
  await click("导入");
  await vi.waitFor(() =>
    expect(io.import).toHaveBeenCalledWith(
      "target",
      {
        sourceScope: "project",
        sourceProjectId: "source",
        assetIds: ["photo"],
      },
      expect.objectContaining({ operationId: expect.any(String) }),
    ),
  );
  await click("文件");
  await click("跨项目");
  await act(async () => task.resolve());
  expect(selected()).toBe("跨项目");
  expect(io.import).toHaveBeenCalledTimes(1);
});
it("does not start a second queued upload after permission loss", async () => {
  const task = Promise.withResolvers<void>();
  io.upload.mockReturnValue(task.promise);
  render();
  const input = document.querySelector('input[type="file"]')!;
  Object.defineProperty(input, "files", {
    value: ["a", "b"].map((n) => new File([n], n + ".png")),
  });
  await act(async () => {
    input.dispatchEvent(new Event("change", { bubbles: true }));
  });
  expect(io.upload).toHaveBeenCalledTimes(1);
  render(true);
  render();
  await act(async () => task.resolve());
  expect(io.upload).toHaveBeenCalledTimes(1);
});
const copied = {
  id: "copy",
  source: "project",
  is_reference: false,
  folder_id: null,
  project_id: "target",
};
it("only imports once, then returns to project files", async () => {
  const task = Promise.withResolvers<{ items: (typeof copied)[] }>();
  io.import.mockReturnValue(task.promise);
  render();
  await click("跨项目");
  await waitButton("导入");
  await act(async () => {
    button("导入")!.click();
    button("导入")!.click();
  });
  expect(io.import).toHaveBeenCalledTimes(1);
  await act(async () => task.resolve({ items: [copied] }));
  expect(selected()).toBe("文件");
});
it("shows a source failure separately from an empty list", async () => {
  io.projects.mockRejectedValue(new Error("offline"));
  render();
  await click("跨项目");
  await waitForRender(() => !!document.querySelector('[role="alert"]'));
  expect(document.querySelector('[role="alert"]')?.textContent).toContain(
    "无法读取来源项目",
  );
  expect(button("导入")).toBeUndefined();
});
it("displays an empty source list without any import action", async () => {
  io.projects.mockResolvedValue({
    items: [{ id: "target", title: "当前项目" }],
  });
  render();
  await click("跨项目");
  await waitForRender(
    () => !!document.body.textContent?.includes("暂无其他可导入的项目"),
  );
  expect(button("导入")).toBeUndefined();
  expect(document.querySelector('[role="alert"]')).toBeNull();
});

it("keeps the current page on an invalid receipt and reuses its operation on manual retry", async () => {
  io.import
    .mockResolvedValueOnce({ items: [{ ...copied, project_id: "elsewhere" }] })
    .mockResolvedValueOnce({ items: [copied] });
  render();
  await click("跨项目");
  await click("导入");
  await waitForRender(
    () => document.body.textContent?.includes("复制回执") ?? false,
  );
  expect(selected()).toBe("跨项目");
  expect(io.import).toHaveBeenCalledTimes(1);
  await click("导入");
  await waitForRender(() => selected() === "文件");
  expect(io.import).toHaveBeenCalledTimes(2);
  expect(io.import.mock.calls[0][2].operationId).toEqual(
    io.import.mock.calls[1][2].operationId,
  );
});

it("retires pending project file requests when the cross-project picker is closed", async () => {
  let pending: AbortSignal | undefined;
  io.read.mockImplementation(
    ({ projectId }: { projectId: string }, signal?: AbortSignal) => {
      if (projectId !== "source") return;
      pending = signal;
      return new Promise((_, reject) =>
        signal?.addEventListener("abort", () => reject(signal.reason), {
          once: true,
        }),
      );
    },
  );
  render();
  await click("跨项目");
  await waitForRender(() =>
    io.read.mock.calls.some(([options]) => options.projectId === "source"),
  );
  expect(pending?.aborted).toBe(false);
  await click("文件");
  expect(pending?.aborted).toBe(true);
  expect(selected()).toBe("文件");
});

it("submits one folder change per confirmation and allows a retry after a rejected write", async () => {
  const first = Promise.withResolvers<void>();
  io.createFolder.mockReturnValueOnce(first.promise).mockResolvedValueOnce({});
  render();
  await click("新建文件夹");
  const form = document.querySelector<HTMLFormElement>(".file-dialog form")!;
  const name = form.querySelector("input")!;
  const submit = () =>
    form.dispatchEvent(
      new Event("submit", { bubbles: true, cancelable: true }),
    );
  const input = (value: string) =>
    act(() => {
      Object.getOwnPropertyDescriptor(
        HTMLInputElement.prototype,
        "value",
      )!.set!.call(name, value);
      name.dispatchEvent(new Event("input", { bubbles: true }));
    });
  input("    ");
  await act(async () => {
    submit();
  });
  expect(io.createFolder).not.toHaveBeenCalled();
  input("  分镜  ");
  await act(async () => {
    submit();
    submit();
  });
  expect(io.createFolder).toHaveBeenCalledTimes(1);
  expect(io.createFolder).toHaveBeenCalledWith("分镜", "target", undefined);
  await act(async () => first.reject(Error("重复名称")));
  await waitForRender(() => !!form.textContent?.includes("重复名称"));
  input("改名");
  await act(async () => {
    submit();
  });
  await waitForRender(() => !form.isConnected);
  expect(io.createFolder).toHaveBeenCalledTimes(2);
  expect(io.createFolder).toHaveBeenLastCalledWith("改名", "target", undefined);
});

it("keeps one upload queue when two file-change events arrive before the next render", async () => {
  const task = Promise.withResolvers<void>();
  io.upload.mockReturnValue(task.promise);
  render();
  const input = document.querySelector('input[type="file"]')!;
  Object.defineProperty(input, "files", { value: [new File(["a"], "a.png")] });
  const select = () =>
    input.dispatchEvent(new Event("change", { bubbles: true }));
  await act(async () => {
    select();
    select();
  });
  expect(io.upload).toHaveBeenCalledTimes(1);
  await act(async () => task.resolve());
  await waitForRender(
    () => !!document.body.textContent?.includes("已成功上传 1 个文件"),
  );
  await act(async () => {
    select();
  });
  expect(io.upload).toHaveBeenCalledTimes(2);
});
