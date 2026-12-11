// @vitest-environment jsdom
import { act, type ReactNode } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, expect, it, vi } from "vitest";
import { VideoReferenceStrip } from "../src/features/visual-workshop/generation/VideoReferenceStrip";
import type { useGenerationDrawerController } from "../src/features/visual-workshop/generation/useGenerationDrawerController";
import { fileQueryKeys } from "../src/features/files/queryKeys";
type Controller = ReturnType<typeof useGenerationDrawerController>;
vi.mock("../src/features/visual-workshop/generation/VideoDesignReferences", () => ({
  VideoDesignReferences: ({ children }: { children: (controls: unknown) => ReactNode }) => children({ open: vi.fn(), details: () => null }),
}));
vi.mock("../src/features/visual-workshop/generation/GenerationMediaPreview", () => ({ GenerationMediaPreview: () => <img alt="fixture" /> }));
vi.mock("../src/features/visual-workshop/generation/ReferenceKindTag", () => ({ ReferenceKindTag: () => null }));
vi.mock("../src/features/visual-workshop/generation/ReferenceAssetDetails", () => ({
  ReferenceAssetDetails: ({ onRemove, onReplace }: { onRemove: () => void; onReplace?: (source: "upload" | "project") => void }) => <>
    <button className="reference-details-trigger" onClick={onRemove}>移除</button>
    {onReplace && <button className="frame-replace-test" onClick={() => onReplace("upload")}>重新上传</button>}
  </>,
}));
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let root: Root | undefined, host: HTMLDivElement, client: QueryClient;
afterEach(() => { if (root) act(() => root!.unmount()); root = undefined; client?.clear(); host?.remove(); });
const files = [
  ...["one", "two", "three", "first", "last"].map(id => ({ id, display_name: id, media_kind: "image", mime_type: "image/png", byte_size: 20 })),
  { id: "clip", display_name: "clip", media_kind: "video", mime_type: "video/mp4", byte_size: 20 },
  { id: "voice", display_name: "voice-reference.wav", media_kind: "audio", mime_type: "audio/wav", byte_size: 20 },
];
function controller(overrides: Partial<Controller> = {}): Controller {
  return {
    kind: "video", omittedAssetIds: [], setOmittedAssetIds: vi.fn(),
    participation: {counts: {image: 3}, reasons: {}}, subjectKey: (id: string) => id,
    projectId: "isolated-ui", canvasNodeId: "shot", videoMode: "reference",
    references: ["one", "two", "three"], imageReferences: ["one", "two", "three"], videoReferences: [], audioReferences: [],
    firstFrame: ["first"], lastFrame: ["last"], linkedAssetIds: { image: [], video: [], audio: [] },
    referenceInputs: [], designReferences: [], availableReferenceFiles: files,
    referenceLimits: { image: 9, video: 1, audio: 3 },
    videoCapabilities: { supported_modes: ["text", "image", "frames", "reference"] },
    setVideoMode: vi.fn(), setReferences: vi.fn(), setVideoReferences: vi.fn(), setAudioReferences: vi.fn(),
    setFirstFrame: vi.fn(), setLastFrame: vi.fn(), persistDraft: vi.fn(),
    ...overrides,
  } as unknown as Controller;
}
async function render(c: Controller) {
  if (!root) {
    host = document.createElement("div"); document.body.append(host); root = createRoot(host);
    client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
    client.setQueryData(fileQueryKeys.folders(c.projectId), { items: [] });
    for (const mediaKind of ["image", "video", "audio"] as const)
      client.setQueryData(fileQueryKeys.list({ projectId: c.projectId, mediaKind, includeReferences: true }), { items: files.filter(file => file.media_kind === mediaKind) });
  }
  await act(async () => root!.render(<QueryClientProvider client={client}><VideoReferenceStrip controller={c} modeControl={<button>{c.videoMode}</button>} expandControl={<button>展开</button>} /></QueryClientProvider>));
}
const picker = (label: string) => [...host.querySelectorAll("fieldset")].find(el => el.querySelector("legend")?.textContent === label)!;
it("shares compact tiles across modes, bans inactive references without arrows, and preserves saved inputs", async () => {
  const c = controller();
  for (const videoMode of ["reference", "text", "image", "frames"] as const) {
    await render({ ...c, videoMode });
    expect(host.querySelector(".video-reference-strip .reference-strip-toolbar")).toBeNull();
    expect(host.querySelector(".reference-strip-media")).not.toBeNull();
    expect(host.querySelectorAll(".reference-strip-add")).toHaveLength(videoMode === "image" || videoMode === "frames" ? 1 : 3);
    expect(host.querySelectorAll(".reference-order-actions")).toHaveLength(0);
    expect(host.querySelector(".reference-strip-status")).toBeNull();
    expect(picker("参考图片").querySelectorAll(".generation-media-card")).toHaveLength(3);
    expect(picker("参考图片").querySelectorAll(".generation-media-ban")).toHaveLength(videoMode === "reference" ? 0 : 3);
  }
  expect(c.persistDraft).not.toHaveBeenCalled(); expect(c.setReferences).not.toHaveBeenCalled();
});
it("keeps over-limit references available for manual choice and bans unsupported types", async () => {
  await render(controller({ referenceLimits: { image: 2, video: 0, audio: 0 }, videoReferences: ["clip"] }));
  expect(picker("参考图片").querySelectorAll(".generation-media-ban")).toHaveLength(0);
  expect((picker("参考图片").querySelector('input[type="file"]') as HTMLInputElement).disabled).toBe(true);
  expect(picker("参考视频").querySelectorAll(".generation-media-ban")).toHaveLength(1);
  expect((picker("参考视频").querySelector('input[type="file"]') as HTMLInputElement).disabled).toBe(true);
  expect([...host.querySelectorAll("legend")].some(el => el.textContent === "参考音频")).toBe(false);
});
it("bans incompatible formats without silently clearing the original selection", async () => {
  const c = controller({ videoCapabilities: { reference_mime_types: { image: ["image/jpeg"] } } as Controller["videoCapabilities"] });
  await render(c);
  expect(picker("参考图片").querySelectorAll('[data-unavailable-reason="当前模型不支持此素材格式"]')).toHaveLength(3);
  expect(c.setReferences).not.toHaveBeenCalled();
});
it("keeps frames image-only and single-select, respects required tails, and edits only the chosen frame", async () => {
  const c = controller({ videoMode: "frames", referenceLimits: { image: 2, video: 0, audio: 0 }, videoCapabilities: { reference_minimums: { image: 2 } } as Controller["videoCapabilities"] });
  await render(c);
  for (const label of ["首帧", "尾帧"]) {
    const input = picker(label).querySelector('input[type="file"]') as HTMLInputElement;
    expect(input.multiple).toBe(false); expect(input.accept).not.toContain("video/"); expect(input.accept).not.toContain("audio/");
  }
  await act(async () => (picker("尾帧").querySelector(".reference-details-trigger") as HTMLButtonElement).click());
  expect(c.setLastFrame).toHaveBeenCalledExactlyOnceWith([]);
  expect(c.persistDraft).toHaveBeenCalledExactlyOnceWith({ last_frame_asset_id: null }, true);
  expect(c.setFirstFrame).not.toHaveBeenCalled(); expect(c.setReferences).not.toHaveBeenCalled();
});
it("blocks a disallowed tail slot even though single-image slots normally permit replacement", async () => {
  await render(controller({ videoMode: "frames", referenceLimits: { image: 1, video: 0, audio: 0 } }));
  expect(picker("尾帧（可选）").querySelector(".generation-media-add")).toBeNull();
  expect((picker("尾帧（可选）").querySelector('input[type="file"]') as HTMLInputElement).disabled).toBe(true);
  expect(picker("尾帧（可选）").querySelectorAll(".generation-media-ban")).toHaveLength(1);
  expect(picker("首帧").querySelectorAll(".generation-media-ban")).toHaveLength(0);
});
it("shows linked frame-only inputs in their frame slots instead of duplicating them as banned reference images", async () => {
  const c = controller({ videoMode: "frames", framesOnly: true, firstFrame: [], lastFrame: [], references: [],
    imageReferences: ["first", "last"], effectiveFirstFrame: "first", effectiveLastFrame: "last",
    linkedAssetIds: { image: ["first", "last"], video: [], audio: [] },
    referenceLimits: { image: 2, video: 0, audio: 0 },
    videoCapabilities: { reference_minimums: { image: 2 } } as Controller["videoCapabilities"],
  });
  await render(c);
  expect(host.querySelectorAll(".generation-media-card")).toHaveLength(2);
  expect(picker("首帧").querySelector('[data-linked-reference="true"]')).not.toBeNull();
  expect(picker("尾帧").querySelector('[data-linked-reference="true"]')).not.toBeNull();
  expect(host.querySelectorAll(".generation-media-ban")).toHaveLength(0);
  expect(c.persistDraft).not.toHaveBeenCalled();
});

it("keeps frame slots and their replacement entry together in the image group", async () => {
  const c = controller({ videoMode: "frames" });
  await render(c);
  for (const label of ["首帧", "尾帧（可选）"]) {
    expect(picker(label).querySelectorAll(".generation-media-card")).toHaveLength(1);
    expect(picker(label).querySelector(".generation-media-add")).toBeNull();
  }
  expect(picker("参考图片").querySelectorAll(".generation-media-add")).toHaveLength(0);
  expect(host.querySelectorAll(".reference-strip-add")).toHaveLength(1);
  await render({ ...c, lastFrame: [] });
  expect(picker("首帧").querySelector(".generation-media-add")).toBeNull();
  expect(picker("尾帧（可选）").querySelectorAll(".generation-media-add")).toHaveLength(0);
  expect((picker("尾帧（可选）").querySelector('input[type="file"]') as HTMLInputElement).disabled).toBe(false);
  expect(c.persistDraft).not.toHaveBeenCalled();
});

it("keeps replacement upload available through the menu after hiding the occupied frame upload tile", async () => {
  const c = controller({ videoMode: "frames" });
  await render(c);
  const uploadClick = vi.spyOn(HTMLInputElement.prototype, "click").mockImplementation(() => {});
  try {
    await act(async () => (picker("首帧").querySelector(".frame-replace-test") as HTMLButtonElement).click());
    expect(uploadClick).toHaveBeenCalledTimes(1);
    expect(uploadClick.mock.instances[0]).toBe(picker("首帧").querySelector('input[type="file"]'));
    expect(c.setFirstFrame).not.toHaveBeenCalled();
    expect(c.persistDraft).not.toHaveBeenCalled();
  } finally { uploadClick.mockRestore(); }
});

it("uses a ban overlay for omitted references and has no participation checkbox row", async () => {
 const c = controller({omittedAssetIds: ["two"]});
 await render(c);
 expect(picker("参考图片").querySelectorAll(".generation-media-ban")).toHaveLength(1);
 expect(picker("参考图片").querySelector('[data-unavailable-reason="这次不用"]')?.textContent).toContain("two");
 expect(host.querySelector('.reference-participation')).toBeNull();
 expect(c.persistDraft).not.toHaveBeenCalled();
});


it("keeps actual filenames below every image, video and audio reference instead of type labels", async () => {
  const audio = { id: "voice", display_name: "voice-reference.wav", media_kind: "audio", mime_type: "audio/wav", byte_size: 20 };
  const c = controller({ firstFrame: [], lastFrame: [], videoReferences: ["clip"], audioReferences: ["voice"], availableReferenceFiles: [...files, audio] as Controller["availableReferenceFiles"] });
  await render(c);
  await act(async () => client.setQueryData(fileQueryKeys.list({ projectId: c.projectId, mediaKind: "audio", includeReferences: true }), { items: [audio] }));
  const names = [...host.querySelectorAll(".reference-media-caption")].map(item => item.textContent);
  expect(names).toEqual(["one", "two", "three", "clip", "voice-reference.wav"]);
  expect(host.querySelector('[title="voice-reference.wav"].reference-media-caption')).not.toBeNull();
  expect(host.querySelectorAll(".generation-media-add")).toHaveLength(0);
  expect(host.querySelectorAll(".reference-strip-add")).toHaveLength(3);
  expect(host.querySelectorAll('[aria-label="添加参考素材"]')).toHaveLength(0);
});

it("keeps empty and populated media queues separate with type-specific upload requests", async () => {
  const c = controller({ firstFrame: [], lastFrame: [], references: [], imageReferences: [] });
  await render(c);
  expect([...host.querySelectorAll(".reference-media-group")].map(group => group.getAttribute("aria-label")))
    .toEqual(["图片队列", "视频队列", "音频队列"]);
  const uploadClick = vi.spyOn(HTMLInputElement.prototype, "click").mockImplementation(() => {});
  try {
    for (const label of ["参考图片", "参考视频", "参考音频"]) {
      const group = picker(label).closest(".reference-media-group")!;
      await act(async () => group.querySelector(".reference-strip-add")!.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true })));
      const items = [...document.querySelectorAll<HTMLElement>('[role="menuitem"]')];
      expect(items.map(item => item.textContent)).toEqual(label === "参考图片"
        ? ["本地上传", "本项目素材", "设定卡"] : ["本地上传", "本项目素材"]);
      await act(async () => items.find(item => item.textContent === "本地上传")!.click());
      expect(uploadClick.mock.instances.at(-1)).toBe(picker(label).querySelector('input[type="file"]'));
    }
    expect(uploadClick).toHaveBeenCalledTimes(3);
    expect(c.persistDraft).not.toHaveBeenCalled();
    await render({ ...c, references: ["one"], imageReferences: ["one"], videoReferences: ["clip"], audioReferences: ["voice"] });
    for (const [kind, name] of [["image", "one"], ["video", "clip"], ["audio", "voice-reference.wav"]]) {
      const group = host.querySelector(`[data-reference-kind="${kind}"]`)!;
      expect([...group.querySelectorAll(".reference-media-caption")].map(item => item.textContent)).toEqual([name]);
      expect(group.querySelectorAll(".reference-strip-add")).toHaveLength(1);
    }
  } finally { uploadClick.mockRestore(); }
});

it("retains missing and unsupported assets in their original queue without changing the draft", async () => {
  const c = controller({ firstFrame: [], lastFrame: [], videoReferences: ["lost-clip"], referenceLimits: { image: 9, video: 0, audio: 0 } });
  await render(c);
  const group = host.querySelector('[data-reference-kind="video"]')!;
  expect(group.querySelector(".reference-missing")?.textContent).toContain("素材暂不可读，保留引用");
  expect((group.querySelector(".reference-strip-add") as HTMLButtonElement).disabled).toBe(true);
  expect(host.querySelector('[data-reference-kind="audio"]')).toBeNull();
  expect(c.persistDraft).not.toHaveBeenCalled();
  await act(async () => (group.querySelector(".reference-missing button") as HTMLButtonElement).click());
  expect(c.setVideoReferences).toHaveBeenCalledExactlyOnceWith([]);
  expect(c.persistDraft).toHaveBeenCalledExactlyOnceWith({ video_asset_ids: [] }, true);
  expect(c.setReferences).not.toHaveBeenCalled();
});
