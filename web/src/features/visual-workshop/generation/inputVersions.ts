import type { VisualCanvasGenerationDraft, VisualCanvasEdge, VisualNodeOutput } from "../api";

export function hasReplayableInput(input: VisualNodeOutput["input_revision"]) {
  return input?.status === "complete" || input?.status === "recovered";
}

export type InputReferences = NonNullable<NonNullable<VisualCanvasGenerationDraft["prompt_versions"]>[number]["references"]> & { omitted_asset_ids?: string[] };
export const referenceFields = ["omitted_asset_ids", "mode", "reference_asset_id", "reference_asset_ids", "first_frame_asset_id", "last_frame_asset_id", "audio_asset_ids", "video_asset_ids", "design_references", "reference_subjects", "reference_order", "prompt_reference_names"] as const;

export function emptyReferences(mode: InputReferences["mode"] = null): InputReferences {
  return { mode, reference_asset_id: null, reference_asset_ids: [], first_frame_asset_id: null,
    last_frame_asset_id: null, audio_asset_ids: [], video_asset_ids: [], design_references: [],
    reference_subjects: null, reference_order: null, prompt_reference_names: {}, legacy_subject: "", incoming_edges: [] };
}

export function captureReferences(draft: VisualCanvasGenerationDraft | null | undefined, edges: VisualCanvasEdge[] = []): InputReferences {
  const data = draft as unknown as Record<string, unknown> | undefined;
  const result = { ...emptyReferences(), ...Object.fromEntries(referenceFields.flatMap(key => data?.[key] !== undefined ? [[key, data[key]]] : [])), incoming_edges: edges, legacy_subject: (data?.workflow_parameters as Record<string, unknown> | undefined)?.video_subject_to_replace ?? "" };
  return structuredClone(result) as InputReferences;
}

export function referenceDraftPatch(refs: InputReferences, kind: "image" | "video" | "audio") {
  const fields: readonly string[] = kind === "video" ? referenceFields : kind === "image"
    ? ["omitted_asset_ids", "reference_asset_id", "reference_asset_ids", "prompt_reference_names"] : ["omitted_asset_ids", "mode", "reference_asset_ids"];
  return Object.fromEntries(fields.flatMap(key => {
    const value = (refs as Record<string, unknown>)[key];
    return value !== undefined && (key !== "mode" || value != null) ? [[key, structuredClone(value)]] : [];
  }));
}

export function attachActiveReferences<T extends VisualCanvasGenerationDraft>(draft: T, refs: InputReferences): T {
  return { ...draft, prompt_versions: draft.prompt_versions?.map(version => version.id === draft.active_prompt_version_id
    ? { ...version, references: structuredClone(refs) } : version) } as T;
}

export function currentInputSignature(refs: InputReferences) {
  // Order is meaningful; following upstream is a binding, not a frozen output.
  return JSON.stringify(refs);
}
