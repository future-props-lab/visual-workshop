import type { ModelTestGenerationOption } from "@features/models/api";
import { parameterError } from "./modelInput";
import "./workflow-video-controls.css";
import "./generation-advanced-settings.css";
import { CustomSelect } from "@shared/ui/CustomSelect";

type Capabilities = NonNullable<
  ModelTestGenerationOption["workflow_capabilities"]
>;
const labels: Record<string, string> = {
  megapixels: "百万像素",
  upscale_factor: "放大倍率",
  width: "宽度",
  height: "高度",
  seed: "种子（可选）",
};
export function WorkflowVideoControls({
  capabilities,
  values,
  onChange,
  ratio = "16:9",
  onRatioChange,
}: {
  capabilities: Capabilities;
  values: Record<string, string>;
  onChange: (values: Record<string, string>) => void;
  ratio?: string;
  onRatioChange?: (ratio: string) => void;
}) {
  return (
    <details className="generation-advanced-settings">
      <summary>高级设置</summary>
      <div className="generation-advanced-settings-grid">
      {capabilities.supports_ratio && onRatioChange && <label className="workflow-parameter-field">
        <span>画面比例（可选）</span>
        <CustomSelect ariaLabel="画面比例" className="video-parameter-select" menuMinWidth={0}
          value={ratio} onChange={onRatioChange}
          options={[{value:"16:9",label:"16:9"}, ...["9:16","4:3","3:4","1:1"].map(value=>({value,label:value}))]} />
      </label>}
      {Object.entries(capabilities.parameters).map(([name, spec]) => {
        const value = values[name] ?? "";
        const label = labels[name] ?? name;
        const error = parameterError({ [name]: { ...spec, label, type: "number" } },
          { [name]: value === "" ? "" : Number(value) });
        return <label key={name} className="workflow-parameter-field">
          <span>{label}{name !== "seed" ? "（可选）" : ""}</span>
          <input
            type="number"
            aria-label={labels[name] ?? name}
            min={spec.minimum}
            max={spec.maximum}
            step={spec.step}
            aria-invalid={Boolean(error) || undefined}
            value={value}
            placeholder={
              name === "seed" ? "留空随机" : `默认 ${spec.default ?? "由服务决定"}`
            }
            onChange={(event) =>
              onChange({ ...values, [name]: event.target.value })
            }
          />
          <small role={error ? "alert" : undefined}>
            {error || (name === "seed" ? "留空随机" : `${spec.minimum}–${spec.maximum}${spec.step && spec.step !== 1 ? `，步长 ${spec.step}` : ""}；留空使用默认 ${spec.default ?? "值"}`)}
          </small>
        </label>
      })}
      </div>
      <p>工作流联合生成视频和音频；未上传的参考槽位不使用示例素材。</p>
    </details>
  );
}
