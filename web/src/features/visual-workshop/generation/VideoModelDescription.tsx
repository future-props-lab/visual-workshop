import type { GenerationModelOption } from "../api";

export function VideoModelDescription({model}: {model: GenerationModelOption}) {
  const caps = model.video_capabilities;
  const inputs = (["image", "audio", "video"] as const).flatMap(kind => {
    const maximum = caps?.reference_limits?.[kind] ?? model.workflow_capabilities?.reference_limits?.[kind] ?? 0;
    if (!maximum) return [];
    const minimum = caps?.reference_minimums?.[kind] ?? 0;
    const amount = minimum === maximum ? `${minimum}` : minimum ? `${minimum}–${maximum}` : `最多 ${maximum}`;
    return [`${amount} ${kind === "image" ? "张图片" : kind === "audio" ? "段音频" : "段视频"}`];
  });
  return <>
    <strong>{model.label}</strong>
    {model.description && model.description !== model.label && <p>{model.description}</p>}
    {inputs.length > 0 && <p>输入素材：{inputs.join("、")}。</p>}
    {caps?.supports_prompt === false && <p>根据输入素材生成，不使用提示词。</p>}
  </>;
}
