import type { Field } from "@features/models/generation/modelInput";

export function DeclaredModelParameters({ fields, values, onChange }: {
  fields: Record<string, Field>; values: Record<string, unknown>;
  onChange: (values: Record<string, unknown>) => void;
}) {
  return <>{Object.entries(fields).map(([key, spec]) => {
    const invalidChoice = Boolean(spec.choices && values[key] != null && values[key] !== "" && !spec.choices.includes(String(values[key])));
    return <label key={key}>
    <span>{spec.label}</span>
    {spec.choices ? <select aria-label={spec.label} value={invalidChoice ? "" : String(values[key] ?? "")} aria-invalid={invalidChoice || undefined} onChange={e => onChange({ ...values, [key]: e.target.value })}>
      {invalidChoice ? <option value="" disabled>请重新选择{spec.label}</option> :
        !spec.required && <option value="">由服务决定</option>}
      {spec.choices.map(value => <option key={value} value={value}>{value}</option>)}
    </select> : spec.type === "boolean" ? <input type="checkbox" aria-label={spec.label} checked={values[key] === true} onChange={e => onChange({ ...values, [key]: e.target.checked })} /> :
    <input type={spec.type === "number" ? "number" : "text"} aria-label={spec.label} min={spec.minimum} max={spec.maximum} step={spec.step ?? "any"} value={String(values[key] ?? "")} onChange={e => onChange({ ...values, [key]: e.target.value === "" ? "" : spec.type === "number" ? Number(e.target.value) : e.target.value })} />}
  </label>; })}</>;
}
