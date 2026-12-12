import {
  browserFile,
  createFileBrowserAdapter,
  type FileBrowserPage,
  type FileBrowserItem,
} from "@fpl/core-ui/files";
import { projectFileTarget, type ProjectFile } from "./api/projectFileTarget";
import { requestApi } from "@platform/api/client";

type Row = Record<string, unknown>;
export const fileBrowser = createFileBrowserAdapter({
  id: "visual-workshop",
  request: requestApi,
  projectFiles: ({ read, write, upload }) => ({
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
        const result = await read<{ items: ProjectFile[] }>(
          "/v1/files?" + params,
          signal,
        );
        items.push(
          ...result.items.map((row) => {
            const target = projectFileTarget(row, projectId);
            const original = !!target && "asset_id" in target;
            return {
              ...browserFile(row, "project", projectId),
              key: `project:${projectId}:${row.reference_id || row.id}`,
              canRename: original,
              canMove: false,
              canRemove: original,
            };
          }),
        );
      }
      return { items, breadcrumbs: [] };
    },
    upload: (projectId, file, signal) =>
      upload("/v1/files", file, signal, { project_id: projectId }),
    async rename(item, name) {
      if (!item.canRename) throw Error("请在项目内管理素材引用。");
      return write(`/v1/files/${encodeURIComponent(item.id)}`, "PATCH", {
        display_name: name,
        expected_revision: item.revision,
      });
    },
    async remove(item) {
      if (!item.canRemove) throw Error("请在项目内解除素材引用。");
      return write(
        `/v1/files/${encodeURIComponent(item.id)}?expected_revision=${item.revision}`,
        "DELETE",
      );
    },
  }),
});
