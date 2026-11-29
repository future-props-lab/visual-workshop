// @vitest-environment jsdom
import { act, useState } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, expect, it, vi } from "vitest";
import { ShotProjectSettings } from "../src/features/visual-workshop/creative/ShotProjectSettings";
import { ScriptBlockEditor } from "../src/features/visual-workshop/creative/ScriptBlockEditor";
import { EntityPicker } from "../src/features/visual-workshop/creative/EntityPicker";
import { shotSettingIds, textSettingIds } from "../src/features/visual-workshop/creative/SettingSummary";
import { newBlock } from "../src/features/visual-workshop/creative/scriptBlocks";
import type { ScriptScene } from "../src/features/visual-workshop/creative/api";
import type { ProjectSetting } from "../src/features/visual-workshop/creative/projectSettingsApi";

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let root: Root | undefined;
afterEach(() => { act(() => root?.unmount()); document.body.replaceChildren(); root = undefined; });
const settings: ProjectSetting[] = [
  { id: "role", kind: "character", title: "林舟" },
  { id: "speaker", kind: "character", title: "陈默" },
  { id: "scene1", kind: "scene", title: "咖啡馆" },
  { id: "scene2", kind: "scene", title: "窗外" },
  { id: "prop", kind: "prop", title: "蓝杯" },
  { id: "same-title", kind: "prop", title: "蓝杯" },
].map(item => ({ ...item, project_id: "p", revision: 0, design: "剧本描述", card_id: null } as ProjectSetting));
const shot: ScriptScene = { id: "shot", title: "递杯", heading: "", text: "林舟拿起蓝杯。\n\n谢谢。", blocks: [
  { ...newBlock("narrative", "林舟拿起蓝杯。"), mentions: [{ setting_id: "role", start: 0, end: 2 }, { setting_id: "prop", start: 4, end: 6 }] },
  { ...newBlock("dialogue", "谢谢。"), speaker_setting_id: "speaker" },
], setting_ids: ["role", "scene1"] };
function render(ui: React.ReactNode) {
  const container = document.createElement("div"); document.body.append(container); root = createRoot(container);
  act(() => root!.render(ui)); return container;
}
function button(name: string) {
  const found = [...document.querySelectorAll<HTMLButtonElement>("button")].find(item => (item.getAttribute("aria-label") ?? item.textContent) === name);
  expect(found, name).toBeTruthy(); return found!;
}
function press(name: string) { act(() => button(name).click()); }
const defaults = { settings, loading: false, failed: false, busy: false, onRetry: vi.fn(), onLocate: vi.fn() };

it("derives shot and excerpt summaries only from text and speakers, ignoring historical manual links", () => {
  expect(textSettingIds(shot)).toEqual(["role", "prop", "speaker"]);
  expect(shotSettingIds(shot)).toEqual(["role", "prop", "speaker"]);
  expect(shotSettingIds(shot, { start: 0, end: 2 })).toEqual(["role"]);
  expect(shotSettingIds(shot, { start: 9, end: 12 })).toEqual(["speaker"]);
});

it.each(["dialogue", "monologue"] as const)("updates the sidebar from the %s speaker picker and removes the last reference automatically", kind => {
  function Harness() {
    const [value, setValue] = useState<ScriptScene>({ ...shot, blocks: [{ ...newBlock(kind, "这杯给你。") }] });
    return <><ScriptBlockEditor blocks={value.blocks} settings={settings} busy={false} readOnly={false}
      onChange={blocks => setValue({ ...value, blocks })} onSelection={vi.fn()} />
      <ShotProjectSettings {...defaults} shot={value} /></>;
  }
  const container = render(<Harness />);
  const summary = () => container.querySelector('.shot-project-settings')!;
  expect(summary().querySelectorAll('.shot-setting-chip')).toHaveLength(0);
  expect(summary().textContent).not.toMatch(/添加|移除|管理/);
  press("Block 1 说话角色：未选择");
  act(() => (document.querySelector('[role="option"]') as HTMLButtonElement).click());
  expect(summary().textContent).toContain("林舟");
  press("Block 1 说话角色：林舟");
  act(() => (document.querySelectorAll('[role="option"]')[1] as HTMLButtonElement).click());
  expect(summary().textContent).toContain("陈默");
  expect(summary().textContent).not.toContain("林舟");
  press("删除 Block 1");
  const dialog = document.querySelector('[role="alertdialog"], [role="dialog"]')!;
  const confirm = [...dialog.querySelectorAll<HTMLButtonElement>('button')].find(b => b.textContent?.includes('删除'))!;
  act(() => confirm.click());
  expect(summary().querySelectorAll('.shot-setting-chip')).toHaveLength(0);
});

it("deduplicates repeated references, shows scenes and props, and retains only referenced same-name IDs", () => {
  const locate = vi.fn();
  const value = { ...shot, blocks: [...shot.blocks, { ...newBlock("narrative", "咖啡馆"),
    mentions: [{ setting_id: "scene1", start: 0, end: 3 }, { setting_id: "role", start: 0, end: 1 }] }] };
  const container = render(<ShotProjectSettings {...defaults} shot={value} onLocate={locate} />);
  expect(container.querySelectorAll('.shot-setting-chip')).toHaveLength(4);
  expect(container.querySelector('[aria-label="使用道具"]')?.textContent).toBe("使用道具蓝杯定位");
  press("定位正文引用：陈默"); expect(locate).toHaveBeenCalledExactlyOnceWith("speaker");
  act(() => root!.render(<ShotProjectSettings {...defaults} shot={{ ...value, blocks: [] }} />));
  expect(container.querySelectorAll('.shot-setting-chip')).toHaveLength(0);
});

it.each(["loading", "failed", "busy"] as const)("handles %s without association editing controls", flag => {
  const retry = vi.fn();
  const container = render(<ShotProjectSettings {...defaults} {...{ [flag]: true }} shot={shot} onRetry={retry} />);
  expect(container.textContent).not.toMatch(/添加|移除|管理/);
  if (flag === "failed") { press("重试"); expect(retry).toHaveBeenCalledOnce(); }
  if (flag === "busy") expect(button("定位正文引用：林舟").disabled).toBe(true);
});

it("shows missing reference and empty summary without exposing manual actions", () => {
  const locate = vi.fn();
  const container = render(<ShotProjectSettings {...defaults} settings={[]} shot={shot} onLocate={locate} />);
  expect(container.querySelectorAll('[role="alert"]')).toHaveLength(3);
  const first = container.querySelector<HTMLButtonElement>('[role="alert"] button')!;
  act(() => first.click()); expect(locate).toHaveBeenCalledWith('role');
  act(() => root!.render(<ShotProjectSettings {...defaults} settings={[]} shot={{ ...shot, blocks: [] }} />));
  expect(container.querySelectorAll('[role="alert"]')).toHaveLength(0);
  expect(container.querySelectorAll('.shot-setting-none')).toHaveLength(3);
});

it("skips disabled options by keyboard and never chooses when all are selected", () => {
  const choose = vi.fn();
  render(<EntityPicker items={settings} kindOnly="scene" disabledIds={["scene1"]} anchor={new DOMRect(10, 10, 20, 20)}
    replacing={false} onChoose={choose} onClose={vi.fn()} />);
  const input = document.querySelector('[role="combobox"]')!;
  act(() => {
    input.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true }));
    input.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true }));
  });
  expect(choose).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ id: "scene2" }));
  act(() => root!.render(<EntityPicker items={settings} kindOnly="scene" disabledIds={["scene1", "scene2"]} anchor={new DOMRect(10, 10, 20, 20)}
    replacing={false} onChoose={choose} onClose={vi.fn()} />));
  act(() => input.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true })));
  expect(choose).toHaveBeenCalledOnce();
});
