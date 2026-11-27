import {
  browserFile,
  browserJson,
  createFileBrowserAdapter,
  referencedBrowserFiles,
  type FileBrowserItem,
  type FileBrowserPage,
} from "@fpl/core-ui/files";
import { requestApi } from "@platform/api/client";
type Row = Record<string, unknown>;
const read = <T>(path: string, signal?: AbortSignal) =>
  browserJson<T>(requestApi, path, { signal });
const write = (
  path: string,
  method: string,
  body?: unknown,
  signal?: AbortSignal,
) =>
  browserJson(requestApi, path, {
    method,
    signal,
    ...(body
      ? {
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(body),
        }
      : {}),
  });
const projects = async (signal?: AbortSignal) =>
  (
    await read<{ items: Array<{ id: string; title?: string; name?: string }> }>(
      "/v1/app/file-projects",
      signal,
    )
  ).items.map((p) => ({ id: p.id, title: p.title || p.name || p.id }));
export const fileBrowser = createFileBrowserAdapter({
  id: "visual-workshop",
  request: requestApi,
  projects,
  projectFiles: {
    async browse(projectId, signal): Promise<FileBrowserPage> {
      const folders = (
        await read<{ items: Row[] }>(
          "/v1/file-folders?project_id=" + encodeURIComponent(projectId),
          signal,
        )
      ).items;
      const items: FileBrowserItem[] = folders.map((row) => ({
        ...browserFile(row, "project", projectId),
        type: "folder",
        name: String(row.name),
        parentId: row.parent_id ? String(row.parent_id) : null,
        canRename: false,
        canMove: false,
        canRemove: false,
      }));
      for (const folder of [
        undefined,
        ...folders.map((row) => String(row.id)),
      ]) {
        const params = new URLSearchParams({
          project_id: projectId,
          include_svg: "true",
        });
        if (folder) params.set("folder_id", folder);
        const result = await read<{ items: Row[] }>(
          "/v1/files?" + params,
          signal,
        );
        items.push(
          ...result.items.map((row) => ({
            ...browserFile(row, "project", projectId),
            key: `project:${projectId}:${row.reference_id || row.id}`,
            canRename: !row.is_reference,
            canMove: false,
            canRemove: !row.is_reference,
          })),
        );
      }
      return { items, breadcrumbs: [] };
    },
    async upload(projectId, file, signal) {
      const body = new FormData();
      body.set("upload", file);
      body.set("project_id", projectId);
      return browserJson(requestApi, "/v1/files", {
        method: "POST",
        body,
        signal,
      });
    },
    rename: (item, name) =>
      write(`/v1/files/${encodeURIComponent(item.id)}`, "PATCH", {
        display_name: name,
        expected_revision: item.revision,
      }),
    remove: (item) =>
      write(
        `/v1/files/${encodeURIComponent(item.id)}?expected_revision=${item.revision}`,
        "DELETE",
      ),
  },
});
