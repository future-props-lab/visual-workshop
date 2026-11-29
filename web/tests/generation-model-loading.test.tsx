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
