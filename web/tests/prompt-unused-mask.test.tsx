// @vitest-environment jsdom
import {act, useState} from "react";
import {createRoot} from "react-dom/client";
import {expect, it, vi} from "vitest";
import {GenerationPromptField} from "../src/features/visual-workshop/generation/GenerationPromptField";

vi.mock("../src/features/visual-workshop/generation/InputDiff", () => ({InputPromptDiff: () => null}));
Object.assign(globalThis, {IS_REACT_ACT_ENVIRONMENT:true});

it("keeps the editor mounted under an inert unused mask and restores editing without losing its text", async () => {
  const host=document.createElement("div"); document.body.append(host);
  const root=createRoot(host);
  const change=vi.fn();
  function Harness() {
    const [unused,setUnused]=useState(false);
    return <><button onClick={()=>setUnused(!unused)}>切换模型</button>
      <div className={unused ? "is-prompt-unused" : ""}>
        <GenerationPromptField unused={unused} value="窗前相视，笑着靠上肩膀" assets={[]}
          label="视频提示词" placeholder="描述镜头" onChange={change} />
      </div></>;
  }
  try {
    await act(async()=>root.render(<Harness/>));
    const field=host.querySelector(".generation-prompt-field")!;
    const editor=host.querySelector('[role="textbox"]')!;
    expect(field.hasAttribute("inert")).toBe(false);
    await act(async()=>host.querySelector("button")!.click());
    expect(host.querySelector(".generation-prompt-field")).toBe(field);
    expect(host.querySelector('[role="textbox"]')).toBe(editor);
    expect(field.hasAttribute("inert")).toBe(true);
    expect(host.querySelector('[role="status"]')?.textContent).toContain("本次不用提示词");
    expect(editor.textContent).toContain("窗前相视，笑着靠上肩膀");
    await act(async()=>host.querySelector("button")!.click());
    expect(field.hasAttribute("inert")).toBe(false);
    expect(host.querySelector(".generation-prompt-unused-mask")).toBeNull();
    expect(editor.textContent).toContain("窗前相视，笑着靠上肩膀");
    expect(change).not.toHaveBeenCalled();
  } finally {act(()=>root.unmount());host.remove();}
});
