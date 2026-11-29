import { remapMentions } from "./scriptMentions";
import type { ScriptBlock } from "./api";
import { blockKinds, blockPrefix, blocksText, isSpeech } from "./scriptBlocks";

const escapeText = (value: string) => value.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/\r/g, "&#13;");
const escapeAttribute = (value: string) => escapeText(value).replace(/"/g, "&quot;").replace(/\n/g, "&#10;").replace(/\t/g, "&#9;");
const attribute = (name: string, value: string) => ` ${name}="${escapeAttribute(value)}"`;
const uuid = /^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$/;

function dialogueProjection(block: ScriptBlock) {
  const prefix = blockPrefix(block);
  const inferredSpeaker = prefix.replace(/[：:]\s*$/, "").trim();
  const speaker = block.speaker_name || inferredSpeaker;
  // Only hide a plain speaker label. Qualifiers such as “冈部（惊讶）:”
  // contain content that must remain visible and editable in the XML body.
  return { speaker, prefix: inferredSpeaker === speaker ? prefix : "" };
}

/** XML exposes content and local identities; storage and formatting stay internal. */
export function scriptBlocksXml(blocks: ScriptBlock[]) {
  const lines = blocks.map((block, index) => {
    const { prefix, speaker } = dialogueProjection(block);
    let attrs = attribute("id", `b${index + 1}`);
    if (isSpeech(block.kind)) attrs += attribute("speaker", speaker);
    return `  <${block.kind}${attrs}>${escapeText(block.text.slice(prefix.length))}</${block.kind}>`;
  });
  return ["<shot>", ...lines, "</shot>"].join("\n");
}

function fail(message: string): never { throw new Error(message); }

function scriptXmlDocument(source: string) {
  if (source.length > 240_000) fail("XML 源码过长，请缩减至 240,000 字以内。");
  if (/<!DOCTYPE|<!ENTITY/i.test(source)) fail("请使用普通 XML 标签，不支持 DTD 或实体声明。");
  const doc = new DOMParser().parseFromString(source, "application/xml");
  if (doc.querySelector("parsererror")) fail("XML 格式不正确，请检查标签闭合、引号以及 &amp;、&lt; 等转义。");
  const root = doc.documentElement;
  if (root.tagName !== "shot" || root.attributes.length) fail("根标签应为 <shot>，且不带属性。");
  return doc;
}

/** Indent the structure only: whitespace inside a block is script content. */
export function formatScriptXml(source: string) {
  const root = scriptXmlDocument(source).documentElement;
  const serializer = new XMLSerializer();
  const children = [...root.childNodes].filter(node => node.nodeType !== 3 || node.textContent?.trim());
  return ["<shot>", ...children.map(node => `  ${serializer.serializeToString(node)}`), "</shot>"].join("\n");
}

type XmlToken = { text: string; kind?: "tag" | "attribute" | "value" | "entity" | "comment" };
/** Tokenize for display without interpreting markup, including incomplete drafts. */
export function highlightScriptXml(source: string): XmlToken[][] {
  const lines: XmlToken[][] = [[]];
  function append(text: string, kind?: XmlToken["kind"]) {
    text.split("\n").forEach((part, index) => {
      if (index) lines.push([]);
      if (part) lines[lines.length - 1].push({ text: part, kind });
    });
  }
  const markup = /<!--[\s\S]*?(?:-->|$)|<!\[CDATA\[[\s\S]*?(?:\]\]>|$)|<\/?[\w:-]+(?:[^>"']|"[^"]*"|'[^']*')*(?:>|$)|&(?:#\d+|#x[\da-f]+|[\w:]+);/gi;
  let offset = 0;
  for (const match of source.matchAll(markup)) {
    append(source.slice(offset, match.index));
    const value = match[0];
    if (value.startsWith("<!--")) append(value, "comment");
    else if (value.startsWith("<![CDATA[")) append(value);
    else if (value.startsWith("&")) append(value, "entity");
    else {
      let cursor = 0;
      for (const token of value.matchAll(/<\/?[\w:-]+|\/?>|[\w:-]+(?=\s*=)|"[^"]*"|'[^']*'/g)) {
        append(value.slice(cursor, token.index));
        append(token[0], /^[<>/]/.test(token[0]) ? "tag" : /^["']/.test(token[0]) ? "value" : "attribute");
        cursor = token.index + token[0].length;
      }
      append(value.slice(cursor));
    }
    offset = match.index + value.length;
  }
  append(source.slice(offset));
  return lines;
}

export function parseScriptBlocksXml(source: string, previous: ScriptBlock[], blockIds = previous.map(block => block.id)): ScriptBlock[] {
  const root = scriptXmlDocument(source).documentElement;
  if ([...root.childNodes].some(node => (node.nodeType === 3 || node.nodeType === 4) && node.textContent?.trim())) fail("正文应放在叙述、对白、音效或音乐标签内。");
  if (root.children.length > 200) fail("每个镜头最多包含 200 个 Block。");
  // Freeze this lookup with the source draft: reordering/deleting blocks must
  // not change what b1, b2, ... refer to on the next keystroke.
  const resolvedIds = [...root.children].map((element, index) => {
    const value = element.getAttribute("id");
    if (value === null) return undefined;
    if (uuid.test(value)) return value; // Accept previously copied XML.
    const id = /^b[1-9]\d*$/.test(value) ? blockIds[Number(value.slice(1)) - 1] : undefined;
    if (!id) fail(`第 ${index + 1} 项的 id 无法识别；请保留原短编号，新增标签可以省略 id。`);
    return id;
  });
  const explicitIds = new Set(resolvedIds);
  const seen = new Set<string>();
  const result = [...root.children].map((element, index): ScriptBlock => {
    const kind = element.tagName as ScriptBlock["kind"];
    if (!blockKinds.some(item => item.value === kind)) fail(`第 ${index + 1} 项标签不支持：${element.tagName}。可使用 narrative、dialogue、monologue、sound、music。`);
    if (element.children.length) fail(`第 ${index + 1} 项只支持纯文字；正文中的 < 请写成 &lt;。`);
    const allowed = isSpeech(kind) ? ["id", "speaker", "prefix", "separator"] : ["id", "separator"];
    if ([...element.attributes].some(attr => !allowed.includes(attr.name))) fail(`第 ${index + 1} 项含不支持的属性。XML 不包含素材关联。`);
    const priorId = previous[index]?.id;
    // An omitted ID means a new block, never a replacement for an original
    // block at the same position. Only reuse an ID assigned within this draft.
    const id = resolvedIds[index] ?? (priorId && !blockIds.includes(priorId) && !explicitIds.has(priorId) && !seen.has(priorId) ? priorId : crypto.randomUUID());
    if (seen.has(id)) fail(`第 ${index + 1} 项的 id 重复；复制标签时请移除 id。`);
    seen.add(id);
    const old = previous.find(block => block.id === id);
    const speaker = isSpeech(kind) ? element.getAttribute("speaker") ?? "" : "";
    if (speaker.length > 120 || /[\r\n]/.test(speaker)) fail(`第 ${index + 1} 项角色名应在 120 字以内，且不含换行。`);
    const oldDialogue = old && isSpeech(old.kind) ? dialogueProjection(old) : undefined;
    // Legacy attributes are accepted on import but never emitted. Omitting
    // them preserves the matched block's formatting, including an empty tail.
    const prefix = isSpeech(kind) ? element.getAttribute("prefix")
      ?? (oldDialogue?.speaker === speaker ? oldDialogue.prefix : speaker ? `${speaker}：` : "") : "";
    const text = prefix + (element.textContent ?? "");
    const separator = element.getAttribute("separator") ?? old?.separator ?? "\n\n";
    if (!/^[\t \r\n]*$/.test(separator) || separator.length > 12_000) fail(`第 ${index + 1} 项 separator 只能包含空格、制表符或换行。`);
    const unchangedInferredSpeaker = old?.kind === kind && old.speaker_name === "" && isSpeech(kind) && speaker === blockPrefix(old).replace(/[：:]\s*$/, "").trim();
    return {
      id, kind, text, separator,
      // Keep legacy hidden metadata on existing blocks without exposing any
      // way to add a material binding through the text editor.
      speaker_name: !isSpeech(kind) ? old?.speaker_name ?? "" : unchangedInferredSpeaker ? "" : speaker,
      speaker_card_id: old?.speaker_setting_id && (!isSpeech(kind) || oldDialogue?.speaker !== speaker) ? null : old?.speaker_card_id ?? null,
      ...(old?.speaker_setting_id ? { speaker_setting_id: isSpeech(kind) && oldDialogue?.speaker === speaker ? old.speaker_setting_id : null } : {}),
      ...(old?.mentions?.length ? { mentions: remapMentions(old.text, text, old.mentions) } : {}),
    };
  });
  result.forEach((block, index) => {
    const next = result[index + 1];
    if (!next || block.separator || root.children[index].hasAttribute("separator")) return;
    const oldIndex = previous.findIndex(old => old.id === block.id);
    // Inserting after a tail with no newline must not join two paragraphs.
    // Preserve intentionally adjacent blocks when their adjacency is unchanged.
    if (previous[oldIndex + 1]?.id !== next.id) block.separator = "\n\n";
  });
  if (blocksText(result).length > 12_000) fail("镜头正文（含角色名与段落分隔）不能超过 12,000 字。");
  return result;
}
