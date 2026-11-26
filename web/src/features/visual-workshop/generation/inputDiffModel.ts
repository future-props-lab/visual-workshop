import { diffArrays } from "diff";
import type { InputReferences } from "./inputVersions";

export type DiffToken = { text: string; changed: boolean };
export type InputDiffRow = { before?: string; after?: string; beforeTokens: DiffToken[]; afterTokens: DiffToken[]; changed: boolean };
const limits = { timeout: 40, maxEditLength: 4000 };
function words(value: string) {
  return typeof Intl.Segmenter === "function"
    ? Array.from(new Intl.Segmenter("zh", { granularity: "word" }).segment(value), item => item.segment)
    : Array.from(value);
}
function row(before?: string, after?: string): InputDiffRow {
  const changed = before !== after;
  const parts = changed && before != null && after != null
    ? diffArrays(words(before), words(after), limits) : undefined;
  return { before, after, changed,
    beforeTokens: parts ? parts.filter(part => !part.added).map(part => ({ text: part.value.join(""), changed: Boolean(part.removed) })) : [{ text: before ?? "", changed }],
    afterTokens: parts ? parts.filter(part => !part.removed).map(part => ({ text: part.value.join(""), changed: Boolean(part.added) })) : [{ text: after ?? "", changed }],
  };
}
export function promptDiff(before: string, after: string): InputDiffRow[] {
  if (before === after) return [row(before, after)];
  const lines = (value: string) => value ? value.match(/[^\r\n]*(?:\r\n|\r|\n|$)/g)!.filter(Boolean) : [];
  const parts = diffArrays(lines(before), lines(after), limits);
  if (!parts) return [row(before, after)];
  const result: InputDiffRow[] = [];
  for (let i = 0; i < parts.length; i++) {
    const part = parts[i];
    if (part.removed) {
      const added = parts[i + 1]?.added ? parts[++i].value : [];
      for (let j = 0; j < Math.max(part.value.length, added.length); j++) result.push(row(part.value[j], added[j]));
    } else if (part.added) result.push(...part.value.map(value => row(undefined, value)));
    else result.push(...part.value.map(value => row(value, value)));
  }
  return result;
}

export type ReferenceEntry = { key: string; assetId?: string; outputId?: string; sourceId?: string; kind: string; label: string; details: string; signature: string };
export function referenceEntries(refs: InputReferences): ReferenceEntry[] {
  const entries: ReferenceEntry[] = [];
  const add = (assetId: string, kind: string, key = `asset:${assetId}`, details = "项目素材") => {
    if (entries.some(item => item.key === key)) return;
    const design = refs.design_references?.find(item => item.asset_id === assetId);
    const label = refs.prompt_reference_names?.[assetId] ?? design?.title ?? "";
    const subject = refs.reference_subjects?.[key] ?? "";
    entries.push({ key: design ? `card:${design.card_id}` : key, assetId, kind, label, details,
      signature: JSON.stringify({ assetId, subject, label, details, design }) });
  };
  for (const id of refs.reference_asset_ids ?? []) add(id, refs.mode === "music" || refs.mode === "sfx" ? "audio" : "image");
  if (refs.reference_asset_id) add(refs.reference_asset_id, "image");
  if (refs.first_frame_asset_id) add(refs.first_frame_asset_id, "image", "frame:first", "首帧");
  if (refs.last_frame_asset_id) add(refs.last_frame_asset_id, "image", "frame:last", "尾帧");
  for (const id of refs.video_asset_ids ?? []) add(id, "video");
  for (const id of refs.audio_asset_ids ?? []) add(id, "audio");
  for (const edge of refs.incoming_edges ?? []) entries.push({ key: `edge:${edge.id}`, sourceId: edge.source_node_id,
    outputId: edge.binding === "fixed" ? edge.output_id ?? undefined : undefined, kind: "linked", label: "",
    details: edge.binding === "fixed" ? "固定输出" : "跟随最终输出 · 当前解析", signature: JSON.stringify(edge) });
  const order = refs.reference_order ?? [];
  entries.sort((a, b) => {
    const position = (entry: ReferenceEntry) => { const i = order.indexOf(entry.key) >= 0 ? order.indexOf(entry.key) : order.indexOf(`asset:${entry.assetId}`); return i < 0 ? order.length : i; };
    return position(a) - position(b);
  });
  return entries;
}

export function referenceDiff(before: InputReferences, after: InputReferences) {
  const left = referenceEntries(before), right = referenceEntries(after);
  const used = new Set<string>();
  const rows = left.map((entry, index) => {
    const other = right.find(item => item.key === entry.key);
    if (other) used.add(other.key);
    const moved = other != null && right.indexOf(other) !== index;
    return { before: entry, after: other, changed: !other || other.signature !== entry.signature || moved, moved };
  });
  return [...rows, ...right.filter(entry => !used.has(entry.key)).map(entry => ({ before: undefined, after: entry, changed: true, moved: false }))];
}
