// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, expect, it, vi } from "vitest";
import { CompactAudioGenerationDrawer } from "../src/features/visual-workshop/generation/CompactAudioGenerationDrawer";
import { visualWorkshopQueryKeys } from "../src/features/visual-workshop/queryKeys";
import { fileQueryKeys } from "../src/features/files/queryKeys";
import type { VisualCanvasGenerationDraft } from "../src/features/visual-workshop/api";
const submit = vi.hoisted(() => vi.fn());
vi.mock("../src/features/visual-workshop/generation/useGenerationSubmission", () => ({ useGenerationSubmission: () => ({ createMutation: { mutate: submit, isPending: false }, requestPending: false, recoverPending: vi.fn(), allowNewGeneration: vi.fn() }) }));
vi.mock("../src/features/visual-workshop/generation/GenerationMediaPreview", () => ({ GenerationMediaPreview: () => <span>波形</span> }));
vi.mock("../src/features/visual-workshop/generation/ReferenceKindTag", () => ({ ReferenceKindTag: () => null }));
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let root: Root | undefined, host: HTMLDivElement, client: QueryClient;
afterEach(() => { if (root) act(() => root!.unmount()); root = undefined; client?.clear(); host?.remove(); submit.mockClear(); });
async function mount() {
  host = document.createElement("div"); document.body.append(host); root = createRoot(host);
  client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
  client.setQueryData(visualWorkshopQueryKeys.generationOptions, { models: [
    { id: "music-model", kind: "audio", slug: "music", label: "音乐模型" },
    { id: "sfx-model", kind: "audio", slug: "sfx", label: "音效模型" },
  ] });
  client.setQueryData(fileQueryKeys.folders("qa"), { items: [] });
  client.setQueryData(fileQueryKeys.list({ projectId: "qa", mediaKind: "audio", includeReferences: true }), { items: [{ id: "voice", display_name: "voice-reference.wav", media_kind: "audio", mime_type: "audio/wav", byte_size: 20 }] });
  const change = vi.fn();
  const draft = { mode: "music", model_id: "music-model", prompt: "保留这段音乐草稿", reference_asset_ids: ["voice"], output_format: "mp3" } as VisualCanvasGenerationDraft;
  await act(async () => root!.render(<QueryClientProvider client={client}><CompactAudioGenerationDrawer projectId="qa" canvasNodeId="node" draft={draft} layout="workbench" onClose={() => {}} onDraftChange={change} /></QueryClientProvider>));
  return change;
}
async function choose(label: string, text: string) {
  await act(async () => (host.querySelector(`[aria-label="${label}"]`) as HTMLButtonElement).click());
  const option = [...document.querySelectorAll<HTMLElement>('[role="option"]')].find(item => item.textContent === text || item.textContent?.startsWith(text));
  expect(option, `missing ${text}`).toBeTruthy();
  await act(async () => option!.click());
}
it("keeps a named square reference and moves format into footer options while preserving the prompt", async () => {
  const change = await mount();
  expect(host.querySelectorAll(".generation-media-card")).toHaveLength(1);
  expect(host.querySelector(".reference-media-caption")?.textContent).toBe("voice-reference.wav");
  expect(host.querySelectorAll(".reference-strip-add")).toHaveLength(1);
  expect(host.querySelectorAll(".reference-media-group")).toHaveLength(1);
  expect(host.querySelector('[aria-label="音频队列"] .reference-media-caption')?.textContent).toBe("voice-reference.wav");
  expect(host.querySelector('[aria-label="添加参考音频"]')).not.toBeNull();
  expect(host.querySelector(".audio-format-options")).toBeNull();
  const settings = host.querySelector("details")!;
  expect(settings.open).toBe(false);
  await act(async () => { settings.open = true; });
  expect(settings.querySelector('[aria-label="音频输出格式"]')).not.toBeNull();
  await choose("音频输出格式", "WAV");
  expect(change.mock.calls.at(-1)?.[0]).toMatchObject({ output_format: "wav", prompt: "保留这段音乐草稿", reference_asset_ids: ["voice"] });
  await choose("音频生成方式", "音效");
  expect(change.mock.calls.at(-1)?.[0]).toMatchObject({ mode: "sfx", model_id: "sfx-model", duration: 10, output_format: "wav", prompt: "保留这段音乐草稿", reference_asset_ids: ["voice"] });
  expect(host.querySelectorAll(".generation-media-ban")).toHaveLength(1);
  expect((host.querySelector('[aria-label="添加参考音频"]') as HTMLButtonElement).disabled).toBe(true);
  expect(host.querySelector('[aria-label="音频队列"] .reference-media-caption')?.textContent).toBe("voice-reference.wav");
  await act(async () => host.querySelector("form")!.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true })));
  expect(submit).toHaveBeenCalledOnce();
  expect(submit.mock.calls[0][0].body).toMatchObject({ mode: "sfx", model_id: "sfx-model", prompt: "保留这段音乐草稿", reference_asset_ids: [] });
});
