import { generationFields, projectParameters, parameterError, referencePolicy, modelParameterKey, type Declaration } from "@features/models/generation/modelInput";
import { useAccountId } from "@platform/auth/AccountAccess";
import { captureReferences, attachActiveReferences, referenceDraftPatch, type InputReferences } from "./inputVersions";
import { useReferenceImageOrder } from "./useReferenceImageOrder";
import { useProjectReferenceIssues } from "./useProjectReferenceIssues";
import { useReferenceSubjectBindings } from "./useReferenceSubjectBindings";
import { type ReferenceSubjects } from "./referenceSubjects";
import { useGenerationSubmission } from "./useGenerationSubmission";
import {
  videoRequestParameters,
  numericWorkflowParameters,
  workflowSelectionError,
  videoSelectionError,
  videoChoices,
} from "@features/models";
import {
  type FormEvent,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { useQuery } from "@tanstack/react-query";
import { usePromptReferenceFiles } from "./usePromptReferenceFiles";
import {
  getGenerationOptions,
  type GenerationTaskInput,
  type VisualCanvasImageGenerationDraft,
  type VisualCanvasVideoGenerationDraft,
} from "@features/visual-workshop/api";
import { apiErrorMessage } from "@platform/api/errors";
import {
  usePromptVersions,
  type PromptVersionState,
} from "./usePromptVersions";
import {
  imageSizeChoices,
  imageInputError,
  type GenerationKind,
  type VideoMode,
} from "@features/visual-workshop/generation/options";
import { visualWorkshopQueryKeys as visualKeys } from "@features/visual-workshop/queryKeys";
import type { GenerationDrawerProps } from "@features/visual-workshop/generation/generationDrawerTypes";
import {
  sameAssetIds,
  uniqueAssetIds,
  orderedReferenceIds,
  reorderPictureReferences,
} from "@features/visual-workshop/generation/referenceOrder";

export function useGenerationDrawerController({
  projectId,
  referenceContext,
  referenceInputs = [],
  referencesReady = true,
  lockedKind,
  draft,
  designReferenceRequest,
  onDraftChange,
  onBeforeSubmit,
  onTaskCreated,
  onBatchCreated,
  compact = false,
  layout = "canvas",
  generating = false,
  canvasNodeId,
  onClose,
  linkedAssetIds = { image: [], video: [], audio: [] },
  linkedReferenceNames = {},
  excludedAssetIds = [],
}: GenerationDrawerProps) {
  const imageDraft =
    lockedKind === "image"
      ? (draft as VisualCanvasImageGenerationDraft | null | undefined)
      : undefined;
  const videoDraft =
    lockedKind === "video"
      ? (draft as VisualCanvasVideoGenerationDraft | null | undefined)
      : undefined;
  const referenceIssues = useProjectReferenceIssues(
    projectId,
    canvasNodeId,
    videoDraft?.design_references ?? [],
    referenceContext,
  );
  const accountId = useAccountId();
  const memoryKey = JSON.stringify(["fpl:model-input", accountId, projectId, canvasNodeId ?? "generator", lockedKind ?? "shared"]);
  const [inputMemory] = useState(() => {
    try { const saved = JSON.parse(sessionStorage.getItem(memoryKey) ?? "{}");
      if (!saved || typeof saved !== "object" || Array.isArray(saved)) throw Error();
      if (saved.models != null && (typeof saved.models !== "object" || Array.isArray(saved.models))) throw Error();
      if (saved.omitted != null && (!Array.isArray(saved.omitted) || saved.omitted.some((id: unknown) => typeof id !== "string"))) throw Error();
      return { models: { ...(saved.models ?? {}), ...(draft?.model_parameter_memory ?? {}) } as Record<string, Record<string, unknown>>, omitted: draft?.omitted_asset_ids ?? (saved.omitted ?? []) as string[], error: "" };
    } catch { return { models: {} as Record<string, Record<string, unknown>>, omitted: [] as string[], error: "参数草稿暂不可读，原存储已保留，请保持窗口打开并核对。" }; }
  });
  const [omittedAssetIds, setOmittedAssetIds] = useState<string[]>(inputMemory.omitted);
  const [modelParameters, setModelParameters] = useState<Record<string, unknown>>(draft?.model_parameters ?? {});
  const [parameterOwner, setParameterOwner] = useState("");
  const [kind, setKindState] = useState<GenerationKind>(lockedKind ?? "image");
  const setKind = (next: GenerationKind) => {
    if (next === "image") setImageReference(uniqueAssetIds(imageReference, references, firstFrame, lastFrame, linkedAssetIds.image));
    if (next === "video") setReferences(uniqueAssetIds(references, imageReference, firstFrame, lastFrame));
    setKindState(next);
  };
  const [modelId, setModelId] = useState(
    imageDraft?.model_id ?? videoDraft?.model_id ?? "",
  );
  const savePrompt = useRef<
    (next: PromptVersionState, immediate: boolean) => void
  >(() => {});
  const restoringInput = useRef(false);
  const inputReferences = useRef<InputReferences>(captureReferences(draft));
  const lastDraft = useRef(draft);
  lastDraft.current = draft;
  if (!restoringInput.current) inputReferences.current = captureReferences(draft,
    referenceContext?.edges.filter(edge => edge.target_node_id === canvasNodeId) ?? []);
  const restoreInput = useRef<(next: PromptVersionState, refs: InputReferences) => Promise<void>>(async () => {});
  const promptVersions = usePromptVersions(
    imageDraft ?? videoDraft,
    (next, immediate) => savePrompt.current(next, immediate),
    { references: () => inputReferences.current, restore: (next, refs) => restoreInput.current(next, refs) },
  );
  const { prompt, edit: setPrompt, read: readPrompt } = promptVersions;
  const [size, setSize] = useState(imageDraft?.size ?? "");
  const [seed, setSeed] = useState(
    imageDraft?.seed == null ? "" : String(imageDraft.seed),
  );
  const [imageCount, setImageCount] = useState(imageDraft?.image_count ?? 1);
  const [gridSize, setGridSize] = useState<1 | 4 | 9>(
    imageDraft?.grid_size ?? 1,
  );
  const [gridOutput, setGridOutput] = useState<"nodes" | "composite">(
    imageDraft?.grid_output ?? "nodes",
  );
  const [imageReference, setImageReference] = useState<string[]>(
    imageDraft?.reference_asset_ids?.length
      ? imageDraft.reference_asset_ids
      : imageDraft?.reference_asset_id
        ? [imageDraft.reference_asset_id]
        : [],
  );
  const [videoMode, setVideoMode] = useState<VideoMode>(
    videoDraft?.mode ?? "text",
  );
  const [duration, setDuration] = useState<number | undefined>(videoDraft?.duration);
  const [resolution, setResolution] = useState<
    "480p" | "720p" | "1080p" | "4k" | "768p" | "960p" | "464x832" | "832x464"
  >(videoDraft?.resolution ?? "720p");
  const [ratio, setRatio] = useState<
    "16:9" | "9:16" | "4:3" | "3:4" | "1:1" | "21:9" | "adaptive"
  >(videoDraft?.ratio ?? "16:9");
  const [watermark, setWatermark] = useState(videoDraft?.watermark ?? true);
  const [generateAudio, setGenerateAudio] = useState(
    videoDraft?.generate_audio ?? false,
  );
  const [firstFrame, setFirstFrame] = useState<string[]>(
    videoDraft?.first_frame_asset_id ? [videoDraft.first_frame_asset_id] : [],
  );
  const [lastFrame, setLastFrame] = useState<string[]>(
    videoDraft?.last_frame_asset_id ? [videoDraft.last_frame_asset_id] : [],
  );
  const [references, setReferences] = useState<string[]>(
    videoDraft?.reference_asset_ids ?? [],
  );
  const [audioReferences, setAudioReferences] = useState<string[]>(
    videoDraft?.audio_asset_ids ?? [],
  );
  const [videoReferences, setVideoReferences] = useState<string[]>(
    videoDraft?.video_asset_ids ?? [],
  );
  const imageOrder = useReferenceImageOrder(
    references,
    linkedAssetIds.image,
    referenceInputs,
    videoDraft?.reference_order,
  );
  const imageReferences = imageOrder.images;
  const [workflowValues, setWorkflowValues] = useState<Record<string, string>>(
    Object.fromEntries(
      Object.entries(videoDraft?.workflow_parameters ?? {})
        .filter(([, value]) => value != null)
        .map(([key, value]) => [key, String(value)]),
    ),
  );
  const saveSubjects = useRef<
    (value: ReferenceSubjects, subject: string) => void
  >(() => {});
  const {
    referenceSubjects,
    subjectKey,
    effectiveSubject,
    changeReferenceSubject,
    replaceReferenceSubjects,
  } = useReferenceSubjectBindings({
    saved: videoDraft?.reference_subjects,
    legacy: workflowValues.video_subject_to_replace ?? "",
    images: imageReferences,
    inputs: referenceInputs,
    ready: referencesReady,
    onSave: (value, subject) => saveSubjects.current(value, subject),
  });
  const [composerExpanded, setComposerExpanded] = useState(false);
  const [notice, setNotice] = useState("");
  const [promptReferenceNames, setPromptReferenceNames] = useState<
    Record<string, string>
  >(
    imageDraft?.prompt_reference_names ??
      videoDraft?.prompt_reference_names ??
      {},
  );
  const selectedPromptAssetIds = useMemo(() => uniqueAssetIds(imageReference, references, firstFrame, lastFrame,
    videoReferences, audioReferences, linkedAssetIds.image, linkedAssetIds.video, linkedAssetIds.audio),
    [imageReference, references, firstFrame, lastFrame, videoReferences, audioReferences, linkedAssetIds]);
  const {
    promptFiles,
    rememberPromptFiles,
    resolvedLinkedReferenceNames,
    promptAssets,
  } = usePromptReferenceFiles(
    selectedPromptAssetIds,
    linkedReferenceNames,
    promptReferenceNames,
  );
  const options = useQuery({
    queryKey: visualKeys.generationOptions,
    queryFn: getGenerationOptions,
  });
  const models = (options.data?.models ?? []).filter(
    (model) => model.kind === kind,
  );
  const selectedModel = models.find((model) => model.id === modelId);
  const videoCapabilities = selectedModel?.video_capabilities;
  const framesOnly =
    videoCapabilities?.supported_modes?.length === 1 &&
    videoCapabilities.supported_modes[0] === "frames";
  const linkedFrames = framesOnly
    ? uniqueAssetIds(firstFrame, lastFrame, imageReferences).filter(id => !omittedAssetIds.includes(id))
    : [];
  const effectiveFirstFrame = firstFrame[0] ?? linkedFrames.find((id) => id !== lastFrame[0]);
  const effectiveLastFrame =
    lastFrame[0] ?? linkedFrames.find((id) => id !== effectiveFirstFrame);
  const videoFrames = videoMode === "frames" || videoMode === "image";
  const effectiveRatio =
    videoCapabilities?.frames_require_adaptive_ratio && videoFrames
      ? "adaptive"
      : ratio;
  const videoOptions = videoChoices(videoCapabilities, videoFrames, resolution);
  const workflowCapabilities = selectedModel?.workflow_capabilities;
  const workflowParameters = useMemo(() => ({
    ...Object.fromEntries(Object.entries(workflowCapabilities?.parameters ?? {}).map(([key, spec]) => [key,
      workflowValues[key] == null || workflowValues[key] === "" ? null : Number(workflowValues[key])])),
    ...(videoCapabilities?.supports_seed ? { seed: workflowValues.seed ? Number(workflowValues.seed) : null } : {}),
    ...(videoCapabilities?.supports_video_subject_to_replace ? { video_subject_to_replace: effectiveSubject } : {}),
  }), [workflowValues, workflowCapabilities, videoCapabilities, effectiveSubject]);
  const referenceLimits = workflowCapabilities?.reference_limits ??
    videoCapabilities?.reference_limits ?? {
      image: kind === "image" ? selectedModel?.max_reference_images ?? 0 : 0,
      video: 0,
      audio: 0,
    };

  const declaredFields = generationFields(selectedModel as Declaration | undefined);
  const parameterIdentity = selectedModel ? modelParameterKey(selectedModel.provider_id, selectedModel.id, kind) : "";
  const declarationSignature = JSON.stringify(declaredFields);
  const currentParameters: Record<string, unknown> = selectedModel?.parameter_fields ? modelParameters : {
    ...(size ? {size} : {}), seed: seed === "" ? null : Number(seed), duration, resolution, ratio, mode: videoMode,
    watermark, generate_audio: generateAudio, ...workflowParameters,
  };
  const materialIds = {
    image: kind === "image" ? orderedReferenceIds(imageReference, linkedAssetIds.image) : videoFrames ? uniqueAssetIds(firstFrame, lastFrame, framesOnly ? imageReferences : linkedAssetIds.image) : uniqueAssetIds(imageReferences, firstFrame, lastFrame),
    audio: orderedReferenceIds(audioReferences, linkedAssetIds.audio),
    video: orderedReferenceIds(videoReferences, linkedAssetIds.video),
  };
  const materialFiles = Object.entries(materialIds).flatMap(([media, ids]) => ids.map(id => ({
    id, mime_type: promptFiles[id]?.mime_type ?? `${media}/unknown`, byte_size: promptFiles[id]?.byte_size,
    name: promptFiles[id]?.display_name ?? id,
  })));
  const materialFormats = (workflowCapabilities ?? videoCapabilities)?.reference_mime_types ??
    (kind === "image" ? { image: selectedModel?.reference_mime_types ?? [] } : undefined);
  const effectiveLimits = kind === "video" && videoMode === "text" ? { image: 0, audio: 0, video: 0 } : videoFrames ? { ...referenceLimits, image: 2, audio: 0, video: 0 } : referenceLimits;
  const participation = referencePolicy(materialFiles, effectiveLimits, omittedAssetIds, materialFormats,
    workflowCapabilities?.max_reference_bytes ?? videoCapabilities?.max_reference_bytes ?? (kind === "video" ? 128 : 20) * 1024 * 1024,
    kind === "video" ? 32 * 1024 * 1024 : undefined);
  const activeMaterialIds = (media: string) => participation.active.filter(file => file.mime_type.startsWith(media + "/")).map(file => file.id);
  const requestOmittedIds = materialFiles.filter(file => !participation.active.some(active => active.id === file.id)).map(file => file.id);
  useEffect(() => {
    if (!parameterIdentity || parameterOwner !== parameterIdentity || inputMemory.error) return;
    inputMemory.models[parameterIdentity] = projectParameters(declaredFields, currentParameters);
    try { sessionStorage.setItem(memoryKey, JSON.stringify({ models: inputMemory.models, omitted: omittedAssetIds })); }
    catch { setNotice("参数草稿保存失败，当前输入仍保留，请保持窗口打开。"); }
  }, [parameterIdentity, parameterOwner, JSON.stringify(currentParameters), JSON.stringify(omittedAssetIds), memoryKey]);

  const availableImageSizes = useMemo(
    () => imageSizeChoices(selectedModel?.sizes ?? []),
    [selectedModel?.sizes],
  );
  const selectedImageSize =
    availableImageSizes.find((option) => option.value === size);
  const publishDraft = useCallback((value: VisualCanvasImageGenerationDraft | VisualCanvasVideoGenerationDraft, immediate: boolean) => {
    const refs = captureReferences(value, referenceContext?.edges.filter(edge => edge.target_node_id === canvasNodeId) ?? []);
    const next = attachActiveReferences(value, refs);
    inputReferences.current = refs;
    lastDraft.current = next;
    promptVersions.update(() => ({ prompt: next.prompt ?? "", prompt_versions: next.prompt_versions!, active_prompt_version_id: next.active_prompt_version_id! }), false, false);
    onDraftChange?.(next, immediate);
  }, [canvasNodeId, onDraftChange, referenceContext?.edges, promptVersions.update]);
  const persistDraft = useCallback(
    (changes: Record<string, unknown> = {}, immediate = false) => {
      if (!lockedKind || !onDraftChange || restoringInput.current) return;
      if (!changes.model_id || changes.model_id === modelId) {
        const workflowPatch = changes.workflow_parameters && typeof changes.workflow_parameters === "object" ? changes.workflow_parameters : {};
        const modelPatch = changes.model_parameters && typeof changes.model_parameters === "object" ? changes.model_parameters : {};
        inputMemory.models[parameterIdentity] = projectParameters(declaredFields, { ...currentParameters, ...changes, ...workflowPatch, ...modelPatch });
      }
      const parameterDraft = {
        model_parameter_memory: { ...inputMemory.models },
        omitted_asset_ids: changes.omitted_asset_ids ?? omittedAssetIds,
        model_parameters: changes.model_parameters ?? (selectedModel?.parameter_fields ? modelParameters : {}),
      };
      const parsedSeed = Number(seed);
      if (lockedKind === "image") {
        publishDraft(
          {
            ...parameterDraft,
            model_id: modelId || null,
            ...readPrompt(),
            size: size || imageDraft?.size || "1024x1024",
            seed:
              seed !== "" && Number.isSafeInteger(parsedSeed) && parsedSeed >= 0
                ? parsedSeed
                : null,
            image_count: imageCount,
            grid_size: gridSize,
            grid_output: gridOutput,
            reference_asset_id: null,
            reference_asset_ids: imageReference,
            prompt_reference_names: promptReferenceNames,
            ...changes,
          } as VisualCanvasImageGenerationDraft,
          immediate,
        );
        return;
      }
      const designReferences = (changes.design_references ??
        videoDraft?.design_references ??
        []) as NonNullable<
        VisualCanvasVideoGenerationDraft["design_references"]
      >;
      const imageIds = (changes.reference_asset_ids ?? references) as string[];
      publishDraft(
        {
          ...parameterDraft,
          model_id: modelId || null,
          ...readPrompt(),
          mode: videoMode,
          duration: duration ?? 5,
          resolution,
          ratio:
            videoCapabilities?.frames_require_adaptive_ratio &&
            ["frames", "image"].includes(String(changes.mode ?? videoMode))
              ? "adaptive"
              : ratio,
          watermark,
          generate_audio: generateAudio,
          workflow_parameters: workflowParameters,
          reference_subjects: referenceSubjects,
          reference_order: referencesReady
            ? imageOrder.order
            : (videoDraft?.reference_order ?? null),
          first_frame_asset_id: firstFrame[0] ?? null,
          last_frame_asset_id: lastFrame[0] ?? null,
          reference_asset_ids: canvasNodeId ? references : imageReferences,
          audio_asset_ids: canvasNodeId
            ? audioReferences
            : orderedReferenceIds(audioReferences, linkedAssetIds.audio),
          video_asset_ids: canvasNodeId
            ? videoReferences
            : orderedReferenceIds(videoReferences, linkedAssetIds.video),
          prompt_reference_names: promptReferenceNames,
          ...changes,
          ...(referenceContext
            ? {
                reference_asset_ids: imageIds.filter(
                  (id) =>
                    !linkedAssetIds.image.includes(id) ||
                    designReferences.some((item) => item.asset_id === id),
                ),
              }
            : {}),
          design_references: designReferences.filter((reference) =>
            imageIds.includes(reference.asset_id),
          ),
        } as VisualCanvasVideoGenerationDraft,
        immediate,
      );
    },
    [
      audioReferences,
      imageReferences,
      imageOrder.order,
      referencesReady,
      videoDraft?.reference_order,
      referenceContext,
      referenceSubjects,
      duration,
      firstFrame,
      generateAudio,
      imageCount,
      gridOutput,
      gridSize,
      imageReference,
      lastFrame,
      linkedAssetIds.image,
      linkedAssetIds.video,
      linkedAssetIds.audio,
      lockedKind,
      canvasNodeId,
      modelId,
      onDraftChange,
      JSON.stringify(omittedAssetIds), JSON.stringify(modelParameters), declarationSignature, parameterIdentity,
      publishDraft,
      readPrompt,
      promptReferenceNames,
      ratio,
      references,
      resolution,
      seed,
      size,
      videoMode,
      videoCapabilities,
      videoDraft?.design_references,
      videoReferences,
      watermark,
      workflowParameters,
    ],
  );
  savePrompt.current = (next, immediate) => persistDraft(next, immediate);
  restoreInput.current = async (next, refs) => {
    if (!lockedKind || lockedKind === "audio") return;
    const incoming = refs.incoming_edges ?? [];
    if (referenceContext && incoming.some(edge => !referenceContext.nodes.some(node => node.id === edge.source_node_id)))
      throw new Error("输入版本引用的上游节点已不存在，请先修复引用。");
    restoringInput.current = true;
    const value = { ...(lastDraft.current ?? draft), ...referenceDraftPatch(refs, lockedKind), ...next } as VisualCanvasImageGenerationDraft | VisualCanvasVideoGenerationDraft;
    if (lockedKind === "video") {
      const video = value as VisualCanvasVideoGenerationDraft;
      video.workflow_parameters = { ...(video.workflow_parameters ?? {}), video_subject_to_replace: refs.legacy_subject ?? "" };
      setVideoMode((refs.mode ?? "text") as VideoMode);
      setFirstFrame(refs.first_frame_asset_id ? [refs.first_frame_asset_id] : []);
      setLastFrame(refs.last_frame_asset_id ? [refs.last_frame_asset_id] : []);
      setReferences(refs.reference_asset_ids ?? []);
      setAudioReferences(refs.audio_asset_ids ?? []);
      setVideoReferences(refs.video_asset_ids ?? []);
      imageOrder.setOrder(refs.reference_order ?? null);
      replaceReferenceSubjects(refs.reference_subjects ?? {});
      setWorkflowValues(current => ({ ...current, video_subject_to_replace: refs.legacy_subject ?? "" }));
    } else setImageReference(refs.reference_asset_ids ?? (refs.reference_asset_id ? [refs.reference_asset_id] : []));
    setOmittedAssetIds(refs.omitted_asset_ids ?? []);
    setPromptReferenceNames(refs.prompt_reference_names ?? {});
    inputReferences.current = refs;
    lastDraft.current = value;
    try {
      if (canvasNodeId && referenceContext) await referenceContext.replaceNodeInput(canvasNodeId, value, incoming);
      else onDraftChange?.(value, true);
    } finally { restoringInput.current = false; }
  };
  const applyModelParameters = (model: NonNullable<typeof selectedModel>, values: Record<string, unknown>) => {
    const fields = generationFields(model as Declaration);
    const next = projectParameters(fields, values);
    inputMemory.models[modelParameterKey(model.provider_id, model.id, kind)] = next;
    const caps = model.video_capabilities;
    setModelParameters(next);
    setDuration(next.duration == null && model.workflow_capabilities ? undefined : Number(next.duration ?? 5));
    // Provider-specific sizes live in model_parameters. Canvas resolution and
    // ratio use the standard video contract, including on later autosaves.
    if (!model.parameter_fields) {
      setResolution(String(next.resolution ?? "720p") as typeof resolution);
      setRatio(String(next.ratio ?? "16:9") as typeof ratio);
    }
    setGenerateAudio(next.generate_audio === true);
    setWatermark(next.watermark === true);
    setSize(String(next.size ?? ""));
    setSeed(next.seed == null ? "" : String(next.seed));
    setWorkflowValues(Object.fromEntries(Object.entries(next).filter(([key]) => key in (model.workflow_capabilities?.parameters ?? {}) || key === "seed").map(([key, value]) => [key, value == null ? "" : String(value)])));
    const compatibleReferences = ((caps?.reference_limits.image ?? 0) > 0 && uniqueAssetIds(references, firstFrame, lastFrame, linkedAssetIds.image).length > 0) ||
      ((caps?.reference_limits.audio ?? 0) > 0 && uniqueAssetIds(audioReferences, linkedAssetIds.audio).length > 0) ||
      ((caps?.reference_limits.video ?? 0) > 0 && uniqueAssetIds(videoReferences, linkedAssetIds.video).length > 0);
    const declaredModes = caps?.supported_modes;
    const preferredMode = compatibleReferences ? "reference" : "text";
    const rawMode = model.parameter_fields
      ? (declaredModes?.length && !declaredModes.includes(preferredMode) ? declaredModes[0] : preferredMode)
      : undefined;
    const nextMode = (next.mode ?? rawMode ?? caps?.supported_modes?.[0] ?? (model.workflow_capabilities ? "reference" : "text")) as VideoMode;
    // Older frame-workflow drafts kept both frames in the ordered image list.
    // Move an unambiguous pair into the editable slots on restore or model switch.
    const frameCandidates = uniqueAssetIds(firstFrame, lastFrame, imageReferences);
    const promoteFrames = nextMode === "frames" && !firstFrame.length && !lastFrame.length &&
      references.length > 0 && frameCandidates.length <= 2;
    if (promoteFrames) {
      setFirstFrame(frameCandidates.slice(0, 1));
      setLastFrame(frameCandidates.slice(1, 2));
      setReferences([]);
    }
    if (nextMode === "reference" && (firstFrame.length || lastFrame.length)) {
      setReferences(uniqueAssetIds(references, firstFrame, lastFrame));
      setFirstFrame([]);
      setLastFrame([]);
    }
    setVideoMode(nextMode);
    setParameterOwner(modelParameterKey(model.provider_id, model.id, kind));
    return { ...next, mode: nextMode,
      ...(promoteFrames ? {reference_asset_ids: [], first_frame_asset_id: frameCandidates[0] ?? null, last_frame_asset_id: frameCandidates[1] ?? null} : {}),
      ...(nextMode === "reference" && (firstFrame.length || lastFrame.length) ? {
        reference_asset_ids: uniqueAssetIds(references, firstFrame, lastFrame),
        first_frame_asset_id: null, last_frame_asset_id: null,
      } : {}),
      workflow_parameters: model.workflow_capabilities ? Object.fromEntries(Object.entries(next).filter(([key]) => key in model.workflow_capabilities!.parameters)) : null };
  };
  const selectModel = (id: string) => {
    const model = models.find(item => item.id === id);
    if (!model || id === modelId) return;
    if (parameterOwner === parameterIdentity) inputMemory.models[parameterIdentity] = projectParameters(declaredFields, currentParameters);
    const identity = modelParameterKey(model.provider_id, id, kind);
    const next = applyModelParameters(model, inputMemory.models[identity] ?? {});
    setModelId(id);
    setNotice(inputMemory.error);
    persistDraft(model.parameter_fields ? { model_id: id, mode: next.mode, ...(next.reference_asset_ids ? { reference_asset_ids: next.reference_asset_ids, first_frame_asset_id: next.first_frame_asset_id, last_frame_asset_id: next.last_frame_asset_id } : {}), workflow_parameters: null, model_parameters: projectParameters(generationFields(model as Declaration), next) } : { model_id: id, ...next }, true);
  };
  useEffect(() => {
    if (!selectedModel || !options.isSuccess) return;
    if (kind === "video" && !Object.keys(declaredFields).length) { setParameterOwner(parameterIdentity); return; }
    // The first saved model restores its own settings; fallback/new models start
    // from their own declaration, never from a different model's state.
    const restoringModel = !parameterOwner && (imageDraft?.model_id ?? videoDraft?.model_id) === selectedModel.id;
    const legacyWorkflow = videoDraft?.workflow_parameters;
    const hasLegacyWorkflow = legacyWorkflow && Object.keys(legacyWorkflow).some(key => key in declaredFields);
    const legacyValues = restoringModel && selectedModel.parameter_fields &&
      (videoDraft?.model_parameters == null || hasLegacyWorkflow) ? {
        ...(declaredFields.duration && videoDraft?.duration != null ? {duration: videoDraft.duration} : {}),
        ...(declaredFields.ratio && videoDraft?.ratio ? {ratio: videoDraft.ratio} : {}),
        ...legacyWorkflow,
      } : {};
    const saved = inputMemory.models[parameterIdentity] ??
      (restoringModel ? selectedModel.parameter_fields ? {...legacyValues, ...modelParameters} : currentParameters : {});
    applyModelParameters(selectedModel, saved);
    if (inputMemory.error) setNotice(inputMemory.error);
  }, [parameterIdentity, declarationSignature, options.isSuccess]);
  const changeModelParameters = (values: Record<string, unknown>) => {
    setModelParameters(values);
    persistDraft({ model_parameters: values }, true);
  };
  const changeOmittedAssetIds = (update: string[] | ((current: string[]) => string[])) => {
    const next = typeof update === "function" ? update(omittedAssetIds) : update;
    setOmittedAssetIds(next);
    persistDraft({ omitted_asset_ids: next }, true);
  };
  saveSubjects.current = (next, subject) =>
    persistDraft(
      {
        reference_subjects: next,
        workflow_parameters: {
          ...workflowParameters,
          video_subject_to_replace: subject,
        },
      },
      true,
    );
  const changeVideoSubject = (value: string) => {
    setWorkflowValues({ ...workflowValues, video_subject_to_replace: value });
    persistDraft({
      workflow_parameters: value ? { video_subject_to_replace: value } : null,
    });
  };
  const changeWorkflowValues = (values: Record<string, string>) => {
    setWorkflowValues(values);
    const parameters = numericWorkflowParameters(values, workflowCapabilities);
    if (parameters) persistDraft({ workflow_parameters: parameters }, true);
  };
  const reorderImages = (next: string[]) => {
    const previous = orderedReferenceIds(
      kind === "image" ? imageReference : imageReferences,
      linkedAssetIds.image,
    );
    if (
      next.length !== previous.length ||
      new Set(next).size !== previous.length ||
      next.some((id) => !previous.includes(id))
    )
      return;
    if (kind === "image") setImageReference(next);
    else {
      setReferences(
        referenceContext
          ? next.filter((id) => !linkedAssetIds.image.includes(id))
          : next,
      );
      imageOrder.setOrder(next.map(imageOrder.keyFor));
    }
    promptVersions.update(
      (current) => ({
        ...current,
        prompt: reorderPictureReferences(current.prompt, previous, next),
        prompt_versions: current.prompt_versions.map((version) => version.id === current.active_prompt_version_id ? ({
          ...version,
          prompt: reorderPictureReferences(version.prompt ?? "", previous, next),
        }) : version),
      }),
      true,
      false,
    );
    persistDraft(
      {
        reference_asset_ids: next,
        ...(kind === "video"
          ? { reference_order: next.map(imageOrder.keyFor) }
          : {}),
      },
      true,
    );
  };
  useEffect(() => {
    if (lockedKind === "image") {
      const next = imageDraft?.reference_asset_ids?.length
        ? imageDraft.reference_asset_ids
        : imageDraft?.reference_asset_id
          ? [imageDraft.reference_asset_id]
          : [];
      setImageReference((current) =>
        sameAssetIds(current, next) ? current : next,
      );
      return;
    }
    if (lockedKind !== "video") return;
    const nextFirstFrame = videoDraft?.first_frame_asset_id
      ? [videoDraft.first_frame_asset_id]
      : [];
    const nextLastFrame = videoDraft?.last_frame_asset_id
      ? [videoDraft.last_frame_asset_id]
      : [];
    const nextReferences = videoDraft?.reference_asset_ids ?? [];
    const nextAudioReferences = videoDraft?.audio_asset_ids ?? [];
    const nextVideoReferences = videoDraft?.video_asset_ids ?? [];
    setFirstFrame((current) =>
      sameAssetIds(current, nextFirstFrame) ? current : nextFirstFrame,
    );
    setLastFrame((current) =>
      sameAssetIds(current, nextLastFrame) ? current : nextLastFrame,
    );
    setReferences((current) =>
      sameAssetIds(current, nextReferences) ? current : nextReferences,
    );
    setAudioReferences((current) =>
      sameAssetIds(current, nextAudioReferences)
        ? current
        : nextAudioReferences,
    );
    setVideoReferences((current) =>
      sameAssetIds(current, nextVideoReferences)
        ? current
        : nextVideoReferences,
    );
  }, [
    imageDraft?.reference_asset_id,
    imageDraft?.reference_asset_ids,
    lockedKind,
    videoDraft?.audio_asset_ids,
    videoDraft?.first_frame_asset_id,
    videoDraft?.last_frame_asset_id,
    videoDraft?.reference_asset_ids,
    videoDraft?.video_asset_ids,
  ]);
  const linkedNamesReady = Object.keys(linkedReferenceNames).every((assetId) =>
    Boolean(promptFiles[assetId]),
  );
  useEffect(() => {
    if (
      !lockedKind ||
      lockedKind === "audio" ||
      !linkedNamesReady ||
      !referencesReady
    )
      return;
    const current = JSON.stringify(promptReferenceNames);
    const next = JSON.stringify(resolvedLinkedReferenceNames);
    if (current === next) return;
    // Loading reference labels is a projection, not a user edit. Publishing here
    // also rewrites unrelated saved parameters from the drawer's derived defaults.
    // Keep the labels local and include them when the user actually edits input.
    setPromptReferenceNames(resolvedLinkedReferenceNames);
  }, [
    linkedNamesReady,
    referencesReady,
    lockedKind,
    promptReferenceNames,
    resolvedLinkedReferenceNames,
  ]);
  const hasLinkedVideoReferences = Object.values(linkedAssetIds).some(
    (ids) => ids.length > 0,
  );
  useEffect(() => {
    if (
      lockedKind !== "video" ||
      options.isLoading ||
      !selectedModel ||
      (!selectedModel.video_capabilities && !selectedModel.workflow_capabilities) ||
      !hasLinkedVideoReferences ||
      (videoCapabilities?.supported_modes && !videoCapabilities.supported_modes.includes("reference")) ||
      framesOnly ||
      videoMode === "reference"
    )
      return;
    setVideoMode("reference");
    persistDraft(
      {
        mode: "reference",
        first_frame_asset_id: null,
        last_frame_asset_id: null,
      },
      true,
    );
  }, [
    hasLinkedVideoReferences,
    options.isLoading,
    selectedModel,
    framesOnly,
    lockedKind,
    persistDraft,
    videoMode,
  ]);
  const invalidSelection = useCallback(() => {
    setNotice("部分已选择素材已失效，已从当前草稿移除。");
  }, []);

  useEffect(() => {
    // An unloaded catalog cannot establish that a saved model is unavailable.
    // Keep it until choices arrive, rather than saving an empty/first model.
    if (!options.isSuccess || !models.length) return;
    const preferred = models.find((model) =>
      kind === "image"
        ? model.slug === "doubao-seedream-4-5-251128"
        : model.slug === "doubao-seedance-2-0-260128",
    );
    if (!models.some((model) => model.id === modelId)) {
      const fallback = preferred ?? models[0];
      const next = fallback?.id ?? "";
      if (next === modelId) return;
      if (fallback) selectModel(fallback.id);
    }
  }, [kind, modelId, models, options.isSuccess, persistDraft]);

  const { createMutation, createBatchMutation, requestPending, recoverPending, allowNewGeneration } = useGenerationSubmission({
    projectId,
    canvasNodeId,
    onBeforeSubmit,
    onTaskCreated,
    onBatchCreated,
    layout,
    setNotice,
  });
  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (requestPending) { recoverPending(); return; }
    if (promptVersions.comparing) { setNotice("请退出只读对比后再生成。"); return; }
    if (referenceIssues.blocking) {
      setNotice("请先修复未收录到当前项目或不可用的参考设定。");
      return;
    }
    if (generating || createMutation.isPending || createBatchMutation.isPending)
      return;
    const prompt = readPrompt().prompt;
    setNotice("");
    if (parameterOwner !== parameterIdentity || !selectedModel) { setNotice("正在读取当前接口参数，请稍后重试。"); return; }
    if (kind === "video" && !videoCapabilities && !workflowCapabilities) { setNotice("当前接口缺少已确认的参数声明，请补齐后生成。"); return; }
    if (participation.error) { setNotice(participation.error); return; }
    for (const [media, min] of Object.entries(videoCapabilities?.reference_minimums ?? {})) {
      if (activeMaterialIds(media).length < min) { setNotice(`当前接口至少需要 ${min} 个${{image:"图片",audio:"音频",video:"视频"}[media] ?? media}，请确认参与素材。`); return; }
    }
    if (participation.active.some(file => !promptFiles[file.id])) { setNotice("本次参与素材尚未读取完成，请稍后重试。"); return; }
    const resolutionChoices = declaredFields.resolution?.choices;
    if (resolutionChoices && currentParameters.resolution != null && currentParameters.resolution !== "" && !resolutionChoices.includes(String(currentParameters.resolution))) {
      setNotice("请重新选择分辨率。");
      return;
    }
    const parameterIssue = parameterError(declaredFields, projectParameters(declaredFields, currentParameters));
    if (parameterIssue) { setNotice(parameterIssue); return; }
    if (!modelId) {
      setNotice("请先在模型中心启用相应的图片或视频模型。");
      return;
    }
    if ((kind === "image" || videoMode === "text" || videoCapabilities?.prompt_required || workflowCapabilities) && !prompt.trim()) {
      setNotice("请输入生成提示词。");
      return;
    }
    if (
      kind === "video" &&
      !selectedModel.parameter_fields &&
      !videoCapabilities?.audio_only &&
      videoMode === "reference" &&
      audioReferences.length + linkedAssetIds.audio.length > 0 &&
      references.length + linkedAssetIds.image.length === 0 &&
      videoReferences.length + linkedAssetIds.video.length === 0
    ) {
      setNotice("参考音频需要搭配至少一张图片或一个视频。");
      return;
    }
    if (kind === "image") {
      const error = imageInputError(
        selectedModel,
        activeMaterialIds("image"),
        promptFiles,
        prompt,
      );
      if (error) {
        setNotice(error);
        return;
      }
    }
    if (kind === "video" && !workflowCapabilities && !selectedModel?.parameter_fields) {
      const error = videoSelectionError(videoCapabilities, {
        mode: videoMode === "image" ? "frames" : videoMode,
        files: selectedPromptAssetIds.flatMap((id) =>
          promptFiles[id] ? [promptFiles[id]] : [],
        ),
        prompt,
        seed: workflowValues.seed,
        subject: effectiveSubject,
        duration: duration ?? NaN,
        resolution,
        ratio: effectiveRatio,
        image:
          videoMode === "reference"
            ? activeMaterialIds("image").length
            : framesOnly
              ? linkedFrames.length
              : firstFrame.length + lastFrame.length,
        audio:
          videoMode === "reference"
            ? activeMaterialIds("audio").length
            : 0,
        video:
          videoMode === "reference"
            ? activeMaterialIds("video").length
            : 0,
      });
      if (error) {
        setNotice(error);
        return;
      }
    }
    if (kind === "video" && workflowCapabilities) {
      const error = workflowSelectionError(
        workflowCapabilities,
        duration ?? NaN,
        prompt,
        videoMode,
        {
          image: activeMaterialIds("image"),
          audio: activeMaterialIds("audio"),
          video: activeMaterialIds("video"),
        },
        promptFiles,
      );
      if (error) {
        setNotice(error);
        return;
      }
    }

    try {
      persistDraft({}, true);
      const canvasRevision = await onBeforeSubmit?.();
      const canvasLink =
        canvasNodeId && typeof canvasRevision === "number"
          ? {
              canvas_node_id: canvasNodeId,
              expected_canvas_revision: canvasRevision,
            }
          : {};
      if (kind === "image") {
        const body = {
          kind: "image",
          model_id: modelId,
          prompt,
          ...(selectedModel.sizes?.length ? {size} : {}),
          ...(selectedModel.supports_seed === true && seed !== "" ? {seed: Number(seed)} : {}),
          reference_asset_id: null,
          reference_asset_ids: activeMaterialIds("image"),
          omitted_asset_ids: requestOmittedIds,
        } satisfies GenerationTaskInput;
        if (gridSize === 4 || gridSize === 9) {
          createBatchMutation.mutate({ ...body, ...canvasLink, grid_size: gridSize, grid_output: gridOutput });
          return;
        }
        createMutation.mutate({ body: { ...body, ...canvasLink }, followupBody: body, count: imageCount });
        return;
      }
      const body = {
        kind: "video",
        model_id: modelId,
        prompt: videoCapabilities?.supports_prompt === false ? "" : prompt,
        mode: videoMode === "image" ? "frames" : videoMode,
        ...(selectedModel.parameter_fields ? { model_parameters: Object.fromEntries(Object.entries(modelParameters).filter(([, value]) => value != null && value !== "")) } : videoCapabilities?.supports_duration === false ? {} : { duration }),
        omitted_asset_ids: requestOmittedIds,
        ...(selectedModel.parameter_fields ? {} : workflowCapabilities
          ? {
              workflow_parameters: Object.fromEntries(
                Object.entries(workflowParameters).filter(
                  ([key, value]) => value != null && value !== "" && (
                    key !== "video_subject_to_replace" ||
                    videoCapabilities?.supports_video_subject_to_replace),
                ),
              ),
              ...(workflowCapabilities.supports_ratio && ratio !== "16:9" ? { ratio } : {}),
            }
          : {
              ...videoRequestParameters(videoCapabilities, {
                resolution,
                ratio: effectiveRatio,
                watermark,
                generateAudio,
                seed: workflowValues.seed,
                subject: effectiveSubject,
              }),
            }),
        first_frame_asset_id:
          videoMode === "frames" || videoMode === "image"
            ? (effectiveFirstFrame && !omittedAssetIds.includes(effectiveFirstFrame) ? effectiveFirstFrame : null)
            : null,
        last_frame_asset_id:
          videoMode === "frames" ? (effectiveLastFrame && !omittedAssetIds.includes(effectiveLastFrame) ? effectiveLastFrame : null) : null,
        reference_asset_ids: videoMode === "reference" ? activeMaterialIds("image") : [],
        audio_asset_ids: videoMode === "reference" ? activeMaterialIds("audio") : [],
        video_asset_ids: videoMode === "reference" ? activeMaterialIds("video") : [],
      } satisfies GenerationTaskInput;
      createMutation.mutate({ body: { ...body, ...canvasLink } });
    } catch (error) {
      setNotice(apiErrorMessage(error, "创建任务失败，请稍后重试。"));
      return;
    }
  };

  return {
    omittedAssetIds, setOmittedAssetIds: changeOmittedAssetIds, participation, declaredFields, modelParameters, setModelParameters: changeModelParameters,
    inputReferences: inputReferences.current,
    imageReferences,
    referenceOrder: imageOrder.order,
    canvasNodeId,
    referenceContext,
    referenceInputs,
    referencesReady,
    referenceSubjects,
    subjectKey,
    changeReferenceSubject,
    replaceReferenceSubjects,
    effectiveSubject,
    videoCapabilities,
    videoOptions,
    effectiveRatio,
    promptVersions: lockedKind && onDraftChange ? promptVersions : undefined,
    availableReferenceFiles: Object.values(promptFiles),
    designReferenceRequest,
    referenceIssues,
    designReferences: videoDraft?.design_references ?? [],
    excludedAssetIds,
    projectId,
    onClose,
    linkedAssetIds,
    lockedKind,
    compact,
    layout,
    generating,
    kind,
    setKind,
    modelId,
    setModelId,
    selectModel,
    workflowCapabilities,
    referenceLimits,
    framesOnly,
    effectiveFirstFrame,
    effectiveLastFrame,
    workflowValues,
    setWorkflowValues,
    changeWorkflowValues,
    changeVideoSubject,
    prompt,
    setPrompt,
    size,
    setSize,
    seed,
    setSeed,
    imageCount,
    setImageCount,
    gridSize,
    setGridSize,
    gridOutput,
    setGridOutput,
    imageReference,
    setImageReference,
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
    hasLinkedVideoReferences,
    setVideoReferences,
    composerExpanded,
    setComposerExpanded,
    notice,
    promptAssets,
    rememberPromptFiles,
    options,
    models,
    selectedModel,
    availableImageSizes,
    selectedImageSize,
    persistDraft,
    invalidSelection,
    createMutation,
    createBatchMutation,
    requestPending, recoverPending, allowNewGeneration,
    isSubmitting: createMutation.isPending || createBatchMutation.isPending,
    submit,
  };
}
