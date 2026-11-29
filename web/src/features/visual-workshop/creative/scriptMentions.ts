import { diffChars } from "diff";
import type { ScriptBlock } from "./api";
export type ScriptMention = { setting_id: string; start: number; end: number };
/** Keep stable references only where their entire token survived a text edit. */
export function remapMentions(before: string, after: string, mentions: readonly ScriptMention[] = []): ScriptMention[] {
  if (before === after) return [...mentions];
  let oldOffset = 0, newOffset = 0;
  const unchanged: { old: number; next: number; length: number }[] = [];
  for (const part of diffChars(before, after)) {
    if (!part.added && !part.removed) unchanged.push({ old: oldOffset, next: newOffset, length: part.value.length });
    if (!part.added) oldOffset += part.value.length;
    if (!part.removed) newOffset += part.value.length;
  }
  return mentions.flatMap(mention => {
    const range = unchanged.find(item => mention.start >= item.old && mention.end <= item.old + item.length);
    return range ? [{ ...mention, start: range.next + mention.start - range.old, end: range.next + mention.end - range.old }] : [];
  });
}
export function replaceMention(block: ScriptBlock, start: number, end: number, setting: { id: string; title: string }): ScriptBlock {
  const delta = setting.title.length - (end - start);
  return { ...block, text: block.text.slice(0, start) + setting.title + block.text.slice(end), mentions: [
    ...(block.mentions ?? []).filter(item => item.end <= start),
    { setting_id: setting.id, start, end: start + setting.title.length },
    ...(block.mentions ?? []).filter(item => item.start >= end).map(item => ({ ...item, start: item.start + delta, end: item.end + delta })),
  ] };
}
