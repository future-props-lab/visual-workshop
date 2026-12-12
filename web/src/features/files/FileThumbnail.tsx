import { LoadingScene } from "@shared/ui/LoadingScene";
import { useState } from "react";
import { useAccountId } from "@platform/auth/AccountAccess";
import { FileText, CirclePlay } from "lucide-react";
import { useVisibleApiBlobUrl } from "@platform/api/useApiBlobUrl";
import { ResponsiveImage } from "@shared/ui/ResponsiveImage";
import type { ManagedFile } from "./api";
import { useFilePreviewMetadata } from "./useFilePreview";
import "./styles/file-content-preview.css";
import { filePreviewKind, previewIdentity } from "./filePreview";

type ThumbnailProps = { file: ManagedFile; compact?: boolean };
export function FileThumbnail(props: ThumbnailProps) {
  const account = useAccountId();
  return account ? (
    <Thumbnail
      key={previewIdentity(props.file, account)}
      account={account}
      {...props}
    />
  ) : null;
}

function Thumbnail({
  file,
  compact = false,
  account,
}: ThumbnailProps & { account: string }) {
  const [failedSource, setFailedSource] = useState("");
  const kind = filePreviewKind(file);
  const visual = kind === "image" || kind === "video";
  const { ref, visible, url, loading, error } = useVisibleApiBlobUrl(
    visual
      ? `/v1/files/${encodeURIComponent(file.id)}/thumbnail?size=320`
      : null,
  );
  const metadata = useFilePreviewMetadata(
    file,
    account,
    visible && kind === "text",
  );
  const failed =
    error ||
    (url && failedSource === url) ||
    (kind === "text" && metadata.error);
  return (
    <div ref={ref} className={`file-content-thumbnail is-${kind}`}>
      {failed ? (
        <span className="file-thumbnail-message">无法显示缩略图</span>
      ) : visual ? (
        url ? (
          <ResponsiveImage
            src={url}
            alt=""
            decoding="async"
            onError={() => setFailedSource(url)}
          />
        ) : compact ? (
          loading ? (
            <span className="file-thumbnail-spinner" aria-hidden="true" />
          ) : null
        ) : (
          <span className="file-thumbnail-message">
            <LoadingScene />
            {loading ? "加载预览…" : "等待预览"}
          </span>
        )
      ) : kind === "audio" ? (
        <span className="file-thumbnail-information">
          <CirclePlay aria-hidden />
          <strong>音频</strong>
          <small>打开播放</small>
        </span>
      ) : kind === "text" &&
        (metadata.isPending || metadata.data?.kind === "text") ? (
        metadata.isPending ? (
          <span className="file-thumbnail-message">加载正文…</span>
        ) : (
          <pre>
            {metadata.data?.text
              ?.slice(0, 320)
              .replace(/[\uD800-\uDBFF]$/, "") || "空白文档"}
          </pre>
        )
      ) : (
        <span className="file-thumbnail-information">
          <FileText aria-hidden />
          <strong>
            {file.original_filename?.split(".").pop()?.toUpperCase() || "文件"}
          </strong>
          <small>{Math.ceil((file.byte_size || 0) / 1024)} KB · 打开查看</small>
        </span>
      )}
      {url && !failed && kind === "video" && (
        <span className="file-thumbnail-caption">视频 · 点击播放</span>
      )}
    </div>
  );
}
