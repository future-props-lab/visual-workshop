import { DetailsPopover } from "@shared/ui/DetailsPopover";
import { DeclaredModelParameters } from "./DeclaredModelParameters";
import { GenerationRequestControls } from "./generationRequestControls";
import { VideoReferenceStrip } from "./VideoReferenceStrip";
import { VideoModelDescription } from "./VideoModelDescription";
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
import { ProviderIcon } from "@fpl/core-ui";
import { type VideoMode } from "@features/visual-workshop/generation/options";
import { GenerationPromptField } from "./GenerationPromptField";
import { promptReferenceSlotsForInputs } from "./promptReferenceSlots";
import { InputReferenceDiff } from "./InputDiff";
import { GenerationSpinner } from "./GenerationActivity";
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
  const modeLabels: Array<{ value: VideoMode; label: string }> = [
    { value: "text", label: "文生视频" },
    { value: "image", label: "图生视频" },
    { value: "frames", label: "首尾帧" },
    { value: "reference", label: controller.videoCapabilities?.supports_prompt === false ? "素材驱动" : "全能参考" },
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
    references,
    setReferences,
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
    Math.min(maximumDuration, duration ?? minimumDuration),
  );
  const durationProgress =
    maximumDuration > minimumDuration
      ? ((sliderDuration - minimumDuration) /
          (maximumDuration - minimumDuration)) *
        100
      : 0;
  const supportsReferenceMode =
    !controller.videoCapabilities?.supported_modes ||
    controller.videoCapabilities.supported_modes.includes("reference");
  const acceptsReferenceDrop =
    isReferenceMode || (videoMode === "text" && supportsReferenceMode);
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
        disabled: !acceptsReferenceDrop,
        onChange: changeImages,
      },
      {
        kind: "video",
        value: videoReferences,
        linkedValue: linkedAssetIds.video,
        multiple: true,
        max: referenceLimits.video,
        disabled: !acceptsReferenceDrop,
        onChange: changeVideos,
      },
      {
        kind: "audio",
        value: audioReferences,
        linkedValue: linkedAssetIds.audio,
        multiple: true,
        max: referenceLimits.audio,
        disabled: !acceptsReferenceDrop,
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
            hasLinkedVideoReferences && supportsReferenceMode &&
            !controller.framesOnly &&
            mode.value !== "reference",
        }))}
      onChange={(value) => {
        setVideoMode(value as VideoMode);
        persistDraft({ mode: value }, true);
      }}
    />
  );
  const expandControl = controller.layout !== "workbench" && (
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
      className={`canvas-generation-drawer is-compact video-node-composer generation-composer${composerExpanded ? " is-expanded" : ""}`}
      aria-label="节点 AI 生成"
    >
      <form className="video-node-composer-form" onSubmit={submit} inert={controller.promptVersions?.busy || undefined}>
        <div className="video-composer-body">
          <ProjectReferenceIssues issues={controller.referenceIssues} />
          {controller.promptVersions?.comparing ? <InputReferenceDiff versions={controller.promptVersions}
            current={controller.inputReferences} projectId={projectId} context={controller.referenceContext} /> : <>
          <VideoReferenceStrip
            controller={controller}
            dropHandlers={acceptsReferenceDrop ? referenceDrop.handlers : undefined}
            dropActive={referenceDrop.active}
            expandControl={expandControl}
          />
          </>}
          <ReferenceDropNotice notice={dropNotice} />
          {referenceDrop.dialogs}
          {referenceDrop.feedback}
          <TransferFeedback progress={referenceDrop.progress} />
          {!isReferenceMode &&
            controller.videoCapabilities?.supports_video_subject_to_replace && (
              <VideoSubjectControl
                value={controller.workflowValues.video_subject_to_replace ?? ""}
                onChange={controller.changeVideoSubject}
                onBlur={() => persistDraft({}, true)}
              />
            )}
            <div className={`video-composer-prompt${controller.videoCapabilities?.supports_prompt === false ? " is-prompt-unused" : ""}`}>
              <GenerationPromptField
                unused={controller.videoCapabilities?.supports_prompt === false}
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

        <footer className="video-composer-footer" inert={controller.promptVersions?.comparing || undefined}>
          <span className="video-composer-kind">
            <Video aria-hidden />
            视频生成
          </span>
          <CustomSelect
            className="video-composer-model"
            menuMinWidth={300}
            ariaLabel="生成模型"
            tooltip={controller.selectedModel ? <VideoModelDescription model={controller.selectedModel} /> : undefined}
            value={modelId}
            disabled={options.isLoading || models.length === 0}
            options={
              models.length
                ? models.map((model) => ({
                    value: model.id,
                    label: model.label,
                    description: model.provider_name,
                    icon: (
                      <ProviderIcon
                        kind={model.provider_kind ?? ""}
                        icon={model.icon}
                        size={18}
                      />
                    ),
                  }))
                : [{ value: "", label: "暂无可用模型", disabled: true }]
            }
            onChange={controller.selectModel}
          />
          {modeControl}
          <DetailsPopover className="video-composer-parameters">
            <summary role="button" aria-label="视频参数">
              <Settings2 aria-hidden />
              {!Object.keys(controller.declaredFields).length ? "参数定义缺失" : controller.selectedModel?.parameter_fields ? "高级设置" : controller.videoCapabilities?.supports_duration === false
                ? `${resolution.replace("x", " × ")} · 随输入视频`
                : workflowCapabilities
                  ? `${duration == null ? "选择时长" : `${duration}S`} · ${workflowCapabilities.supports_ratio ? ratio : `${controller.workflowValues.width ?? workflowCapabilities.parameters.width?.default} × ${controller.workflowValues.height ?? workflowCapabilities.parameters.height?.default}`}`
                  : `${controller.effectiveRatio === "adaptive" ? "自适应" : controller.effectiveRatio} · ${duration === -1 ? "自动时长" : `${duration}S`} · ${resolution.toUpperCase()}`}
              <ChevronDown aria-hidden />
            </summary>
            <div className="video-parameter-popover">
              {!Object.keys(controller.declaredFields).length ? <p role="alert">接口参数定义不完整，请补齐后生成。</p> : controller.selectedModel?.parameter_fields ? <DeclaredModelParameters groupOptional={false} fields={controller.declaredFields} values={controller.modelParameters} onChange={controller.setModelParameters} /> : <>
              {workflowCapabilities ? (
                <label className="declared-parameter-field">
                  <span>时长（秒）</span>
                  <CustomSelect ariaLabel="视频时长" value={duration == null ? "" : String(duration)}
                    placeholder="请选择时长" options={controller.videoOptions.durations}
                    onChange={value => { setDuration(Number(value)); persistDraft({duration: Number(value)}, true); }} />
                </label>
              ) : controller.videoCapabilities?.supports_duration === false ? (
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
                !workflowCapabilities && (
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
                      placeholder="请重新选择分辨率"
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
                  ratio={ratio}
                  onRatioChange={(value) => {
                    const next = value as typeof ratio;
                    setRatio(next);
                    persistDraft({ratio:next},true);
                  }}
                />
              )}
              </>}
            </div>
          </DetailsPopover>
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
