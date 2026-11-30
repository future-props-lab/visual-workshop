import { useRef, useState } from "react";
import type { VisualCanvasGenerationDraft, VisualCanvasNode, VisualCanvasEdge, VisualNodeOutput } from "../api";
import { captureReferences, referenceDraftPatch, hasReplayableInput } from "../generation/inputVersions";
import type { BoardController } from "./boardTypes";
import { removeDisconnectedEdgeReferences } from "../canvas/canvasGraph";

export const isOutputSnapshot = (id: string) => id.startsWith("snapshot:");

export function outputInputDraft(node: VisualCanvasNode, output?: VisualNodeOutput): VisualCanvasGenerationDraft | undefined {
  const input = output?.input_revision;
  if (node.kind === "text" || !input || !hasReplayableInput(input) || input.kind !== node.kind) return undefined;
  const id = `snapshot:${input.id}`;
  const draft = { ...input.draft, ...referenceDraftPatch(input.references, node.kind) } as VisualCanvasGenerationDraft;
  if (node.kind === "video") {
    const video = draft as Extract<VisualCanvasNode, {kind: "video"}>["generation_draft"] & {};
    video.workflow_parameters = { ...video.workflow_parameters, video_subject_to_replace: input.references.legacy_subject ?? "" };
  }
  return { ...draft, prompt: draft.prompt ?? "", active_prompt_version_id: id,
    prompt_versions: [...(node.generation_draft?.prompt_versions ?? []), {
      id, name: `输出 v${output!.version} · ${input.prompt_version_name ?? "历史输入"}`,
      prompt: draft.prompt ?? "", references: structuredClone(input.references),
    }] };
}

export function forkOutputInput(node: VisualCanvasNode, output: VisualNodeOutput, draft: VisualCanvasGenerationDraft, incoming: VisualCanvasEdge[]): VisualCanvasGenerationDraft {
  if (node.kind === "text") throw new Error("文本节点没有模型输入版本");
  const versions = node.generation_draft?.prompt_versions ?? [];
  if (versions.length >= 20) throw new Error("已保留 20 个可编辑输入版本，请返回当前草稿整理版本后再编辑历史输入。");
  const active = draft.prompt_versions?.find(item => item.id === draft.active_prompt_version_id);
  const id = crypto.randomUUID();
  const references = captureReferences(draft, incoming);
  return { ...draft, active_prompt_version_id: id, prompt_versions: [...versions, {
    id, name: `基于输出 v${output.version}`, prompt: draft.prompt ?? "", references,
    derived_from_output_id: output.id, derived_from_output_version: output.version,
    ...(active && !isOutputSnapshot(active.id) ? { name: active.name } : {}),
  }] } as VisualCanvasGenerationDraft;
}

/** Historical inputs are a view; only the first edit writes a new working variant. */
export function useOutputInputEditor(c: BoardController, node: VisualCanvasNode, preview?: VisualNodeOutput) {
  const selection = useRef(preview);
  const sequence = useRef(0);
  const editing = useRef(false);
  const [error, setError] = useState("");
  const [, render] = useState(0);
  if (selection.current !== preview) {
    selection.current = preview;
    sequence.current++;
    editing.current = false;
  }
  const historical = !editing.current ? outputInputDraft(node, preview) : undefined;
  const edges = historical && preview?.input_revision
    ? [...c.edges.filter(edge => edge.target_node_id !== node.id), ...(preview.input_revision.references.incoming_edges ?? [])]
    : c.edges;
  const shownNode = historical ? { ...node, generation_draft: historical } as VisualCanvasNode : node;
  const blocked = Boolean(historical && node.kind !== "text" && (node.generation_draft?.prompt_versions?.length ?? 0) >= 20);
  const begin = (draft: VisualCanvasGenerationDraft, incoming: VisualCanvasEdge[]) => {
    const current = c.readCanvas().nodes.find(item => item.id === node.id) ?? node;
    let next = draft;
    if (historical && !editing.current && preview) {
      if (draft.active_prompt_version_id && !isOutputSnapshot(draft.active_prompt_version_id)) {
        next = { ...draft, prompt_versions: draft.prompt_versions?.filter(item => !isOutputSnapshot(item.id)) };
      } else next = forkOutputInput(current, preview, draft, incoming);
      editing.current = true;
      render(value => value + 1);
    } else if (node.kind !== "text" && current.kind !== "text" && current.generation_draft) {
      // The drawer can publish again before React receives the first derived ID.
      const active = current.generation_draft.active_prompt_version_id;
      if (draft.active_prompt_version_id && isOutputSnapshot(draft.active_prompt_version_id)) {
        next = { ...draft, active_prompt_version_id: active,
          prompt_versions: current.generation_draft.prompt_versions?.map(item => item.id === active
            ? { ...item, prompt: draft.prompt ?? "", references: captureReferences(draft, incoming) } : item) };
      }
    }
    return next;
  };
  const replaceInput = async (nodeId: string, draft: VisualCanvasGenerationDraft, incoming: VisualCanvasEdge[]) => {
    if (nodeId !== node.id) return c.replaceNodeInput(nodeId, draft, incoming);
    const next = begin(draft, incoming);
    try { await c.replaceNodeInput(nodeId, next, incoming); setError(""); }
    catch (reason) { setError(reason instanceof Error ? reason.message : "输入版本未保存"); throw reason; }
  };
  const patch: BoardController["patchNode"] = (nodeId, value, immediate) => {
    if (nodeId !== node.id || !("generation_draft" in value) || !value.generation_draft) return c.patchNode(nodeId, value, immediate);
    const draft = value.generation_draft;
    const incoming = edges.filter(edge => edge.target_node_id === node.id);
    if (historical && !editing.current) {
      // Blur can publish an unchanged input. It must not create a working copy.
      if (draft.prompt === historical.prompt && draft.active_prompt_version_id === historical.active_prompt_version_id
        && JSON.stringify(captureReferences(draft, incoming)) === JSON.stringify(captureReferences(historical, incoming))
        && !settingsChanged(historical, draft)) return;
      try { void replaceInput(nodeId, draft, incoming).catch(() => {}); }
      catch (reason) { setError(reason instanceof Error ? reason.message : "无法派生输入版本"); }
    } else c.patchNode(nodeId, { ...value, generation_draft: begin(draft, incoming) } as Partial<VisualCanvasNode>, immediate);
  };
  const replaceEdges: BoardController["replaceEdges"] = (update, immediate) => {
    if (!historical || editing.current) return c.replaceEdges(update, immediate);
    const next = typeof update === "function" ? update(edges) : update;
    try { void replaceInput(node.id, historical, next.filter(edge => edge.target_node_id === node.id)).catch(() => {}); }
    catch (reason) { setError(reason instanceof Error ? reason.message : "无法派生输入版本"); }
  };
  const removeEdge = (id: string) => {
    if (!historical || editing.current) return c.removeEdge(id);
    const viewNodes = c.nodes.map(current => {
      if (current.id === node.id) return shownNode;
      const frozen = preview?.input_revision?.resolved_inputs?.find(item => item.node_id === current.id);
      return frozen && current.kind !== "text" ? { ...current, asset_id: frozen.asset_id as string | null } : current;
    });
    const cleaned = removeDisconnectedEdgeReferences(viewNodes, edges, [id]).find(item => item.id === node.id);
    if (!cleaned || cleaned.kind === "text" || !cleaned.generation_draft) return;
    try { void replaceInput(node.id, cleaned.generation_draft, edges.filter(edge => edge.target_node_id === node.id && edge.id !== id)).catch(() => {}); }
    catch (reason) { setError(reason instanceof Error ? reason.message : "无法派生输入版本"); }
  };
  const prepare = async () => {
    if (historical && !editing.current) await replaceInput(node.id, historical, edges.filter(edge => edge.target_node_id === node.id));
    return c.prepareCanvasForAgent();
  };
  return { node: shownNode, edges, patch, replaceInput, replaceEdges, removeEdge, prepare, blocked, error,
    editorKey: `${node.id}:${sequence.current}`,
    historical: Boolean(historical),
  };
}

function settingsChanged(before: VisualCanvasGenerationDraft, after: VisualCanvasGenerationDraft) {
  const a = before as unknown as Record<string, unknown>, b = after as unknown as Record<string, unknown>;
  return ["model_id", "size", "seed", "duration", "resolution", "ratio", "watermark", "generate_audio", "theme", "style", "smart_duration", "prompt_influence", "output_format"]
    .some(key => key in a && key in b && JSON.stringify(a[key] ?? null) !== JSON.stringify(b[key] ?? null));
}
