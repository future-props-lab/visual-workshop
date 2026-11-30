import type { Card } from "../creative/api";
import type { VisualCanvasEdge, VisualCanvasNode } from "../api";
import { attachActiveReferences, captureReferences } from "../generation/inputVersions";

export type DesignReferenceIssue = {
  key: string;
  nodeId: string;
  nodeTitle: string;
  reference: NonNullable<NonNullable<Extract<VisualCanvasNode, { kind: "video" }>["generation_draft"]>["design_references"]>[number];
  latest?: Card;
};
export type DesignReferenceReplacement = DesignReferenceIssue & {
  replacement: { asset_id: string; card_id: string; card_revision: number; title: string } | null;
};

export function outdatedDesignReferences(nodes: VisualCanvasNode[], cards: Card[]): DesignReferenceIssue[] {
  const byId = new Map(cards.map(card => [card.id, card]));
  return nodes.flatMap(node => node.kind !== "video" ? [] :
    (node.generation_draft?.design_references ?? []).flatMap(reference => {
      const latest = byId.get(reference.card_id);
      if (latest && !latest.archived && latest.adopted_asset_id && latest.revision === reference.card_revision) return [];
      return [{ key: JSON.stringify([node.id, reference.card_id, reference.asset_id, reference.card_revision]),
        nodeId: node.id, nodeTitle: node.title, reference, latest }];
    }));
}

// Repair the pending input in place, before attempting a save. Flushing the
// invalid draft first would make recovering from design_card_changed impossible.
export function replaceOutdatedDesignReferences(nodes: VisualCanvasNode[], edges: VisualCanvasEdge[], choices: DesignReferenceReplacement[]): VisualCanvasNode[] {
  for (const choice of choices) {
    const node = nodes.find(node => node.id === choice.nodeId);
    if (node?.kind !== "video" || !node.generation_draft?.design_references?.some(ref =>
      ref.asset_id === choice.reference.asset_id && ref.card_id === choice.reference.card_id && ref.card_revision === choice.reference.card_revision))
      throw new Error("镜头引用已改变，请重新选择采用图；当前编辑已保留。");
  }
  return nodes.map(node => {
    const changes = choices.filter(choice => choice.nodeId === node.id);
    if (node.kind !== "video" || !node.generation_draft || !changes.length) return node;
    let draft = structuredClone(node.generation_draft);
    for (const { reference, replacement } of changes) {
      const old = reference.asset_id;
      const next = replacement?.asset_id;
      draft.reference_asset_ids = [...new Set((draft.reference_asset_ids ?? []).flatMap(id => id !== old ? [id] : next ? [next] : []))];
      draft.design_references = (draft.design_references ?? []).flatMap(ref => ref.asset_id !== old ? [ref] : replacement ? [replacement] : []);
      draft.reference_order = draft.reference_order?.flatMap(key => key !== `asset:${old}` ? [key] : next ? [`asset:${next}`] : []) ?? null;
      if (draft.reference_subjects) draft.reference_subjects = Object.fromEntries(Object.entries(draft.reference_subjects)
        .flatMap(([key, value]) => key !== `asset:${old}` ? [[key, value]] : next ? [[`asset:${next}`, value]] : []));
      const names = { ...draft.prompt_reference_names };
      const label = names[old];
      delete names[old];
      if (next) names[next] = next === old ? label ?? replacement!.title : replacement!.title;
      draft.prompt_reference_names = names;
    }
    if (new Set(draft.design_references?.map(ref => ref.asset_id)).size !== draft.design_references?.length)
      throw new Error("同一镜头不能重复采用同一张设定图，请重新选择。");
    draft = attachActiveReferences(draft, captureReferences(draft, edges.filter(edge => edge.target_node_id === node.id)));
    return { ...node, generation_draft: draft };
  });
}
