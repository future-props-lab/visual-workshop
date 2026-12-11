// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, expect, it } from "vitest";
import { DetailsPopover } from "../src/shared/ui/DetailsPopover";
import { CustomSelect } from "../src/shared/ui/CustomSelect";

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let host: HTMLDivElement;
let root: ReturnType<typeof createRoot>;
afterEach(() => { act(() => root?.unmount()); host?.remove(); });
async function mount() {
  host = document.createElement("div"); document.body.append(host); root = createRoot(host);
  await act(async () => root.render(<><DetailsPopover className="video-composer-parameters">
    <summary role="button" aria-label="视频参数">高级设置</summary>
    <div className="video-parameter-popover"><input aria-label="时长" defaultValue="5" />
      <CustomSelect ariaLabel="比例" value="16:9" onChange={() => {}} options={[{value:"16:9",label:"16:9"}]} />
    </div>
  </DetailsPopover><button data-outside onPointerDown={event => event.stopPropagation()}>外部画布</button></>));
  const details = host.querySelector("details")!;
  await act(async () => { details.open = true; details.dispatchEvent(new Event("toggle")); });
  return details;
}
it("keeps parameter edits and nested selections open, but dismisses from an outside canvas that stops bubbling", async () => {
  const details = await mount();
  const field = host.querySelector("input")!;
  await act(async () => { field.value = "8"; field.dispatchEvent(new Event("pointerdown", {bubbles:true})); });
  expect(details.open).toBe(true);
  await act(async () => host.querySelector<HTMLButtonElement>('[role="combobox"]')!.click());
  await act(async () => host.querySelector('[role="option"]')!.dispatchEvent(new Event("pointerdown", {bubbles:true})));
  expect(details.open).toBe(true);
  await act(async () => host.querySelector<HTMLButtonElement>('[role="option"]')!.click());
  expect(details.open).toBe(true);
  await act(async () => host.querySelector<HTMLButtonElement>("[data-outside]")!.dispatchEvent(new Event("pointerdown", {bubbles:true})));
  expect(details.open).toBe(false);
  expect(field.value).toBe("8");
});
it("lets Escape close a nested select first, then the parameter panel and restore its trigger", async () => {
  const details = await mount();
  await act(async () => host.querySelector<HTMLButtonElement>('[role="combobox"]')!.click());
  await act(async () => document.activeElement!.dispatchEvent(new KeyboardEvent("keydown", {key:"Escape",bubbles:true,cancelable:true})));
  expect(details.open).toBe(true);
  expect(host.querySelector('[role="listbox"]')).toBeNull();
  await act(async () => document.activeElement!.dispatchEvent(new KeyboardEvent("keydown", {key:"Escape",bubbles:true,cancelable:true})));
  expect(details.open).toBe(false);
  expect(document.activeElement).toBe(host.querySelector("summary"));
});
