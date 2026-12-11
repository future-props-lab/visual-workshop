import { LoadingState } from "@shared/ui/LoadingState";
import { useEffect, useRef, useState } from "react";
import { ChevronDown, Palette } from "lucide-react";
import { useQuery } from "@tanstack/react-query";
import { useApiBlobUrl } from "@platform/api/useApiBlobUrl";
import { CustomColorPicker } from "@shared/ui/CustomColorPicker";
import { getVideoMediaInfo, visualAssetDownloadPath } from "../api";
import { visualWorkshopQueryKeys } from "../queryKeys";
import "./output-preview.css";
import "./video-output-preview.css";

const COLORS = [
  ["黑", "#000000"],
  ["白", "#FFFFFF"],
  ["灰", "#808080"],
  ["绿", "#00FF00"],
  ["洋红", "#FF00FF"],
] as const;

function MediaInfo({
  assetId,
  label,
}: {
  assetId?: string | null;
  label: string;
}) {
  const info = useQuery({
    queryKey: visualWorkshopQueryKeys.videoMediaInfo(assetId ?? ""),
    queryFn: () => getVideoMediaInfo(assetId!),
    enabled: !!assetId,
    staleTime: 60_000,
    retry: false,
  });
  const [readyGeneration, setReadyGeneration] = useState(0);
  const retriedGeneration = useRef(0);
  useEffect(() => {
    const ready = () => setReadyGeneration((value) => value + 1);
    window.addEventListener("fpl:media-source-ready", ready);
    return () => window.removeEventListener("fpl:media-source-ready", ready);
  }, []);
  useEffect(() => {
    if (info.isError && readyGeneration > retriedGeneration.current) {
      retriedGeneration.current = readyGeneration;
      void info.refetch();
    }
  }, [info.isError, info.refetch, readyGeneration]);
  if (!assetId) return null;
  const data = info.data;
  return (
    <p className="board-video-info" role="status">
      {label && `${label}：`}
      {data ? (
        [
          data.container ?? "格式未知",
          data.codec?.toUpperCase() ?? "编码未知",
          {
            present: "含透明通道",
            absent: "无透明通道",
            unknown: "透明通道未知",
          }[data.alpha_channel],
        ].join(" · ")
      ) : info.isError ? (
        "格式信息暂不可用 · 透明通道未知"
      ) : (
        <LoadingState variant="inline" label="正在读取格式…" />
      )}
      {info.isError && (
        <button type="button" onClick={() => void info.refetch()}>
          重试
        </button>
      )}
    </p>
  );
}

export function VideoOutputPreview({
  assetId,
  inspectionAssetId,
  background,
  onBackgroundChange,
}: {
  assetId?: string | null;
  inspectionAssetId?: string | null;
  background: string;
  onBackgroundChange: (color: string) => void;
}) {
  const [original, setOriginal] = useState(false);
  const [playbackError, setPlaybackError] = useState(false);
  const activeId = original ? assetId : (inspectionAssetId ?? assetId);
  const blob = useApiBlobUrl(
    activeId ? visualAssetDownloadPath(activeId) : undefined,
  );
  const failed = playbackError || !!blob.error;
  const inspection = !!inspectionAssetId && !original;
  return (
    <div
      className="board-video-preview"
      style={{ backgroundColor: background }}
    >
      <div className="board-large-preview" style={{ background: background }}>
        {failed ? (
          <div className="board-video-error" role="alert">
            <span>{inspection ? "透明检查视频不可播放" : "视频不可播放"}</span>
            {inspection && (
              <button
                type="button"
                onClick={() => {
                  setOriginal(true);
                  setPlaybackError(false);
                }}
              >
                查看原输出 MP4
              </button>
            )}
          </div>
        ) : blob.url ? (
          <video
            src={blob.url}
            controls
            preload="metadata"
            style={{ backgroundColor: background }}
            aria-label="输出视频预览"
            onError={() => setPlaybackError(true)}
          />
        ) : (
          <div className="board-preview-placeholder">
            {activeId ? "加载素材…" : "暂无输出"}
          </div>
        )}
      </div>
      <div className="board-video-meta">
        <MediaInfo assetId={activeId} label={inspection ? "检查视频" : ""} />
        <details className="board-preview-background">
          <summary aria-label="视频预览背景"><Palette size={14} aria-hidden />背景<ChevronDown size={12} aria-hidden /></summary>
          <div className="board-background-popover">
            <div className="board-video-tools" role="group" aria-label="选择视频预览背景">
              {COLORS.map(([name, color]) => (
                <button key={color} type="button" aria-label={`${name}色背景`}
                  aria-pressed={background === color} onClick={() => onBackgroundChange(color)}>
                  <i style={{ backgroundColor: color }} aria-hidden />{name}
                </button>
              ))}
              <CustomColorPicker value={background} onChange={onBackgroundChange}
                ariaLabel="自定义预览背景" compact colors={COLORS.map(([, color]) => color)} />
            </div>
            <p>背景仅显示在透明区域；旧 GIF 黑底 MP4 需重新上传原 GIF 才能检查透明边缘。</p>
            {inspection && <MediaInfo assetId={assetId} label="原输出" />}
          </div>
        </details>
      </div>
    </div>
  );
}
