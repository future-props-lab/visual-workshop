import type {
  RegisterReferenceImage,
  DesignReference,
} from "./useReferenceUploads";
import { ReferenceKindTag } from "./ReferenceKindTag";
import { CardReferencePicker } from "../creative/CardReferencePicker";
import { LoadingScene } from "@shared/ui/LoadingScene";
import { useTransferProgress } from "@platform/api/useTransferProgress";
import { TransferFeedback } from "@shared/ui/TransferFeedback";
import { ResponsiveImage } from "@shared/ui/ResponsiveImage";
import { LoadingState } from "@shared/ui/LoadingState";
import {
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { createPortal } from "react-dom";
import { useMutation, useQueries, useQuery } from "@tanstack/react-query";
import {
  Check,
  Ban,
  ChevronLeft,
  ChevronRight,
  Download,
  FolderOpen,
  Image,
  Music,
  MoreHorizontal,
  Upload,
  Video,
  X,
} from "lucide-react";
import {
  fileQueryKeys,
  getFiles,
  getFolders,
  type ManagedFile,
  type MediaKind,
} from "@features/files";
import { apiErrorMessage } from "@platform/api/errors";
import { fetchApiDownload } from "@platform/api/client";
import { useApiBlobUrl } from "@platform/api/useApiBlobUrl";
import { visualAssetDownloadPath } from "@features/visual-workshop/api";
import { MEDIA_ACCEPT } from "@features/visual-workshop/generation/options";
import { GenerationMediaPreview } from "@features/visual-workshop/generation/GenerationMediaPreview";
import { ProjectMediaSourceDialog } from "@features/visual-workshop/generation/ProjectMediaSourceDialog";
import {
  moveReference,
  orderedReferenceIds,
} from "@features/visual-workshop/generation/referenceOrder";
import { ReferenceDropNotice } from "./ReferenceDropNotice";
import "./media-upload-tile.css";
import {
  useProjectReferenceDrop,
  type ReferenceDropNotice as ReferenceDropNoticeState,
} from "./useProjectReferenceDrop";

function GenerationMediaPreviewDialog({
  file,
  onClose,
}: {
  file: ManagedFile;
  onClose: () => void;
}) {
  const { run: runTransfer, progress: activeTransferProgress } =
    useTransferProgress();

  const titleId = useId();
  const { url: source, error } = useApiBlobUrl(
    `/v1/files/${encodeURIComponent(file.id)}/${file.media_kind === "image" && file.mime_type !== "image/svg+xml" ? "thumbnail?size=1280" : "content"}`,
  );
  const failed = Boolean(error);
  const download = useMutation({
    mutationFn: async () => {
      const result = await runTransfer((onProgress) =>
        fetchApiDownload(visualAssetDownloadPath(file.id), { onProgress }),
      );
      const url = URL.createObjectURL(result.blob);
      const anchor = document.createElement("a");
      try {
        anchor.href = url;
        anchor.download = result.filename || file.original_filename;
        document.body.append(anchor);
        anchor.click();
      } finally {
        anchor.remove();
        URL.revokeObjectURL(url);
      }
    },
    retry: false,
  });

  useEffect(() => {
    const closeOnEscape = (event: KeyboardEvent) => {
      if (event.key === "Escape") onClose();
    };
    document.addEventListener("keydown", closeOnEscape);
    return () => document.removeEventListener("keydown", closeOnEscape);
  }, [onClose]);

  const kindLabel =
    file.media_kind === "video"
      ? "视频"
      : file.media_kind === "audio"
        ? "音频"
        : "图片";

  return (
    <div
      className="generation-media-preview-backdrop"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onClose();
      }}
    >
      <TransferFeedback progress={activeTransferProgress} />

      <section
        className="generation-media-preview-dialog"
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
      >
        <header>
          <div>
            <span>{kindLabel}预览</span>
            <h2 id={titleId}>{file.display_name}</h2>
          </div>
          <div className="generation-media-preview-actions">
            <button
              type="button"
              className="generation-media-preview-download"
              aria-label="下载当前预览素材"
              title="下载当前预览素材"
              disabled={download.isPending}
              onClick={() => download.mutate()}
            >
              {download.isPending ? null : <Download aria-hidden />}
              {download.isPending ? (
                <LoadingState variant="inline" label="下载中…" />
              ) : (
                "下载"
              )}
            </button>
            <button
              type="button"
              aria-label="关闭预览"
              title="关闭"
              onClick={onClose}
            >
              <X aria-hidden />
            </button>
          </div>
        </header>
        {download.isError ? (
          <p className="generation-picker-error" role="alert">
            {apiErrorMessage(download.error, "下载失败，请重试。")}
          </p>
        ) : null}
        <div className={`generation-media-preview-stage ${file.media_kind}`}>
          {!source && !failed ? (
            <span className="generation-media-preview-state">
              <LoadingState label="正在加载预览…" />
            </span>
          ) : null}
          {failed ? (
            <span className="generation-media-preview-state" role="alert">
              预览加载失败，请关闭后重试。
            </span>
          ) : null}
          {source && file.media_kind === "image" ? (
            <ResponsiveImage src={source} alt={file.display_name} />
          ) : null}
          {source && file.media_kind === "video" ? (
            <video src={source} controls />
          ) : null}
          {source && file.media_kind === "audio" ? (
            <div className="generation-audio-preview">
              <Music aria-hidden />
              <strong>{file.display_name}</strong>
              <audio src={source} controls />
            </div>
          ) : null}
        </div>
      </section>
    </div>
  );
}

export function ProjectMediaPicker({
  projectId,
  registerImage,
  dropTargetKey,
  compactStrip = false,
  hideAddControl = false,
  hideUploadWhenSelected = false,
  addRequest,
  renderItemTools,
  itemUnavailableReason,
  referenceCardIds,
  label,
  tileLabel,
  uploadLabel,
  kind = "image",
  value,
  linkedValue = [],
  multiple = false,
  max = 1,
  minimal = false,
  showLabel = false,
  uploadLast = false,
  disabled = false,
  excludedAssetIds = [],
  onChange,
  onRemove,
  onReorder,
  onFilesLoaded,
  onInvalidSelection,
  onDropResult,
}: {
  projectId: string;
  registerImage?: RegisterReferenceImage;
  dropTargetKey?: string;
  compactStrip?: boolean;
  /** A shared reference-list menu owns adding; keep inputs/dialogs available. */
  hideAddControl?: boolean;
  /** Fixed single-frame slots show either their selected frame or the upload tile. */
  hideUploadWhenSelected?: boolean;
  addRequest?: { id: number; action: "upload" | "project" };
  referenceCardIds?: Record<string, string[]>;
  renderItemTools?: (
    file: ManagedFile,
    order: { index: number; total: number; move: (to: number) => void },
  ) => ReactNode;
  /** Retain incompatible selections visibly so the owner can repair them. */
  itemUnavailableReason?: (file: ManagedFile, index: number) => string | undefined;
  label: string;
  /** Compact caption below tiles; selection and validation remain unchanged. */
  tileLabel?: string;
  /** Label for the upload tile without repeating it below selected media. */
  uploadLabel?: string;
  kind?: Extract<MediaKind, "image" | "video" | "audio">;
  value: string[];
  linkedValue?: string[];
  multiple?: boolean;
  max?: number;
  minimal?: boolean;
  showLabel?: boolean;
  uploadLast?: boolean;
  disabled?: boolean;
  excludedAssetIds?: string[];
  onChange: (value: string[], design?: DesignReference) => void;
  /** Lets the owner remove linked inputs through its existing reference flow. */
  onRemove?: (assetId: string) => void;
  onReorder?: (value: string[]) => void;
  onFilesLoaded?: (files: ManagedFile[]) => void;
  onInvalidSelection?: () => void;
  onDropResult?: (notice: ReferenceDropNoticeState) => void;
}) {
  const uploadInput = useRef<HTMLInputElement>(null);
  const sourceTrigger = useRef<HTMLButtonElement>(null);
  const sourceMenuRef = useRef<HTMLDivElement>(null);
  const [cardsOpen, setCardsOpen] = useState(false);
  const [sourceMenuOpen, setSourceMenuOpen] = useState(false);
  const [sourceMenuPosition, setSourceMenuPosition] = useState({
    top: 0,
    left: 0,
  });
  const [dialogMode, setDialogMode] = useState<"project">();
  const [previewFile, setPreviewFile] = useState<ManagedFile>();
  const [optimisticFiles, setOptimisticFiles] = useState<ManagedFile[]>([]);
  const draggedId = useRef<string | undefined>(undefined);
  const [dropTarget, setDropTarget] = useState<string>();
  const [orderNotice, setOrderNotice] = useState("");
  const linkedIds = useMemo(() => [...new Set(linkedValue)], [linkedValue]);
  const linkedSet = useMemo(() => new Set(linkedIds), [linkedIds]);
  const manualIds = useMemo(() => [...new Set(value)], [value]);
  const combinedValue = useMemo(
    () => orderedReferenceIds(manualIds, linkedIds),
    [linkedIds, manualIds],
  );
  const reorder = (from: string, to: string) => {
    if (disabled || !onReorder) return;
    const next = moveReference(combinedValue, from, to);
    if (next === combinedValue) return;
    onReorder(next);
    setOrderNotice(
      `图片已移至第 ${next.indexOf(from) + 1} 位，提示词图片编号已同步。`,
    );
  };
  const manualLimit = Math.max(0, max - linkedIds.length);
  const remaining = Math.max(0, max - combinedValue.length);
  const canReplaceManual = max > 0 && !multiple && linkedIds.length === 0;
  const folders = useQuery({
    queryKey: fileQueryKeys.folders(projectId),
    queryFn: () => getFolders(projectId),
  });
  const folderIds = useMemo(
    () => [undefined, ...(folders.data?.items.map((item) => item.id) ?? [])],
    [folders.data],
  );
  const fileQueries = useQueries({
    queries: folderIds.map((folderId) => ({
      queryKey: fileQueryKeys.list({
        projectId,
        folderId,
        mediaKind: kind,
        includeReferences: true,
      }),
      queryFn: () =>
        getFiles({
          projectId,
          folderId,
          mediaKind: kind,
          includeReferences: true,
        }),
      enabled: !folders.isLoading,
    })),
  });
  const files = useMemo(() => {
    const unique = new Map<string, ManagedFile>();
    fileQueries.forEach((query) =>
      query.data?.items.forEach((file) => unique.set(file.id, file)),
    );
    optimisticFiles.forEach((file) => unique.set(file.id, file));
    return [...unique.values()].sort((left, right) =>
      left.display_name.localeCompare(right.display_name, "zh-CN"),
    );
  }, [fileQueries, optimisticFiles]);
  const loading =
    folders.isLoading || fileQueries.some((query) => query.isLoading);
  const selectionReady =
    folders.isSuccess &&
    !folders.isFetching &&
    fileQueries.every((query) => query.isSuccess && !query.isFetching);
  useEffect(() => {
    if (!selectionReady) return;
    onFilesLoaded?.(files);
    if (compactStrip) return;
    const available = new Set(files.map((file) => file.id));
    const valid = value.filter(
      (assetId) =>
        available.has(assetId) && !excludedAssetIds.includes(assetId),
    );
    if (valid.length === value.length) return;
    onChange(valid);
    if (value.some((id) => !available.has(id))) onInvalidSelection?.();
  }, [
    files,
    compactStrip,
    excludedAssetIds,
    onChange,
    onFilesLoaded,
    onInvalidSelection,
    selectionReady,
    value,
  ]);
  const referenceDrop = useProjectReferenceDrop({
    projectId,
    targetKey: dropTargetKey,
    registerImage,
    onFilesLoaded: (loaded) => {
      setOptimisticFiles((current) => [
        ...current.filter(
          (file) => !loaded.some((item) => item.id === file.id),
        ),
        ...loaded,
      ]);
      onFilesLoaded?.(loaded);
    },
    files,
    excludedAssetIds,
    onResult: onDropResult,
    selections: [
      {
        kind,
        value,
        linkedValue,
        multiple,
        max,
        disabled,
        onChange,
      },
    ],
  });
  const visibleFiles = useMemo(() => {
    if (!minimal)
      return files.filter((file) => !excludedAssetIds.includes(file.id));
    const byId = new Map(files.map((file) => [file.id, file]));
    return combinedValue.flatMap((id) => {
      const file = byId.get(id);
      return file ? [file] : [];
    });
  }, [combinedValue, files, minimal, excludedAssetIds]);
  const UploadIcon =
    kind === "video" ? Video : kind === "audio" ? Music : Image;

  useEffect(() => {
    if (disabled) setSourceMenuOpen(false);
  }, [disabled]);

  useEffect(() => {
    if (!sourceMenuOpen) return;
    const trigger = sourceTrigger.current;
    if (!trigger) return;
    const rect = trigger.getBoundingClientRect();
    const menuHeight = 174;
    setSourceMenuPosition({
      top:
        rect.bottom + menuHeight + 6 <= window.innerHeight
          ? rect.bottom + 6
          : Math.max(8, rect.top - menuHeight - 6),
      left: Math.max(8, Math.min(rect.left, window.innerWidth - 196)),
    });
    const firstItem = window.setTimeout(
      () =>
        sourceMenuRef.current
          ?.querySelector<HTMLButtonElement>("button")
          ?.focus(),
      0,
    );
    const closeOnPointer = (event: MouseEvent) => {
      const target = event.target as Node;
      if (
        !sourceMenuRef.current?.contains(target) &&
        !sourceTrigger.current?.contains(target)
      ) {
        setSourceMenuOpen(false);
      }
    };
    const closeOnEscape = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      setSourceMenuOpen(false);
      sourceTrigger.current?.focus();
    };
    const closeOnViewportChange = () => setSourceMenuOpen(false);
    document.addEventListener("mousedown", closeOnPointer);
    document.addEventListener("keydown", closeOnEscape);
    window.addEventListener("resize", closeOnViewportChange);
    window.addEventListener("scroll", closeOnViewportChange, true);
    return () => {
      window.clearTimeout(firstItem);
      document.removeEventListener("mousedown", closeOnPointer);
      document.removeEventListener("keydown", closeOnEscape);
      window.removeEventListener("resize", closeOnViewportChange);
      window.removeEventListener("scroll", closeOnViewportChange, true);
    };
  }, [sourceMenuOpen]);

  const handledRequest = useRef<number | undefined>(undefined);
  useEffect(() => {
    if (!addRequest || handledRequest.current === addRequest.id) return;
    handledRequest.current = addRequest.id;
    if (addRequest.action === "upload") uploadInput.current?.click();
    else setDialogMode(addRequest.action);
  }, [addRequest]);

  const uploadDisabled =
    disabled || referenceDrop.pending || (remaining === 0 && !canReplaceManual);
  const uploadButton = hideAddControl || (hideUploadWhenSelected && combinedValue.length > 0) ? null : (
    <span className="generation-media-add">
      <button
        type="button"
        className="generation-media-upload"
        aria-label={`上传${label}`}
        title={`上传${label}`}
        disabled={uploadDisabled}
        onClick={() => uploadInput.current?.click()}
        onContextMenu={(event) => {
          event.preventDefault();
          if (!uploadDisabled) setSourceMenuOpen(true);
        }}
      >
        {referenceDrop.pending ? (
          <LoadingScene />
        ) : minimal ? (
          <UploadIcon aria-hidden />
        ) : (
          <Upload aria-hidden />
        )}
        <span className={minimal ? "sr-only" : undefined}>
          {referenceDrop.pending ? (
            <LoadingState variant="inline" label="上传中" />
          ) : (
            "上传"
          )}
        </span>
      </button>
      <button
        ref={sourceTrigger}
        type="button"
        className="generation-media-sources"
        aria-label={`${label}更多来源`}
        title="选择当前项目的素材或设定卡"
        aria-haspopup="menu"
        aria-expanded={sourceMenuOpen}
        disabled={uploadDisabled}
        onClick={() => setSourceMenuOpen((current) => !current)}
      >
        <MoreHorizontal size={14} aria-hidden />
      </button>
      {compactStrip || tileLabel ? (
        <span className="generation-media-upload-label" aria-hidden>
          {uploadLabel ?? tileLabel ??
            (kind === "image" ? "图片" : kind === "video" ? "视频" : "音频")}
        </span>
      ) : null}
    </span>
  );
  const sourceMenu = sourceMenuOpen
    ? createPortal(
        <div
          ref={sourceMenuRef}
          className="generation-source-menu"
          role="menu"
          aria-label={`${label}来源`}
          style={sourceMenuPosition}
        >
          <button
            type="button"
            role="menuitem"
            disabled={remaining === 0 && !canReplaceManual}
            onClick={() => {
              setSourceMenuOpen(false);
              uploadInput.current?.click();
            }}
          >
            <Upload aria-hidden />
            <span>
              <strong>本地上传</strong>
              <small>从这台电脑选择文件</small>
            </span>
          </button>
          <button
            type="button"
            role="menuitem"
            disabled={manualLimit === 0}
            onClick={() => {
              setSourceMenuOpen(false);
              setDialogMode("project");
            }}
          >
            <FolderOpen aria-hidden />
            <span>
              <strong>本项目素材</strong>
              <small>选择当前项目已有素材</small>
            </span>
          </button>
          {kind === "image" && (
            <button
              type="button"
              role="menuitem"
              disabled={remaining === 0 && !canReplaceManual}
              onClick={() => {
                setSourceMenuOpen(false);
                setCardsOpen(true);
              }}
            >
              <FolderOpen aria-hidden />
              <span>
                <strong>设定卡</strong>
                <small>引用卡片已采用的图片</small>
              </span>
            </button>
          )}
        </div>,
        document.body,
      )
    : null;

  return (
    <fieldset
      className={`generation-image-picker${compactStrip ? " is-compact-strip" : ""}${minimal ? " is-minimal" : ""}${disabled ? " is-disabled" : ""}${referenceDrop.active ? " is-reference-dragover" : ""}`}
      {...referenceDrop.handlers}
      disabled={disabled && !minimal}
      aria-disabled={disabled && !minimal}
    >
      <TransferFeedback progress={referenceDrop.progress} />
      {cardsOpen && (
        <CardReferencePicker
          project={projectId}
          onClose={() => {
            setCardsOpen(false);
            sourceTrigger.current?.focus();
          }}
          onChoose={(asset) => {
            if (!multiple && !linkedIds.length) onChange([asset]);
            else if (remaining > 0 && !combinedValue.includes(asset))
              onChange([...value, asset]);
            setCardsOpen(false);
            sourceTrigger.current?.focus();
          }}
        />
      )}

      <legend
        className={minimal && (!showLabel || tileLabel) ? "sr-only" : undefined}
      >
        {label}
      </legend>
      <input
        ref={uploadInput}
        hidden
        type="file"
        aria-label={`上传${label}文件`}
        disabled={uploadDisabled}
        multiple={multiple}
        accept={MEDIA_ACCEPT[kind]}
        onChange={(event) => {
          const selected = [...(event.target.files ?? [])].slice(
            0,
            multiple ? remaining : canReplaceManual ? 1 : remaining,
          );
          if (selected.length) void referenceDrop.uploadFiles(selected);
          event.currentTarget.value = "";
        }}
      />
      {loading ? (
        <span className="generation-picker-state">
          {minimal ? (
            <span role="status" aria-label="正在读取项目素材…">
              <LoadingScene />
            </span>
          ) : (
            <LoadingState label="正在读取项目素材…" />
          )}
        </span>
      ) : (
        <div
          className={`generation-image-options${onReorder ? " has-reference-order" : ""}`}
        >
          {compactStrip || minimal || uploadLast ? null : uploadButton}
          {visibleFiles.map((file) => {
            const linked = linkedSet.has(file.id);
            const selected = combinedValue.includes(file.id);
            const index = combinedValue.indexOf(file.id);
            const unavailableReason = itemUnavailableReason?.(file, index);
            if (minimal) {
              return (
                <span
                  className={`generation-media-card${linked ? " is-linked" : ""}${unavailableReason ? " is-unavailable" : ""}`}
                  data-unavailable-reason={unavailableReason}
                  key={file.id}
                  data-linked-reference={linked || undefined}
                  data-reference-position={onReorder ? index + 1 : undefined}
                  data-drop-target={dropTarget === file.id || undefined}
                  draggable={Boolean(onReorder && !disabled)}
                  onDragStart={
                    onReorder
                      ? (event) => {
                          event.stopPropagation();
                          draggedId.current = file.id;
                          event.dataTransfer.effectAllowed = "move";
                          event.dataTransfer.setData("text/plain", file.id);
                        }
                      : undefined
                  }
                  onDragOver={
                    onReorder
                      ? (event) => {
                          if (disabled || !draggedId.current) return;
                          event.preventDefault();
                          event.stopPropagation();
                          event.dataTransfer.dropEffect = "move";
                          setDropTarget(file.id);
                        }
                      : undefined
                  }
                  onDrop={
                    onReorder
                      ? (event) => {
                          if (!draggedId.current) return;
                          event.preventDefault();
                          event.stopPropagation();
                          reorder(draggedId.current, file.id);
                          draggedId.current = undefined;
                          setDropTarget(undefined);
                        }
                      : undefined
                  }
                  onDragEnd={() => {
                    draggedId.current = undefined;
                    setDropTarget(undefined);
                  }}
                >
                  {onReorder ? (
                    <span
                      className="reference-order-number"
                      aria-label={`图片 ${index + 1}`}
                    >
                      {index + 1}
                    </span>
                  ) : null}
                  <button
                    type="button"
                    className="generation-media-open selected"
                    aria-pressed="true"
                    aria-label={file.display_name}
                    title={
                      unavailableReason ?? (linked
                        ? `预览 ${file.display_name}（由画布连线引用）`
                        : `预览 ${file.display_name}`)
                    }
                    onClick={() => setPreviewFile(file)}
                  >
                    <span
                      className="generation-media-preview"
                      data-media-kind={file.media_kind}
                    >
                      <GenerationMediaPreview file={file} thumbnailOnly />
                      <ReferenceKindTag
                        projectId={projectId}
                        assetId={file.id}
                        cardIds={referenceCardIds?.[file.id]}
                      />
                      {unavailableReason && <span className="generation-media-ban" role="img" aria-label={unavailableReason}>
                        <Ban aria-hidden />
                      </span>}
                    </span>
                  </button>
                  {linked && !onRemove ? null : (
                    <button
                      type="button"
                      className="generation-media-remove"
                      aria-label={`移除参考文件 ${file.display_name}`}
                      title="移除参考文件"
                      disabled={disabled}
                      onClick={() => {
                        if (onRemove) onRemove(file.id);
                        else onChange(value.filter((item) => item !== file.id));
                      }}
                    />
                  )}
                  {onReorder && !compactStrip ? (
                    <span className="reference-order-actions">
                      <button
                        type="button"
                        aria-label={`前移 ${file.display_name}`}
                        title="前移（自动更新图片编号）"
                        disabled={disabled || index === 0}
                        onClick={() =>
                          reorder(file.id, combinedValue[index - 1])
                        }
                      >
                        <ChevronLeft aria-hidden />
                      </button>
                      <button
                        type="button"
                        aria-label={`后移 ${file.display_name}`}
                        title="后移（自动更新图片编号）"
                        disabled={
                          disabled || index === combinedValue.length - 1
                        }
                        onClick={() =>
                          reorder(file.id, combinedValue[index + 1])
                        }
                      >
                        <ChevronRight aria-hidden />
                      </button>
                    </span>
                  ) : null}
                  {renderItemTools?.(file, {
                    index,
                    total: combinedValue.length,
                    move: (to) => reorder(file.id, combinedValue[to]),
                  })}
                  {tileLabel ? (
                    <span className="generation-media-upload-label" aria-hidden>
                      {tileLabel}
                    </span>
                  ) : null}
                </span>
              );
            }
            return (
              <button
                type="button"
                className={selected ? "selected" : ""}
                aria-pressed={selected}
                aria-label={file.display_name}
                title={file.display_name}
                disabled={disabled && !linked}
                key={file.id}
                onClick={() => {
                  if (linked) {
                    setPreviewFile(file);
                    return;
                  }
                  if (!multiple) {
                    onChange(selected ? [] : [file.id]);
                    return;
                  }
                  if (selected)
                    onChange(value.filter((item) => item !== file.id));
                  else if (combinedValue.length < max)
                    onChange([...value, file.id]);
                }}
              >
                <span
                  className="generation-media-preview"
                  data-media-kind={file.media_kind}
                >
                  <GenerationMediaPreview file={file} />
                </span>
                {minimal ? null : <span>{file.display_name}</span>}
                {!minimal && selected ? <Check aria-hidden /> : null}
              </button>
            );
          })}
          {compactStrip || minimal || uploadLast ? uploadButton : null}
        </div>
      )}
      {multiple && !minimal ? (
        <small>
          已选 {combinedValue.length}/{max}
        </small>
      ) : null}
      {onReorder ? (
        <span className="sr-only" role="status">
          {orderNotice}
        </span>
      ) : null}
      {referenceDrop.dialogs}
      {referenceDrop.feedback}
      {compactStrip &&
        (folders.isError || fileQueries.some((query) => query.isError)) && (
          <small role="alert" className="generation-picker-error">
            素材读取失败，原引用已保留。
            <button
              type="button"
              onClick={() => {
                void folders.refetch();
                fileQueries.forEach((query) => void query.refetch());
              }}
            >
              重试
            </button>
          </small>
        )}
      {onDropResult ? null : (
        <ReferenceDropNotice notice={referenceDrop.notice} />
      )}
      {sourceMenu}
      {previewFile
        ? createPortal(
            <GenerationMediaPreviewDialog
              file={previewFile}
              onClose={() => setPreviewFile(undefined)}
            />,
            document.body,
          )
        : null}
      {dialogMode
        ? createPortal(
            <ProjectMediaSourceDialog
              mode={dialogMode}
              projectId={projectId}
              kind={kind}
              excludedAssetIds={excludedAssetIds}
              initialValue={manualIds.filter((id) => !linkedSet.has(id))}
              multiple={multiple}
              limit={manualLimit}
              onClose={() => {
                setDialogMode(undefined);
                sourceTrigger.current?.focus();
              }}
              onConfirm={(ids, selectedFiles) => {
                onChange(
                  orderedReferenceIds(
                    combinedValue.filter(
                      (id) => linkedSet.has(id) || ids.includes(id),
                    ),
                    ids,
                  ),
                );
                onFilesLoaded?.(selectedFiles);
                setDialogMode(undefined);
                sourceTrigger.current?.focus();
              }}
            />,
            document.body,
          )
        : null}
    </fieldset>
  );
}
