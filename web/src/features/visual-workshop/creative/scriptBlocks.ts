import type { ScriptBlock } from "./api";

export const blockKinds = [
  { value: "narrative", label: "叙述" },
  { value: "dialogue", label: "对白" },
  { value: "monologue", label: "内心独白" },
  { value: "sound", label: "音效" },
  { value: "music", label: "背景音乐" },
] as const;
export function newBlock(
  kind: ScriptBlock["kind"] = "narrative",
  text = "",
): ScriptBlock {
  return {
    id: crypto.randomUUID(),
    kind,
    text,
    separator: "\n\n",
    speaker_name: "",
    speaker_card_id: null,
  };
}
export const blocksText = (blocks: ScriptBlock[]) =>
  blocks.map((block) => block.text + block.separator).join("");
export function blockPrefix(block: ScriptBlock) {
  if (!isSpeech(block.kind)) return "";
  if (block.speaker_name) {
    const start = block.text.match(/^\s*/)?.[0] ?? "";
    for (const delimiter of ["：", ":"]) {
      const prefix = start + block.speaker_name + delimiter;
      if (block.text.startsWith(prefix))
        return prefix + (block.text.slice(prefix.length).match(/^\s*/)?.[0] ?? "");
    }
  }
  return block.text.match(/^\s*[^：:\r\n]{1,24}[：:]\s*/)?.[0] ?? "";
}

/** A final legacy block may have no trailing newline; moving or inserting after
 * it must still leave a paragraph boundary in the derived text. */
export function withBlockBoundaries(blocks: ScriptBlock[]) {
  return blocks.map((block, i) =>
    i < blocks.length - 1 && !block.separator
      ? { ...block, separator: "\n\n" }
      : block,
  );
}

export const isSpeech = (kind: ScriptBlock["kind"]) => kind === "dialogue" || kind === "monologue";

export function setSpeaker(block: ScriptBlock, setting: { id: string; title: string; card_id?: string | null }): ScriptBlock {
  const prefix = blockPrefix(block);
  const nextPrefix = `${setting.title}：`;
  const shift = nextPrefix.length - prefix.length;
  return { ...block, speaker_name: setting.title, speaker_setting_id: setting.id, speaker_card_id: setting.card_id ?? null,
    text: nextPrefix + block.text.slice(prefix.length),
    mentions: (block.mentions ?? []).filter(m => m.start >= prefix.length).map(m => ({ ...m, start: m.start + shift, end: m.end + shift })),
  };
}
