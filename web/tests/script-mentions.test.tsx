import { ScriptContentEditor } from "../src/features/visual-workshop/creative/ScriptContentEditor";
// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, expect, it, vi } from "vitest";
import { remapMentions, replaceMention } from "../src/features/visual-workshop/creative/scriptMentions";
import { parseScriptBlocksXml, scriptBlocksXml } from "../src/features/visual-workshop/creative/scriptXml";
import { newBlock } from "../src/features/visual-workshop/creative/scriptBlocks";
import { EntityPicker } from "../src/features/visual-workshop/creative/EntityPicker";
import { readMentionDOM } from "../src/features/visual-workshop/creative/ScriptMentionEditor";
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let root: Root | undefined;
afterEach(() => { act(() => root?.unmount()); document.body.replaceChildren(); root = undefined; });
const mentions = [{ setting_id: "character", start: 2, end: 4 }, { setting_id: "prop", start: 6, end: 7 }];
it("moves identified tokens across text edits and drops only edited tokens", () => {
  expect(remapMentions("😀林舟拿起杯", "雨夜😀林舟拿起杯。", mentions)).toEqual([
    { setting_id: "character", start: 4, end: 6 }, { setting_id: "prop", start: 8, end: 9 },
  ]);
  expect(remapMentions("😀林舟拿起杯", "😀陈默拿起杯", mentions)).toEqual([{ setting_id: "prop", start: 6, end: 7 }]);
});
it("replaces a prop with a scene without touching identical plain prose or other IDs", () => {
  const block = { ...newBlock("narrative", "杯旁边有杯和林舟"), mentions: [
    { setting_id: "prop", start: 0, end: 1 }, { setting_id: "character", start: 6, end: 8 },
  ] };
  const next = replaceMention(block, 0, 1, { id: "scene", title: "咖啡馆" });
  expect(next.text).toBe("咖啡馆旁边有杯和林舟");
  expect(next.mentions).toEqual([{ setting_id: "scene", start: 0, end: 3 }, { setting_id: "character", start: 8, end: 10 }]);
});
it("retains IDs through XML roundtrip and remaps their offsets when prose changes", () => {
  const block = { ...newBlock("narrative", "雨中林舟"), mentions: [{ setting_id: "role-id", start: 2, end: 4 }] };
  const xml = scriptBlocksXml([block]);
  expect(xml).not.toContain("role-id");
  expect(parseScriptBlocksXml(xml, [block])[0].mentions).toEqual(block.mentions);
  expect(parseScriptBlocksXml(xml.replace("雨中林舟", "雨夜里的林舟"), [block])[0].mentions).toEqual([
    { setting_id: "role-id", start: 4, end: 6 },
  ]);
});
it("serializes known atomic spans but ignores icon text and HTML attributes outside tokens", () => {
  const el = document.createElement("div");
  el.innerHTML = '雨中<span data-setting-id="role-id" data-title="林舟"><svg><title>icon</title></svg>林舟</span><br>拿起杯。';
  expect(readMentionDOM(el)).toEqual({ text: "雨中林舟\n拿起杯。", mentions: [{ setting_id: "role-id", start: 2, end: 4 }] });
});
it.each([false, true])("uses one all-type picker for insertion and replacement (replacing=%s)", replacing => {
  const container = document.createElement("div"); document.body.append(container); root = createRoot(container);
  const choose = vi.fn();
  const base = { project_id: "p", revision: 0, design: "描述", card_id: null };
  act(() => root!.render(<EntityPicker anchor={new DOMRect(100, 100, 20, 20)} replacing={replacing} current={replacing ? "prop" : undefined}
    items={[{ ...base, id: "role", kind: "character", title: "林舟" }, { ...base, id: "prop", kind: "prop", title: "蓝杯" }, { ...base, id: "scene", kind: "scene", title: "咖啡馆" }]}
    onChoose={choose} onClose={vi.fn()} />));
  expect(document.querySelectorAll('[role="option"]')).toHaveLength(3);
  expect(document.querySelectorAll('[role="tab"]')).toHaveLength(4);
  act(() => (document.querySelectorAll('[role="option"]')[2] as HTMLElement).click());
  expect(choose.mock.calls[0][0]).toMatchObject({ id: "scene", kind: "scene" });
});

it("shows the @ usage hint once for the whole editor, not once per block", () => {
  const container = document.createElement("div"); document.body.append(container); root = createRoot(container);
  act(() => root!.render(<ScriptContentEditor blocks={[newBlock(), newBlock("dialogue"), newBlock("sound")]}
    settings={[]} busy={false} readOnly={false} onChange={vi.fn()} onSelection={vi.fn()} onXmlDraftChange={vi.fn()} />));
  expect(container.querySelectorAll(".script-mention-hint")).toHaveLength(1);
  expect(container.querySelector(".script-content-toolbar .script-mention-hint")?.textContent).toContain("输入 @");
  expect(container.querySelectorAll(".script-block .script-mention-hint")).toHaveLength(0);
});
