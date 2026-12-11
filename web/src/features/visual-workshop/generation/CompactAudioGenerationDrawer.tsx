import { DetailsPopover } from "@shared/ui/DetailsPopover";
import * as Menu from "@radix-ui/react-dropdown-menu";
import { GenerationRequestControls } from "./generationRequestControls";
import { useGenerationSubmission } from "./useGenerationSubmission";
import { captureReferences, attachActiveReferences, referenceDraftPatch, type InputReferences } from "./inputVersions";
import { InputReferenceDiff, InputPromptDiff } from "./InputDiff";
import { type FormEvent, useEffect, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  ChevronDown,
  Music,
  Maximize2,
  Minimize2,
  ArrowUp,
  Settings2,
  Waves,
  X,
} from "lucide-react";
import { ProjectMediaPicker } from "./ProjectMediaPicker";
import { ReferenceAddMenu } from "./ReferenceAddMenu";
import { ReferenceMediaGroup } from "./ReferenceMediaGroup";
import { CustomSelect } from "@shared/ui/CustomSelect";
import { ReferenceDropNotice } from "./ReferenceDropNotice";
import type { ReferenceDropNotice as ReferenceDropNoticeState } from "./useProjectReferenceDrop";
import {
  getGenerationOptions,
  type VisualCanvasAudioGenerationDraft,
} from "@features/visual-workshop/api";
import { visualWorkshopQueryKeys } from "@features/visual-workshop/queryKeys";
import { apiErrorMessage } from "@platform/api/errors";
import type { GenerationDrawerProps } from "./generationDrawerTypes";
import {
  usePromptVersions,
  type PromptVersionState,
} from "./usePromptVersions";
import { PromptVersionControls } from "./PromptVersionControls";
import { GenerationSpinner } from "./GenerationActivity";

export function CompactAudioGenerationDrawer({
  projectId,
  referenceContext,
  canvasNodeId,
  draft,
  onDraftChange,
  onBeforeSubmit,
  onTaskCreated,
  onClose,
  layout = "canvas",
  generating = false,
  linkedAssetIds = { image: [], video: [], audio: [] },
  excludedAssetIds = [],
}: GenerationDrawerProps) {
  const audioDraft = draft as
    VisualCanvasAudioGenerationDraft | null | undefined;
  const [mode, setMode] = useState<"music" | "sfx">(
    audioDraft?.mode ?? "music",
  );
  const [modelId, setModelId] = useState(audioDraft?.model_id ?? "");
  const savePrompt = useRef<
    (next: PromptVersionState, immediate: boolean) => void
  >(() => {});
  const restoring = useRef(false);
  const lastDraft = useRef(audioDraft);
  lastDraft.current = audioDraft;
  const refs = useRef<InputReferences>(captureReferences(audioDraft));
  if (!restoring.current) refs.current = captureReferences(audioDraft, referenceContext?.edges.filter(edge => edge.target_node_id === canvasNodeId) ?? []);
  const restore = useRef<(next: PromptVersionState, value: InputReferences) => Promise<void>>(async () => {});
  const promptVersions = usePromptVersions(audioDraft, (next, immediate) => savePrompt.current(next, immediate),
    { references: () => refs.current, restore: (next, value) => restore.current(next, value) });
  const { prompt, edit: setPrompt } = promptVersions;
  const [theme, setTheme] = useState(audioDraft?.theme ?? "");
  const [style, setStyle] = useState(audioDraft?.style ?? "");
  const [duration, setDuration] = useState(audioDraft?.duration ?? 15);
  const [smartDuration, setSmartDuration] = useState(
    audioDraft?.smart_duration ?? true,
  );
  const [influence, setInfluence] = useState(
    audioDraft?.prompt_influence ?? 0.5,
  );
  const [format, setFormat] = useState<"mp3" | "wav">(
    audioDraft?.output_format ?? "mp3",
  );
  const [references, setReferences] = useState(
    audioDraft?.reference_asset_ids ?? [],
  );
  const [notice, setNotice] = useState("");
  const [dropNotice, setDropNotice] = useState<ReferenceDropNoticeState | null>(
    null,
  );
  const [expanded, setExpanded] = useState(false);
  const [addRequest, setAddRequest] = useState<{ id: number; action: "upload" | "project" }>();
  const options = useQuery({
    queryKey: visualWorkshopQueryKeys.generationOptions,
    queryFn: getGenerationOptions,
  });
  const models = (options.data?.models ?? []).filter(
    (model) =>
      model.kind === "audio" &&
      (mode === "music"
        ? model.slug.includes("music")
        : model.slug.includes("sfx")),
  );
  useEffect(() => {
    const next = audioDraft?.reference_asset_ids ?? [];
    setReferences((current) =>
      current.length === next.length &&
      current.every((id, index) => id === next[index])
        ? current
        : next,
    );
  }, [audioDraft?.reference_asset_ids]);
  useEffect(() => {
    if (!options.isSuccess) return;
    if (models.some((model) => model.id === modelId)) return;
    setModelId(models[0]?.id ?? "");
  }, [modelId, models, options.isSuccess]);
  const saveDraft = (
    immediate = false,
    nextMode = mode,
    changes: Partial<VisualCanvasAudioGenerationDraft> = {},
  ) => {
    if (restoring.current) return;
    const value = {
        model_id: modelId || null,
        mode: nextMode,
        ...promptVersions.read(),
        theme,
        style,
        duration,
        smart_duration: smartDuration,
        prompt_influence: influence,
        output_format: format,
        reference_asset_ids: references,
        ...changes,
      };
    const captured = captureReferences(value, referenceContext?.edges.filter(edge => edge.target_node_id === canvasNodeId) ?? []);
    const next = attachActiveReferences(value, captured);
    refs.current = captured;
    lastDraft.current = next;
    promptVersions.update(() => ({ prompt: next.prompt, prompt_versions: next.prompt_versions, active_prompt_version_id: next.active_prompt_version_id! }), false, false);
    onDraftChange?.(next, immediate);
  };
  savePrompt.current = (next, immediate) => saveDraft(immediate, mode, next);
  restore.current = async (next, value) => {
    if (referenceContext && value.incoming_edges?.some(edge => !referenceContext.nodes.some(node => node.id === edge.source_node_id)))
      throw new Error("输入版本引用的上游节点已不存在，请先修复引用。");
    restoring.current = true;
    const restored = { ...(lastDraft.current ?? audioDraft), ...referenceDraftPatch(value, "audio"), ...next } as VisualCanvasAudioGenerationDraft;
    setReferences(value.reference_asset_ids ?? []);
    if (value.mode === "music" || value.mode === "sfx") setMode(value.mode);
    refs.current = value;
    lastDraft.current = restored;
    try {
      if (canvasNodeId && referenceContext) await referenceContext.replaceNodeInput(canvasNodeId, restored, value.incoming_edges ?? []);
      else onDraftChange?.(restored, true);
    } finally { restoring.current = false; }
  };
  const { createMutation: create, requestPending, recoverPending, allowNewGeneration } = useGenerationSubmission({
    projectId, canvasNodeId, onBeforeSubmit, onTaskCreated, layout, setNotice,
  });
  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (requestPending) { recoverPending(); return; }
    if (promptVersions.comparing) { setNotice("请退出只读对比后再生成。"); return; }
    if (generating || create.isPending) return;
    const prompt = promptVersions.read().prompt;
    if (!modelId) {
      setNotice("请先配置并启用对应的音频生成供应商。");
      return;
    }
    if (!prompt.trim()) {
      setNotice("请输入音乐或音效描述。");
      return;
    }
    saveDraft(true);
    try {
      const revision = await onBeforeSubmit?.();
      create.mutate({ body: {
        kind: "audio",
        model_id: modelId,
        mode,
        prompt: prompt.trim(),
        theme,
        style,
        duration,
        smart_duration: smartDuration,
        prompt_influence: influence,
        output_format: format,
        reference_asset_ids: mode === "music" ? references : [],
        ...(canvasNodeId && typeof revision === "number"
          ? {
              canvas_node_id: canvasNodeId,
              expected_canvas_revision: revision,
            }
          : {}),
      } });
    } catch (error) {
      setNotice(apiErrorMessage(error, "保存画布失败，请重试。"));
    }
  };

  const changeMode = (value: "music" | "sfx") => {
    const nextModel = (options.data?.models ?? []).find(model => model.kind === "audio" && model.slug.includes(value));
    const nextDuration = value === "sfx" ? Math.min(10, Math.max(1, duration)) : duration;
    setMode(value);
    setModelId(nextModel?.id ?? "");
    setDuration(nextDuration);
    saveDraft(true, value, { model_id: nextModel?.id ?? null, duration: nextDuration });
  };
  const expandControl = (
    <button type="button" className="video-composer-close"
      aria-label={layout === "canvas" ? "折叠生成面板" : expanded ? "收起音频生成器" : "展开音频生成器"}
      onClick={() => layout === "canvas" ? onClose?.() : setExpanded(!expanded)}>
      {layout === "canvas" ? <X aria-hidden /> : expanded ? <Minimize2 aria-hidden /> : <Maximize2 aria-hidden />}
    </button>
  );
  return (
    <form className={`audio-generation-composer generation-composer${expanded ? " is-expanded" : ""}`}
      onSubmit={submit} inert={promptVersions.busy || undefined}>
      <div className="audio-composer-tools">{expandControl}</div>
      <div className="audio-generation-reference-stack">
        {promptVersions.comparing ? <InputReferenceDiff versions={promptVersions} current={refs.current} context={referenceContext} projectId={projectId} /> :
          (mode === "music" || references.length > 0 || linkedAssetIds.audio.length > 0) && (
          <section className="video-reference-strip" aria-label="参考素材">
            <div className="reference-strip-media" role="group" aria-label="固定参考素材">
              <ReferenceMediaGroup kind="audio" addControl={
                <ReferenceAddMenu kind="audio" label="参考音频" disabled={mode !== "music" || new Set([...references, ...linkedAssetIds.audio]).size >= 3}>
                  <Menu.Item onSelect={() => setAddRequest({ id: Date.now(), action: "upload" })}>本地上传</Menu.Item>
                  <Menu.Item onSelect={() => setAddRequest({ id: Date.now(), action: "project" })}>本项目素材</Menu.Item>
                </ReferenceAddMenu>
              }>
                <ProjectMediaPicker compactStrip hideAddControl minimal
                  dropTargetKey={canvasNodeId} excludedAssetIds={excludedAssetIds} onDropResult={setDropNotice}
                  projectId={projectId} label="参考音频" kind="audio" value={references}
                  multiple max={3} disabled={mode !== "music"} linkedValue={linkedAssetIds.audio}
                  addRequest={addRequest}
                  itemUnavailableReason={() => mode !== "music" ? "当前音效模式不使用参考音频" : undefined}
                  renderItemTools={file => <span className="reference-media-caption" title={file.display_name}>{file.display_name}</span>}
                  onChange={value => { setReferences(value); saveDraft(true, mode, { reference_asset_ids: value }); }} />
              </ReferenceMediaGroup>
            </div>
          </section>
        )}
        <ReferenceDropNotice notice={dropNotice} />
      </div>
      <div className="audio-generation-editor">
        {onDraftChange && !promptVersions.comparing && <PromptVersionControls versions={promptVersions} />}
        {promptVersions.comparing ? <InputPromptDiff versions={promptVersions} /> : (
          <textarea aria-label="音频提示词" maxLength={6000} value={prompt}
            placeholder={mode === "music" ? "描述 BGM 的情绪、节奏、乐器与使用场景…" : "描述需要的音效，例如：雨夜中远处驶过的列车…"}
            onChange={event => setPrompt(event.target.value)} onBlur={() => saveDraft(true)} />
        )}
      </div>
      <GenerationRequestControls pending={requestPending} busy={create.isPending} recover={recoverPending} allowNew={allowNewGeneration} />
      {notice && <div className="generation-notice" role="status">{notice}</div>}
      <footer className="video-composer-footer audio-composer-footer">
        <span className="video-composer-kind">{mode === "music" ? <Music aria-hidden /> : <Waves aria-hidden />}音频生成</span>
        <CustomSelect className="video-composer-model" ariaLabel="音频生成模型" value={modelId}
          disabled={options.isLoading || models.length === 0 || promptVersions.comparing}
          options={models.length ? models.map(model => ({ value: model.id, label: model.label, description: model.provider_name })) : [{ value: "", label: "暂无可用模型", disabled: true }]}
          onChange={value => { setModelId(value); saveDraft(true, mode, { model_id: value }); }} />
        <CustomSelect className="audio-mode-select" ariaLabel="音频生成方式" value={mode} disabled={promptVersions.comparing}
          options={[{ value: "music", label: "音乐" }, { value: "sfx", label: "音效" }]}
          onChange={value => changeMode(value as "music" | "sfx")} />
        <DetailsPopover className="video-composer-parameters audio-composer-parameters">
          <summary role="button" aria-label="音频参数"><Settings2 aria-hidden />高级设置<ChevronDown aria-hidden /></summary>
          <div className="video-parameter-popover audio-parameter-popover">
            <fieldset disabled={promptVersions.comparing}>
              {mode === "music" && <>
                <label><span>主题（可选）</span><input aria-label="音乐主题" value={theme} onChange={event => { setTheme(event.target.value); saveDraft(false, mode, { theme: event.target.value }); }} onBlur={() => saveDraft(true)} /></label>
                <label><span>风格（可选）</span><input aria-label="音乐风格" value={style} onChange={event => { setStyle(event.target.value); saveDraft(false, mode, { style: event.target.value }); }} onBlur={() => saveDraft(true)} /></label>
              </>}
              {mode === "sfx" && <label className="audio-parameter-toggle"><span>智能时长</span><input type="checkbox" checked={smartDuration}
                onChange={event => { setSmartDuration(event.target.checked); saveDraft(true, mode, { smart_duration: event.target.checked }); }} /></label>}
              <label><span>时长 <output>{mode === "sfx" && smartDuration ? "自动" : `${duration} 秒`}</output></span>
                <input type="range" aria-label="音频时长" min={1} max={mode === "sfx" ? 10 : 180} value={duration} disabled={mode === "sfx" && smartDuration}
                  onChange={event => { const value = Number(event.target.value); setDuration(value); saveDraft(false, mode, { duration: value }); }} onPointerUp={() => saveDraft(true)} onBlur={() => saveDraft(true)} />
              </label>
              {mode === "sfx" && <label><span>提示词影响 <output>{Math.round(influence * 100)}%</output></span>
                <input type="range" aria-label="提示词影响" min={0} max={1} step={0.05} value={influence}
                  onChange={event => { const value = Number(event.target.value); setInfluence(value); saveDraft(false, mode, { prompt_influence: value }); }} onPointerUp={() => saveDraft(true)} onBlur={() => saveDraft(true)} />
              </label>}
              <label><span>输出格式</span><CustomSelect ariaLabel="音频输出格式" value={format}
                options={[{ value: "mp3", label: "MP3" }, { value: "wav", label: "WAV" }]}
                onChange={value => { const next = value as "mp3" | "wav"; setFormat(next); saveDraft(true, mode, { output_format: next }); }} /></label>
            </fieldset>
          </div>
        </DetailsPopover>
        <button type="submit" className="video-composer-submit audio-generate-submit"
          disabled={promptVersions.comparing || generating || create.isPending || (!requestPending && (!modelId || !prompt.trim()))}
          aria-busy={generating || create.isPending}>
          {create.isPending || generating ? <GenerationSpinner /> : <ArrowUp aria-hidden />}
          <span>{generating ? "生成中" : create.isPending ? "提交中" : "生成"}</span>
        </button>
      </footer>
    </form>
  );
}
