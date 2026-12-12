import {
  createFolder,
  deleteFolder,
  deleteManagedFile,
  patchFolder,
  patchManagedFile,
  type ManagedFile,
  type ManagedFolder,
} from "./api";
import { stripOriginalExtension } from "./fileNames";

export type FileEditor =
  | { kind: "create-folder"; name: string }
  | { kind: "rename-folder"; folder: ManagedFolder; name: string }
  | { kind: "rename-file"; file: ManagedFile; name: string }
  | { kind: "move-folder"; folder: ManagedFolder; target: string }
  | { kind: "move-file"; file: ManagedFile; target: string }
  | { kind: "delete-folder"; folder: ManagedFolder }
  | { kind: "delete-file"; file: ManagedFile };

type EditorAction = {
  title: string;
  label: string;
  run?: () => Promise<unknown>;
};

// An unavailable command disables confirmation and prevents keyboard submits.
export function editorAction(
  editor: FileEditor,
  projectId: string,
  folderId?: string,
): EditorAction {
  switch (editor.kind) {
    case "create-folder": {
      const name = editor.name.trim();
      return {
        title: "新建文件夹",
        label: "创建文件夹",
        run: name ? () => createFolder(name, projectId, folderId) : undefined,
      };
    }
    case "rename-folder": {
      const name = editor.name.trim();
      return {
        title: "重命名文件夹",
        label: "保存名称",
        run:
          name && name !== editor.folder.name
            ? () => patchFolder(editor.folder, { name })
            : undefined,
      };
    }
    case "rename-file": {
      const { file } = editor;
      const name = stripOriginalExtension(editor.name, file);
      return {
        title: "重命名文件",
        label: "保存名称",
        run:
          name && name !== stripOriginalExtension(file.display_name, file)
            ? () => patchManagedFile(projectId, file, { display_name: name })
            : undefined,
      };
    }
    case "move-folder": {
      const { folder, target } = editor;
      return {
        title: "移动文件夹",
        label: "确认移动",
        run:
          target === (folder.parent_id ?? "root")
            ? undefined
            : () =>
                patchFolder(
                  folder,
                  target === "root"
                    ? { move_to_root: true }
                    : { parent_id: target },
                ),
      };
    }
    case "move-file": {
      const { file, target } = editor;
      return {
        title: "移动文件",
        label: "确认移动",
        run:
          target === (file.folder_id ?? "root")
            ? undefined
            : () =>
                patchManagedFile(
                  projectId,
                  file,
                  target === "root"
                    ? { move_to_root: true }
                    : { folder_id: target },
                ),
      };
    }
    case "delete-folder":
      return {
        title: "删除文件夹",
        label: "确认删除",
        run: () => deleteFolder(editor.folder),
      };
    case "delete-file": {
      const link = editor.file.is_reference;
      return {
        title: link ? "移除文件引用" : "删除文件",
        label: link ? "移除引用" : "确认删除",
        run: () => deleteManagedFile(projectId, editor.file),
      };
    }
  }
}
