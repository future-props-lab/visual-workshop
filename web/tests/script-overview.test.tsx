// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, expect, it, vi } from "vitest";
import { ScriptEpisodeOverview } from "../src/features/visual-workshop/creative/ScriptEpisodeOverview";
import { newBlock } from "../src/features/visual-workshop/creative/scriptBlocks";
import type { ProjectSetting } from "../src/features/visual-workshop/creative/projectSettingsApi";
import type { ScriptScene } from "../src/features/visual-workshop/creative/api";

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let root: Root;
afterEach(() => { act(() => root?.unmount()); document.body.replaceChildren(); });
const settings = [
  { id: "speaker", kind: "character", title: "林舟" },
  { id: "cafe", kind: "scene", title: "咖啡馆" },
  { id: "cup", kind: "prop", title: "蓝杯" },
  { id: "old", kind: "prop", title: "历史关联" },
] as ProjectSetting[];
const shots: ScriptScene[] = [
  { id: "one", title: "全景建立", heading: "不重复的机位信息", text: "正文", setting_ids: ["old"], blocks: [
    { ...newBlock("narrative", "咖啡馆里放着蓝杯。后续正文不在概览堆叠。"), mentions: [
      { setting_id: "cafe", start: 0, end: 3 }, { setting_id: "cup", start: 6, end: 8 },
      { setting_id: "cup", start: 6, end: 8 },
    ] },
    { ...newBlock("dialogue", "你好。"), speaker_setting_id: "speaker" },
  ] },
  { id: "two", title: "取杯行走", heading: "", text: "林舟取杯。", blocks: [newBlock("narrative", "林舟取杯。")] },
];
function mount(overrides = {}) {
  const host = document.createElement("div"); document.body.append(host); root = createRoot(host);
  const props = { episode: { id: "group", title: "吧台", scenes: shots }, settings,
    busy: false, readOnly: false, onEdit: vi.fn(), onOrder: vi.fn(), ...overrides };
  act(() => root.render(<ScriptEpisodeOverview {...props} />));
  return { host, ...props };
}
function click(name: string) {
  const button = [...document.querySelectorAll<HTMLButtonElement>("button")]
    .find(item => item.getAttribute("aria-label") === name || item.textContent === name)!;
  expect(button).toBeTruthy(); act(() => button.click()); return button;
}
it("shows deduplicated current references and one sentence per shot, without historical links or empty categories", () => {
  const { host, onEdit } = mount();
  const rows = host.querySelectorAll(".script-episode-row");
  expect(rows).toHaveLength(2);
  expect(rows[0].querySelector('[aria-label="角色"]')?.textContent).toBe("林舟");
  expect(rows[0].querySelector('[aria-label="场景"]')?.textContent).toBe("咖啡馆");
  expect(rows[0].querySelector('[aria-label="道具"]')?.textContent).toBe("蓝杯");
  expect(rows[1].querySelector(".script-shot-row-references")).toBeNull();
  expect(rows[0].querySelector(".script-shot-row-summary")?.textContent).toBe("咖啡馆里放着蓝杯。");
  expect(host.textContent).not.toMatch(/历史关联|后续正文|等待制作|暂无|不重复的机位信息/);
  expect(host.querySelector(".script-episode-thumbnail")).toBeNull();
  click("编辑镜头 取杯行走"); expect(onEdit).toHaveBeenCalledWith("two");
});
it("preserves shot objects and references when ordering through the menu", () => {
  const { onOrder } = mount();
  click("调整镜头顺序 全景建立"); click("下移镜头");
  expect(onOrder).toHaveBeenCalledExactlyOnceWith([shots[1], shots[0]]);
});
it("removes ordering in read-only mode and disables opening while busy", () => {
  const { host, onEdit } = mount({ readOnly: true, busy: true });
  expect(host.querySelector(".script-shot-row-menu")).toBeNull();
  expect(click("编辑镜头 全景建立").disabled).toBe(true);
  expect(onEdit).not.toHaveBeenCalled();
});

it("renders every character, scene and prop as an individual tag", () => {
  const allSettings = [...settings,
    { id: "chen", kind: "character", title: "陈默" },
    { id: "window", kind: "scene", title: "窗外" },
    { id: "umbrella", kind: "prop", title: "雨伞" },
  ] as ProjectSetting[];
  const text = "林舟、陈默在咖啡馆，经过窗外，拿着蓝杯与雨伞。";
  const referenced = allSettings.filter(item => item.id !== "old");
  const block = { ...newBlock("narrative", text), mentions: referenced.map(item => ({
    setting_id: item.id, start: text.indexOf(item.title), end: text.indexOf(item.title) + item.title.length,
  })) };
  const { host } = mount({ settings: allSettings, episode: { id: "group", title: "吧台", scenes: [{ ...shots[0], blocks: [block] }] } });
  const references = host.querySelector(".script-shot-row-references")!;
  expect([...references.querySelectorAll('[aria-label="角色"] .script-shot-setting-tag')].map(item => item.textContent)).toEqual(["林舟", "陈默"]);
  expect([...references.querySelectorAll('[aria-label="场景"] .script-shot-setting-tag')].map(item => item.textContent)).toEqual(["咖啡馆", "窗外"]);
  expect([...references.querySelectorAll('[aria-label="道具"] .script-shot-setting-tag')].map(item => item.textContent)).toEqual(["蓝杯", "雨伞"]);
  expect(references.textContent).not.toContain("、");
});
