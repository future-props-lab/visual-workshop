// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { AccountAccessProvider } from "@platform/auth/AccountAccess";
import { ApiError } from "@platform/api/errors";
import { FileThumbnail } from "@features/files/FileThumbnail";
import { FilePreviewDialog } from "@features/files/FilePreviewDialog";
import type { ManagedFile } from "@features/files/api";

const io = vi.hoisted(() => ({
  metadata: vi.fn(),
  blob: vi.fn(),
  download: vi.fn(),
}));
vi.mock("@features/files/api", () => ({ getFilePreview: io.metadata }));
vi.mock("@platform/api/client", () => ({
  fetchApiBlob: io.blob,
  requestApi: io.download,
}));
vi.mock("@shared/ui/LoadingScene", () => ({ LoadingScene: () => null }));
vi.mock("@shared/ui/LoadingState", () => ({ LoadingState: () => null }));
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let root: Root;
let cache: QueryClient;
const base: ManagedFile = {
  id: "doc",
  revision: 3,
  media_kind: "document",
  mime_type: "text/plain",
  display_name: "样本",
  original_filename: "example.txt",
  byte_size: 4,
  folder_id: null,
  project_id: null,
  source: "library",
  is_reference: false,
  updated_at: "",
  created_at: "",
};
const pdf = {
  ...base,
  mime_type: "application/pdf",
  original_filename: "example.pdf",
};
const audio: ManagedFile = {
  ...base,
  id: "song",
  mime_type: "audio/wav",
  media_kind: "audio",
  original_filename: "song.wav",
};
const click = async (name: string) =>
  act(async () => {
    const button =
      document.querySelector<HTMLButtonElement>(
        `button[aria-label="${name}"]`,
      ) ??
      [...document.querySelectorAll("button")].find(
        (b) => b.textContent === name,
      );
    if (!button) throw Error("按钮不存在 " + name);
    button.click();
  });
const settle = () =>
  act(async () => {
    await new Promise((r) => setTimeout(r, 15));
  });
const text = () => document.body.textContent!;
async function render(
  file: ManagedFile,
  account = "reader",
  dialog = true,
  delegate?: () => Promise<void>,
) {
  await act(async () =>
    root.render(
      <QueryClientProvider client={cache}>
        <AccountAccessProvider userId={account} permissions={[]}>
          <FileThumbnail file={file} />
          {dialog && (
            <FilePreviewDialog
              file={file}
              onClose={() => {}}
              onDownload={delegate}
            />
          )}
        </AccountAccessProvider>
      </QueryClientProvider>,
    ),
  );
  await settle();
}
beforeEach(() => {
  vi.resetAllMocks();
  cache = new QueryClient();
  root = createRoot(document.body.appendChild(document.createElement("div")));
  io.blob.mockResolvedValue(new Blob(["media"]));
  Object.assign(URL, {
    createObjectURL: vi.fn(() => "blob:test"),
    revokeObjectURL: vi.fn(),
  });
  vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
  vi.spyOn(HTMLMediaElement.prototype, "pause").mockImplementation(() => {});
});
afterEach(() => {
  act(() => root.unmount());
  cache.clear();
  document.body.replaceChildren();
  vi.restoreAllMocks();
});

it("audio reads the original only on open, uses real duration and releases it", async () => {
  await render(audio, "reader", false);
  expect(io.blob).not.toHaveBeenCalled();
  expect(io.metadata).not.toHaveBeenCalled();
  expect(text()).toContain("音频");
  await render(audio);
  expect(io.blob).toHaveBeenCalledTimes(1);
  expect(io.blob.mock.calls[0][0]).toMatch(/^\/v1\/files\/song\/content/);
  expect(text()).not.toContain("波形");
  const player = document.querySelector("audio")!;
  Object.defineProperty(player, "duration", { value: 78 });
  act(() => {
    player.dispatchEvent(new Event("loadedmetadata"));
  });
  expect(text()).toContain("1:18");
  await render(audio, "reader", false);
  expect(player.pause).toHaveBeenCalled();
  expect(URL.revokeObjectURL).toHaveBeenCalledWith("blob:test");
});

it("only explicitly paged PDF hosts enable page rendering", async () => {
  io.metadata
    .mockResolvedValueOnce({ kind: "unsupported" })
    .mockResolvedValueOnce({ kind: "pdf", page_count: 0 })
    .mockResolvedValueOnce({ kind: "pdf", page_count: 2 });
  await render(pdf, "reader", false);
  expect(io.metadata).not.toHaveBeenCalled();
  expect(io.blob).not.toHaveBeenCalled();
  await render(pdf);
  expect(text()).toContain("暂不支持在线预览");
  await render({ ...pdf, revision: 4 });
  expect(io.blob).not.toHaveBeenCalled();
  await render({ ...pdf, revision: 5 });
  expect(io.blob).toHaveBeenCalledTimes(1);
  expect(io.blob.mock.calls[0][0]).toContain("page=1");
  await click("下一页");
  expect(io.blob.mock.calls[1][0]).toContain("page=2");
  expect(
    document.querySelector<HTMLButtonElement>('[aria-label="下一页"]')!
      .disabled,
  ).toBe(true);
});

it("shares text metadata, retries once, preserves Unicode and hides stale text on 403", async () => {
  io.metadata
    .mockRejectedValueOnce(new Error("broken"))
    .mockResolvedValueOnce({ kind: "text", text: "内容🙂", truncated: true })
    .mockRejectedValueOnce(new ApiError("读取被拒绝", {}, 403));
  await render(base);
  await click("重新加载预览");
  await settle();
  expect(io.metadata).toHaveBeenCalledTimes(2);
  expect(text()).toContain("内容🙂");
  expect(text()).toContain("64 KiB");
  await act(async () => {
    await cache.invalidateQueries();
  });
  await settle();
  expect(text()).not.toContain("内容🙂");
  expect(text()).toContain("读取被拒绝");
});

it("switching accounts and files drops late metadata, even when the source ignores abort", async () => {
  let done!: (value: unknown) => void;
  io.metadata
    .mockImplementationOnce(() => new Promise((r) => (done = r)))
    .mockResolvedValueOnce({ kind: "text", text: "乙" })
    .mockResolvedValueOnce({ kind: "text", text: "丙" });
  await render(base);
  await render(base, "second");
  expect(io.metadata.mock.calls[0][1].aborted).toBe(true);
  expect(text()).toContain("乙");
  await render({ ...base, id: "other" }, "second");
  done({ kind: "text", text: "甲" });
  await settle();
  expect(text()).not.toContain("甲");
  expect(text()).not.toContain("乙");
  expect(text()).toContain("丙");
});

it("a stale download cannot click after replacement, and duplicate clicks share one read", async () => {
  let done!: (value: Response) => void;
  io.download.mockImplementation(() => new Promise((r) => (done = r)));
  io.metadata.mockResolvedValue({ kind: "unsupported" });
  await render(pdf);
  const btn = document.querySelector<HTMLButtonElement>(
    '[aria-label="下载文件"]',
  )!;
  act(() => {
    btn.click();
    btn.click();
  });
  expect(io.download).toHaveBeenCalledTimes(1);
  await render(pdf, "second");
  expect(io.download.mock.calls[0][1].signal.aborted).toBe(true);
  done(new Response("data"));
  await settle();
  expect(HTMLAnchorElement.prototype.click).not.toHaveBeenCalled();
});

it("checks original receipt and bytes, preserves reference names and accepts absent optional headers", async () => {
  io.metadata.mockResolvedValue({ kind: "unsupported" });
  const headers = { "X-Fpl-File-Revision": "4", "X-Fpl-File-Kind": "document" };
  io.download
    .mockResolvedValueOnce(new Response("data", { headers }))
    .mockResolvedValueOnce(new Response("x"))
    .mockResolvedValueOnce(new Response("data", { headers }))
    .mockResolvedValueOnce(new Response("data"));
  await render(pdf);
  await click("下载文件");
  expect(text()).toContain("版本");
  await click("下载文件");
  expect(text()).toContain("大小");
  expect(HTMLAnchorElement.prototype.click).not.toHaveBeenCalled();
  await render({ ...pdf, is_reference: true, reference_id: "alias" });
  await click("下载文件");
  expect(HTMLAnchorElement.prototype.click).toHaveBeenCalledTimes(1);
  expect(vi.mocked(HTMLAnchorElement.prototype.click).mock.contexts[0])
    .toHaveProperty("download", "样本.pdf");
  await click("下载文件");
  expect(HTMLAnchorElement.prototype.click).toHaveBeenCalledTimes(2);
  expect(text()).toContain("已交给浏览器");
});

it("a denied revalidation cancels a pending download without reusing its receipt", async () => {
  let done!: (value: Response) => void;
  io.download.mockImplementation(() => new Promise((r) => (done = r)));
  io.metadata
    .mockResolvedValueOnce({ kind: "text", text: "原文" })
    .mockRejectedValueOnce(new ApiError("无权访问", {}, 403));
  await render(base);
  await click("下载文件");
  await act(async () => {
    await cache.invalidateQueries();
  });
  await settle();
  expect(io.download.mock.calls[0][1].signal.aborted).toBe(true);
  expect(text()).not.toContain("原文");
  expect(text()).not.toContain("正在下载");
  expect(
    document.querySelector<HTMLButtonElement>('header [aria-label="下载文件"]')
      ?.disabled,
  ).toBe(true);
  done(new Response("data"));
  await settle();
  expect(HTMLAnchorElement.prototype.click).not.toHaveBeenCalled();
});

it("delegates download exactly once and ignores a late failure after changing revision", async () => {
  let reject!: (error: Error) => void;
  const delegate = vi.fn(() => new Promise<void>((_, r) => (reject = r)));
  io.metadata.mockResolvedValue({ kind: "unsupported" });
  await render(pdf, "reader", true, delegate);
  await click("下载文件");
  expect(delegate).toHaveBeenCalledTimes(1);
  await render({ ...pdf, revision: 4 });
  reject(new Error("expired owner"));
  await settle();
  expect(text()).not.toContain("expired owner");
  expect(io.download).not.toHaveBeenCalled();
});

it("rejects incomplete or mismatched downloads and does not expose an expired session", async () => {
  io.metadata.mockResolvedValue({ kind: "unsupported" });
  io.download
    .mockResolvedValueOnce(new Response("data", { status: 206 }))
    .mockResolvedValueOnce(
      new Response("data", { headers: { "X-Fpl-File-Kind": "video" } }),
    );
  await render(pdf);
  await click("下载文件");
  expect(text()).toContain("完整文件");
  await click("下载文件");
  expect(text()).toContain("类型");
  expect(HTMLAnchorElement.prototype.click).not.toHaveBeenCalled();
  await render(pdf, "");
  expect(document.querySelector('[role="dialog"]')).toBeNull();
});
