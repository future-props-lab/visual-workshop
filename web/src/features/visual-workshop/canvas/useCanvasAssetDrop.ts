import { useCallback, useRef, type DragEvent } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { apiErrorMessage } from "@platform/api/errors";
import {
  useProjectAssetImport,
  type ManagedFile,
  invalidateFileScope,
} from "@features/files";
import type { VisualCanvasNode } from "@features/visual-workshop/api";
import { isCanvasAssetDrag, readCanvasAssetDragData } from "./canvasAssetDrag";
import type { CanvasUploadNotice } from "./useCanvasUpload";

export function useCanvasAssetDrop({
  projectId,
  screenToWorld,
  createMediaNodeFromAsset,
  setUploadNotice,
}: {
  projectId: string;
  screenToWorld: (clientX: number, clientY: number) => { x: number; y: number };
  createMediaNodeFromAsset: (
    asset: {
      id: string;
      media_kind: "image" | "video" | "audio";
      display_name: string;
    },
    position: { x: number; y: number },
  ) => VisualCanvasNode;
  setUploadNotice: (notice: CanvasUploadNotice | null) => void;
}) {
  const client = useQueryClient();
  const dropping = useRef(false);

  const onAssetDragOver = useCallback((event: DragEvent<HTMLElement>) => {
    if (!isCanvasAssetDrag(event.dataTransfer)) return;
    event.preventDefault();
    event.dataTransfer.dropEffect = "copy";
  }, []);

  const imports = useProjectAssetImport(projectId);

  const onAssetDrop = useCallback(
    async (event: DragEvent<HTMLElement>) => {
      if (!isCanvasAssetDrag(event.dataTransfer)) return;
      event.preventDefault();
      event.stopPropagation();
      const payload = readCanvasAssetDragData(event.dataTransfer);
      if (!payload) return;
      if (dropping.current) return;
      dropping.current = true;
      const position = screenToWorld(event.clientX, event.clientY);
      const needsImport = payload.importMode !== "none";
      if (needsImport) {
        setUploadNotice({
          tone: "pending",
          message: "正在导入并添加到画布…",
        });
      }
      let signal: AbortSignal | undefined;
      try {
        signal = imports.signal();
        const attach = async (file?: ManagedFile) => {
          if (file && file.media_kind !== payload.mediaKind)
            throw new Error("素材类型已变化，请重新选择。");
          await invalidateFileScope(client, projectId);
          signal?.throwIfAborted();
          createMediaNodeFromAsset(
            {
              id: file?.id ?? payload.assetId,
              media_kind: payload.mediaKind,
              display_name: file?.display_name || payload.displayName,
            },
            position,
          );
        };
        if (payload.importMode === "none") {
          await attach();
        } else {
          const sourceProjectId = payload.sourceProjectId;
          if (payload.importMode === "cross-project" && !sourceProjectId)
            throw new Error("无法确定跨项目素材的来源项目");
          const assetIds = [payload.assetId];
          await imports.run(
            payload.importMode === "library"
              ? { sourceScope: "library", assetIds }
              : {
                  sourceScope: "project",
                  sourceProjectId: sourceProjectId!,
                  assetIds,
                },
            ([file]) => attach(file),
          );
        }
        signal.throwIfAborted();
        setUploadNotice({
          tone: "success",
          message: needsImport ? "已导入并添加到画布" : "已添加到画布",
        });
      } catch (error) {
        if (signal?.aborted) return;
        setUploadNotice({
          tone: "error",
          message: apiErrorMessage(error, "添加到画布失败，请稍后重试。"),
        });
      } finally {
        dropping.current = false;
      }
    },
    [
      client,
      createMediaNodeFromAsset,
      imports,
      projectId,
      screenToWorld,
      setUploadNotice,
    ],
  );

  return { onAssetDragOver, onAssetDrop };
}
