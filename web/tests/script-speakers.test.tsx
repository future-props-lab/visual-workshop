// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, expect, it, vi } from "vitest";
import { ScriptBlockEditor } from "../src/features/visual-workshop/creative/ScriptBlockEditor";
import { newBlock } from "../src/features/visual-workshop/creative/scriptBlocks";

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
const dialogue = { ...newBlock("dialogue", "冈部：诸位，历史性的一刻——"), speaker_name: "冈部", speaker_card_id: "legacy-card" };
let root: Root | undefined;
afterEach(() => { act(() => root?.unmount()); root = undefined; });
function mount(block = dialogue, readOnly = false) {
  const container = document.createElement("div");
  const onChange = vi.fn();
  root = createRoot(container);
  act(() => root!.render(<ScriptBlockEditor blocks={[block]} busy={false}
    readOnly={readOnly} onChange={onChange} onSelection={vi.fn()} />));
  return { container, onChange };
}

it.each([false, true])("keeps speaker names and dialogue independent of material bindings (readOnly=%s)", readOnly => {
  const { container, onChange } = mount(dialogue, readOnly);
  const name = container.querySelector<HTMLInputElement>('.block-speaker input');
  expect(name?.value ?? container.querySelector('.script-speaker-label')?.textContent).toBe("冈部");
  expect(container.querySelector('.block-speaker img, .block-speaker [role="combobox"], .block-speaker button')).toBeNull();
  expect(readOnly ? container.querySelector('article > p')?.textContent : container.querySelector('textarea')?.value).toBe("诸位，历史性的一刻——");
  expect(onChange).not.toHaveBeenCalled();
});

it("edits a speaker as plain text without changing the dialogue or existing stored metadata", () => {
  const { container, onChange } = mount();
  const input = container.querySelector<HTMLInputElement>('[aria-label="Block 1 角色名"]')!;
  act(() => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(input, "研究员");
    input.dispatchEvent(new Event("input", { bubbles: true }));
  });
  expect(onChange.mock.calls[0][0][0]).toMatchObject({ speaker_name: "研究员", text: "研究员：诸位，历史性的一刻——", speaker_card_id: "legacy-card" });
});

it("displays the original text prefix when a legacy block has no separate speaker name", () => {
  const { container } = mount({ ...dialogue, speaker_name: "", speaker_card_id: null });
  expect(container.querySelector<HTMLInputElement>('.block-speaker input')?.value).toBe("冈部");
});

const role = { id: "role-1", project_id: "project", kind: "character" as const, title: "林舟与很长的角色称呼", design: "角色说明", revision: 0, card_id: null };
it.each(["dialogue", "monologue"] as const)("binds the speaker of %s only to a project character", kind => {
  const container = document.createElement("div"); document.body.append(container);
  const onChange = vi.fn(); root = createRoot(container);
  act(() => root!.render(<ScriptBlockEditor blocks={[{ ...newBlock(kind, "林舟：这杯给你。"), speaker_name: "林舟" }]}
    settings={[role, { ...role, id: "prop-1", kind: "prop", title: "蓝杯" }]} busy={false} readOnly={false}
    onChange={onChange} onSelection={vi.fn()} />));
  act(() => container.querySelector<HTMLButtonElement>(".script-speaker-trigger")!.click());
  const picker = document.querySelector('[aria-label="选择说话角色"]')!;
  expect(picker.querySelectorAll('[role="option"]')).toHaveLength(1);
  expect(picker.textContent).not.toContain("蓝杯");
  act(() => (picker.querySelector('[role="option"]') as HTMLButtonElement).click());
  expect(onChange.mock.calls[0][0][0]).toMatchObject({ kind, speaker_name: role.title, speaker_setting_id: role.id,
    text: role.title + "：这杯给你。", speaker_card_id: null });
  container.remove();
});

it("renders an entire long bound role name and keeps read-only speaker selection disabled", () => {
  const container = document.createElement("div"); document.body.append(container); root = createRoot(container);
  act(() => root!.render(<ScriptBlockEditor blocks={[{ ...newBlock("monologue", role.title + "：心里的一句话。"), speaker_name: role.title, speaker_setting_id: role.id }]}
    settings={[role]} busy={false} readOnly onChange={vi.fn()} onSelection={vi.fn()} />));
  const button = container.querySelector<HTMLButtonElement>(".script-speaker-trigger")!;
  expect(button.textContent).toBe(role.title); expect(button.disabled).toBe(true);
  expect(container.querySelector(".script-mention-editable")?.textContent).toBe("心里的一句话。");
  container.remove();
});
