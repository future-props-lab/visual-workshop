import { LoadingState } from "@shared/ui/LoadingState";
import { Trash2, X } from "lucide-react";
import { CustomSelect, useDrawerFocus, type SelectOption } from "@fpl/controls";
import { useId, useMemo, useState, type FormEvent } from "react";
import { editorAction, type FileEditor } from "./fileEditor";
import { fileDisplayName } from "./fileNames";
import { folderOptionLabel, isFolderWithin } from "./folderPaths";
import type { ManagedFolder } from "./api";

export function AssetBrowserEditorDialog({
  initial,
  projectId,
  folderId,
  folders,
  editorError,
  pending,
  onClose,
  onConfirm,
}: {
  initial: FileEditor;
  projectId: string;
  folderId?: string;
  folders: ManagedFolder[];
  editorError: string;
  pending: boolean;
  onClose: () => void;
  onConfirm: (operation: () => Promise<unknown>) => void;
}) {
  const [editor, setEditor] = useState(initial);
  const dialogRef = useDrawerFocus<HTMLDivElement>(onClose, true, false);
  const dialogTitleId = useId();
  const moveTargetOptions = useMemo<SelectOption[]>(() => {
    if (editor.kind !== "move-folder" && editor.kind !== "move-file") return [];
    const available =
      editor.kind === "move-folder"
        ? folders.filter(
            (folder) => !isFolderWithin(folder, editor.folder.id, folders),
          )
        : folders;
    return [
      { value: "root", label: "根目录" },
      ...available.map((folder) => ({
        value: folder.id,
        label: folderOptionLabel(folder, folders),
      })),
    ];
  }, [editor, folders]);

  const {
    title: editorTitle,
    label: editorSubmitLabel,
    run,
  } = editorAction(editor, projectId, folderId);
  const editorSubmitDisabled =
    !run ||
    ("target" in editor &&
      !moveTargetOptions.some((option) => option.value === editor.target));
  const onSubmit = (event?: FormEvent) => {
    event?.preventDefault();
    if (!pending && !editorSubmitDisabled && run) onConfirm(run);
  };
  return (
    <div
      className="file-dialog-backdrop"
      role="presentation"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onClose();
      }}
    >
      <div
        ref={dialogRef}
        className="file-dialog"
        role="dialog"
        aria-modal="true"
        aria-labelledby={dialogTitleId}
      >
        <header>
          <div>
            <span>文件操作</span>
            <h2 id={dialogTitleId}>{editorTitle}</h2>
          </div>
          <button
            type="button"
            aria-label={`关闭${editorTitle}`}
            disabled={pending}
            onClick={onClose}
          >
            <X aria-hidden />
          </button>
        </header>
        {editor.kind === "create-folder" ||
        editor.kind === "rename-folder" ||
        editor.kind === "rename-file" ? (
          <form onSubmit={onSubmit}>
            <label>
              <span>
                {editor.kind === "create-folder" ? "文件夹名称" : "新名称"}
              </span>
              <input
                autoFocus
                required
                maxLength={120}
                value={editor.name}
                onChange={(event) =>
                  setEditor({ ...editor, name: event.target.value })
                }
                placeholder="请输入名称"
              />
            </label>
            {editorError ? (
              <p className="file-dialog-error">{editorError}</p>
            ) : null}
            <div className="file-dialog-actions">
              <button type="button" disabled={pending} onClick={onClose}>
                取消
              </button>
              <button
                className="primary"
                disabled={pending || editorSubmitDisabled}
              >
                {pending ? (
                  <LoadingState variant="inline" label="处理中…" />
                ) : (
                  editorSubmitLabel
                )}
              </button>
            </div>
          </form>
        ) : editor.kind === "move-folder" || editor.kind === "move-file" ? (
          <form onSubmit={onSubmit}>
            <label>
              <span>目标文件夹</span>
              <CustomSelect
                ariaLabel="目标文件夹"
                className="file-move-select"
                value={editor.target}
                options={moveTargetOptions}
                disabled={pending}
                onChange={(target) => setEditor({ ...editor, target })}
              />
            </label>
            <small>移动后可通过上方路径继续访问该内容。</small>
            {editorError ? (
              <p className="file-dialog-error">{editorError}</p>
            ) : null}
            <div className="file-dialog-actions">
              <button type="button" disabled={pending} onClick={onClose}>
                取消
              </button>
              <button
                className="primary"
                disabled={pending || editorSubmitDisabled}
              >
                {pending ? (
                  <LoadingState variant="inline" label="处理中…" />
                ) : (
                  editorSubmitLabel
                )}
              </button>
            </div>
          </form>
        ) : (
          <div className="file-delete-dialog">
            <div className="file-delete-icon">
              <Trash2 aria-hidden />
            </div>
            <p>
              {editor.kind === "delete-folder"
                ? `删除“${editor.folder.name}”及其中全部文件和子文件夹后将无法恢复。`
                : editor.file.is_reference
                  ? "只会从当前项目移除引用，文件管理中的源文件不会受到影响。"
                  : `删除“${fileDisplayName(editor.file)}”后将无法恢复。`}
            </p>
            {editorError ? (
              <p className="file-dialog-error">{editorError}</p>
            ) : null}
            <div className="file-dialog-actions">
              <button type="button" disabled={pending} onClick={onClose}>
                取消
              </button>
              <button
                type="button"
                className="danger"
                disabled={pending}
                onClick={() => onSubmit()}
              >
                {!pending && <Trash2 aria-hidden />}
                {pending ? (
                  <LoadingState variant="inline" label="处理中…" />
                ) : (
                  editorSubmitLabel
                )}
              </button>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
