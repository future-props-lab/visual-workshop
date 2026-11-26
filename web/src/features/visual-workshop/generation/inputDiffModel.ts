import { diffArrays } from "diff";
import type { InputReferences } from "./inputVersions";

export type DiffToken = { text: string; changed: boolean };
export type InputDiffRow = { before?: string; after?: string; beforeLine?: number; afterLine?: number; beforeTokens: DiffToken[]; afterTokens: DiffToken[]; changed: boolean };
const limits = { timeout: 40, maxEditLength: 4000 };
function words(value: string) {
  return typeof Intl.Segmenter === "function"
    ? Array.from(new Intl.Segmenter("zh", { granularity: "word" }).segment(value), item => item.segment)
    : Array.from(value);
}
function row(before?: string, after?: string, detailed = true): InputDiffRow {
  const changed = before !== after;
  const parts = detailed && changed && before != null && after != null
    ? diffArrays(words(before), words(after), limits) : undefined;
  return { before, after, changed,
    beforeTokens: parts ? parts.filter(part => !part.added).map(part => ({ text: part.value.join(""), changed: Boolean(part.removed) })) : [{ text: before ?? "", changed }],
    afterTokens: parts ? parts.filter(part => !part.removed).map(part => ({ text: part.value.join(""), changed: Boolean(part.added) })) : [{ text: after ?? "", changed }],
  };
}
export function promptDiff(before: string, after: string): InputDiffRow[] {
  const lines = (value: string) => value ? value.match(/[^\r\n]*(?:\r\n|\r|\n|$)/g)!.filter(Boolean) : [];
  const left = lines(before), right = lines(after);
  const numbered = (rows: InputDiffRow[]) => {
    let beforeLine = 0, afterLine = 0;
    return rows.map(item => ({ ...item,
      beforeLine: item.before == null ? undefined : ++beforeLine,
      afterLine: item.after == null ? undefined : ++afterLine,
    }));
  };
  if (before === after) return numbered(left.map(line => row(line, line)));
  const parts = diffArrays(left, right, limits);
  if (!parts) return numbered(Array.from({ length: Math.max(left.length, right.length) }, (_, i) => row(left[i], right[i], false)));
  const result: InputDiffRow[] = [];
  for (let i = 0; i < parts.length; i++) {
    const part = parts[i];
    if (part.removed) {
      const added = parts[i + 1]?.added ? parts[++i].value : [];
      for (let j = 0; j < Math.max(part.value.length, added.length); j++) result.push(row(part.value[j], added[j]));
    } else if (part.added) result.push(...part.value.map(value => row(undefined, value)));
    else result.push(...part.value.map(value => row(value, value)));
  }
  return numbered(result);
}

export type ReferenceEntry = { key: string; assetId?: string; outputId?: string; sourceId?: string; kind: string; label: string; details: string; signature: string; position: number; slot: string };
export function referenceEntries(refs: InputReferences, sourceKinds: Record<string, string> = {}): ReferenceEntry[] {
  const entries: ReferenceEntry[] = [];
  const add = (assetId: string, kind: string, key = `asset:${assetId}`, details = "项目素材") => {
    if (entries.some(item => item.key === key)) return;
    const design = refs.design_references?.find(item => item.asset_id === assetId);
    const label = refs.prompt_reference_names?.[assetId] ?? design?.title ?? "";
    const subject = refs.reference_subjects?.[key] ?? "";
    entries.push({ key: key.startsWith("frame:") ? key : design ? `card:${design.card_id}` : key, position: 0, slot: "", assetId, kind, label, details: subject ? `${details} · ${subject}` : details,
      signature: JSON.stringify({ assetId, subject, label, design }) });
  };
  for (const id of refs.reference_asset_ids ?? []) add(id, refs.mode === "music" || refs.mode === "sfx" ? "audio" : "image");
  if (refs.reference_asset_id) add(refs.reference_asset_id, "image");
  if (refs.first_frame_asset_id) add(refs.first_frame_asset_id, "image", "frame:first", "首帧");
  if (refs.last_frame_asset_id) add(refs.last_frame_asset_id, "image", "frame:last", "尾帧");
  for (const id of refs.video_asset_ids ?? []) add(id, "video");
  for (const id of refs.audio_asset_ids ?? []) add(id, "audio");
  for (const edge of refs.incoming_edges ?? []) entries.push({ key: `edge:${edge.id}`, sourceId: edge.source_node_id,
    outputId: edge.binding === "fixed" ? edge.output_id ?? undefined : undefined, kind: sourceKinds[edge.source_node_id] ?? "linked", position: 0, slot: "", label: "",
    details: `${edge.binding === "fixed" ? "固定输出" : "跟随最终输出 · 当前解析"}${refs.reference_subjects?.[`edge:${edge.id}`] ? ` · ${refs.reference_subjects[`edge:${edge.id}`]}` : ""}`, signature: JSON.stringify({ edge, subject: refs.reference_subjects?.[`edge:${edge.id}`] }) });
  const order = refs.reference_order ?? [];
  entries.sort((a, b) => {
    const position = (entry: ReferenceEntry) => { const i = order.indexOf(entry.key) >= 0 ? order.indexOf(entry.key) : order.indexOf(`asset:${entry.assetId}`); return i < 0 ? order.length : i; };
    return position(a) - position(b);
  });
  const counts: Record<string, number> = {};
  for (const [index, entry] of entries.entries()) {
    entry.position = index + 1;
    const kind = entry.kind;
    counts[kind] = (counts[kind] ?? 0) + 1;
    const labels: Record<string, string> = { image: "图片", video: "视频", audio: "音频", text: "文本" };
    entry.slot = entry.key === "frame:first" ? "首帧" : entry.key === "frame:last" ? "尾帧"
      : `${labels[kind] ?? "引用"} ${counts[kind]}`;
  }
  return entries;
}

export function referenceDiff(before: InputReferences, after: InputReferences, sourceKinds: Record<string, string> = {}) {
  const left = referenceEntries(before, sourceKinds), right = referenceEntries(after, sourceKinds);
  const matches = new Map<ReferenceEntry, ReferenceEntry>();
  const used = new Set<ReferenceEntry>();
  const frame = (entry: ReferenceEntry) => entry.key.startsWith("frame:");
  // Stable identities first. A frame slot is a role, so retain asset identity when frames swap.
  for (const entry of left) {
    const other = right.find(item => item.key === entry.key && (!frame(entry) || item.assetId === entry.assetId));
    if (other) { matches.set(entry, other); used.add(other); }
  }
  for (const entry of left.filter(item => frame(item) && !matches.has(item))) {
    const candidates = right.filter(item => frame(item) && !used.has(item) && item.assetId === entry.assetId);
    const sources = left.filter(item => frame(item) && !matches.has(item) && item.assetId === entry.assetId);
    if (candidates.length === 1 && sources.length === 1) { matches.set(entry, candidates[0]); used.add(candidates[0]); }
  }
  for (const entry of left.filter(item => !matches.has(item))) {
    const other = right.find(item => !used.has(item) && item.key === entry.key);
    if (other) { matches.set(entry, other); used.add(other); }
  }
  const rows = left.map(entry => {
    const other = matches.get(entry);
    const moved = other != null && (other.position !== entry.position || other.slot !== entry.slot);
    const contentChanged = other != null && other.signature !== entry.signature;
    return { before: entry, after: other, changed: !other || contentChanged || moved, contentChanged, moved };
  });
  return [...rows, ...right.filter(entry => !used.has(entry)).map(entry => ({ before: undefined, after: entry, changed: true, contentChanged: false, moved: false }))];
}

export type ReferenceDiffRow = ReturnType<typeof referenceDiff>[number];
export function referenceChangeLabel(row: ReferenceDiffRow) {
  if (!row.before) return "已新增";
  if (!row.after) return "已移除";
  const changes: string[] = [];
  if (row.moved) {
    changes.push(row.before.slot !== row.after.slot ? `${row.before.slot} → ${row.after.slot}`
      : `位置 ${row.before.position} → 位置 ${row.after.position}`);
  }
  if (row.contentChanged) changes.push("配置已调整");
  return changes.join(" · ") || "未变化";
}
