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
