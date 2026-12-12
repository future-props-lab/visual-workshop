import { beforeEach, expect, it, vi } from "vitest";
import { editorAction } from "@features/files/fileEditor";
import type { ManagedFile, ManagedFolder } from "@features/files/api";

const writes = vi.hoisted(() => ({
  PATCH: vi.fn(),
  DELETE: vi.fn(),
  POST: vi.fn(),
}));
vi.mock("@platform/api/client", async (original) => ({
  ...(await original<object>()),
  api: writes,
  unwrap: (value: unknown) => value,
}));
const file = {
  id: "a",
  project_id: "p",
  folder_id: null,
  display_name: "分镜.png",
  original_filename: "original.png",
  revision: 7,
  source: "project",
  is_reference: false,
} as ManagedFile;
const folder = {
  id: "f",
  name: "图",
  parent_id: null,
  revision: 5,
} as ManagedFolder;
const link = {
  ...file,
  is_reference: true,
  source: "library",
  reference_id: "r",
} as ManagedFile;

beforeEach(() => vi.clearAllMocks());

it("does not issue redundant rename or move commands", () => {
  expect(
    editorAction({ kind: "rename-file", file, name: "  分镜.PNG " }, "p").run,
  ).toBeUndefined();
  expect(
    editorAction({ kind: "rename-folder", folder, name: "图 " }, "p").run,
  ).toBeUndefined();
  expect(
    editorAction({ kind: "move-folder", folder, target: "root" }, "p").run,
  ).toBeUndefined();
  expect(
    editorAction({ kind: "move-file", file, target: "root" }, "p").run,
  ).toBeUndefined();
});
it("preserves project, parent and revision for ordinary edits", async () => {
  await editorAction({ kind: "create-folder", name: " 新图 " }, "p", "parent")
    .run!();
  expect(writes.POST).toHaveBeenCalledWith("/v1/file-folders", {
    body: {
      name: "新图",
      scope: "project",
      project_id: "p",
      parent_id: "parent",
    },
  });
  await editorAction({ kind: "move-folder", folder, target: "folder2" }, "p")
    .run!();
  expect(writes.PATCH).toHaveBeenCalledWith("/v1/file-folders/{folder_id}", {
    params: { path: { folder_id: "f" } },
    body: { parent_id: "folder2", move_to_root: false, expected_revision: 5 },
  });
  await editorAction({ kind: "rename-file", file, name: "新分镜.PNG" }, "p")
    .run!();
  expect(writes.PATCH).toHaveBeenCalledWith("/v1/files/{asset_id}", {
    params: { path: { asset_id: "a" } },
    body: { display_name: "新分镜", move_to_root: false, expected_revision: 7 },
  });
  await editorAction({ kind: "delete-folder", folder }, "p").run!();
  expect(writes.DELETE).toHaveBeenCalledWith("/v1/file-folders/{folder_id}", {
    params: { path: { folder_id: "f" }, query: { expected_revision: 5 } },
  });
});
it("removes and moves the project reference, preserving its original", async () => {
  const path =
    "/v1/visual-workshop/projects/{project_id}/asset-references/{reference_id}";
  const target = { project_id: "p", reference_id: "r" };
  await editorAction({ kind: "move-file", file: link, target: "f" }, "p")
    .run!();
  expect(writes.PATCH).toHaveBeenCalledWith(path, {
    params: { path: target },
    body: { folder_id: "f", move_to_root: false, expected_revision: 7 },
  });
  const remove = editorAction({ kind: "delete-file", file: link }, "p");
  expect(remove.title).toBe("移除文件引用");
  await remove.run!();
  expect(writes.DELETE).toHaveBeenCalledWith(path, {
    params: { path: target, query: { expected_revision: 7 } },
  });
  await editorAction({ kind: "delete-file", file }, "p").run!();
  expect(writes.DELETE).toHaveBeenLastCalledWith("/v1/files/{asset_id}", {
    params: { path: { asset_id: "a" }, query: { expected_revision: 7 } },
  });
});
it.each([
  { reference_id: null },
  { project_id: null },
  { project_id: "other" },
  { reference_id: " " },
  { is_reference: false },
  { revision: -1 },
  { source: "project" as const },
])(
  "never falls back to the original for an inconsistent link %j",
  async (override) => {
    const invalid = { ...link, ...override };
    await expect(
      editorAction({ kind: "delete-file", file: invalid }, "p").run!(),
    ).rejects.toThrow(/引用/);
    await expect(
      editorAction({ kind: "rename-file", file: invalid, name: "改名" }, "p")
        .run!(),
    ).rejects.toThrow(/引用/);
    expect(writes.PATCH).not.toHaveBeenCalled();
    expect(writes.DELETE).not.toHaveBeenCalled();
  },
);
