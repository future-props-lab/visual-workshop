// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { createBlobHooks, type BlobSource } from "@fpl/transfer/react";

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
const host = document.createElement("div");
let root: ReturnType<typeof createRoot>;
const create = vi.fn((blob: Blob) => "blob:" + blob.type);
const revoke = vi.fn();

beforeEach(() => {
  root = createRoot(host);
  vi.clearAllMocks();
  vi.stubGlobal(
    "URL",
    class extends URL {
      static createObjectURL = create;
      static revokeObjectURL = revoke;
    },
  );
});
afterEach(async () => {
  await act(async () => root.unmount());
  vi.unstubAllGlobals();
});

it("defers a preview until visible and releases the fallback URL when the path clears", async () => {
  let visible!: () => void;
  const disconnect = vi.fn();
  vi.stubGlobal(
    "IntersectionObserver",
    class {
      constructor(callback: IntersectionObserverCallback) {
        visible = () =>
          callback(
            [{ isIntersecting: true } as IntersectionObserverEntry],
            this as unknown as IntersectionObserver,
          );
      }
      observe() {}
      disconnect = disconnect;
    },
  );
  const readBlob = vi.fn(
    async () => new Blob(["data"], { type: "application/octet-stream" }),
  );
  const { useVisibleApiBlobUrl } = createBlobHooks({ readBlob });
  function Preview({ path }: { path: string | null }) {
    const { ref, url } = useVisibleApiBlobUrl(path, {
      fallbackMimeType: "image/png",
    });
    return <div ref={ref}>{url}</div>;
  }
  await act(async () => root.render(<Preview path="/one" />));
  expect(readBlob).not.toHaveBeenCalled();
  await act(async () => visible());
  expect(readBlob).toHaveBeenCalledTimes(1);
  expect(host.textContent).toBe("blob:image/png");
  expect(disconnect).toHaveBeenCalled();
  await act(async () => root.render(<Preview path={null} />));
  expect(revoke).toHaveBeenCalledExactlyOnceWith("blob:image/png");
  expect(host.textContent).toBe("");
});

it("drops late progress and data from a replaced path; releases only completed object URLs", async () => {
  let old!: Parameters<BlobSource["readBlob"]>[1];
  let finish!: (blob: Blob) => void;
  const { useApiBlobUrl } = createBlobHooks({
    readBlob: (path, options) => {
      if (path !== "/old")
        return Promise.resolve(new Blob(["image"], { type: "image/webp" }));
      old = options;
      return new Promise((resolve) => {
        finish = resolve;
      });
    },
  });
  function Preview({ path }: { path: string }) {
    const { url, progress } = useApiBlobUrl(path);
    return <div>{url || progress?.loaded}</div>;
  }
  await act(async () => root.render(<Preview path="/old" />));
  const report = () =>
    old.onProgress?.({
      direction: "download",
      loaded: 5,
      total: 20,
      phase: "transferring",
      bytesPerSecond: 0,
    });
  await act(async () => report());
  expect(host.textContent).toBe("5");
  await act(async () => root.render(<Preview path="/new" />));
  expect(old.signal.aborted).toBe(true);
  await act(async () => {
    report();
    finish(new Blob(["stale"]));
  });
  expect(host.textContent).toBe("blob:image/webp");
  expect(create).toHaveBeenCalledTimes(1);
  await act(async () => root.render(null));
  expect(revoke).toHaveBeenCalledExactlyOnceWith("blob:image/webp");
});
