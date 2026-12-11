import { numericParameterValue, parameterError, type Field } from "@features/models/generation/modelInput";
import { CustomSelect } from "@shared/ui/CustomSelect";
import "./declared-model-parameters.css";
import "@features/models/generation/generation-advanced-settings.css";

export function DeclaredModelParameters({ fields, values, onChange, groupOptional = true }: {
  fields: Record<string, Field>;
  values: Record<string, unknown>;
  onChange: (values: Record<string, unknown>) => void;
  groupOptional?: boolean;
}) {
  const entries = Object.entries(fields);
  const primaryField = ([key, spec]: [string, Field]) =>
    ["duration", "resolution", "workflow_mode", "style_preset", "ratio", "megapixels", "upscale_factor", "width", "height"].includes(key) ||
    (spec.required === true && spec.default == null);
  const primary = entries.filter(primaryField);
  const additional = entries.filter(entry => !primaryField(entry));
  const renderField = ([key, spec]: [string, Field]) => {
    const value = values[key];
    const defaultChoice = spec.default != null && spec.choices?.includes(String(spec.default))
      ? String(spec.default) : "";
    const selectedChoice = value == null || value === "" ? defaultChoice : String(value);
    const invalidChoice = Boolean(spec.choices && value != null && value !== "" &&
      !spec.choices.includes(String(value)));
    const required = spec.required === true && spec.default == null;
    const error = value == null || value === "" ? "" : parameterError({ [key]: spec }, { [key]: value });
    return <label key={key} className="declared-parameter-field">
      <span>{spec.label}{required ? " *" : ""}{!required && !spec.label.includes("可选") ? "（可选）" : ""}</span>
      {spec.choices ? (
        <CustomSelect
          className="declared-parameter-select"
          ariaLabel={spec.label}
          ariaInvalid={Boolean(error)}
          menuMinWidth={0}
          value={selectedChoice}
          placeholder={invalidChoice ? `请重新选择${spec.label}` : `请选择${spec.label}`}
          options={spec.choices.map(choice => ({ value: choice, label: choice }))}
          onChange={next => onChange({ ...values, [key]: next })}
        />
      ) : spec.type === "boolean" ? (
        <input type="checkbox" aria-label={spec.label} checked={value === true}
          onChange={event => onChange({ ...values, [key]: event.target.checked })} />
      ) : (
        <input type={spec.type === "number" ? "number" : "text"} aria-label={spec.label}
          aria-invalid={Boolean(error) || undefined}
          required={required}
          placeholder={required ? undefined : key === "seed" ? "留空随机" : spec.default != null ? `默认 ${String(spec.default)}` : "由服务决定"}
          min={spec.minimum} max={spec.maximum} step={spec.step ?? "any"}
          value={String(value ?? "")} onChange={event => {
            const next = event.target.value;
            onChange({ ...values, [key]: next === "" ? "" : spec.type === "number" ? numericParameterValue(spec, next) : next });
          }} />
      )}
      {error ? <small role="alert">{error}</small> : key === "seed" ? <small>留空随机</small> : spec.type === "number" ? <small>{[
        spec.minimum != null || spec.maximum != null ? `${spec.minimum ?? "不限"}–${spec.maximum ?? "不限"}` : "",
        spec.step && spec.step !== 1 ? `步长 ${spec.step}` : "",
      ].filter(Boolean).join("，")}</small> : null}
    </label>;
  };
  return <>
    {primary.map(renderField)}
    {additional.length > 0 && (groupOptional ? <details className="generation-advanced-settings">
      <summary>高级设置</summary>
      <div className="generation-advanced-settings-grid">{additional.map(renderField)}</div>
    </details> : additional.map(renderField))}
  </>;
}
