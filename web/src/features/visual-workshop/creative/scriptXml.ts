import type { ScriptBlock } from "./api";
import { blockKinds, blockPrefix, blocksText } from "./scriptBlocks";

const escapeText = (value: string) => value.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/\r/g, "&#13;");
const escapeAttribute = (value: string) => escapeText(value).replace(/"/g, "&quot;").replace(/\n/g, "&#10;").replace(/\t/g, "&#9;");
const attribute = (name: string, value: string) => ` ${name}="${escapeAttribute(value)}"`;
const uuid = /^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$/;

/** XML is an editing projection. Asset bindings never appear in the source. */
export function scriptBlocksXml(blocks: ScriptBlock[]) {
  const lines = blocks.map(block => {
    const prefix = blockPrefix(block);
    const speaker = block.speaker_name || prefix.replace(/[：:]\s*$/, "").trim();
    let attrs = attribute("id", block.id);
    if (block.kind === "dialogue") {
      attrs += attribute("speaker", speaker);
      if (prefix !== (speaker ? `${speaker}：` : "")) attrs += attribute("prefix", prefix);
    }
    if (block.separator !== "\n\n") attrs += attribute("separator", block.separator);
    return `  <${block.kind}${attrs}>${escapeText(block.text.slice(prefix.length))}</${block.kind}>`;
  });
  return ["<shot>", ...lines, "</shot>"].join("\n");
}

function fail(message: string): never { throw new Error(message); }

export function parseScriptBlocksXml(source: string, previous: ScriptBlock[]): ScriptBlock[] {
  if (source.length > 240_000) fail("XML 源码过长，请缩减至 240,000 字以内。");
  if (/<!DOCTYPE|<!ENTITY/i.test(source)) fail("请使用普通 XML 标签，不支持 DTD 或实体声明。");
  const doc = new DOMParser().parseFromString(source, "application/xml");
  if (doc.querySelector("parsererror")) fail("XML 格式不正确，请检查标签闭合、引号以及 &amp;、&lt; 等转义。");
  const root = doc.documentElement;
  if (root.tagName !== "shot" || root.attributes.length) fail("根标签应为 <shot>，且不带属性。");
  if ([...root.childNodes].some(node => (node.nodeType === 3 || node.nodeType === 4) && node.textContent?.trim())) fail("正文应放在叙述、对白、音效或音乐标签内。");
  if (root.children.length > 200) fail("每个镜头最多包含 200 个 Block。");
  const explicitIds = new Set([...root.children].map(element => element.getAttribute("id")));
  const seen = new Set<string>();
  const result = [...root.children].map((element, index): ScriptBlock => {
    const kind = element.tagName as ScriptBlock["kind"];
    if (!blockKinds.some(item => item.value === kind)) fail(`第 ${index + 1} 项标签不支持：${element.tagName}。可使用 narrative、dialogue、sound、music。`);
    if (element.children.length) fail(`第 ${index + 1} 项只支持纯文字；正文中的 < 请写成 &lt;。`);
    const allowed = kind === "dialogue" ? ["id", "speaker", "prefix", "separator"] : ["id", "separator"];
    if ([...element.attributes].some(attr => !allowed.includes(attr.name))) fail(`第 ${index + 1} 项含不支持的属性。XML 不包含素材关联。`);
    const priorId = previous[index]?.id;
    const id = element.getAttribute("id") ?? (priorId && !explicitIds.has(priorId) ? priorId : crypto.randomUUID());
    if (!uuid.test(id)) fail(`第 ${index + 1} 项的 id 格式不正确；新增标签可以省略 id。`);
    if (seen.has(id)) fail(`第 ${index + 1} 项的 id 重复；复制标签时请移除 id。`);
    seen.add(id);
    const old = previous.find(block => block.id === id);
    const speaker = kind === "dialogue" ? element.getAttribute("speaker") ?? "" : "";
    if (speaker.length > 120 || /[\r\n]/.test(speaker)) fail(`第 ${index + 1} 项角色名应在 120 字以内，且不含换行。`);
    const prefix = kind === "dialogue" ? element.getAttribute("prefix") ?? (speaker ? `${speaker}：` : "") : "";
    const text = prefix + (element.textContent ?? "");
    const separator = element.getAttribute("separator") ?? "\n\n";
    if (!/^[\t \r\n]*$/.test(separator) || separator.length > 12_000) fail(`第 ${index + 1} 项 separator 只能包含空格、制表符或换行。`);
    const unchangedInferredSpeaker = old?.kind === kind && old.speaker_name === "" && kind === "dialogue" && speaker === blockPrefix(old).replace(/[：:]\s*$/, "").trim();
    return {
      id, kind, text, separator,
      // Keep legacy hidden metadata on existing blocks without exposing any
      // way to add a material binding through the text editor.
      speaker_name: kind !== "dialogue" ? old?.speaker_name ?? "" : unchangedInferredSpeaker ? "" : speaker,
      speaker_card_id: old?.speaker_card_id ?? null,
    };
  });
  if (blocksText(result).length > 12_000) fail("镜头正文（含角色名与段落分隔）不能超过 12,000 字。");
  return result;
}
