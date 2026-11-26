// @vitest-environment jsdom
import { act, useState } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ScriptContentEditor, type ScriptXmlDraft } from "../src/features/visual-workshop/creative/ScriptContentEditor";
import { newBlock, blockPrefix, blocksText } from "../src/features/visual-workshop/creative/scriptBlocks";
import { parseScriptBlocksXml, scriptBlocksXml } from "../src/features/visual-workshop/creative/scriptXml";

const originals = [
  { ...newBlock("narrative", "  草原 <远景> & 😀\r\n下一行\t"), separator: "\r\n\r\n" },
  { ...newBlock("dialogue", " 冈部（惊讶）:  终于抵达！"), speaker_name: "冈部", speaker_card_id: "old-hidden-binding", separator: "\n" },
  { ...newBlock("sound", "声音：羊叫"), separator: "\t\n" },
  { ...newBlock("music", "BGM：木琴"), separator: "" },
];
describe("script XML projection", () => {
  it("roundtrips exact text, whitespace, identities and hidden metadata without exposing asset bindings", () => {
    const xml = scriptBlocksXml(originals);
    expect(xml).not.toContain("old-hidden-binding");
    expect(xml).not.toContain("speaker_card_id");
    expect(parseScriptBlocksXml(xml, originals)).toEqual(originals);
  });
  it("edits and reorders blocks while preserving their stable identities", () => {
    const xml = `<shot><dialogue id="${originals[1].id}" speaker="研究员">新台词 &amp; &lt;提示&gt;</dialogue><narrative id="${originals[0].id}" separator="">新场景</narrative></shot>`;
    const blocks = parseScriptBlocksXml(xml, originals);
    expect(blocks.map(block => block.id)).toEqual([originals[1].id, originals[0].id]);
    expect(blocksText(blocks)).toBe("研究员：新台词 & <提示>\n\n新场景");
    expect(blocks[0].speaker_card_id).toBe("old-hidden-binding");
  });
  it("allows new blocks without IDs and retains assigned identities on the next edit", () => {
    const xml = '<shot><dialogue speaker="新人">你好</dialogue></shot>';
    const first = parseScriptBlocksXml(xml, []);
    expect(first[0].speaker_card_id).toBeNull();
    expect(parseScriptBlocksXml(xml.replace("你好", "再见"), first)[0].id).toBe(first[0].id);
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
  it.each([
    '<shot><dialogue></shot>', '<other/>', '<shot>未放入标签的文字</shot>',
    '<shot><![CDATA[未放入标签的文字]]></shot>', '<shot><unknown>未知类型</unknown></shot>',
    '<shot><dialogue><b>嵌套文字</b></dialogue></shot>',
    '<shot><dialogue speaker_card_id="material">正文</dialogue></shot>',
    '<!DOCTYPE shot [<!ENTITY custom "text">]><shot><narrative>&custom;</narrative></shot>',
    `<shot><sound id="${originals[0].id}"/><music id="${originals[0].id}"/></shot>`,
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
  expect(change).not.toHaveBeenCalled();
});
