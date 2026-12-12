import { useRef, useState } from "react";
import * as Dialog from "@radix-ui/react-dialog";
import { useAccountId } from "@platform/auth/AccountAccess";
import {
  ChevronLeft,
  ChevronRight,
  Download,
  X,
  ZoomIn,
  ZoomOut,
} from "lucide-react";

import { apiErrorMessage } from "@platform/api/errors";
import { ResponsiveImage } from "@shared/ui/ResponsiveImage";
import { LoadingState } from "@shared/ui/LoadingState";
import type { ManagedFile } from "./api";
import { useFilePreview } from "./useFilePreview";
import { useFilePreviewDownload } from "./useFilePreviewDownload";
import { FileMediaPlayer } from "./FileMediaPlayer";
import { previewIdentity } from "./filePreview";
import "./styles/file-content-preview.css";
import { fileDisplayName } from "./fileNames";

function PreviewContent({
  file,
  preview,
  downloading,
  onDownload,
}: {
  file: ManagedFile;
  preview: ReturnType<typeof useFilePreview>;
  downloading: boolean;
  onDownload: () => void;
}) {
  const [zoom, setZoom] = useState(1);
  const {
    kind,
    page,
    pages,
    setPage,
    failed,
    loading,
    unsupported,
    metadata,
    blob,
    readError,
    retry,
    onDecodeError,
  } = preview;
  return (
    <div className={`file-content-stage is-${kind}`}>
      {failed ? (
        <div className="file-content-state" role="alert">
          <p>
            {readError
              ? apiErrorMessage(readError, "文件预览读取失败。")
              : "预览失败，文件可能损坏、已加密或格式无法播放。"}
          </p>
          <button type="button" onClick={retry}>
            重新加载预览
          </button>
          <button type="button" onClick={onDownload} disabled={downloading}>
            下载文件
          </button>
        </div>
      ) : loading ? (
        <div className="file-content-state">
          <LoadingState label="正在加载预览…" progress={blob.progress} />
        </div>
      ) : unsupported ? (
        <div className="file-content-state">
          <strong>{file.original_filename}</strong>
          <p>
            {Math.ceil(file.byte_size / 1024)} KB ·
            该格式暂不支持在线预览，可下载后查看。
          </p>
          <button type="button" onClick={onDownload} disabled={downloading}>
            下载文件
          </button>
        </div>
      ) : kind === "text" ? (
        <>
          <pre className="file-document-text" tabIndex={0}>
            {metadata?.text || "空白文档"}
          </pre>
          {metadata?.truncated && (
            <p className="file-preview-note">
              正文已截断，最多预览原件前 64 KiB，下载可查看完整文件。
            </p>
          )}
        </>
      ) : kind === "pdf" && blob.url ? (
        <>
          <div className="file-pdf-toolbar">
            <button
              type="button"
              aria-label="上一页"
              disabled={page <= 1}
              onClick={() => setPage(page - 1)}
            >
              <ChevronLeft aria-hidden />
            </button>
            <span>
              第 {page} / {pages} 页
            </span>
            <button
              type="button"
              aria-label="下一页"
              disabled={page >= pages}
              onClick={() => setPage(page + 1)}
            >
              <ChevronRight aria-hidden />
            </button>
            <button
              type="button"
              aria-label="缩小"
              disabled={zoom <= 0.5}
              onClick={() => setZoom(Math.max(0.5, zoom - 0.25))}
            >
              <ZoomOut aria-hidden />
            </button>
            <output>{Math.round(zoom * 100)}%</output>
            <button
              type="button"
              aria-label="放大"
              disabled={zoom >= 2}
              onClick={() => setZoom(Math.min(2, zoom + 0.25))}
            >
              <ZoomIn aria-hidden />
            </button>
          </div>
          <div
            className="file-pdf-page"
            tabIndex={0}
            aria-label={`PDF 第 ${page} 页`}
          >
            <img
              src={blob.url}
              alt={`第 ${page} 页`}
              style={{ width: `${zoom * 100}%`, maxWidth: "none" }}
              onError={onDecodeError}
            />
          </div>
        </>
      ) : blob.url && kind === "image" ? (
        <ResponsiveImage
          src={blob.url}
          alt={fileDisplayName(file)}
          onError={onDecodeError}
        />
      ) : blob.url && ["video", "audio"].includes(kind) ? (
        <FileMediaPlayer
          file={file}
          source={blob.url}
          onError={onDecodeError}
        />
      ) : null}
    </div>
  );
}

type DialogProps = {
  file: ManagedFile;
  onClose: () => void;
  onDownload?: () => void | Promise<void>;
};

function PreviewBody({
  file,
  account,
  onDownload,
}: Omit<DialogProps, "onClose"> & { account: string }) {
  const preview = useFilePreview(file, account);
  const { message, pending, download } = useFilePreviewDownload(
    file,
    preview.denied,
    onDownload,
  );
  return (
    <>
      <header>
        <Dialog.Title>{fileDisplayName(file)}</Dialog.Title>
        <button
          type="button"
          onClick={() => void download()}
          aria-label="下载文件"
          disabled={pending || preview.denied}
        >
          <Download aria-hidden />
        </button>
        <Dialog.Close aria-label="关闭预览">
          <X aria-hidden />
        </Dialog.Close>
      </header>
      <PreviewContent
        preview={preview}
        downloading={pending || preview.denied}
        file={file}
        onDownload={() => void download()}
      />
      {message && (
        <p className="file-preview-note" role="status">
          {message}
        </p>
      )}
    </>
  );
}

export function FilePreviewDialog({ file, onClose, onDownload }: DialogProps) {
  const account = useAccountId();
  const returnFocus = useRef(document.activeElement as HTMLElement | null);
  if (!account) return null;
  return (
    <Dialog.Root
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <Dialog.Portal>
        <Dialog.Overlay className="file-content-overlay" />
        <Dialog.Content
          className="file-content-dialog"
          aria-describedby={undefined}
          onCloseAutoFocus={(event) => {
            event.preventDefault();
            if (returnFocus.current?.isConnected) returnFocus.current.focus();
          }}
        >
          <PreviewBody
            key={previewIdentity(file, account)}
            account={account}
            file={file}
            onDownload={onDownload}
          />
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}
