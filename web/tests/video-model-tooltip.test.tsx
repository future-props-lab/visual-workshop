// @vitest-environment jsdom
import {act, useState} from "react";
import {createRoot} from "react-dom/client";
import {expect, it} from "vitest";
import {CustomSelect} from "../src/shared/ui/CustomSelect";
import {VideoModelDescription} from "../src/features/visual-workshop/generation/VideoModelDescription";
import type {GenerationModelOption} from "../src/features/visual-workshop/api";

Object.assign(globalThis, {IS_REACT_ACT_ENVIRONMENT:true});
const model={id:'lip-sync',label:'H3图生视频-音频同步(自动对口型)',description:'根据人物图片和音频生成口型同步的视频。',
 video_capabilities:{supports_prompt:false,reference_limits:{image:1,audio:1,video:0},reference_minimums:{image:1,audio:1}}} as GenerationModelOption;

it("shows the full video model description on focus and dismisses it when opening the model menu", async()=>{
 const host=document.createElement('div');document.body.append(host);const root=createRoot(host);
 function Harness(){const [value,setValue]=useState(model.id);return <CustomSelect ariaLabel="生成模型" value={value}
  onChange={setValue} options={[{value:model.id,label:model.label}]}
  tooltip={<VideoModelDescription model={model}/>} />;}
 try{
  await act(async()=>root.render(<Harness/>));
  expect(document.querySelector('[role="tooltip"]')).toBeNull();
  const select=host.querySelector<HTMLButtonElement>('[role="combobox"]')!;
  expect(select.hasAttribute('title')).toBe(false);
  await act(async()=>select.focus());
  expect(document.querySelector('[role="tooltip"]')?.textContent).toContain(model.label);
  expect(document.querySelector('[role="tooltip"]')?.textContent).toContain(model.description);
  expect(document.querySelector('[role="tooltip"]')?.textContent).toContain('1 张图片、1 段音频');
  await act(async()=>select.click());
  expect(document.querySelector('[role="tooltip"]')).toBeNull();
  expect(host.querySelector('[role="listbox"]')).not.toBeNull();
 }finally{act(()=>root.unmount());host.remove();}
});
