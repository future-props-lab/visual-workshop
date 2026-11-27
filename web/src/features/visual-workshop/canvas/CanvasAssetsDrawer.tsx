import {
  ProductFilePicker,
  readLibraryFile,
} from "@shared/ui/LibraryAttachmentPicker";
import type { DragEvent } from "react";
import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { ArrowUpRight, Grid2X2, List, X } from "lucide-react";
import { AssetBrowser, type AssetViewMode } from "@features/files";
import type { ManagedFile } from "@features/files";
import { importManagedFiles } from "@features/files";
import { getVisualWorkshopProjects } from "@features/visual-workshop/api";
import { visualWorkshopQueryKeys } from "@features/visual-workshop/queryKeys";
import { visualWorkshopPath } from "../paths";
import {
  isCanvasMediaKind,
  setCanvasAssetDragData,
  type CanvasAssetImportMode,
} from "./canvasAssetDrag";

export type CanvasAssetTab = "project" | "cross" | "library";

function assetDragStartHandler(
  importMode: CanvasAssetImportMode,
  browseProjectId?: string,
) {
  return (event: DragEvent<HTMLElement>, file: ManagedFile) => {
    if (!isCanvasMediaKind(file.media_kind)) {
      event.preventDefault();
      return;
    }
    const sourceProjectId =
      importMode === "cross-project"
        ? browseProjectId || file.project_id || undefined
        : undefined;
    if (importMode === "cross-project" && !sourceProjectId) {
      event.preventDefault();
      return;
    }
    setCanvasAssetDragData(event.dataTransfer, {
      assetId: file.id,
      mediaKind: file.media_kind,
      displayName: file.display_name,
      importMode,
      sourceProjectId,
    });
  };
}

export function CanvasAssetsDrawer({
  projectId,
  onChooseAttachment,
  attachmentDisabled,
  assetTab,
  onAssetTabChange,
  assetView,
  onAssetViewChange,
  onClose,
}: {
  projectId: string;
  onChooseAttachment?: (file: File) => Promise<unknown>;
  attachmentDisabled?: boolean;
  assetTab: CanvasAssetTab;
  onAssetTabChange: (tab: CanvasAssetTab) => void;
  assetView: AssetViewMode;
  onAssetViewChange: (view: AssetViewMode) => void;
  onClose: () => void;
}) {
  const [crossSourceProjectId, setCrossSourceProjectId] = useState("");
  const mediaSourceProjects = useQuery({
    queryKey: visualWorkshopQueryKeys.projectsForMediaSource,
    queryFn: getVisualWorkshopProjects,
    enabled: assetTab === "cross" || assetTab === "library",
  });
  const sourceProjects = useMemo(
    () =>
      mediaSourceProjects.data?.items.filter(
        (project) => project.id !== projectId,
      ) ?? [],
    [mediaSourceProjects.data, projectId],
  );
  const projectDragStart = useMemo(() => assetDragStartHandler("none"), []);
  const crossDragStart = useMemo(
    () => assetDragStartHandler("cross-project", crossSourceProjectId),
    [crossSourceProjectId],
  );
  const libraryDragStart = useMemo(() => assetDragStartHandler("library"), []);

  return (
    <aside className="canvas-assets-drawer" aria-label="项目素材库">
      <header>
        <div className="canvas-assets-title">
          <strong>素材库</strong>
        </div>
        <div className="canvas-assets-header-actions">
          {onChooseAttachment && (
            <ProductFilePicker
              label="从文件库选用"
              projectId={projectId}
              accept="image/*,audio/*,video/*"
              disabled={attachmentDisabled}
              multiple
              onSelect={async (items, signal) => {
                for (const item of items) {
                  signal.throwIfAborted();
                  if (item.source === "core")
                    await onChooseAttachment(
                      await readLibraryFile(item, signal),
                    );
                  else if (
                    item.source === "project" &&
                    item.projectId !== projectId
                  )
                    await importManagedFiles(projectId, {
                      sourceScope: "project",
                      sourceProjectId: item.projectId!,
                      assetIds: [item.id],
                    });
                  else if (item.source === "application")
                    await importManagedFiles(projectId, {
                      sourceScope: "library",
                      assetIds: [item.id],
                    });
                }
                signal.throwIfAborted();
                onAssetTabChange("project");
              }}
            />
          )}
          <a
            className="canvas-assets-manage"
            href={visualWorkshopPath("visual-workshop-assets", projectId)}
            target="_blank"
            rel="noopener"
          >
            管理素材与设定
            <ArrowUpRight size={13} aria-hidden />
          </a>
          <div className="file-view-toggle" role="group" aria-label="文件视图">
            <button
              type="button"
              aria-label="卡片视图"
              aria-pressed={assetView === "grid"}
              className={assetView === "grid" ? "active" : ""}
              onClick={() => onAssetViewChange("grid")}
            >
              <Grid2X2 aria-hidden />
            </button>
            <button
              type="button"
              aria-label="列表视图"
              aria-pressed={assetView === "list"}
              className={assetView === "list" ? "active" : ""}
              onClick={() => onAssetViewChange("list")}
            >
              <List aria-hidden />
            </button>
          </div>
          <button
            className="canvas-assets-close"
            aria-label="关闭素材库"
            onClick={onClose}
          >
            <X aria-hidden />
          </button>
        </div>
      </header>
      <nav className="canvas-assets-tabs" role="tablist">
        <button
          className={assetTab === "project" ? "active" : ""}
          role="tab"
          aria-selected={assetTab === "project"}
          onClick={() => onAssetTabChange("project")}
        >
          本项目
        </button>
        <button
          className={assetTab === "cross" ? "active" : ""}
          role="tab"
          aria-selected={assetTab === "cross"}
          onClick={() => onAssetTabChange("cross")}
        >
          跨项目
        </button>
        <button
          className={assetTab === "library" ? "active" : ""}
          role="tab"
          aria-selected={assetTab === "library"}
          onClick={() => onAssetTabChange("library")}
        >
          总文件
        </button>
      </nav>
      {assetTab === "project" ? (
        <AssetBrowser
          compact
          projectId={projectId}
          viewMode={assetView}
          onViewModeChange={onAssetViewChange}
          onAssetDragStart={projectDragStart}
        />
      ) : assetTab === "cross" ? (
        <AssetBrowser
          compact
          importSource="cross-project"
          projectId={projectId}
          browseProjectId={crossSourceProjectId || undefined}
          onBrowseProjectIdChange={setCrossSourceProjectId}
          sourceProjects={sourceProjects}
          sourceProjectsLoading={mediaSourceProjects.isLoading}
          viewMode={assetView}
          onViewModeChange={onAssetViewChange}
          onImported={() => onAssetTabChange("project")}
          onAssetDragStart={crossDragStart}
        />
      ) : (
        <AssetBrowser
          compact
          importSource="library"
          projectId={projectId}
          sourceProjects={sourceProjects}
          sourceProjectsLoading={mediaSourceProjects.isLoading}
          viewMode={assetView}
          onViewModeChange={onAssetViewChange}
          onImported={() => onAssetTabChange("project")}
          onAssetDragStart={libraryDragStart}
        />
      )}
    </aside>
  );
}
