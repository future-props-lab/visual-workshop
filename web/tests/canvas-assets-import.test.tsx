// @vitest-environment jsdom
import { act, StrictMode, type DragEvent } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, afterEach, expect, it, vi } from "vitest";
import { AccountAccessProvider } from "@platform/auth/AccountAccess";
import { useCanvasAssetDrop } from "@features/visual-workshop/canvas/useCanvasAssetDrop";
import {
  CANVAS_ASSET_DRAG_MIME,
  type CanvasAssetDragPayload,
} from "@features/visual-workshop/canvas/canvasAssetDrag";

const io = vi.hoisted(() => ({
  post: vi.fn(),
  create: vi.fn(),
  notice: vi.fn(),
}));
vi.mock("@platform/api/client", () => ({
  api: { POST: io.post },
  unwrap: (value: unknown) => value,
  createUploadTransfer: vi.fn(),
}));
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let root: Root,
  cache: QueryClient,
  drop: ReturnType<typeof useCanvasAssetDrop>["onAssetDrop"];
function Canvas({ projectId }: { projectId: string }) {
  drop = useCanvasAssetDrop({
    projectId,
    screenToWorld: (x, y) => ({ x: x * 2, y: y * 2 }),
    createMediaNodeFromAsset: io.create,
    setUploadNotice: io.notice,
  }).onAssetDrop;
  return null;
}
const render = async (project = "target", owner = "actor", write = true) =>
  act(async () =>
    root.render(
      <StrictMode>
        <QueryClientProvider client={cache}>
          <AccountAccessProvider
            userId={owner}
            permissions={write ? ["content.write"] : []}
          >
            <Canvas projectId={project} />
          </AccountAccessProvider>
        </QueryClientProvider>
      </StrictMode>,
    ),
  );
const input: CanvasAssetDragPayload = {
  assetId: "src",
  mediaKind: "image",
  displayName: "原图",
  importMode: "cross-project",
  sourceProjectId: "origin",
};
function event(data: Partial<CanvasAssetDragPayload> = {}, x = 5) {
  const payload = JSON.stringify({ ...input, ...data });
  return {
    preventDefault: vi.fn(),
    stopPropagation: vi.fn(),
    clientX: x,
    clientY: 4,
    dataTransfer: { types: [CANVAS_ASSET_DRAG_MIME], getData: () => payload },
  } as unknown as DragEvent<HTMLElement>;
}
const file = {
  id: "copy",
  source: "project",
  project_id: "target",
  media_kind: "image",
  display_name: "副本",
  is_reference: false,
  folder_id: null,
};
const op = (n: number) =>
  io.post.mock.calls[n][1].headers["X-FPL-Operation-ID"];
beforeEach(async () => {
  vi.resetAllMocks();
  root = createRoot(document.body.appendChild(document.createElement("div")));
  cache = new QueryClient();
  io.post.mockResolvedValue({ items: [file] });
  await render();
});
afterEach(() => {
  act(() => root.unmount());
  cache.clear();
  document.body.replaceChildren();
});

it("keeps the drop position and retries only an unconfirmed project copy", async () => {
  io.post.mockRejectedValueOnce(new Error("network"));
  await drop(event());
  expect(io.create).not.toHaveBeenCalled();
  await drop(event({}, 8));
  expect(io.post).toHaveBeenCalledTimes(2);
  expect(io.post.mock.calls[1][1].body).toEqual({
    source_scope: "project",
    source_project_id: "origin",
    asset_ids: ["src"],
  });
  expect(op(0)).toEqual(op(1));
  expect(io.create).toHaveBeenCalledWith(
    { id: "copy", media_kind: "image", display_name: "副本" },
    { x: 16, y: 8 },
  );
  await drop(event());
  expect(op(2)).not.toEqual(op(1));
});

it("reuses the confirmed file after the canvas edit failed", async () => {
  io.create.mockImplementationOnce(() => {
    throw new Error("editing failed");
  });
  await drop(event());
  await drop(event());
  expect(io.post).toHaveBeenCalledTimes(1);
  expect(io.create).toHaveBeenCalledTimes(2);
});

it("allows an existing library reference but never treats an unrelated ID as a reference", async () => {
  const link = {
    ...file,
    id: "src",
    source: "library",
    is_reference: true,
    reference_id: "ref",
  };
  io.post
    .mockResolvedValueOnce({ items: [{ ...link, id: "other" }] })
    .mockResolvedValueOnce({ items: [link] });
  await drop(event({ importMode: "library" }));
  expect(io.create).not.toHaveBeenCalled();
  await drop(event({ importMode: "library" }));
  expect(io.post.mock.calls[1][1].body.source_scope).toBe("library");
  expect(io.create.mock.calls[0][0].id).toBe("src");
  expect(op(0)).toBe(op(1));
});

it("rejects a missing source and skips all imports for a local drag", async () => {
  await drop(event({ sourceProjectId: undefined }));
  expect(io.create).not.toHaveBeenCalled();
  await drop(event({ importMode: "none" }));
  expect(io.post).not.toHaveBeenCalled();
  expect(io.create.mock.calls[0][0].id).toBe("src");
});

it.each([
  ["different", "actor", true],
  ["target", "other", true],
  ["target", "actor", false],
] as const)(
  "ignores a stale receipt after project=%s account=%s writable=%s",
  async (p, o, w) => {
    const task = Promise.withResolvers<{ items: (typeof file)[] }>();
    io.post.mockReturnValueOnce(task.promise);
    const pending = drop(event());
    await drop(event());
    expect(io.post).toHaveBeenCalledTimes(1);
    await render(p, o, w);
    expect(io.post.mock.calls[0][1].signal.aborted).toBe(true);
    task.resolve({ items: [file] });
    await pending;
    expect(io.create).not.toHaveBeenCalled();
    expect(io.notice).not.toHaveBeenCalledWith(
      expect.objectContaining({ tone: "success" }),
    );
  },
);

it("rechecks the scope after invalidation before adding a node", async () => {
  const task = Promise.withResolvers<void>();
  const wait = vi
    .spyOn(cache, "invalidateQueries")
    .mockReturnValueOnce(task.promise);
  const pending = drop(event());
  await vi.waitFor(() => expect(wait).toHaveBeenCalled());
  await render("other");
  task.resolve();
  await pending;
  expect(io.create).not.toHaveBeenCalled();
});
