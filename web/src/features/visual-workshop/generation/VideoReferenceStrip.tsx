import * as Menu from "@radix-ui/react-dropdown-menu";
import { useState, type ReactNode, type HTMLAttributes } from "react";
import { ChevronDown, Link2 } from "lucide-react";
import { ProjectMediaPicker } from "./ProjectMediaPicker";
import { VideoDesignReferences } from "./VideoDesignReferences";
import { ReferenceSubjectEditor } from "./ReferenceSubjectEditor";
import { ReferenceAssetDetails } from "./ReferenceAssetDetails";
import { TaskOutputReferenceDialog } from "./TaskOutputReferenceDialog";
import { LegacyReferenceSubjects } from "./LegacyReferenceSubjects";
import { orderedReferenceIds } from "./referenceOrder";
import { subjectLabel } from "./referenceSubjects";
import { referenceCardIdsForInputs } from "./referenceCardLinks";
import type { useGenerationDrawerController } from "./useGenerationDrawerController";
import type { VisualCanvasEdge } from "../api";

type Media = "image" | "video" | "audio";
type Frame = "first" | "last";
export function VideoReferenceStrip({
  controller: c,
  modeControl,
  expandControl,
  dropHandlers,
  dropActive = false,
}: {
  controller: ReturnType<typeof useGenerationDrawerController>;
  modeControl: ReactNode;
  expandControl: ReactNode;
  dropHandlers?: HTMLAttributes<HTMLElement>;
  dropActive?: boolean;
}) {
  const [request, setRequest] = useState<{
    id: number;
    kind: Media | Frame;
    action: "upload" | "project";
  }>();
  const [taskDialog, setTaskDialog] = useState<{ edge?: VisualCanvasEdge }>();
  const referenceMode = c.kind === "image" || c.videoMode === "reference";
  const frameMode = c.kind === "video" && (c.videoMode === "image" || c.videoMode === "frames");
  const supportsReferenceMode =
    !c.videoCapabilities?.supported_modes ||
    c.videoCapabilities.supported_modes.includes("reference");
  const frameActive = (frame: Frame) =>
    frame === "first" ? frameMode : c.kind === "video" && c.videoMode === "frames";
  const frameValue = (frame: Frame) => {
    const manual = frame === "first" ? c.firstFrame : c.lastFrame;
    const effective = frame === "first" ? c.effectiveFirstFrame : c.effectiveLastFrame;
    return manual.length || !c.framesOnly || !effective ? manual : [effective];
  };
  const frames = (["first", "last"] as Frame[]).filter(
    (frame) => frameActive(frame) || frameValue(frame).length > 0,
  );
  const frameLabels = {
    first: c.videoMode === "image" ? "起始画面" : "首帧",
    last: (c.videoCapabilities?.reference_minimums?.image ?? 0) >= 2 ? "尾帧" : "尾帧（可选）",
  };
  const changeFrame = (frame: Frame, next: string[]) => {
    (frame === "first" ? c.setFirstFrame : c.setLastFrame)(next);
    c.persistDraft(
      { [frame === "first" ? "first_frame_asset_id" : "last_frame_asset_id"]: next[0] ?? null },
      true,
    );
  };
  const removeFrame = (frame: Frame) => {
    const linked = c.framesOnly ? c.referenceInputs.filter(input => frameValue(frame).includes(input.assetId ?? "")) : [];
    for (const input of linked) c.referenceContext?.removeEdge(input.edge.id);
    changeFrame(frame, []);
  };
  const selections = {
    image: c.kind === "image" ? c.imageReference : c.references,
    video: c.videoReferences,
    audio: c.audioReferences,
  };
  const fields = {
    image: "reference_asset_ids",
    video: "video_asset_ids",
    audio: "audio_asset_ids",
  } as const;
  const labels = {
    image: "参考图片",
    video: c.videoCapabilities?.uses_temporary_reference_urls
      ? "源视频"
      : "参考视频",
    audio: "参考音频",
  };
  const setters = {
    image: c.kind === "image" ? c.setImageReference : c.setReferences,
    video: c.setVideoReferences,
    audio: c.setAudioReferences,
  };
  const ids = (kind: Media) =>
    kind === "image"
      ? (c.kind === "image" ? orderedReferenceIds(c.imageReference, c.linkedAssetIds.image) : c.imageReferences).filter(id => !(
          frameMode && c.framesOnly && c.linkedAssetIds.image.includes(id) && !c.references.includes(id)
        ))
      : orderedReferenceIds(selections[kind], c.linkedAssetIds[kind]);
  const images = ids("image");
  const titleFor = (id: string) =>
    c.referenceInputs.find((item) => item.assetId === id)?.title ??
    c.designReferences.find((item) => item.asset_id === id)?.title ??
    c.availableReferenceFiles.find((item) => item.id === id)?.display_name ??
    "素材读取中";
  const change = (
    kind: Media,
    next: string[],
    design?: import("./useReferenceUploads").DesignReference,
  ) => {
    setters[kind](next);
    const activate = c.kind === "video" && c.videoMode === "text" && next.length > 0;
    if (activate) c.setVideoMode("reference");
    const subjects = c.referenceSubjects;
    c.persistDraft(
      {
        [fields[kind]]: next,
        ...(design
          ? {
              design_references: [
                ...c.designReferences.filter(
                  (item) => item.asset_id !== design.asset_id,
                ),
                design,
              ],
            }
          : {}),
        ...(activate ? { mode: "reference" } : {}),
        ...(kind === "image" && subjects
          ? {
              reference_subjects: Object.fromEntries(
                Object.entries(subjects).filter(
                  ([key]) =>
                    !key.startsWith("asset:") ||
                    next.includes(key.slice(6)) ||
                    c.linkedAssetIds.image.includes(key.slice(6)),
                ),
              ),
            }
          : {}),
      },
      true,
    );
  };
  const remove = (kind: Media, id: string) => {
    change(
      kind,
      selections[kind].filter((value) => value !== id),
    );
    const linked = c.referenceInputs.filter((item) => item.assetId === id);
    for (const input of linked) c.referenceContext?.removeEdge(input.edge.id);
  };
  const missing = c.referenceInputs.filter(
    (item) => !item.assetId || item.kind === "text",
  );
  const activeKinds = (Object.keys(selections) as Media[]).filter(
    (kind) =>
      ids(kind).length > 0 ||
        (!frameMode && (referenceMode || supportsReferenceMode) && c.referenceLimits[kind] > 0),
  );
  const toggleParticipation = (id: string) => {
    c.setOmittedAssetIds(current => current.includes(id)
      ? current.filter(assetId => assetId !== id)
      : [...current, id]);
  };
  const unavailableReason = (kind: Media, id: string, mime: string) => {
    if (!referenceMode) return "当前生成模式不使用此参考素材";
    const max = c.referenceLimits[kind] ?? 0;
    if (max <= 0) return "当前模型不支持此类参考素材";
    // Count overflow requires manual confirmation; never auto-pick first N.
    if (c.omittedAssetIds.includes(id)) return "这次不用";
    const accepted = (c.workflowCapabilities ?? c.videoCapabilities)?.reference_mime_types?.[kind];
    if (accepted?.length && !accepted.includes(mime)) return "当前模型不支持此素材格式";
  };
  const supportsSubjects = Boolean(
    c.videoCapabilities?.supports_video_subject_to_replace,
  );
  return (
    <VideoDesignReferences controller={c}>
      {({ open, details }) => (
        <section
          className="video-reference-strip"
          aria-label="参考素材"
          {...dropHandlers}
        >
          <div className="reference-strip-toolbar">
            {modeControl}
            {referenceMode && supportsSubjects &&
              c.referenceSubjects === null &&
              c.effectiveSubject.trim() && (
                <LegacyReferenceSubjects
                  legacy={c.effectiveSubject}
                  images={images}
                  titleFor={titleFor}
                  keyFor={c.subjectKey}
                  onSave={c.replaceReferenceSubjects}
                />
              )}
            <Menu.Root>
              <Menu.Trigger asChild>
                <button
                  type="button"
                  className="reference-add"
                  aria-label="添加参考素材"
                >
                  <Link2 size={14} />
                  引用
                  <ChevronDown size={12} />
                </button>
              </Menu.Trigger>
              <Menu.Portal>
                <Menu.Content className="reference-menu" sideOffset={5}>
                  {([["project", "本项目素材"]] as const).map(
                    ([action, label]) => (
                      <Menu.Sub key={action}>
                        <Menu.SubTrigger>
                          {label}
                          <ChevronDown size={12} />
                        </Menu.SubTrigger>
                        <Menu.Portal>
                          <Menu.SubContent
                            className="reference-menu"
                            sideOffset={5}
                          >
                            {frames.filter(frameActive).map((frame) => (
                              <Menu.Item key={frame} disabled={c.referenceLimits.image <= (frame === "first" ? 0 : 1)} onSelect={() => setRequest({ id: Date.now(), kind: frame, action })}>
                                {frameLabels[frame]}
                              </Menu.Item>
                            ))}
                            {activeKinds.map((kind) => (
                              <Menu.Item
                                key={kind}
                                disabled={
                                  frameMode || !supportsReferenceMode || ids(kind).length >= c.referenceLimits[kind]
                                }
                                onSelect={() =>
                                  setRequest({ id: Date.now(), kind, action })
                                }
                              >
                                {labels[kind]}
                              </Menu.Item>
                            ))}
                          </Menu.SubContent>
                        </Menu.Portal>
                      </Menu.Sub>
                    ),
                  )}
                  <Menu.Item
                    disabled={frameMode || !supportsReferenceMode || images.length >= c.referenceLimits.image}
                    onSelect={open}
                  >
                    设定卡
                  </Menu.Item>
                  {c.referenceContext && (
                    <Menu.Item onSelect={() => setTaskDialog({})}>
                      引用任务输出
                    </Menu.Item>
                  )}
                </Menu.Content>
              </Menu.Portal>
            </Menu.Root>
            <span role="status">{(["image", "audio", "video"] as Media[]).filter(kind => ids(kind).length || c.referenceLimits[kind] > 0).map(kind => `${{image:"图",audio:"音频",video:"视频"}[kind]} ${c.participation.counts[kind] ?? 0}/${c.referenceLimits[kind] ?? 0}`).join(" · ")}</span>
            {expandControl}
          </div>
          <div
            className={`reference-strip-media${dropActive ? " is-reference-dragover" : ""}`}
            role="group"
            aria-label="固定参考素材"
            onDragOverCapture={dropHandlers?.onDragOver}
            onDropCapture={dropHandlers?.onDrop}
          >
            {frames.map((frame) => (
              <ProjectMediaPicker
                key={frame}
                compactStrip
                hideUploadWhenSelected
                minimal
                label={frameLabels[frame]}
                projectId={c.projectId}
                registerImage={c.referenceContext?.registerReferenceImage}
                referenceCardIds={referenceCardIdsForInputs(c)}
                dropTargetKey={c.canvasNodeId}
                value={frameValue(frame)}
                linkedValue={c.framesOnly ? frameValue(frame).filter(id => c.linkedAssetIds.image.includes(id)) : []}
                disabled={!frameActive(frame)}
                max={c.referenceLimits.image > (frame === "first" ? 0 : 1) ? 1 : 0}
                itemUnavailableReason={(file) => {
                  if (!frameActive(frame)) return "当前生成模式不使用此画面";
                  if (c.omittedAssetIds.includes(file.id)) return "这次不用";
                  if (c.referenceLimits.image <= (frame === "first" ? 0 : 1)) return "超过当前模型的图片数量上限";
                  const accepted = c.videoCapabilities?.reference_mime_types?.image;
                  if (accepted?.length && !accepted.includes(file.mime_type)) return "当前模型不支持此素材格式";
                }}
                excludedAssetIds={c.excludedAssetIds}
                addRequest={request?.kind === frame ? request : undefined}
                onFilesLoaded={c.rememberPromptFiles}
                onInvalidSelection={c.invalidSelection}
                onChange={(next) => changeFrame(frame, next)}
                uploadLabel={frameLabels[frame]}
                renderItemTools={(file) => <>
                  <span className="reference-media-caption" title={titleFor(file.id)}>{frameLabels[frame]}</span>
                  <ReferenceAssetDetails
                    title={titleFor(file.id)}
                    omitted={c.omittedAssetIds.includes(file.id)}
                    onToggleUse={frameActive(frame) && c.referenceLimits.image > (frame === "first" ? 0 : 1)
                      ? () => toggleParticipation(file.id) : undefined}
                    onRemove={() => removeFrame(frame)}
                    onReplace={frameActive(frame) &&
                      c.referenceLimits.image > (frame === "first" ? 0 : 1) &&
                      !(c.framesOnly && c.linkedAssetIds.image.includes(file.id))
                      ? (action) => setRequest({ id: Date.now(), kind: frame, action })
                      : undefined}
                  />
                </>}
              />
            ))}
            {activeKinds.map((kind) => (
              <ProjectMediaPicker
                key={kind}
                compactStrip
                referenceCardIds={referenceCardIdsForInputs(c)}
                minimal
                label={labels[kind]}
                kind={kind}
                projectId={c.projectId}
                registerImage={c.referenceContext?.registerReferenceImage}
                dropTargetKey={c.canvasNodeId}
                value={kind === "image" ? ids(kind) : selections[kind]}
                linkedValue={c.linkedAssetIds[kind]}
                max={c.referenceLimits[kind] ?? 0}
                multiple
                disabled={!referenceMode && (frameMode || ids(kind).length > 0 || !supportsReferenceMode)}
                itemUnavailableReason={file => unavailableReason(kind, file.id, file.mime_type)}
                excludedAssetIds={c.excludedAssetIds}
                addRequest={request?.kind === kind ? request : undefined}
                onFilesLoaded={c.rememberPromptFiles}
                onInvalidSelection={c.invalidSelection}
                onChange={(next, design) => change(kind, next, design)}
                onRemove={
                  c.referenceContext ? (id) => remove(kind, id) : undefined
                }
                onReorder={kind === "image" ? c.reorderImages : undefined}
                renderItemTools={(file, order) => {
                  const input = c.referenceInputs.find(
                    (item) => item.assetId === file.id,
                  );
                  const value =
                    c.referenceSubjects?.[c.subjectKey(file.id)] ??
                    c.referenceSubjects?.[`asset:${file.id}`] ??
                    "";
                  return (
                    <>
                      {referenceMode && kind === "image" && supportsSubjects ? (
                        <ReferenceSubjectEditor
                          disabled={
                            c.referenceSubjects === null &&
                            Boolean(c.effectiveSubject.trim())
                          }
                          value={value}
                          title={titleFor(file.id)}
                          onChange={(target) =>
                            c.changeReferenceSubject(file.id, target)
                          }
                        />
                      ) : (
                        <span
                          className="reference-media-caption"
                          title={titleFor(file.id)}
                        >
                          {kind === "image" ? titleFor(file.id) : labels[kind]}
                        </span>
                      )}
                      <ReferenceAssetDetails
                        title={titleFor(file.id)}
                        omitted={c.omittedAssetIds.includes(file.id)}
                        onToggleUse={referenceMode && c.referenceLimits[kind] > 0
                          ? () => toggleParticipation(file.id) : undefined}
                        input={input}
                        subject={value ? subjectLabel(value) : undefined}
                        order={kind === "image" ? order : undefined}
                        onManage={
                          input
                            ? () => setTaskDialog({ edge: input.edge })
                            : undefined
                        }
                        onRemove={() => remove(kind, file.id)}
                      >
                        {details(file.id)}
                      </ReferenceAssetDetails>
                    </>
                  );
                }}
              />
            ))}
            {missing.map((input) => (
              <button
                type="button"
                key={input.key}
                className="reference-pending"
                onClick={() => setTaskDialog({ edge: input.edge })}
                title={`${input.title} · ${input.error ?? "读取中"}`}
              >
                <strong>{input.title}</strong>
                <small>
                  {input.kind === "text" ? "文本上下文 · " : ""}
                  {input.loading
                    ? "读取中…"
                    : (input.error ?? `v${input.version}`)}
                </small>
              </button>
            ))}
            {activeKinds
              .flatMap((kind) =>
                ids(kind).filter(
                  (id) =>
                    !c.availableReferenceFiles.some((file) => file.id === id),
                ),
              )
              .map((id) => (
                <span key={id} className="reference-missing">
                  {titleFor(id)}
                  <small>素材暂不可读，保留引用</small>
                  {activeKinds
                    .filter((kind) => ids(kind).includes(id))
                    .map((kind) => (
                      <button
                        type="button"
                        key={kind}
                        onClick={() => remove(kind, id)}
                      >
                        移除
                      </button>
                    ))}
                </span>
              ))}
          </div>
          {c.participation.error && <p role="alert">{c.participation.error}</p>}
          {taskDialog && c.referenceContext && c.canvasNodeId && (
            <TaskOutputReferenceDialog
              projectId={c.projectId}
              nodeId={c.canvasNodeId}
              context={c.referenceContext}
              edge={taskDialog.edge}
              onClose={() => setTaskDialog(undefined)}
            />
          )}
        </section>
      )}
    </VideoDesignReferences>
  );
}
