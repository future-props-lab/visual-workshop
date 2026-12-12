// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import { it, afterEach, vi, expect } from "vitest";
import {
  VisualCanvasFrameExportDialog,
  type VisualCanvasFrameExport,
} from "@features/visual-workshop/canvas/VisualCanvasFrameExportDialog";
import { exportImageCrop } from "@features/visual-workshop/canvas/imageCropExport";

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  document.body.replaceChildren();
});

it("restores the paused source position when cancelling during a visual canvas seek", async () => {
  vi.useFakeTimers();
  vi.stubGlobal("matchMedia", () => ({ matches: false }));
  const root = createRoot(
    document.body.appendChild(document.createElement("div")),
  );
  const video = document.createElement("video");
  Object.defineProperties(video, {
    duration: { value: 2 },
    pause: { value: vi.fn() },
  });
  const frameExport: VisualCanvasFrameExport = {
    video,
    capturedAt: 1.5,
    node: {
      kind: "video",
      title: "合成素材",
    } as VisualCanvasFrameExport["node"],
  };
  const onSave = vi.fn();
  const onClose = vi.fn();
  try {
    await act(async () =>
      root.render(
        <VisualCanvasFrameExportDialog
          frameExport={frameExport}
          onSave={onSave}
          onClose={onClose}
        />,
      ),
    );
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });
    const slider = document.querySelector<HTMLInputElement>(
      ".frame-export-scrubber input",
    )!;
    expect(slider.max).toBe("1.999");
    expect(slider.step).toBe("0.001");
    act(() => {
      Object.getOwnPropertyDescriptor(
        HTMLInputElement.prototype,
        "value",
      )!.set!.call(slider, "0.125");
      slider.dispatchEvent(new Event("input", { bubbles: true }));
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(180);
    });
    expect(video.currentTime).toBe(0.125);
    act(() =>
      document
        .querySelector<HTMLButtonElement>(".frame-export-dialog footer button")!
        .click(),
    );
    expect(video.currentTime).toBe(1.5);
    expect(video.pause).toHaveBeenCalled();
    expect(onClose).toHaveBeenCalledOnce();
    expect(onSave).not.toHaveBeenCalled();
  } finally {
    act(() => root.unmount());
  }
  expect(vi.getTimerCount()).toBe(0);
});

it("keeps crop geometry and filename ownership in the canvas adapter", async () => {
  const drawImage = vi.fn();
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({
    drawImage,
  } as unknown as CanvasRenderingContext2D);
  vi.spyOn(HTMLCanvasElement.prototype, "toBlob").mockImplementation(
    (callback) => callback(new Blob(["png"], { type: "image/png" })),
  );
  const source = document.createElement("img");
  const file = await exportImageCrop(
    source,
    { width: 100, height: 50 },
    { x: 5.1, y: 10.2, width: 12, height: 9 },
    "a:b.png",
  );
  expect(drawImage).toHaveBeenCalledWith(source, 5, 10, 12, 9, 0, 0, 12, 9);
  expect(file.name).toBe("a-b-裁剪.png");
  expect(file.type).toBe("image/png");
});
