import type { Field } from "@features/models/generation/modelInput";

export function DeclaredModelParameters({ fields, values, onChange }: {
  fields: Record<string, Field>;
  values: Record<string, unknown>;
  onChange: (values: Record<string, unknown>) => void;
}) {
  return <>{Object.entries(fields).map(([key, spec]) => {
    const value = values[key];
    const invalidChoice = Boolean(spec.choices && value != null && value !== "" &&
      !spec.choices.includes(String(value)));
    return <label key={key}>
      <span>{spec.label}</span>
      {spec.choices ? (
        <select aria-label={spec.label} value={invalidChoice ? "" : String(value ?? "")}
          aria-invalid={invalidChoice || undefined}
          onChange={event => onChange({ ...values, [key]: event.target.value })}>
          {invalidChoice ? <option value="" disabled>请重新选择{spec.label}</option> :
            spec.required ? <option value="" disabled>请选择{spec.label}</option> :
              <option value="">由服务决定</option>}
          {spec.choices.map(choice => <option key={choice} value={choice}>{choice}</option>)}
        </select>
      ) : spec.type === "boolean" ? (
        <input type="checkbox" aria-label={spec.label} checked={value === true}
          onChange={event => onChange({ ...values, [key]: event.target.checked })} />
      ) : (
        <input type={spec.type === "number" ? "number" : "text"} aria-label={spec.label}
          min={spec.minimum} max={spec.maximum} step={spec.step ?? "any"}
          value={String(value ?? "")} onChange={event => {
            const next = event.target.value;
            onChange({ ...values, [key]: next === "" ? "" : spec.type === "number" ? Number(next) : next });
          }} />
      )}
    </label>;
  })}</>;
}
