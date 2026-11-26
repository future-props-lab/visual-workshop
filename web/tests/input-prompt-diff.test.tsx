// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, expect, it } from "vitest";
import { InputPromptDiff } from "../src/features/visual-workshop/generation/InputDiff";
import type { usePromptVersions } from "../src/features/visual-workshop/generation/usePromptVersions";

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let root: Root | undefined;
afterEach(() => { act(() => root?.unmount()); root = undefined; });

it("retains original line numbers in changes-only view and numbered columns when context expands", () => {
  const container = document.createElement("div");
  const versions = { baseline: { prompt: "开头\n删除\n结尾" }, comparison: { prompt: "开头\n结尾" } } as ReturnType<typeof usePromptVersions>;
  root = createRoot(container);
  act(() => root!.render(<InputPromptDiff versions={versions} />));
  const change = container.querySelector('.input-diff-text > .input-diff-row')!;
  expect(change.querySelector('.before .input-diff-line-number')?.textContent).toBe("2");
  expect(change.querySelector('.after .input-diff-line-number')?.textContent).toBe("");
  const fold = container.querySelectorAll('details')[1];
  act(() => fold.querySelector('summary')!.click());
  expect(fold.open).toBe(true);
  expect([...fold.querySelectorAll('.input-diff-line-number')].map(node => node.textContent)).toEqual(["3", "2"]);
  act(() => container.querySelector<HTMLInputElement>('input[type="checkbox"]')!.click());
  expect(container.querySelector('details')).toBeNull();
  expect([...container.querySelectorAll('.input-diff-line-number')].map(node => node.textContent)).toEqual(["1", "1", "2", "", "3", "2"]);
  expect([...container.querySelectorAll('.before pre')].map(node => node.textContent).join("")).toBe("删除\n");
});
