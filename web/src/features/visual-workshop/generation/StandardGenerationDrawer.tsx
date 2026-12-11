import { VideoReferenceStrip } from "./VideoReferenceStrip";
import { VideoModelDescription } from "./VideoModelDescription";
import { DeclaredModelParameters } from "./DeclaredModelParameters";
import { ProjectReferenceIssues } from "./ProjectReferenceIssues";
import { Image, Sparkles, Video, X } from "lucide-react";
import { GenerationSpinner } from "./GenerationActivity";
import { WorkflowVideoControls } from "@features/models";
import { CustomSelect } from "@shared/ui/CustomSelect";
import { ProviderIcon } from "@fpl/core-ui";
import { GenerationPromptEditor } from "@features/visual-workshop/generation/GenerationPromptEditor";
import { GenerationPromptField } from "./GenerationPromptField";
import { promptReferenceSlotsForInputs } from "./promptReferenceSlots";
import { PromptVersionControls } from "./PromptVersionControls";
import { ProjectMediaPicker } from "@features/visual-workshop/generation/ProjectMediaPicker";
import { useGenerationDrawerController } from "@features/visual-workshop/generation/useGenerationDrawerController";

export function StandardGenerationDrawer({
  controller,
}: {
  controller: ReturnType<typeof useGenerationDrawerController>;
}) {
  const PromptField =
    controller.kind === "video"
      ? GenerationPromptField
      : GenerationPromptEditor;
  const {
    projectId,
    onClose,
    lockedKind,
    compact,
    kind,
    setKind,
    modelId,
    selectModel,
    workflowCapabilities,
    referenceLimits,
    prompt,
    setPrompt,
    size,
    setSize,
    seed,
    setSeed,
    imageReference,
    setImageReference,
    videoMode,
    setVideoMode,
    duration,
    setDuration,
    resolution,
    setResolution,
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
    audioReferences,
    setAudioReferences,
    videoReferences,
    setVideoReferences,
    notice,
    promptAssets,
    rememberPromptFiles,
    options,
    models,
    selectedModel,
    createMutation,
    submit,
  } = controller;
  return (
    <aside
      className={`canvas-generation-drawer${compact ? " is-compact" : ""}`}
      aria-label={lockedKind ? "节点 AI 生成" : "AI 生成"}
    >
      <header>
        <div>
          <strong>AI 生成</strong>
          <small>生成完成后自动保存输出版本</small>
        </div>
        <button aria-label="关闭 AI 生成" onClick={onClose}>
          <X aria-hidden />
        </button>
      </header>
      {!lockedKind ? (
        <div className="generation-kind-tabs" role="tablist">
          <button
            type="button"
            role="tab"
            aria-selected={kind === "image"}
            className={kind === "image" ? "active" : ""}
            onClick={() => setKind("image")}
          >
            <Image aria-hidden /> 图片
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={kind === "video"}
            className={kind === "video" ? "active" : ""}
            onClick={() => setKind("video")}
          >
            <Video aria-hidden /> 视频
          </button>
        </div>
      ) : null}
      <form className="generation-form" onSubmit={submit}>
        <ProjectReferenceIssues issues={controller.referenceIssues} />
        <label>
          <span>模型</span>
          <CustomSelect
            ariaLabel="生成模型"
            tooltip={kind === "video" && selectedModel ? <VideoModelDescription model={selectedModel} /> : undefined}
            value={modelId}
            onChange={selectModel}
            disabled={options.isLoading}
            options={
              models.length
                ? models.map((model) => ({
                    value: model.id,
                    label: model.label,
                    description: kind === "video" ? model.slug : undefined,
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
          />
          {kind !== "video" && selectedModel?.description ? (
            <small>{selectedModel.description}</small>
          ) : null}
        </label>
        <div className={`generation-form-prompt${kind === "video" && controller.videoCapabilities?.supports_prompt === false ? " is-prompt-unused" : ""}`}>
          {kind === "video" ? null : controller.promptVersions ? (
            <PromptVersionControls versions={controller.promptVersions} />
          ) : (
            <span>提示词</span>
          )}
          <PromptField
            key={`${projectId}:${controller.canvasNodeId ?? ""}`}
            versions={kind === "video" ? controller.promptVersions : undefined}
            {...(kind === "video" ? {unused: controller.videoCapabilities?.supports_prompt === false} : {})}
            value={prompt}
            assets={promptAssets}
            {...(kind === "video"
              ? { referenceSlots: promptReferenceSlotsForInputs(controller) }
              : {})}
            label={kind === "image" ? "图片提示词" : "视频提示词"}
            placeholder={
              kind === "image" ? "描述要生成的画面…" : "描述镜头、动作和氛围…"
            }
            onChange={setPrompt}
            onBlur={() => controller.persistDraft({}, true)}
          />
        </div>
        {kind === "image" ? (
          <>
            <div className="generation-form-grid">
              {Boolean(selectedModel?.sizes?.length) && <label>
                <span>尺寸</span>
                <CustomSelect
                  ariaLabel="生成尺寸"
                  value={size}
                  onChange={setSize}
                  options={(selectedModel?.sizes ?? []).map((option) => ({
                    value: option,
                    label: option,
                  }))}
                />
              </label>}
              {selectedModel?.supports_seed === true && (
                <label>
                  <span>种子（可选）</span>
                  <input
                    type="number"
                    min="0"
                    placeholder="随机"
                    value={seed}
                    onChange={(event) => setSeed(event.target.value)}
                  />
                </label>
              )}
            </div>
            <VideoReferenceStrip controller={controller} modeControl={<span>输入素材</span>} expandControl={null} />
          </>
        ) : (
          <>
            {controller.selectedModel?.parameter_fields ? <DeclaredModelParameters fields={controller.declaredFields} values={controller.modelParameters} onChange={controller.setModelParameters} /> : <div className="generation-form-grid generation-form-grid-three">
              <label>
                <span>时长</span>
                <CustomSelect
                  ariaLabel="视频时长"
                  value={duration == null ? "" : String(duration)}
                  placeholder="请选择时长"
                  onChange={(value) => setDuration(Number(value))}
                  options={controller.videoOptions.durations}
                />
              </label>
              {!workflowCapabilities && (
                <label>
                  <span>分辨率</span>
                  <CustomSelect
                    ariaLabel="视频分辨率"
                    value={resolution}
                    onChange={(value) =>
                      setResolution(value as typeof resolution)
                    }
                    options={controller.videoOptions.resolutions.map(
                      (value) => ({
                        value,
                        label: value,
                      }),
                    )}
                  />
                </label>
              )}
              {!workflowCapabilities && (
                <label>
                  <span>比例</span>
                  <CustomSelect
                    ariaLabel="视频比例"
                    value={controller.effectiveRatio}
                    onChange={(value) =>
                      setRatio(value as typeof controller.ratio)
                    }
                    options={controller.videoOptions.ratios.map((value) => ({
                      value,
                      label: value === "adaptive" ? "自适应" : value,
                    }))}
                  />
                </label>
              )}
            </div>
            }
            <fieldset className="generation-mode-options">
              <legend>输入方式</legend>
              {(["text", "image", "frames", "reference"] as const)
                .filter(
                  (value) =>
                    (workflowCapabilities ? value === "text" || value === "reference" :
                      (!controller.framesOnly || value === "frames") && controller.videoCapabilities?.supported_modes?.includes(value === "image" ? "frames" : value) === true),
                )
                .map((value) => (
                  <button
                    type="button"
                    className={videoMode === value ? "selected" : ""}
                    aria-pressed={videoMode === value}
                    key={value}
                    onClick={() => setVideoMode(value)}
                  >
                    {value === "text"
                      ? "纯文本"
                      : value === "image"
                        ? "图生视频"
                        : value === "frames"
                          ? "首尾帧"
                          : "参考素材"}
                  </button>
                ))}
            </fieldset>
            <VideoReferenceStrip controller={controller} modeControl={<span>输入素材</span>} expandControl={null} />
            {!workflowCapabilities && !controller.selectedModel?.parameter_fields && controller.videoCapabilities && (
              <div className="generation-switches">
                <label>
                  <input
                    type="checkbox"
                    checked={watermark}
                    onChange={(event) => setWatermark(event.target.checked)}
                  />{" "}
                  保留水印
                </label>
                <label>
                  <input
                    type="checkbox"
                    checked={generateAudio}
                    onChange={(event) => setGenerateAudio(event.target.checked)}
                  />{" "}
                  生成音频
                </label>
              </div>
            )}
            {workflowCapabilities && (
              <WorkflowVideoControls
                capabilities={workflowCapabilities}
                values={controller.workflowValues}
                onChange={controller.changeWorkflowValues}
                ratio={controller.ratio}
                onRatioChange={(value) => setRatio(value as typeof controller.ratio)}
              />
            )}
          </>
        )}
        {notice ? (
          <div className="generation-notice" role="status">
            {notice}
          </div>
        ) : null}
        <button
          className="generation-submit"
          disabled={
            controller.generating || createMutation.isPending || !modelId
          }
          aria-busy={controller.generating || createMutation.isPending}
          type="submit"
        >
          {createMutation.isPending || controller.generating ? (
            <GenerationSpinner />
          ) : (
            <Sparkles aria-hidden />
          )}
          {controller.generating ? (
            "生成中"
          ) : createMutation.isPending ? (
            "正在提交"
          ) : (
            "创建生成任务"
          )}
        </button>
      </form>
    </aside>
  );
}
