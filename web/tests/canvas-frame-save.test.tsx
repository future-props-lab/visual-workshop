// @vitest-environment jsdom
import { act, type ComponentProps, type ReactNode } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, expect, it, vi } from "vitest";
import { AccountAccessProvider } from "@platform/auth/AccountAccess";
import { VisualWorkshopCanvasView } from "@features/visual-workshop/canvas/VisualWorkshopCanvasView";

const ports = vi.hoisted(() => ({
  upload: vi.fn(),
  getMe: vi.fn(),
}));
vi.mock("@features/files", () => ({ uploadManagedFile: ports.upload }));
vi.mock("@features/accounts/api", () => ({ getMe: ports.getMe }));
vi.mock("@platform/api/useApiBlobUrl", () => ({
  useApiBlobUrl: vi.fn(),
  useVisibleApiBlobUrl: () => ({ url: "blob:source", ref: null }),
}));
vi.mock("@features/visual-workshop/canvas/ToonflowCanvas", () => ({
  ToonflowCanvas: ({ children }: { children: ReactNode }) => children,
}));
vi.mock("@features/visual-workshop/canvas/CanvasScreenChrome", () => ({
  CanvasScreenChrome: () => null,
}));
vi.mock("@features/visual-workshop/canvas/CanvasProjectDesigns", () => ({
  CanvasProjectDesigns: () => null,
}));
vi.mock("@features/visual-workshop/canvas/CanvasNodeInspector", () => ({
  CanvasNodeInspector: () => null,
}));
vi.mock("@features/visual-workshop/canvas/useImageGridComposition", () => ({
  useImageGridComposition: () => ({}),
}));

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.clearAllMocks();
  vi.unstubAllGlobals();
  document.body.replaceChildren();
});
it.each([
  "replace",
  "remove",
  "detach",
  "unmount",
  "project",
  "owner",
  "revoke",
  "before upload",
  "source URL",
  "server owner",
  "server permission",
  "replacement during revalidation",
  "move",
])("checks the canvas between upload and insertion: %s", async (change) => {
  vi.useFakeTimers();
  vi.stubGlobal("matchMedia", () => ({ matches: false }));
  vi.stubGlobal(
    "URL",
    class extends URL {
      static createObjectURL() {
        return "blob:frame";
      }
      static revokeObjectURL() {}
    },
  );
  const click = vi
    .spyOn(HTMLAnchorElement.prototype, "click")
    .mockImplementation(() => {});
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({
    drawImage: vi.fn(),
  } as unknown as CanvasRenderingContext2D);
  vi.spyOn(HTMLCanvasElement.prototype, "toBlob").mockImplementation(
    (callback) => callback(new Blob(["frame"], { type: "image/png" })),
  );
  const root = createRoot(
    document.body.appendChild(document.createElement("div")),
  );
  let owner = "owner",
    projectId = "project",
    writable = true;
  let nodes = [
    {
      id: "node",
      kind: "video",
      title: "Video",
      position: { x: 0, y: 0 },
      asset_id: "A",
    },
  ];
  const insert = vi.fn();
  const asset = { id: "frame-of-A", display_name: "A" };
  let release!: (asset: { id: string; display_name: string }) => void;
  ports.upload.mockImplementation(
    () =>
      new Promise((resolve) => {
        release = resolve;
      }),
  );
  ports.getMe.mockImplementation(async () => ({
    user: { id: owner },
    permission_keys: writable ? ["content.write"] : [],
  }));
  const controller = {
    nodes,
    readCanvas: () => ({ nodes }),
    edges: [],
    groups: [],
    alignmentGuides: [],
    pan: { current: null },
    selectedId: "node",
    selectedNodeIds: ["node"],
    projectQuery: { data: { title: "Synthetic" } },
    canvasQuery: { data: {} },
    uploadInput: { current: null },
    surface: { current: null },
    viewport: { x: 0, y: 0, zoom: 1 },
    addCapturedFrameNode: insert,
  };
  type Controller = ComponentProps<
    typeof VisualWorkshopCanvasView
  >["controller"];
  const render = () =>
    act(async () =>
      root.render(
        <AccountAccessProvider
          userId={owner}
          permissions={writable ? ["content.write"] : []}
        >
          <VisualWorkshopCanvasView
            controller={
              { ...controller, nodes, projectId } as unknown as Controller
            }
          />
        </AccountAccessProvider>,
      ),
    );
  let mounted = true;
  try {
    await render();
    const button = (label: string) =>
      document.querySelector<HTMLButtonElement>(
        '[aria-label="' + label + '"]',
      )!;
    act(() => button("播放视频").click());
    const video = document.querySelector("video")!;
    Object.defineProperties(video, {
      pause: { value: vi.fn() },
      duration: { value: 2 },
      readyState: { value: 2 },
      videoWidth: { value: 80 },
      videoHeight: { value: 60 },
    });
    act(() => video.dispatchEvent(new Event("loadeddata")));
    act(() => button("导出当前视频帧").click());
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });
    if (change === "before upload") nodes = [{ ...nodes[0], asset_id: "B" }];
    await act(async () =>
      document
        .querySelector<HTMLButtonElement>(
          ".frame-export-dialog footer .primary",
        )!
        .click(),
    );
    if (change === "before upload") {
      expect(ports.upload).not.toHaveBeenCalled();
      expect(insert).not.toHaveBeenCalled();
      return;
    }
    expect(ports.upload).toHaveBeenCalledOnce();
    if (change === "source URL") video.src = "blob:new-source";
    if (change === "server owner")
      ports.getMe.mockResolvedValueOnce({
        user: { id: "another" },
        permission_keys: ["content.write"],
      });
    if (change === "server permission")
      ports.getMe.mockResolvedValueOnce({
        user: { id: owner },
        permission_keys: [],
      });
    if (change === "replacement during revalidation")
      ports.getMe.mockImplementationOnce(async () => {
        nodes = [{ ...nodes[0], asset_id: "B" }];
        return { user: { id: owner }, permission_keys: ["content.write"] };
      });
    if (change === "replace") nodes = [{ ...nodes[0], asset_id: "B" }];
    if (change === "remove") nodes = [];
    if (change === "move")
      nodes = [{ ...nodes[0], position: { x: 600, y: 40 } }];
    if (change === "detach")
      act(() => video.dispatchEvent(new Event("emptied")));
    if (change === "unmount") {
      act(() => root.unmount());
      mounted = false;
    }
    if (change === "project") projectId = "new";
    if (change === "owner") owner = "new";
    if (change === "revoke") writable = false;
    if (mounted && !["replace", "remove"].includes(change)) await render();
    await act(async () => release(asset));
    expect(ports.upload).toHaveBeenCalledOnce();
    if (change === "move") {
      expect(insert).toHaveBeenCalledWith("node", asset);
      expect(click).toHaveBeenCalledOnce();
    } else {
      expect(insert).not.toHaveBeenCalled();
      expect(click).not.toHaveBeenCalled();
    }
  } finally {
    if (mounted) act(() => root.unmount());
  }
});
