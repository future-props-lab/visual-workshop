// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, expect, it, vi } from "vitest";
import { useGenerationDrawerController } from "../src/features/visual-workshop/generation/useGenerationDrawerController";
import type { VisualCanvasVideoGenerationDraft } from "../src/features/visual-workshop/api";

const fixture = vi.hoisted(() => ({ options: vi.fn() }));
vi.mock("../src/features/visual-workshop/api", async (original) => ({
  ...(await original<object>()),
  getGenerationOptions: fixture.options,
}));
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let root: Root | undefined;
let client: QueryClient;
let host: HTMLDivElement;
afterEach(() => {
  if (root) act(() => root!.unmount());
  client?.clear();
  host?.remove();
});

it("preserves the saved model while its catalog is loading instead of saving an empty or first model", async () => {
  let resolveOptions!: (value: unknown) => void;
  fixture.options.mockReturnValue(new Promise((resolve) => { resolveOptions = resolve; }));
  const save = vi.fn();
  const draft = {
    prompt: "isolated first shot", prompt_versions: [], model_id: "live-h3",
    mode: "reference", duration: 12, resolution: "768p", ratio: "16:9",
    reference_asset_ids: [], audio_asset_ids: [], video_asset_ids: [],
  } as unknown as VisualCanvasVideoGenerationDraft;
  function Harness() {
    const controller = useGenerationDrawerController({
      projectId: "isolated-project", canvasNodeId: "isolated-shot", lockedKind: "video",
      draft, onDraftChange: save, onClose: vi.fn(),
    });
    return <output>{controller.modelId}</output>;
  }
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(<QueryClientProvider client={client}><Harness /></QueryClientProvider>);
  });
  expect(host.querySelector("output")?.textContent).toBe("live-h3");
  await act(async () => {
    resolveOptions({ models: [
      { id: "retired-gpu", kind: "video", slug: "retired-gpu", label: "Old GPU" },
      { id: "live-h3", kind: "video", slug: "live-h3", label: "H3" },
    ] });
    await new Promise((resolve) => setTimeout(resolve, 20));
  });
  expect(host.querySelector("output")?.textContent).toBe("live-h3");
  expect(save.mock.calls.every(([next]) => next.model_id === "live-h3")).toBe(true);
});

it("resolves late reference labels without saving the canvas, then includes them in a real edit", async () => {
  fixture.options.mockResolvedValue({models: [{id: "saved-video", kind: "video", slug: "saved-video", label: "Video"}]});
  const save = vi.fn();
  const draft = {model_id: "saved-video", prompt: "saved input", mode: "reference", resolution: "720p", ratio: "16:9",
    reference_asset_ids: [], audio_asset_ids: [], video_asset_ids: [], prompt_reference_names: {"reference-image": "old label"},
    workflow_parameters: {video_subject_to_replace: ""}, reference_subjects: {"asset:reference-image": "saved character"},
  } as unknown as VisualCanvasVideoGenerationDraft;
  let controller!: ReturnType<typeof useGenerationDrawerController>;
  function Harness() {
    controller = useGenerationDrawerController({projectId: "isolated-project", canvasNodeId: "isolated-shot", lockedKind: "video", draft,
      linkedAssetIds: {image: ["reference-image"], video: [], audio: []}, linkedReferenceNames: {"reference-image": "Character"},
      onDraftChange: save, onClose: vi.fn()});
    return null;
  }
  host = document.createElement("div"); document.body.append(host); root = createRoot(host);
  client = new QueryClient({defaultOptions: {queries: {retry: false}}});
  await act(async () => {root!.render(<QueryClientProvider client={client}><Harness /></QueryClientProvider>); await new Promise(resolve => setTimeout(resolve, 20));});
  expect(save).not.toHaveBeenCalled();
  await act(async () => {controller.rememberPromptFiles([{id: "reference-image", display_name: "reference.png", media_kind: "image", mime_type: "image/png"} as never]);});
  expect(save).not.toHaveBeenCalled();
  await act(async () => {controller.setPrompt("edited input");});
  expect(save).toHaveBeenCalled();
  const edited = save.mock.calls.at(-1)![0];
  expect(edited.prompt).toBe("edited input");
  expect(edited.prompt_reference_names["reference-image"]).toContain("Character");
  expect(draft.workflow_parameters).toEqual({video_subject_to_replace: ""});
});
