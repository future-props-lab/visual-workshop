import { LoadingScene } from "@shared/ui/LoadingScene";
import { FileBrowserLocation } from "./FileBrowserLocation";
import { LoadingState } from "@shared/ui/LoadingState";
import { TransferFeedback } from "@shared/ui/TransferFeedback";
import { FileEmptyState } from "./FileEmptyState";
import { AssetBrowserEditorDialog } from "./AssetBrowserEditorDialog";
import { useDrawerFocus, CustomSelect } from "@fpl/controls";
import { createPortal } from "react-dom";
import {
  AlertCircle,
  CheckCircle2,
  Download,
  Folder,
  FolderOpen,
  FolderPlus,
  Grid2X2,
  List,
  Plus,
  Search,
  Upload,
  X,
} from "lucide-react";
import {
  ACCEPT,
  AssetPreview,
  AssetPreviewDialog,
  ItemActionMenu,
  KIND_OPTIONS,
  SORT_OPTIONS,
  extensionLabel,
  fileDisplayName,
  kindLabel,
  relativeUpdatedAt,
  uploadStatusLabel,
} from "@features/files/AssetBrowserParts";
import { formatFileSize } from "@shared/lib/fileSize";
import {
  type AssetBrowserProps,
  useAssetBrowserController,
} from "@features/files/useAssetBrowserController";
import "@features/files/files.css";

export function AssetBrowser(props: AssetBrowserProps) {
  const {
    browseProjectId,
    onBrowseProjectIdChange,
    sourceProjects = [],
  } = props;
  const {
    transferProgress,
    importFileToProject,
    fileInput,
    dialogTitleId,
    setFolderId,
    query,
    setQuery,
    kind,
    setKind,
    sort,
    setSort,
    view,
    notice,
    setNotice,
    uploads,
    setUploads,
    openMenu,
    setOpenMenu,
    previewFile,
    setPreviewFile,
    editor,
    editorError,
    foldersLoading,
    filesLoading,
    foldersFailed,
    filesFailed,
    act,
    upload,
    canManage,
    showImport,
    browseAllCross,
    sourceReady,
    files,
    childFolders,
    path,
    completedUploads,
    moveTargetOptions,
    setView,
    openEditor,
    closeEditor,
    updateEditorName,
    updateEditorTarget,
    submitEditor,
    uploadFiles,
    downloadFile,
    showContent,
    noMatches,
    editorTitle,
    editorSubmitLabel,
    editorSubmitDisabled,
  } = useAssetBrowserController(props);
  const fileDialog = useDrawerFocus<HTMLDivElement>(
    closeEditor,
    !!editor,
    false,
  );
  const noSourceProjects = showImport && sourceProjects.length === 0;
  const sourceProjectOptions = [
    { value: "", label: "全部" },
    ...(sourceProjects ?? []).map((project) => ({
      value: project.id,
      label: project.title,
    })),
  ];
  const rootBreadcrumbLabel = showImport
    ? browseAllCross
      ? "全部项目"
      : "来源项目"
    : "项目素材";

  return (
    <section className="file-browser">
      <TransferFeedback progress={transferProgress} />

      <div className="file-browser-controls">
        <div className="file-browser-toolbar">
          <FileBrowserLocation
            rootLabel={rootBreadcrumbLabel}
            path={path}
            folderCount={childFolders.length}
            fileCount={files.length}
            loading={foldersLoading || filesLoading}
            onOpenFolder={setFolderId}
          />
          {canManage ? (
            <div className="file-primary-actions">
              <button
                type="button"
                onClick={() => openEditor({ kind: "create-folder", name: "" })}
              >
                <FolderPlus aria-hidden /> 新建文件夹
              </button>
            </div>
          ) : null}
        </div>
        <div className="file-browser-filters">
          <label>
            <Search aria-hidden />
            <input
              aria-label="搜索文件或文件夹"
              placeholder="搜索文件或文件夹"
              value={query}
              onChange={(event) => setQuery(event.target.value)}
            />
          </label>
          {showImport ? (
            <CustomSelect
              ariaLabel="来源项目"
              className="file-filter-select"
              value={browseProjectId ?? ""}
              disabled={noSourceProjects}
              onChange={(value) => onBrowseProjectIdChange?.(value)}
              options={
                noSourceProjects
                  ? [{ value: "", label: "暂无其他项目", disabled: true }]
                  : sourceProjectOptions
              }
            />
          ) : null}
          <CustomSelect
            ariaLabel="文件类型"
            className="file-filter-select"
            value={kind}
            options={KIND_OPTIONS}
            onChange={(value) => setKind(value as typeof kind)}
          />
          <CustomSelect
            ariaLabel="文件排序"
            className="file-filter-select file-sort-select"
            value={sort}
            options={SORT_OPTIONS}
            onChange={(value) => setSort(value as typeof sort)}
          />
          <div className="file-view-toggle" role="group" aria-label="文件视图">
            <button
              type="button"
              aria-label="卡片视图"
              aria-pressed={view === "grid"}
              className={view === "grid" ? "active" : ""}
              onClick={() => setView("grid")}
            >
              <Grid2X2 aria-hidden />
            </button>
            <button
              type="button"
              aria-label="列表视图"
              aria-pressed={view === "list"}
              className={view === "list" ? "active" : ""}
              onClick={() => setView("list")}
            >
              <List aria-hidden />
            </button>
          </div>
        </div>
      </div>
      {canManage ? (
        <input
          ref={fileInput}
          hidden
          multiple
          type="file"
          accept={ACCEPT}
          aria-label="选择要上传的文件"
          disabled={upload.isPending}
          onChange={(event) => {
            uploadFiles(event.target.files);
            event.target.value = "";
          }}
        />
      ) : null}
      {notice ? (
        <div className="file-notice" role="status">
          <span>{notice}</span>
          <button
            type="button"
            aria-label="关闭提示"
            onClick={() => setNotice("")}
          >
            <X aria-hidden />
          </button>
        </div>
      ) : null}
      {uploads.length ? (
        <section
          className="file-upload-feedback"
          aria-label="上传状态"
          aria-live="polite"
        >
          <header>
            <div>
              <strong>
                {upload.isPending
                  ? `正在上传 ${Math.min(completedUploads + 1, uploads.length)}/${uploads.length}`
                  : "失败详情"}
              </strong>
              <span>
                {upload.isPending
                  ? "支持图片、视频、音频、PDF、Office、文本、CSV、JSON 与 ZIP，可一次选择多个"
                  : "请检查失败原因后重新上传"}
              </span>
            </div>
            {!upload.isPending ? (
              <button
                type="button"
                aria-label="关闭上传状态"
                onClick={() => setUploads([])}
              >
                <X aria-hidden />
              </button>
            ) : null}
          </header>
          <div className="file-upload-list">
            {uploads.map((item) => (
              <div
                className={`file-upload-item ${item.status}`}
                key={item.id}
                role={item.status === "error" ? "alert" : undefined}
              >
                {item.status === "uploading" || item.status === "queued" ? (
                  <LoadingScene />
                ) : item.status === "success" ? (
                  <CheckCircle2 aria-hidden />
                ) : (
                  <AlertCircle aria-hidden />
                )}
                <span>
                  <strong title={item.name}>{item.name}</strong>
                  <small>{item.error ?? uploadStatusLabel(item.status)}</small>
                </span>
              </div>
            ))}
          </div>
        </section>
      ) : null}
      {noSourceProjects || !sourceReady ? (
        <FileEmptyState
          label={noSourceProjects ? "暂无其他可导入的项目" : "所选项目已不可用"}
        />
      ) : foldersLoading || filesLoading ? (
        <LoadingState
          label="正在读取文件…"
          variant="region"
          className="file-empty"
        />
      ) : foldersFailed || filesFailed ? (
        <div className="file-empty">文件暂时无法读取，请稍后重试。</div>
      ) : showContent ? (
        <div className={`file-items ${view}`}>
          {canManage ? (
            <article className="file-upload-card">
              <button
                type="button"
                className="file-upload-card-main"
                disabled={upload.isPending}
                onClick={() => fileInput.current?.click()}
              >
                <span className="file-upload-card-icon">
                  {upload.isPending ? <LoadingScene /> : <Upload aria-hidden />}
                </span>
                <span className="file-upload-card-copy">
                  <strong>
                    {upload.isPending
                      ? `正在上传 ${completedUploads}/${uploads.length}`
                      : "上传文件"}
                  </strong>
                  <small>
                    图片、视频、音频、PDF、Office、文本、CSV、JSON 与 ZIP
                  </small>
                </span>
                <span className="file-upload-card-action">
                  <Plus aria-hidden /> 可多选
                </span>
              </button>
            </article>
          ) : null}
          <div className="file-folder-collection">
            {childFolders.map((folder) => {
              const menuKey = `folder-${folder.id}`;
              return (
                <article className="file-folder-item" key={folder.id}>
                  <button
                    type="button"
                    className="file-item-main"
                    onClick={() => setFolderId(folder.id)}
                  >
                    <span className="file-item-preview folder">
                      <Folder aria-hidden />
                    </span>
                    <span className="file-item-copy">
                      <strong title={folder.name}>{folder.name}</strong>
                      <small>文件夹</small>
                    </span>
                  </button>
                  <div className="file-item-footer">
                    <time dateTime={folder.updated_at}>
                      {relativeUpdatedAt(folder.updated_at)}
                    </time>
                    <span className="file-open-label">
                      打开 <FolderOpen aria-hidden />
                    </span>
                  </div>
                  {canManage ? (
                    <ItemActionMenu
                      id={`file-menu-${menuKey}`}
                      label={folder.name}
                      open={openMenu === menuKey}
                      deleteLabel="删除"
                      onToggle={() =>
                        setOpenMenu((current) =>
                          current === menuKey ? undefined : menuKey,
                        )
                      }
                      onClose={() => setOpenMenu(undefined)}
                      onRename={() =>
                        openEditor({
                          kind: "rename-folder",
                          folder,
                          name: folder.name,
                        })
                      }
                      onMove={() =>
                        openEditor({
                          kind: "move-folder",
                          folder,
                          target: folder.parent_id ?? "root",
                        })
                      }
                      onDelete={() =>
                        openEditor({ kind: "delete-folder", folder })
                      }
                    />
                  ) : null}
                </article>
              );
            })}
          </div>
          <div className="file-asset-collection">
            {files.map((file) => {
              const itemKey = `${file.reference_id ?? "asset"}-${file.id}`;
              const menuKey = `file-${itemKey}`;
              const displayName = fileDisplayName(file);
              return (
                <article className="file-asset-item" key={itemKey}>
                  <button
                    type="button"
                    className="file-item-main"
                    aria-label={`预览 ${displayName}`}
                    title={`预览 ${displayName}`}
                    onClick={() => setPreviewFile(file)}
                  >
                    <span className={`file-item-preview ${file.media_kind}`}>
                      <AssetPreview file={file} compact={view === "list"} />
                    </span>
                    <span className="file-item-copy">
                      <strong title={displayName}>{displayName}</strong>
                      <span className="file-item-tags">
                        <small>{kindLabel(file.media_kind)}</small>
                        <small>{extensionLabel(file)}</small>
                        {file.is_reference ? <small>来自文件管理</small> : null}
                      </span>
                      <small className="file-item-size">
                        {formatFileSize(file.byte_size)}
                      </small>
                    </span>
                  </button>
                  <div className="file-item-footer">
                    <time dateTime={file.updated_at}>
                      {relativeUpdatedAt(file.updated_at)}
                    </time>
                    {showImport ? (
                      <button
                        type="button"
                        className="file-item-primary-action"
                        disabled={act.isPending}
                        onClick={() => importFileToProject(file)}
                      >
                        <Plus aria-hidden /> 导入
                      </button>
                    ) : (
                      <button
                        type="button"
                        className="file-item-primary-action"
                        onClick={() => void downloadFile(file)}
                      >
                        <Download aria-hidden /> 下载
                      </button>
                    )}
                  </div>
                  {canManage ? (
                    <ItemActionMenu
                      id={`file-menu-${menuKey}`}
                      label={fileDisplayName(file)}
                      open={openMenu === menuKey}
                      deleteLabel={file.is_reference ? "移除引用" : "删除"}
                      onToggle={() =>
                        setOpenMenu((current) =>
                          current === menuKey ? undefined : menuKey,
                        )
                      }
                      onClose={() => setOpenMenu(undefined)}
                      onDownload={() => {
                        setOpenMenu(undefined);
                        void downloadFile(file);
                      }}
                      onRename={() =>
                        openEditor({
                          kind: "rename-file",
                          file,
                          name: fileDisplayName(file),
                        })
                      }
                      onMove={() =>
                        openEditor({
                          kind: "move-file",
                          file,
                          target: file.folder_id ?? "root",
                        })
                      }
                      onDelete={() => openEditor({ kind: "delete-file", file })}
                    />
                  ) : null}
                </article>
              );
            })}
          </div>
          {noMatches ? (
            <div className="file-results-empty">
              <Search aria-hidden />
              <strong>没有找到匹配的内容</strong>
              <span>换个关键词或文件类型试试。</span>
            </div>
          ) : null}
        </div>
      ) : (
        <FileEmptyState
          label={
            noMatches ? "没有找到可导入的文件" : "暂无其他项目可导入的文件"
          }
        />
      )}
      {act.isPending ? (
        <LoadingState
          label="正在处理…"
          variant="region"
          className="file-busy"
        />
      ) : null}
      {previewFile
        ? createPortal(
            <AssetPreviewDialog
              file={previewFile}
              onClose={() => setPreviewFile(undefined)}
            />,
            document.body,
          )
        : null}
      {editor ? (
        <AssetBrowserEditorDialog
          dialogRef={fileDialog}
          dialogTitleId={dialogTitleId}
          editor={editor}
          editorTitle={editorTitle}
          editorError={editorError}
          editorSubmitLabel={editorSubmitLabel}
          editorSubmitDisabled={editorSubmitDisabled}
          pending={act.isPending}
          moveTargetOptions={moveTargetOptions}
          onClose={closeEditor}
          onSubmit={submitEditor}
          onUpdateName={updateEditorName}
          onUpdateTarget={updateEditorTarget}
        />
      ) : null}
    </section>
  );
}
