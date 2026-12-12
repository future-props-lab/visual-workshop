import { useCallback, useLayoutEffect, useRef, useState } from "react";
import { useTransferProgress } from "@fpl/transfer/react";
import {
  useAccountId,
  useAccountPermission,
} from "@platform/auth/AccountAccess";
import { getMe } from "@features/accounts/api";
import { uploadManagedFile } from "@features/files";
import type { VisualCanvasFrameExport } from "./VisualCanvasFrameExportDialog";
import type { useVisualCanvasController } from "./useVisualCanvasController";

type Target = VisualCanvasFrameExport & {
  owner: string;
  projectId: string;
  source: string;
  assetId: string | undefined;
};

function sourceUrl(video: HTMLVideoElement) {
  return video.src || video.currentSrc;
}

function videoAsset(node: VisualCanvasFrameExport["node"]) {
  return node.asset_id ?? node.generation_draft?.video_asset_ids?.[0];
}

// Uploading an asset and attaching it to the canvas are separate writes.
// A completed upload never grants permission to edit a replacement node.
export function useCanvasFrameExport({
  projectId,
  readCanvas,
  addCapturedFrameNode,
}: Pick<
  ReturnType<typeof useVisualCanvasController>,
  "projectId" | "readCanvas" | "addCapturedFrameNode"
>) {
  const owner = useAccountId();
  const writable = useAccountPermission("content.write");
  const { run, progress } = useTransferProgress();
  const [target, setTarget] = useState<Target>();
  const active = useRef<Target | undefined>(undefined);

  const close = useCallback(() => {
    active.current = undefined;
    setTarget(undefined);
  }, []);
  useLayoutEffect(() => {
    close();
    return () => {
      active.current = undefined;
    };
  }, [owner, projectId, writable, close]);

  const videoChanged = useCallback(
    (id: string, video: HTMLVideoElement | null) => {
      const current = active.current;
      if (
        current?.node.id === id &&
        (current.video !== video || current.source !== sourceUrl(current.video))
      )
        close();
    },
    [close],
  );

  function open(node: Target["node"], video: HTMLVideoElement) {
    if (!owner || !writable) return;
    video.pause();
    const next = {
      owner,
      projectId,
      node,
      video,
      capturedAt: video.currentTime,
      source: sourceUrl(video),
      assetId: videoAsset(node),
    };
    active.current = next;
    setTarget(next);
  }

  function checkSource(frame: Target) {
    if (active.current !== frame || sourceUrl(frame.video) !== frame.source) {
      throw new Error("导出来源已失效，未向画布添加节点。");
    }
    const node = readCanvas().nodes.find((item) => item.id === frame.node.id);
    // Position and title can change while the file uploads.
    if (node?.kind !== "video" || videoAsset(node) !== frame.assetId) {
      throw new Error("源视频已删除或替换，未向画布添加节点。");
    }
  }

  async function save(file: File) {
    if (!target) throw new Error("导出来源已失效。");
    checkSource(target);
    const asset = await run((onProgress) =>
      uploadManagedFile(file, projectId, undefined, undefined, { onProgress }),
    );
    checkSource(target);
    // The file upload checks its own receipt. Revalidate the separate canvas write.
    const account = await getMe();
    if (
      account.user.id !== target.owner ||
      !account.permission_keys?.includes("content.write")
    )
      throw new Error("账号或写入权限已变化，已上传的图片未加入画布。");
    checkSource(target);
    await addCapturedFrameNode(target.node.id, asset);
  }

  return { target, open, close, save, videoChanged, progress, writable };
}
