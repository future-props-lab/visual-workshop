// @vitest-environment jsdom
import { act, useState } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ScriptContentEditor, type ScriptXmlDraft } from "../src/features/visual-workshop/creative/ScriptContentEditor";
import { newBlock, blockPrefix, blocksText } from "../src/features/visual-workshop/creative/scriptBlocks";
import { formatScriptXml, highlightScriptXml, parseScriptBlocksXml, scriptBlocksXml } from "../src/features/visual-workshop/creative/scriptXml";

const originals = [
  { ...newBlock("narrative", "  草原 <远景> & 😀\r\n下一行\t"), separator: "\r\n\r\n" },
  { ...newBlock("dialogue", " 冈部（惊讶）:  终于抵达！"), speaker_name: "冈部", speaker_card_id: "old-hidden-binding", separator: "\n" },
  { ...newBlock("sound", "声音：羊叫"), separator: "\t\n" },
  { ...newBlock("music", "BGM：木琴"), separator: "" },
];
describe("script XML projection", () => {
  it("formats structural indentation without changing dialogue whitespace or reordered identities", () => {
    const source = '<shot><dialogue id="b2" speaker="冈部">  前后空格\n\t与 &amp; 转义  </dialogue><!-- 注释 --><narrative id="b1"><![CDATA[<保留正文>]]></narrative></shot>';
    const formatted = formatScriptXml(source);
    expect(formatted).toContain('\n  <dialogue id="b2"');
    expect(formatted).toContain('>  前后空格\n\t与 &amp; 转义  </dialogue>');
    expect(formatted).toContain('<!-- 注释 -->');
    expect(formatted).toContain('<![CDATA[<保留正文>]]>');
    expect(parseScriptBlocksXml(formatted, originals)).toEqual(parseScriptBlocksXml(source, originals));
    expect(formatScriptXml(formatted)).toBe(formatted);
  });
  it("highlights attributes, escaped entities and comments while retaining every source character", () => {
    const source = '<shot>\n\n<dialogue id="b2" speaker="长\n名称">文字 &amp; &lt;\t</dialogue><!-- 注\n释 -->\n<unfinished';
    const lines = highlightScriptXml(source);
    expect(lines.map(line => line.map(token => token.text).join("")).join("\n")).toBe(source);
    const tokens = lines.flat();
    expect(tokens).toContainEqual({ text: "speaker", kind: "attribute" });
    expect(tokens).toContainEqual({ text: "&amp;", kind: "entity" });
    expect(tokens.some(token => token.kind === "comment")).toBe(true);
  });
  it("roundtrips exact text, whitespace, identities and hidden metadata without exposing asset bindings", () => {
    const xml = scriptBlocksXml(originals);
    expect(xml).not.toContain("old-hidden-binding");
    expect(xml).not.toContain("speaker_card_id");
    expect(xml).not.toContain("separator=");
    expect(xml).not.toContain("prefix=");
    expect(xml).toContain('speaker="冈部"> 冈部（惊讶）:  终于抵达！</dialogue>');
    originals.forEach((block, index) => {
      expect(xml).not.toContain(block.id);
      expect(xml).toContain(`id="b${index + 1}"`);
    });
    expect(parseScriptBlocksXml(xml, originals)).toEqual(originals);
  });
  it("resolves short IDs across reorder, deletion, insertion and repeated edits", () => {
    const blockIds = originals.map(block => block.id);
    const xml = '<shot><dialogue id="b2" speaker="研究员">新台词</dialogue><sound>新音效</sound><narrative id="b1">新场景</narrative></shot>';
    const first = parseScriptBlocksXml(xml, originals, blockIds);
    expect(first[0].id).toBe(originals[1].id);
    expect(first[2].id).toBe(originals[0].id);
    expect(blockIds).not.toContain(first[1].id);
    expect(first[0].speaker_card_id).toBe("old-hidden-binding");
    const next = parseScriptBlocksXml(xml.replace("新台词", "继续修改"), first, blockIds);
    expect(next.map(block => block.id)).toEqual(first.map(block => block.id));
    expect(next[0].speaker_card_id).toBe("old-hidden-binding");
    const deleted = '<shot><dialogue id="b2" speaker="研究员">只留对白</dialogue></shot>';
    const last = parseScriptBlocksXml(deleted, next, blockIds);
    expect(parseScriptBlocksXml(deleted.replace("只留对白", "再次修改"), last, blockIds)[0].id).toBe(originals[1].id);
  });
  it("edits and reorders blocks while preserving their stable identities", () => {
    const xml = `<shot><dialogue id="${originals[1].id}" speaker="研究员">新台词 &amp; &lt;提示&gt;</dialogue><narrative id="${originals[0].id}" separator="">新场景</narrative></shot>`;
    const blocks = parseScriptBlocksXml(xml, originals);
    expect(blocks.map(block => block.id)).toEqual([originals[1].id, originals[0].id]);
    expect(blocksText(blocks)).toBe("研究员：新台词 & <提示>\n新场景");
    expect(blocks[0].speaker_card_id).toBe("old-hidden-binding");
  });
  it("allows new blocks without IDs and retains assigned identities on the next edit", () => {
    const xml = '<shot><dialogue speaker="新人">你好</dialogue></shot>';
    const first = parseScriptBlocksXml(xml, []);
    expect(first[0].speaker_card_id).toBeNull();
    expect(first[0].separator).toBe("\n\n");
    expect(parseScriptBlocksXml(xml.replace("你好", "再见"), first, [])[0].id).toBe(first[0].id);
  });
  it("does not give an inserted block the identity or metadata of a deleted block at the same position", () => {
    const blockIds = originals.map(block => block.id);
    const xml = '<shot><sound id="b3">雨声</sound><music>钢琴</music><narrative id="b1">雨停</narrative></shot>';
    const first = parseScriptBlocksXml(xml, originals, blockIds);
    expect(blockIds).not.toContain(first[1].id);
    expect(first[1]).toMatchObject({ speaker_name: "", speaker_card_id: null, separator: "\n\n" });
    const next = parseScriptBlocksXml(xml.replace("钢琴", "钢琴渐弱"), first, blockIds);
    expect(next[1].id).toBe(first[1].id);
    const replacement = parseScriptBlocksXml('<shot><dialogue speaker="新人">新台词</dialogue></shot>', [originals[1]]);
    expect(replacement[0].id).not.toBe(originals[1].id);
    expect(replacement[0].speaker_card_id).toBeNull();
  });
  it("retains legacy inferred names without rewriting an untouched script", () => {
    const block = { ...newBlock("dialogue", "冈部:  hello"), speaker_name: "" };
    expect(parseScriptBlocksXml(scriptBlocksXml([block]), [block])).toEqual([block]);
  });
  it("keeps long explicit speaker names out of the displayed dialogue", () => {
    const name = "角色".repeat(20);
    const [block] = parseScriptBlocksXml(`<shot><dialogue speaker="${name}">台词正文</dialogue></shot>`, []);
    expect(block.text.slice(blockPrefix(block).length)).toBe("台词正文");
    expect(parseScriptBlocksXml(scriptBlocksXml([block]), [block])).toEqual([block]);
  });
  it("retains hidden formatting through text edits and resets the speaker label on rename", () => {
    const block = { ...newBlock("dialogue", "  冈部: \t原台词"), speaker_name: "冈部", separator: "\r\n" };
    const xml = scriptBlocksXml([block]);
    expect(xml).toContain('<dialogue id="b1" speaker="冈部">原台词</dialogue>');
    const edited = parseScriptBlocksXml(xml.replace("原台词", "新台词"), [block]);
    expect(edited[0]).toEqual({ ...block, text: "  冈部: \t新台词" });
    const renamed = parseScriptBlocksXml(xml.replace('speaker="冈部"', 'speaker="助手"'), [block]);
    expect(renamed[0].text).toBe("助手：原台词");
    expect(renamed[0].separator).toBe("\r\n");
  });
  it("keeps qualifiers editable and preserves dialogue without a speaker label", () => {
    const qualified = originals[1];
    const xml = scriptBlocksXml([qualified]).replace("（惊讶）", "（低声）");
    expect(parseScriptBlocksXml(xml, [qualified])[0].text).toBe(" 冈部（低声）:  终于抵达！");
    const plain = { ...newBlock("dialogue", "没有前缀的台词"), speaker_name: "冈部" };
    expect(parseScriptBlocksXml(scriptBlocksXml([plain]), [plain])).toEqual([plain]);
  });
  it("keeps separators attached to IDs after reordering and separates a moved empty tail", () => {
    const blocks = [
      { ...newBlock("narrative", "叙述"), separator: "\r\n" },
      { ...newBlock("sound", "雨声"), separator: "\t\n" },
      { ...newBlock("music", "音乐"), separator: "" },
    ];
    const xml = '<shot><sound id="b2">细雨声</sound><narrative id="b1">新叙述</narrative><music id="b3">音乐</music></shot>';
    const edited = parseScriptBlocksXml(xml, blocks);
    expect(edited.map(block => block.separator)).toEqual(["\t\n", "\r\n", ""]);
    const moved = '<shot><music id="b3">音乐</music><narrative id="b1">叙述</narrative></shot>';
    expect(blocksText(parseScriptBlocksXml(moved, blocks))).toBe("音乐\n\n叙述\r\n");
    const appended = scriptBlocksXml([blocks[2]]).replace("</shot>", "<sound>新音效</sound></shot>");
    expect(blocksText(parseScriptBlocksXml(appended, [blocks[2]]))).toBe("音乐\n\n新音效\n\n");
    const adjacent = [{ ...blocks[0], separator: "" }, blocks[1]];
    expect(parseScriptBlocksXml(scriptBlocksXml(adjacent), adjacent)).toEqual(adjacent);
  });
  it("imports legacy formatting attributes without exposing them on the next export", () => {
    const xml = `<shot><dialogue id="${originals[1].id}" speaker="冈部" prefix=" 冈部（惊讶）:  " separator="&#13;&#10;">旧台词</dialogue></shot>`;
    const blocks = parseScriptBlocksXml(xml, originals);
    expect(blocks[0].text).toBe(" 冈部（惊讶）:  旧台词");
    expect(blocks[0].separator).toBe("\r\n");
    expect(scriptBlocksXml(blocks)).not.toMatch(/\b(?:prefix|separator)=/);
    expect(parseScriptBlocksXml(scriptBlocksXml(blocks), blocks)).toEqual(blocks);
  });
  it.each([
    '<shot><dialogue></shot>', '<other/>', '<shot>未放入标签的文字</shot>',
    '<shot><![CDATA[未放入标签的文字]]></shot>', '<shot><unknown>未知类型</unknown></shot>',
    '<shot><dialogue><b>嵌套文字</b></dialogue></shot>',
    '<shot><dialogue speaker_card_id="material">正文</dialogue></shot>',
    '<!DOCTYPE shot [<!ENTITY custom "text">]><shot><narrative>&custom;</narrative></shot>',
    `<shot><sound id="${originals[0].id}"/><music id="${originals[0].id}"/></shot>`,
    '<shot><sound id="b1"/><music id="b1"/></shot>',
    `<shot><sound id="b1"/><music id="${originals[0].id}"/></shot>`,
    '<shot><narrative id="b999"/></shot>', '<shot><narrative id="b0"/></shot>',
    '<shot><narrative separator="not whitespace"/></shot>',
    `<shot><narrative>${"字".repeat(12_001)}</narrative></shot>`,
    `<shot>${"<sound/>".repeat(201)}</shot>`,
  ])("rejects invalid or unsupported XML without producing a partial result", source => {
    expect(() => parseScriptBlocksXml(source, originals)).toThrow();
  });
});

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let root: Root | undefined;
afterEach(() => { act(() => root?.unmount()); root = undefined; });
function mount(readOnly = false) {
  const container = document.createElement("div");
  const change = vi.fn();
  function Harness() {
    const [blocks, setBlocks] = useState(originals);
    const [xmlDraft, setXmlDraft] = useState<ScriptXmlDraft>();
    return <ScriptContentEditor blocks={blocks} busy={false} readOnly={readOnly} onSelection={vi.fn()}
      xmlDraft={xmlDraft} onXmlDraftChange={setXmlDraft} onChange={value => { change(value); setBlocks(value); }} />;
  }
  root = createRoot(container);
  act(() => root!.render(<Harness />));
  return { container, change };
}
function setSource(container: HTMLDivElement, text: string) {
  const input = container.querySelector<HTMLTextAreaElement>('[aria-label="当前镜头 XML 源码"]')!;
  act(() => {
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")!.set!.call(input, text);
    input.dispatchEvent(new Event("input", { bubbles: true }));
  });
}
it("synchronizes valid source and preserves an invalid source draft until explicitly restored", () => {
  const { container, change } = mount();
  act(() => [...container.querySelectorAll<HTMLButtonElement>('[role="tab"]')][1].click());
  const value = scriptBlocksXml(originals).replace("终于抵达！", "更新后的台词");
  setSource(container, value);
  expect(change.mock.calls.at(-1)?.[0][1].text).toContain("更新后的台词");
  change.mockClear();
  setSource(container, "<shot><dialogue>");
  expect(change).not.toHaveBeenCalled();
  expect(container.querySelector('textarea')?.value).toBe("<shot><dialogue>");
  expect(container.querySelector('[role="alert"]')?.textContent).toContain("源码草稿已保留");
  expect(container.querySelector<HTMLButtonElement>('[role="tab"]')?.disabled).toBe(true);
  act(() => [...container.querySelectorAll<HTMLButtonElement>('button')].find(button => button.textContent === "还原为当前内容")!.click());
  expect(container.querySelector('textarea')?.value).toContain("更新后的台词");
});
it("supports a read-only XML view without an editing or restoration action", () => {
  const { container, change } = mount(true);
  act(() => [...container.querySelectorAll<HTMLButtonElement>('[role="tab"]')][1].click());
  expect(container.querySelector('textarea')?.readOnly).toBe(true);
  expect([...container.querySelectorAll('button')].some(button => button.textContent === "格式化")).toBe(false);
  expect(change).not.toHaveBeenCalled();
});
it("formats the current source while retaining its draft mapping and blocks", () => {
  const { container, change } = mount();
  act(() => [...container.querySelectorAll<HTMLButtonElement>('[role="tab"]')][1].click());
  setSource(container, '<shot><dialogue id="b2" speaker="冈部">  台词  </dialogue><narrative id="b1">叙述</narrative></shot>');
  const before = change.mock.calls.at(-1)![0];
  const format = [...container.querySelectorAll<HTMLButtonElement>('button')].find(button => button.textContent === "格式化")!;
  act(() => format.click());
  expect(container.querySelector('textarea')?.value).toContain('\n  <dialogue id="b2"');
  expect(change.mock.calls.at(-1)![0]).toEqual(before);
  setSource(container, '<shot><dialogue');
  expect(format.disabled).toBe(true);
  expect(container.querySelector('textarea')?.value).toBe('<shot><dialogue');
});
it("keeps short ID mappings while editing reordered source and recovering from invalid XML", () => {
  const { container, change } = mount();
  act(() => [...container.querySelectorAll<HTMLButtonElement>('[role="tab"]')][1].click());
  const reordered = '<shot><dialogue id="b2" speaker="冈部">修改对白</dialogue><narrative id="b1">修改叙述</narrative></shot>';
  setSource(container, reordered);
  setSource(container, '<shot><dialogue');
  setSource(container, reordered.replace("修改对白", "继续修改"));
  const blocks = change.mock.calls.at(-1)![0];
  expect(blocks.map((block: { id: string }) => block.id)).toEqual([originals[1].id, originals[0].id]);
  expect(blocks[0].speaker_card_id).toBe("old-hidden-binding");
});

it("roundtrips inner monologue and its stable speaker reference, detaching when XML changes the speaker", () => {
  const block = { ...newBlock("monologue", "林舟：也许雨快停了。"), speaker_name: "林舟", speaker_setting_id: "role-1", speaker_card_id: "card-1" };
  const xml = scriptBlocksXml([block]);
  expect(xml).toContain('<monologue id="b1" speaker="林舟">也许雨快停了。</monologue>');
  expect(xml).not.toContain("role-1");
  expect(parseScriptBlocksXml(xml, [block])[0]).toMatchObject(block);
  expect(parseScriptBlocksXml(xml.replace('speaker="林舟"', 'speaker="陈默"'), [block])[0]).toMatchObject({
    kind: "monologue", speaker_name: "陈默", speaker_setting_id: null, speaker_card_id: null,
  });
});
