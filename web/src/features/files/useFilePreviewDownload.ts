import { useLayoutEffect, useRef, useState } from "react";
import { requestApi } from "@platform/api/client";
import { apiErrorMessage } from "@platform/api/errors";
import type { ManagedFile } from "./api";
import { fileDownloadName } from "./fileNames";

async function downloadOriginal(file: ManagedFile, signal: AbortSignal) {
  const response = await requestApi(
    `/v1/files/${encodeURIComponent(file.id)}/download`,
    { signal },
  );
  signal.throwIfAborted();
  if (!response.ok || response.status !== 200) {
    await response.body?.cancel();
    throw new Error("未能读取完整文件，请重试。");
  }
  const revision = response.headers.get("X-Fpl-File-Revision");
  const kind = response.headers.get("X-Fpl-File-Kind");
  // Reference revisions track the alias, not the version of the original.
  if (
    (!file.is_reference &&
      revision !== null &&
      revision !== String(file.revision)) ||
    (kind !== null && kind !== file.media_kind)
  ) {
    await response.body?.cancel();
    throw new Error("文件版本或类型已变化，请刷新列表。");
  }
  const blob = await response.blob();
  signal.throwIfAborted();
  if (blob.size !== file.byte_size)
    throw new Error("文件大小与列表不符，请刷新后再下载。");
  const url = URL.createObjectURL(blob);
  try {
    const anchor = document.createElement("a");
    anchor.href = url;
    anchor.download = fileDownloadName(file);
    anchor.click();
  } finally {
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
}

export function useFilePreviewDownload(
  file: ManagedFile,
  denied: boolean,
  delegate?: () => void | Promise<void>,
) {
  const active = useRef<AbortController | null>(null);
  const [message, setMessage] = useState("");
  const [pending, setPending] = useState(false);
  useLayoutEffect(() => () => active.current?.abort(), []);
  useLayoutEffect(() => {
    if (!denied) return;
    active.current?.abort();
    active.current = null;
    setPending(false);
    setMessage("");
  }, [denied]);
  const download = async () => {
    if (active.current || denied) return;
    const controller = new AbortController();
    active.current = controller;
    setPending(true);
    setMessage("正在下载…");
    try {
      if (delegate) await delegate();
      else await downloadOriginal(file, controller.signal);
      if (!controller.signal.aborted)
        setMessage(delegate ? "" : "已交给浏览器下载。");
    } catch (error) {
      if (!controller.signal.aborted)
        setMessage(apiErrorMessage(error, "下载失败，请重试。"));
    } finally {
      if (active.current === controller) {
        active.current = null;
        if (!controller.signal.aborted) setPending(false);
      }
    }
  };
  return { message, pending, download };
}
