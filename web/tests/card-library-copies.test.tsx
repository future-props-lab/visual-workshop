// @vitest-environment jsdom
import { act, StrictMode } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { AccountAccessProvider } from "@platform/auth/AccountAccess";
import { useCardLibraryCopies } from "@features/visual-workshop/creative/useCardLibraryCopies";
import {
  createCard,
  saveCard,
  type Card,
} from "@features/visual-workshop/creative/api";
import { projectModelPath } from "@features/visual-workshop/previs/projectModels";

const io = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn() }));
vi.mock("@platform/api/client", () => ({
  api: { GET: io.get, POST: io.post, PUT: io.put },
  unwrap: (result: unknown) => result,
  createUploadTransfer: vi.fn(),
}));

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let root: Root;
let client: QueryClient;
let editor: ReturnType<typeof useCardLibraryCopies>;
function Harness({ id, readOnly }: { id: string; readOnly: boolean }) {
  editor = useCardLibraryCopies(id, readOnly);
  return null;
}
const model = "dddddddd-dddd-4ddd-addd-dddddddddddd";
const copy = "aaaaaaaa-aaaa-4aaa-aaaa-aaaaaaaaaaaa";
const card: Card = {
  id: "card",
  revision: 7,
  kind: "character",
  title: "人物",
  design: "设计",
  archived: false,
  adopted_asset_id: "img",
  voice_asset_id: "voice",
  model_asset_key: projectModelPath(model),
  candidate_asset_ids: ["img", "saved"],
  media_projects: { img: "old", voice: "project", [model]: "project" },
};
const selection = {
  card,
  picked: {},
  generatedProject: "project",
  candidates: ["duplicate", "img"],
  aliases: new Map([["duplicate", "saved"]]),
};
const file = (id: string, kind: string) => ({
  id,
  media_kind: kind,
  source: "library",
  project_id: null,
  folder_id: null,
  is_reference: false,
  mime_type: kind === "document" ? "model/gltf-binary" : kind + "/test",
});
const image = file("img-copy", "image");
const voice = file("voice-copy", "audio");
const glb = file(copy, "document");
const receipt = { items: [image, voice, glb] };
const account = (id: string) => ({
  user: { id },
  permission_keys: ["content.write"],
});
const operation = (call: number) =>
  io.post.mock.calls[call][1].headers["X-FPL-Operation-ID"];
async function render(
  owner = "owner",
  writable = true,
  readOnly = false,
  id = "card",
) {
  await act(async () =>
    root.render(
      <StrictMode>
        <QueryClientProvider client={client}>
          <AccountAccessProvider
            userId={owner}
            permissions={writable ? ["content.write"] : []}
          >
            <Harness id={id} readOnly={readOnly} />
          </AccountAccessProvider>
        </QueryClientProvider>
      </StrictMode>,
    ),
  );
}
beforeEach(async () => {
  vi.resetAllMocks();
  root = createRoot(document.body.appendChild(document.createElement("div")));
  client = new QueryClient();
  io.get.mockResolvedValue(account("owner"));
  io.post.mockResolvedValue(receipt);
  await render();
});
afterEach(() => {
  act(() => root.unmount());
  client.clear();
  document.body.replaceChildren();
});

it("copies image, voice and GLB in one ordered request, then sends a revision-checked save", async () => {
  const invalidate = vi.spyOn(client, "invalidateQueries");
  const signal = editor.signal();
  const prepared = await editor.prepare(selection, signal);
  expect(io.post).toHaveBeenCalledTimes(1);
  expect(io.post).toHaveBeenCalledWith(
    "/v1/file-library/asset-imports",
    expect.objectContaining({
      signal,
      headers: { "X-FPL-Operation-ID": expect.any(String) },
      body: {
        source_project_id: "project",
        asset_ids: ["img", "voice", model],
        display_names: {},
      },
    }),
  );
  expect(prepared).toMatchObject({
    adopted_asset_id: image.id,
    voice_asset_id: voice.id,
    model_asset_key: projectModelPath(copy),
    candidate_asset_ids: [image.id, "saved"],
  });
  expect(card.adopted_asset_id).toBe("img");
  expect(invalidate).toHaveBeenCalledWith({
    queryKey: ["managed-files", "library"],
  });
  expect(invalidate).toHaveBeenCalledWith({
    queryKey: ["visual-project-models", "library"],
  });
  await saveCard(prepared, "confirmed", signal);
  expect(io.put).toHaveBeenCalledWith(
    "/v1/visual-workshop/asset-cards/{card_id}",
    expect.objectContaining({
      params: { path: { card_id: "card" } },
      signal,
      body: expect.objectContaining({
        sync_confirmation: "confirmed",
        expected_revision: 7,
        adopted_asset_id: image.id,
      }),
    }),
  );
  expect(await editor.prepare(selection, signal)).toEqual(prepared);
  expect(io.post).toHaveBeenCalledTimes(1);
});

it("reuses only completed groups when a second project's receipt is lost", async () => {
  io.post
    .mockResolvedValueOnce({ items: [image, glb] })
    .mockRejectedValueOnce(new Error("lost"))
    .mockResolvedValueOnce({ items: [voice] });
  const other = {
    ...selection,
    picked: { voice: { id: "voice", label: "语音", projectId: "second" } },
  };
  await expect(editor.prepare(other, editor.signal())).rejects.toThrow("lost");
  expect(io.post).toHaveBeenCalledTimes(2);
  expect(io.post.mock.calls[0][1].body.asset_ids).toEqual(["img", model]);
  expect(io.post.mock.calls[1][1].body).toMatchObject({
    source_project_id: "second",
    asset_ids: ["voice"],
  });
  const prepared = await editor.prepare(other, editor.signal());
  expect(prepared.voice_asset_id).toBe(voice.id);
  expect(io.post).toHaveBeenCalledTimes(3);
  expect(operation(1)).toEqual(operation(2));
  expect(operation(0)).not.toEqual(operation(1));
});

it.each([
  ["missing", [image]],
  ["duplicate", [image, { ...voice, id: image.id }, glb]],
  ["reference", [image, { ...voice, is_reference: true }, glb]],
  ["project", [image, voice, { ...glb, project_id: "project" }]],
  ["wrong media", [voice, image, glb]],
  ["source", [image, voice, { ...glb, id: model }]],
] as const)(
  "does not publish a partial mapping on a %s receipt",
  async (_label, items) => {
    io.post.mockResolvedValueOnce({ items });
    await expect(editor.prepare(selection, editor.signal())).rejects.toThrow(
      "复制回执",
    );
    expect(editor.copies.size).toBe(0);
    await editor.prepare(selection, editor.signal());
    expect(operation(0)).toBe(operation(1));
  },
);

it("keeps explicit library selections even when the old source was a project", async () => {
  const picked = Object.fromEntries(
    ["img", "voice", projectModelPath(model)].map((id) => [
      id,
      { id, label: id },
    ]),
  );
  const saved = await editor.prepare({ ...selection, picked }, editor.signal());
  expect(saved).toEqual(card);
  expect(io.get).not.toHaveBeenCalled();
  expect(io.post).not.toHaveBeenCalled();
});

it("stops a late receipt on revocation, retains the retry key and drops it on account or card change", async () => {
  let finish!: (value: typeof receipt) => void;
  io.post.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = resolve;
      }),
  );
  const previous = editor;
  const signal = previous.signal();
  const pending = previous.prepare(selection, signal);
  await vi.waitFor(() => expect(io.post).toHaveBeenCalledTimes(1));
  await render("owner", false);
  expect(signal.aborted).toBe(true);
  expect(editor.signal).toThrow();
  await render();
  expect(previous.signal).toThrow();
  finish(receipt);
  await expect(pending).rejects.toThrow();
  expect(editor.copies.size).toBe(0);
  await editor.prepare(selection, editor.signal());
  expect(operation(0)).toBe(operation(1));
  await render("other");
  expect(editor.copies.size).toBe(0);
  await expect(editor.prepare(selection, editor.signal())).rejects.toThrow(
    "账号",
  );
  expect(io.post).toHaveBeenCalledTimes(2);
  io.get.mockResolvedValue(account("other"));
  await editor.prepare(selection, editor.signal());
  expect(operation(1)).not.toBe(operation(2));
  await render("other", true, false, "other card");
  expect(editor.copies.size).toBe(0);
  await render("other", true, true, "other card");
  expect(editor.signal).toThrow();
});

it("checks the server session again before trusting a completed import", async () => {
  io.get
    .mockResolvedValueOnce(account("owner"))
    .mockResolvedValueOnce(account("another"));
  await expect(editor.prepare(selection, editor.signal())).rejects.toThrow(
    "账号",
  );
  expect(editor.copies.size).toBe(0);
  expect(io.put).not.toHaveBeenCalled();
});
it("passes the creation operation through both adapters without changing the request body", async () => {
  const signal = editor.signal();
  for (const project of [undefined, "p"]) {
    await createCard(
      project,
      { kind: "character", title: "卡片" },
      "op",
      signal,
    );
    expect(io.post).toHaveBeenLastCalledWith(
      project
        ? "/v1/visual-workshop/projects/{project_id}/asset-cards"
        : "/v1/visual-workshop/asset-cards",
      expect.objectContaining({
        signal,
        headers: { "X-FPL-Operation-ID": "op" },
        body: { kind: "character", title: "卡片", design: "", archived: false },
      }),
    );
  }
});

it("reconciles the same manual save after a lost reply without repeating completed file copies", async () => {
  const signal = editor.signal();
  io.put
    .mockRejectedValueOnce(new Error("lost"))
    .mockResolvedValueOnce({ ...card, revision: 8 });
  await expect(editor.save(selection, "token", signal)).rejects.toThrow("lost");
  expect(io.put).toHaveBeenCalledTimes(1);
  const next = await editor.save(selection, "token", signal);
  expect(next.revision).toBe(8);
  const saveId = (n: number) =>
    io.put.mock.calls[n][1].headers["X-FPL-Operation-ID"];
  expect(saveId(0)).toEqual(expect.any(String));
  expect(saveId(0)).toBe(saveId(1));
  expect(io.post).toHaveBeenCalledTimes(1);
  expect(io.put.mock.calls[1][1].body).toEqual(io.put.mock.calls[0][1].body);
  io.put
    .mockResolvedValueOnce({ ...card, id: "foreign", revision: 8 })
    .mockResolvedValueOnce({ ...card, revision: 7 });
  await expect(editor.save(selection, "token", signal)).rejects.toThrow(
    "保存回执",
  );
  await expect(
    editor.save(
      { ...selection, card: { ...card, title: "新草稿" } },
      "token",
      signal,
    ),
  ).rejects.toThrow("保存回执");
  expect(saveId(2)).not.toBe(saveId(3));
});
