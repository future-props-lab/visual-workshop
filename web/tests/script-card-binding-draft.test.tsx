// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, expect, it, vi } from "vitest";
import { useScriptCardBinding } from "../src/features/visual-workshop/creative/useScriptCardBinding";
import { getScript, saveScript, scriptKey, type Script } from "../src/features/visual-workshop/creative/api";

vi.mock("../src/features/visual-workshop/creative/api", async importOriginal => ({
  ...await importOriginal<typeof import("../src/features/visual-workshop/creative/api")>(),
  saveScript: vi.fn(),
  getScript: vi.fn(),
}));
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let root: Root | undefined;
let binding: ReturnType<typeof useScriptCardBinding>;
afterEach(() => { act(() => root?.unmount()); vi.clearAllMocks(); });
const initial = { revision: 2, episodes: [{ id: "episode", title: "第一集", scenes: [
  { id: "lab", title: "实验室", props: "手机", shots: [] },
] }] } as Script;
async function mount(client: QueryClient) {
  vi.mocked(getScript).mockImplementation(async () => client.getQueryData<Script>(scriptKey("project"))!);
  function Harness() { binding = useScriptCardBinding("project", "prop", "card"); return null; }
  root = createRoot(document.createElement("div"));
  await act(async () => root!.render(<QueryClientProvider client={client}><Harness /></QueryClientProvider>));
}

it("keeps a binding draft and its original revision through background updates and CAS failures", async () => {
  const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity, retry: false } } });
  client.setQueryData(scriptKey("project"), initial);
  await mount(client);
  act(() => binding.change([binding.targets[0]], true));
  expect(binding.dirty).toBe(true);
  await act(async () => { client.setQueryData(scriptKey("project"), { ...initial, revision: 3 }); });
  vi.mocked(saveScript).mockRejectedValueOnce(new Error("剧本已在其他窗口更新"));
  await act(async () => { await expect(binding.save()).rejects.toThrow("其他窗口"); });
  expect(vi.mocked(saveScript).mock.calls[0][1].revision).toBe(2);
  expect(binding.dirty).toBe(true);
  expect(binding.targets[0].cardIds).toEqual(["card"]);
  expect(client.getQueryData<Script>(scriptKey("project"))?.revision).toBe(3);
  await act(async () => { await binding.reload(); });
  expect(binding.dirty).toBe(false);
  expect(binding.targets[0].cardIds).toEqual([]);
});

it("saves bindings once, clears the draft, and restores the saved selection on reopening", async () => {
  const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity, retry: false } } });
  client.setQueryData(scriptKey("project"), initial);
  await mount(client);
  act(() => binding.change([binding.targets[0]], true));
  vi.mocked(saveScript).mockImplementationOnce(async (_project, value) => ({ ...value, revision: 3 }));
  await act(async () => { await binding.save(); });
  expect(binding.dirty).toBe(false);
  expect(client.getQueryData<Script>(scriptKey("project"))?.episodes[0].scenes[0].prop_bindings).toEqual({ "手机": "card" });
  act(() => root!.unmount());
  await mount(client);
  expect(binding.targets[0].cardIds).toEqual(["card"]);
  await act(async () => { await binding.save(); });
  expect(saveScript).toHaveBeenCalledTimes(1);
});
