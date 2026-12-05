import { GenerationRequestControls } from "./generationRequestControls";
import { referenceCardIdsForInputs } from "./referenceCardLinks";
import { VideoReferenceStrip } from "./VideoReferenceStrip";
import { VideoContextReferences } from "./VideoContextReferences";
import { VideoDesignReferences } from "./VideoDesignReferences";
import { ProjectReferenceIssues } from "./ProjectReferenceIssues";
import { useId, useState, type CSSProperties } from "react";
import {
  ArrowUp,
  ChevronDown,
  Maximize2,
  Minimize2,
  Settings2,
  Video,
} from "lucide-react";
import {
  VideoSeedControl,
  VideoSubjectControl,
  WorkflowVideoControls,
} from "@features/models";
import { CustomSelect } from "@shared/ui/CustomSelect";
import { type VideoMode } from "@features/visual-workshop/generation/options";
import { GenerationPromptField } from "./GenerationPromptField";
import { promptReferenceSlotsForInputs } from "./promptReferenceSlots";
import { InputReferenceDiff } from "./InputDiff";
import { GenerationSpinner } from "./GenerationActivity";
import { ProjectMediaPicker } from "@features/visual-workshop/generation/ProjectMediaPicker";
import { ReferenceDropNotice } from "@features/visual-workshop/generation/ReferenceDropNotice";
import { TransferFeedback } from "@shared/ui/TransferFeedback";
import { useGenerationDrawerController } from "@features/visual-workshop/generation/useGenerationDrawerController";
import {
  useProjectReferenceDrop,
  type ReferenceDropNotice as ReferenceDropNoticeState,
} from "./useProjectReferenceDrop";

export function CompactVideoGenerationDrawer({
  controller,
}: {
  controller: ReturnType<typeof useGenerationDrawerController>;
}) {
  const referenceCardIds = referenceCardIdsForInputs(controller);
  const modeLabels: Array<{ value: VideoMode; label: string }> = [
    { value: "text", label: "文生视频" },
    { value: "image", label: "图生视频" },
    { value: "frames", label: "首尾帧" },
    { value: "reference", label: "全能参考" },
  ];
  const {
    projectId,
    modelId,
    prompt,
    setPrompt,
    videoMode,
    setVideoMode,
    duration,
    setDuration,
    resolution,
    setResolution,
    ratio,
    setRatio,
    watermark,
    setWatermark,
    generateAudio,
    setGenerateAudio,
    firstFrame,
    setFirstFrame,
    lastFrame,
    setLastFrame,
    references,
    setReferences,
    reorderImages,
    audioReferences,
    setAudioReferences,
    videoReferences,
    setVideoReferences,
    composerExpanded,
    setComposerExpanded,
    notice,
    promptAssets,
    linkedAssetIds,
    rememberPromptFiles,
    options,
    models,
    workflowCapabilities,
    referenceLimits,
    persistDraft,
    invalidSelection,
    createMutation,
    generating,
    submit,
    hasLinkedVideoReferences,
  } = controller;
  const isReferenceMode = videoMode === "reference";
  const characterReplacement =
    controller.videoCapabilities?.uses_temporary_reference_urls;
  const minimumDuration =
    controller.videoCapabilities?.duration_min ??
    (workflowCapabilities ? 4 : 2);
  const maximumDuration = controller.videoCapabilities?.duration_max ?? 15;
  const durationInputId = useId();
  const durationLabel = controller.videoCapabilities?.duration_label ?? "时长";
  const sliderDuration = Math.max(
    minimumDuration,
    Math.min(maximumDuration, duration),
  );
  const durationProgress =
    maximumDuration > minimumDuration
      ? ((sliderDuration - minimumDuration) /
          (maximumDuration - minimumDuration)) *
        100
      : 0;
  const hasFrameReferences = firstFrame.length > 0 || lastFrame.length > 0;
  const hasOmniReferences =
    references.length > 0 ||
    videoReferences.length > 0 ||
    audioReferences.length > 0 ||
    linkedAssetIds.image.length > 0 ||
    linkedAssetIds.video.length > 0 ||
    linkedAssetIds.audio.length > 0;
  const showUnifiedReferenceBar =
    isReferenceMode ||
    (videoMode === "text" &&
      !hasFrameReferences &&
      !hasOmniReferences &&
      (!controller.videoCapabilities?.supported_modes ||
        controller.videoCapabilities.supported_modes.includes("reference")) &&
      Object.values(referenceLimits).some((limit) => limit > 0));
  const showReferenceBar =
    videoMode !== "text" || hasFrameReferences || hasOmniReferences;
  const changeImages = (
    value: string[],
    design?: NonNullable<typeof controller.designReferences>[number],
  ) => {
    setReferences(value);
    if (videoMode === "text" && value.length) setVideoMode("reference");
    persistDraft(
      {
        reference_asset_ids: value,
        ...(design
          ? {
              design_references: [
                ...controller.designReferences.filter(
                  (item) => item.asset_id !== design.asset_id,
                ),
                design,
              ],
            }
          : {}),
        ...(videoMode === "text" && value.length ? { mode: "reference" } : {}),
      },
      true,
    );
  };
  const changeVideos = (value: string[]) => {
    setVideoReferences(value);
    if (videoMode === "text" && value.length) setVideoMode("reference");
    persistDraft(
      {
        video_asset_ids: value,
        ...(videoMode === "text" && value.length ? { mode: "reference" } : {}),
      },
      true,
    );
  };
  const changeAudio = (value: string[]) => {
    setAudioReferences(value);
    if (videoMode === "text" && value.length) setVideoMode("reference");
    persistDraft(
      {
        audio_asset_ids: value,
        ...(videoMode === "text" && value.length ? { mode: "reference" } : {}),
      },
      true,
    );
  };
  const [dropNotice, setDropNotice] = useState<ReferenceDropNoticeState | null>(
    null,
  );
  const referenceDrop = useProjectReferenceDrop({
    projectId,
    targetKey: controller.canvasNodeId,
    registerImage: controller.referenceContext?.registerReferenceImage,
    onFilesLoaded: controller.rememberPromptFiles,
    files: controller.availableReferenceFiles,
    excludedAssetIds: controller.excludedAssetIds,
    onResult: setDropNotice,
    selections: [
      {
        kind: "image",
        value: references,
        linkedValue: linkedAssetIds.image,
        multiple: true,
        max: referenceLimits.image,
        disabled: !showUnifiedReferenceBar,
        onChange: changeImages,
      },
      {
        kind: "video",
        value: videoReferences,
        linkedValue: linkedAssetIds.video,
        multiple: true,
        max: referenceLimits.video,
        disabled: !showUnifiedReferenceBar,
        onChange: changeVideos,
      },
      {
        kind: "audio",
        value: audioReferences,
        linkedValue: linkedAssetIds.audio,
        multiple: true,
        max: referenceLimits.audio,
        disabled: !showUnifiedReferenceBar,
        onChange: changeAudio,
      },
    ],
  });
  const modeControl = (
    <CustomSelect
      className="video-mode-select"
      ariaLabel="视频生成方式"
      value={videoMode}
      options={modeLabels
        .filter(
          (mode) =>
            (!workflowCapabilities ||
              ["text", "reference"].includes(mode.value)) &&
            (!controller.videoCapabilities?.supported_modes ||
              controller.videoCapabilities.supported_modes.includes(
                mode.value,
              )),
        )
        .map((mode) => ({
          ...mode,
          disabled:
            hasLinkedVideoReferences &&
            !controller.framesOnly &&
            mode.value !== "reference",
        }))}
      onChange={(value) => {
        setVideoMode(value as VideoMode);
        persistDraft({ mode: value }, true);
      }}
    />
  );
  const expandControl = (
    <button
      type="button"
      className="video-composer-close"
      aria-label={composerExpanded ? "收起视频生成器" : "展开视频生成器"}
      title={composerExpanded ? "收起" : "展开"}
      onClick={() => setComposerExpanded((current) => !current)}
    >
      {composerExpanded ? <Minimize2 aria-hidden /> : <Maximize2 aria-hidden />}
    </button>
  );
  return (
    <aside
      className={`canvas-generation-drawer is-compact video-node-composer${composerExpanded ? " is-expanded" : ""}`}
      aria-label="节点 AI 生成"
    >
      <form className="video-node-composer-form" onSubmit={submit} inert={controller.promptVersions?.busy || undefined}>
        <div className="video-composer-body">
          <ProjectReferenceIssues issues={controller.referenceIssues} />
          {controller.promptVersions?.comparing ? <InputReferenceDiff versions={controller.promptVersions}
            current={controller.inputReferences} projectId={projectId} context={controller.referenceContext} /> : <>
          {!showUnifiedReferenceBar && (
            <header className="reference-strip-toolbar">
              {modeControl}
              <VideoContextReferences controller={controller} />
              {expandControl}
            </header>
          )}
          {!showUnifiedReferenceBar && controller.lockedKind === "video" && (
            <VideoDesignReferences controller={controller} />
          )}
          {showUnifiedReferenceBar ? (
            <VideoReferenceStrip
              controller={controller}
              dropHandlers={referenceDrop.handlers}
              dropActive={referenceDrop.active}
              modeControl={modeControl}
              expandControl={expandControl}
            />
          ) : showReferenceBar ? (
            <div
              className={`video-composer-reference${referenceDrop.active ? " is-reference-dragover" : ""}`}
              {...referenceDrop.handlers}
              onDragOverCapture={
                isReferenceMode ? referenceDrop.handlers.onDragOver : undefined
              }
              onDropCapture={
                isReferenceMode ? referenceDrop.handlers.onDrop : undefined
              }
              role="group"
              aria-label="固定参考素材"
            >
              {videoMode === "image" ||
              (firstFrame.length > 0 && videoMode !== "frames") ? (
                <ProjectMediaPicker
                  registerImage={
                    controller.referenceContext?.registerReferenceImage
                  }
                  referenceCardIds={referenceCardIds}
                  excludedAssetIds={controller.excludedAssetIds}
                  onDropResult={setDropNotice}
                  projectId={projectId}
                  dropTargetKey={controller.canvasNodeId}
                  label="起始画面"
                  tileLabel="起始画面"
                  minimal
                  showLabel={controller.layout === "workbench"}
                  value={firstFrame}
                  disabled={videoMode !== "image"}
                  onChange={(value) => {
                    setFirstFrame(value);
                    persistDraft(
                      { first_frame_asset_id: value[0] ?? null },
                      true,
                    );
                  }}
                  onFilesLoaded={rememberPromptFiles}
                  onInvalidSelection={invalidSelection}
                />
              ) : null}
              {videoMode === "frames" ? (
                <>
                  <ProjectMediaPicker
                    registerImage={
                      controller.referenceContext?.registerReferenceImage
                    }
                    referenceCardIds={referenceCardIds}
                    excludedAssetIds={controller.excludedAssetIds}
                    onDropResult={setDropNotice}
                    projectId={projectId}
                    dropTargetKey={controller.canvasNodeId}
                    label="首帧"
                    tileLabel="首帧"
                    minimal
                    showLabel={controller.layout === "workbench"}
                    value={firstFrame}
                    onChange={(value) => {
                      setFirstFrame(value);
                      persistDraft(
                        { first_frame_asset_id: value[0] ?? null },
                        true,
                      );
                    }}
                    onFilesLoaded={rememberPromptFiles}
                    onInvalidSelection={invalidSelection}
                  />
                  <ProjectMediaPicker
                    registerImage={
                      controller.referenceContext?.registerReferenceImage
                    }
                    referenceCardIds={referenceCardIds}
                    excludedAssetIds={controller.excludedAssetIds}
                    onDropResult={setDropNotice}
                    projectId={projectId}
                    dropTargetKey={controller.canvasNodeId}
                    label="尾帧（可选）"
                    tileLabel="尾帧·可选"
                    minimal
                    showLabel={controller.layout === "workbench"}
                    value={lastFrame}
                    onChange={(value) => {
                      setLastFrame(value);
                      persistDraft(
                        { last_frame_asset_id: value[0] ?? null },
                        true,
                      );
                    }}
                    onFilesLoaded={rememberPromptFiles}
                    onInvalidSelection={invalidSelection}
                  />
                </>
              ) : null}
              {lastFrame.length > 0 && videoMode !== "frames" ? (
                <ProjectMediaPicker
                  registerImage={
                    controller.referenceContext?.registerReferenceImage
                  }
                  referenceCardIds={referenceCardIds}
                  excludedAssetIds={controller.excludedAssetIds}
                  onDropResult={setDropNotice}
                  projectId={projectId}
                  dropTargetKey={controller.canvasNodeId}
                  label="尾帧"
                  tileLabel="尾帧"
                  minimal
                  showLabel={controller.layout === "workbench"}
                  value={lastFrame}
                  disabled
                  onChange={(value) => {
                    setLastFrame(value);
                    persistDraft(
                      { last_frame_asset_id: value[0] ?? null },
                      true,
                    );
                  }}
                  onFilesLoaded={rememberPromptFiles}
                  onInvalidSelection={invalidSelection}
                />
              ) : null}
              {isReferenceMode || hasOmniReferences ? (
                <>
                  {isReferenceMode ||
                  references.length ||
                  linkedAssetIds.image.length ? (
                    <ProjectMediaPicker
                      registerImage={
                        controller.referenceContext?.registerReferenceImage
                      }
                      referenceCardIds={referenceCardIds}
                      excludedAssetIds={controller.excludedAssetIds}
                      onDropResult={setDropNotice}
                      projectId={projectId}
                      dropTargetKey={controller.canvasNodeId}
                      label={characterReplacement ? "角色参考图" : "参考图片"}
                      tileLabel="图片"
                      onReorder={
                        !characterReplacement || referenceLimits.image > 1
                          ? reorderImages
                          : undefined
                      }
                      minimal
                      showLabel={controller.layout === "workbench"}
                      value={references}
                      linkedValue={linkedAssetIds.image}
                      multiple
                      max={referenceLimits.image}
                      disabled={!isReferenceMode}
                      onChange={changeImages}
                      onFilesLoaded={rememberPromptFiles}
                      onInvalidSelection={invalidSelection}
                    />
                  ) : null}
                  {(isReferenceMode && referenceLimits.video > 0) ||
                  videoReferences.length ||
                  linkedAssetIds.video.length ? (
                    <ProjectMediaPicker
                      registerImage={
                        controller.referenceContext?.registerReferenceImage
                      }
                      referenceCardIds={referenceCardIds}
                      excludedAssetIds={controller.excludedAssetIds}
                      onDropResult={setDropNotice}
                      projectId={projectId}
                      dropTargetKey={controller.canvasNodeId}
                      label={characterReplacement ? "源视频" : "参考视频"}
                      tileLabel={characterReplacement ? "源视频" : "视频"}
                      kind="video"
                      minimal
                      showLabel={controller.layout === "workbench"}
                      value={videoReferences}
                      linkedValue={linkedAssetIds.video}
                      multiple
                      max={referenceLimits.video}
                      disabled={!isReferenceMode}
                      onChange={changeVideos}
                      onFilesLoaded={rememberPromptFiles}
                      onInvalidSelection={invalidSelection}
                    />
                  ) : null}
                  {(isReferenceMode && referenceLimits.audio > 0) ||
                  audioReferences.length ||
                  linkedAssetIds.audio.length ? (
                    <ProjectMediaPicker
                      registerImage={
                        controller.referenceContext?.registerReferenceImage
                      }
                      referenceCardIds={referenceCardIds}
                      excludedAssetIds={controller.excludedAssetIds}
                      onDropResult={setDropNotice}
                      projectId={projectId}
                      dropTargetKey={controller.canvasNodeId}
                      label="参考音频"
                      tileLabel="音频"
                      kind="audio"
                      minimal
                      showLabel={controller.layout === "workbench"}
                      value={audioReferences}
                      linkedValue={linkedAssetIds.audio}
                      multiple
                      max={referenceLimits.audio}
                      disabled={!isReferenceMode}
                      onChange={changeAudio}
                      onFilesLoaded={rememberPromptFiles}
                      onInvalidSelection={invalidSelection}
                    />
                  ) : null}
                </>
              ) : null}
            </div>
          ) : null}
          </>}
          <ReferenceDropNotice notice={dropNotice} />
          {referenceDrop.dialogs}
          {referenceDrop.feedback}
          <TransferFeedback progress={referenceDrop.progress} />
          {!showUnifiedReferenceBar &&
            controller.videoCapabilities?.supports_video_subject_to_replace && (
              <VideoSubjectControl
                value={controller.workflowValues.video_subject_to_replace ?? ""}
                onChange={controller.changeVideoSubject}
                onBlur={() => persistDraft({}, true)}
              />
            )}
          {controller.videoCapabilities?.supports_prompt !== false && (
            <div className="video-composer-prompt">
              <GenerationPromptField
                key={`${projectId}:${controller.canvasNodeId ?? ""}`}
                versions={controller.promptVersions}
                value={prompt}
                maxLength={
                  controller.videoCapabilities?.max_prompt_length ?? 6000
                }
                assets={promptAssets}
                referenceSlots={promptReferenceSlotsForInputs(controller)}
                label="视频提示词"
                placeholder={
                  characterReplacement
                    ? "提示词可留空，也可指定哪张图替换哪个角色"
                    : "描述您的修改或生成需求…"
                }
                canvasHistoryShortcuts
                onChange={setPrompt}
                onBlur={() => persistDraft({}, true)}
              />
            </div>
          )}
        </div>

        <GenerationRequestControls pending={controller.requestPending} busy={controller.isSubmitting} recover={controller.recoverPending} allowNew={controller.allowNewGeneration} />
        {notice ? (
          <div
            className="generation-notice video-composer-notice"
            role="status"
          >
            {notice}
          </div>
        ) : null}

        <footer className="video-composer-footer">
          <span className="video-composer-kind">
            <Video aria-hidden />
            视频生成
          </span>
          <CustomSelect
            className="video-composer-model"
            menuMinWidth={320}
            ariaLabel="生成模型"
            value={modelId}
            disabled={options.isLoading || models.length === 0}
            options={
              models.length
                ? models.map((model) => ({
                    value: model.id,
                    label: model.label,
                    description: model.slug,
                  }))
                : [{ value: "", label: "暂无可用模型", disabled: true }]
            }
            onChange={controller.selectModel}
          />
          <details className="video-composer-parameters">
            <summary role="button" aria-label="视频参数">
              <Settings2 aria-hidden />
              {controller.videoCapabilities?.supports_duration === false
                ? `${resolution.replace("x", " × ")} · 随输入视频`
                : workflowCapabilities
                  ? `${duration}S · ${workflowCapabilities.supports_ratio ? ratio : `${controller.workflowValues.width ?? workflowCapabilities.parameters.width?.default} × ${controller.workflowValues.height ?? workflowCapabilities.parameters.height?.default}`}`
                  : `${controller.effectiveRatio === "adaptive" ? "自适应" : controller.effectiveRatio} · ${duration === -1 ? "自动时长" : `${duration}S`} · ${resolution.toUpperCase()}`}
              <ChevronDown aria-hidden />
            </summary>
            <div className="video-parameter-popover">
              {controller.videoCapabilities?.supports_duration === false ? (
                <p>时长随输入视频</p>
              ) : (
                <div className="video-duration-control">
                  <div className="video-duration-head">
                    <label htmlFor={durationInputId}>{durationLabel}</label>
                    <span className="video-duration-value">
                      {controller.videoCapabilities?.supports_auto_duration && (
                        <button
                          type="button"
                          className="video-duration-auto"
                          aria-pressed={duration === -1}
                          onClick={() => {
                            const value =
                              duration === -1 ? minimumDuration : -1;
                            setDuration(value);
                            persistDraft({ duration: value }, true);
                          }}
                        >
                          自动时长
                        </button>
                      )}
                      <output htmlFor={durationInputId}>
                        {duration === -1 ? "自动" : `${duration} 秒`}
                      </output>
                    </span>
                  </div>
                  <div className="video-duration-track">
                    <input
                      id={durationInputId}
                      type="range"
                      aria-label={durationLabel}
                      min={minimumDuration}
                      max={maximumDuration}
                      step="1"
                      value={sliderDuration}
                      disabled={
                        duration === -1 || maximumDuration === minimumDuration
                      }
                      style={
                        {
                          "--video-duration-progress": `${durationProgress}%`,
                        } as CSSProperties
                      }
                      onChange={(event) => {
                        const value = Number(event.target.value);
                        setDuration(value);
                        persistDraft({ duration: value });
                      }}
                      onPointerUp={() => persistDraft({}, true)}
                      onBlur={() => persistDraft({}, true)}
                    />
                  </div>
                  <span className="video-duration-limits" aria-hidden="true">
                    <span>{minimumDuration} 秒</span>
                    <span>{maximumDuration} 秒</span>
                  </span>
                </div>
              )}
              {controller.videoCapabilities?.supports_ratio !== false &&
                (!workflowCapabilities ||
                  workflowCapabilities.supports_ratio) && (
                  <label>
                    <span>画面比例</span>
                    <CustomSelect
                      ariaLabel="画面比例"
                      className="video-parameter-select"
                      menuMinWidth={0}
                      value={controller.effectiveRatio}
                      options={controller.videoOptions.ratios.map((value) => ({
                        value,
                        label: value === "adaptive" ? "自适应" : value,
                      }))}
                      onChange={(value) => {
                        const next = value as typeof ratio;
                        setRatio(next);
                        persistDraft({ ratio: next }, true);
                      }}
                    />
                  </label>
                )}
              {!workflowCapabilities && (
                <>
                  <label>
                    <span>清晰度</span>
                    <CustomSelect
                      ariaLabel="清晰度"
                      className="video-parameter-select"
                      menuMinWidth={0}
                      value={resolution}
                      options={controller.videoOptions.resolutions.map(
                        (value) => ({ value, label: value.toUpperCase() }),
                      )}
                      onChange={(value) => {
                        const next = value as typeof resolution;
                        setResolution(next);
                        persistDraft({ resolution: next }, true);
                      }}
                    />
                  </label>
                  {controller.videoCapabilities?.supports_watermark !== false &&
                    controller.videoCapabilities?.supports_generate_audio !==
                      false && (
                      <div className="video-parameter-switches">
                        <label>
                          <input
                            type="checkbox"
                            checked={generateAudio}
                            onChange={(event) => {
                              setGenerateAudio(event.target.checked);
                              persistDraft(
                                { generate_audio: event.target.checked },
                                true,
                              );
                            }}
                          />
                          生成音频
                        </label>
                        <label>
                          <input
                            type="checkbox"
                            checked={watermark}
                            onChange={(event) => {
                              setWatermark(event.target.checked);
                              persistDraft(
                                { watermark: event.target.checked },
                                true,
                              );
                            }}
                          />
                          保留水印
                        </label>
                      </div>
                    )}
                </>
              )}
              <VideoSeedControl
                capabilities={controller.videoCapabilities}
                value={controller.workflowValues.seed ?? ""}
                onChange={(seed) => {
                  controller.setWorkflowValues({
                    ...controller.workflowValues,
                    seed,
                  });
                }}
                onCommit={(seed) =>
                  persistDraft(
                    { workflow_parameters: seed === null ? null : { seed } },
                    true,
                  )
                }
              />
              {workflowCapabilities && (
                <WorkflowVideoControls
                  capabilities={workflowCapabilities}
                  values={controller.workflowValues}
                  onChange={controller.changeWorkflowValues}
                />
              )}
            </div>
          </details>
          <button
            className="video-composer-submit"
            disabled={
              controller.promptVersions?.comparing ||
              createMutation.isPending ||
              generating ||
              !modelId ||
              (controller.videoCapabilities?.supports_prompt !== false &&
                (videoMode === "text" ||
                  controller.videoCapabilities?.prompt_required) &&
                !prompt.trim())
            }
            type="submit"
            aria-label={
              generating
                ? "视频生成中"
                : createMutation.isPending
                  ? "正在提交"
                  : "生成视频"
            }
            aria-busy={generating || createMutation.isPending}
          >
            {createMutation.isPending || generating ? (
              <GenerationSpinner />
            ) : (
              <ArrowUp aria-hidden />
            )}
            {controller.layout === "workbench" && (
              <span>
                {generating ? (
                  "生成中"
                ) : createMutation.isPending ? (
                  "提交中"
                ) : (
                  "生成"
                )}
              </span>
            )}
          </button>
        </footer>
      </form>
    </aside>
  );
}
