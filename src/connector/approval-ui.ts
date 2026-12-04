import {
  createElement as h,
  useEffect,
  useId,
  useState,
  type ComponentType,
} from "react";
import {
  internalFields,
  labels,
  names,
  resolveSchema,
  variantsOf,
  selectedSchema,
  schemaDefault,
  operationSummary,
  type JsonSchema,
} from "./approval-schema.js";
import { approvalStyles } from "./approval-styles.js";

export interface FieldProps {
  schema: JsonSchema;
  root: JsonSchema;
  value: any;
  onChange: (value: any) => void;
  label: string;
  path: string;
  disabled?: boolean;
  depth?: number;
}
const editors = new Map<string, ComponentType<FieldProps>>();
/** Optional specialized editor keyed by provider schema title or x-fpl-editor. */
export function registerApprovalFieldEditor(
  name: string,
  component: ComponentType<FieldProps>,
) {
  if (editors.has(name)) throw new Error("审批字段编辑器已注册：" + name);
  editors.set(name, component);
  return () => {
    if (editors.get(name) === component) editors.delete(name);
  };
}
const fieldName = (key: string, s: JsonSchema) => labels[key] || s.title || key;
const primary = new Set([
  "title",
  "kind",
  "prompt",
  "text",
  "content",
  "model_id",
  "ratio",
  "size",
  "duration",
  "position",
  "generation_draft",
  "operations",
  "value",
]);
const immutable = new Set(["id", "action", "entity"]);

function JsonField(p: FieldProps) {
  const [text, setText] = useState(JSON.stringify(p.value ?? null, null, 2));
  useEffect(
    () => setText(JSON.stringify(p.value ?? null, null, 2)),
    [JSON.stringify(p.value)],
  );
  return h("textarea", {
    value: text,
    rows: 5,
    disabled: p.disabled,
    "aria-label": p.label,
    onChange: (e: any) => {
      setText(e.target.value);
      try {
        const value = JSON.parse(e.target.value);
        e.target.setCustomValidity("");
        p.onChange(value);
      } catch {
        e.target.setCustomValidity("请输入有效 JSON");
      }
    },
  });
}
export function SchemaField(p: FieldProps): any {
  const { root, value, onChange, disabled, path } = p,
    id = useId(),
    depth = p.depth || 0;
  const declared = resolveSchema(p.schema, root),
    choices = variantsOf(declared, root),
    s = selectedSchema(declared, root, value);
  const custom = editors.get(s["x-fpl-editor"] || s.title);
  if (custom) return h(custom, p);
  if (depth > 9) return h(JsonField, p);
  const discriminator =
    declared.discriminator?.propertyName ||
    (choices.length > 1 && choices.every((c) => c.properties?.kind?.const)
      ? "kind"
      : undefined);
  const selector =
    discriminator && choices.length > 1
      ? h(
          "label",
          { className: "fpl-ap-field" },
          h("span", {}, labels[discriminator] || discriminator),
          h(
            "select",
            {
              "aria-label": labels[discriminator] || discriminator,
              disabled,
              value:
                value?.[discriminator] ?? s.properties?.[discriminator]?.const,
              onChange: (e: any) => {
                const next = choices.find(
                  (c) =>
                    String(c.properties?.[discriminator]?.const) ===
                    e.target.value,
                )!;
                const draft = schemaDefault(next, root);
                // Carry common fields; kind-specific data is intentionally reset when the user changes kind.
                for (const key of Object.keys(next.properties || {})) {
                  if (
                    key === discriminator ||
                    key === "generation_draft" ||
                    value?.[key] === undefined ||
                    !s.properties?.[key]
                  )
                    continue;
                  const previous = selectedSchema(
                      s.properties[key],
                      root,
                      value[key],
                    ),
                    following = selectedSchema(
                      next.properties[key],
                      root,
                      value[key],
                    );
                  const commonScalar =
                    ["string", "number", "integer", "boolean"].includes(
                      following.type,
                    ) &&
                    previous.type === following.type &&
                    (!following.enum || following.enum.includes(value[key]));
                  if (
                    commonScalar ||
                    JSON.stringify(s.properties[key]) ===
                      JSON.stringify(next.properties[key])
                  )
                    draft[key] = value[key];
                }
                onChange(draft);
              },
            },
            choices.map((c) => {
              const v = c.properties[discriminator].const;
              return h("option", { key: v, value: v }, names[v] || v);
            }),
          ),
          h("small", {}, "切换类型会重置该类型的专属参数。"),
        )
      : null;
  if (s.type === "object" || s.properties) {
    const fields = s.properties || {},
      current = value || {};
    const keys = [
      ...new Set([...Object.keys(fields), ...Object.keys(current)]),
    ].filter((key) => !internalFields.has(key) && key !== discriminator);
    const shown = keys.filter(
      (key) => current[key] !== undefined || (s.required || []).includes(key),
    );
    const absent = keys.filter((key) => !shown.includes(key));
    const field = (key: string) => {
      const fs =
        fields[key] ||
        (typeof s.additionalProperties === "object"
          ? s.additionalProperties
          : {});
      return h(SchemaField, {
        key,
        schema: fs,
        root,
        value: current[key],
        label: fieldName(key, fs),
        path: path + "." + key,
        depth: depth + 1,
        disabled:
          disabled ||
          (immutable.has(key) && /operations\.\d+(\.value)?$/.test(path)),
        onChange: (v: any) => onChange({ ...current, [key]: v }),
      });
    };
    const important = shown.filter(
      (key) =>
        !immutable.has(key) &&
        (primary.has(key) || (s.required || []).includes(key)),
    );
    const other = shown.filter((key) => !important.includes(key));
    return h(
      "fieldset",
      { className: "fpl-ap-object", disabled },
      p.label ? h("legend", {}, p.label) : null,
      h("div", { className: "fpl-ap-grid" }, selector, ...important.map(field)),
      other.length
        ? h(
            "details",
            { className: "fpl-ap-advanced" },
            h("summary", {}, `更多参数（${other.length}）`),
            h("div", { className: "fpl-ap-grid" }, ...other.map(field)),
          )
        : null,
      absent.length && !disabled
        ? h(
            "label",
            { className: "fpl-ap-add" },
            "添加可选参数 ",
            h(
              "select",
              {
                "aria-label": p.label + "添加可选参数",
                value: "",
                onChange: (e: any) => {
                  if (e.target.value)
                    onChange({
                      ...current,
                      [e.target.value]: schemaDefault(
                        fields[e.target.value],
                        root,
                      ),
                    });
                },
              },
              h("option", { value: "" }, "选择字段…"),
              absent.map((key) =>
                h(
                  "option",
                  { key, value: key },
                  fieldName(key, fields[key] || {}),
                ),
              ),
            ),
          )
        : null,
    );
  }
  if (s.type === "array" || Array.isArray(value)) {
    const fixed = path.endsWith(".operations");
    return h(
      "fieldset",
      { className: "fpl-ap-array", disabled },
      h("legend", {}, p.label),
      ...(value || []).map((item: any, i: number) =>
        h(
          "div",
          { key: i, className: "fpl-ap-item" },
          h(SchemaField, {
            schema: s.prefixItems?.[i] || s.items || {},
            root,
            value: item,
            path: path + "." + i,
            depth: depth + 1,
            disabled,
            label: fixed
              ? s.prefixItems?.[i]?.title || `操作 ${i + 1}`
              : `${p.label} ${i + 1}`,
            onChange: (v: any) =>
              onChange(
                value.map((entry: any, j: number) => (j === i ? v : entry)),
              ),
          }),
          !fixed && !disabled
            ? h(
                "button",
                {
                  type: "button",
                  className: "fpl-ap-link",
                  onClick: () =>
                    onChange(value.filter((_: any, j: number) => i !== j)),
                },
                "移除这一项",
              )
            : null,
        ),
      ),
      !fixed && !disabled
        ? h(
            "button",
            {
              type: "button",
              className: "fpl-ap-link",
              onClick: () =>
                onChange([
                  ...(value || []),
                  schemaDefault(s.items || {}, root),
                ]),
            },
            "添加一项",
          )
        : null,
    );
  }
  const isLong = /prompt|text|content/.test(path),
    nullable = (declared.anyOf || declared.oneOf || []).some(
      (v: any) => v.type === "null",
    );
  let input;
  if (s.const !== undefined)
    input = h("input", {
      id,
      readOnly: true,
      value: names[s.const] || s.const,
    });
  else if (s.enum)
    input = h(
      "select",
      {
        id,
        disabled,
        value: value == null ? "" : String(value),
        onChange: (e: any) =>
          onChange(s.enum.find((v: any) => String(v) === e.target.value)),
      },
      value == null ? h("option", { value: "" }, "请选择") : null,
      s.enum.map((v: any) =>
        h(
          "option",
          { key: String(v), value: String(v) },
          names[v] || String(v),
        ),
      ),
    );
  else if (s.type === "boolean")
    input = h("input", {
      id,
      type: "checkbox",
      disabled,
      checked: value === true,
      onChange: (e: any) => onChange(e.target.checked),
    });
  else if (s.type === "number" || s.type === "integer")
    input = h("input", {
      id,
      type: "number",
      disabled,
      value: value ?? "",
      min: s.minimum,
      max: s.maximum,
      step: s.multipleOf || (s.type === "integer" ? 1 : "any"),
      required: !nullable,
      onChange: (e: any) =>
        onChange(e.target.value === "" ? null : Number(e.target.value)),
    });
  else if (s.type === "string")
    input = h(isLong ? "textarea" : "input", {
      id,
      disabled,
      value: value ?? "",
      rows: isLong ? 3 : undefined,
      minLength: s.minLength,
      maxLength: s.maxLength,
      required: !!s.minLength,
      onChange: (e: any) => onChange(e.target.value),
    });
  else input = h(JsonField, p);
  return h(
    "div",
    { className: "fpl-ap-field" + (isLong ? " fpl-ap-wide" : "") },
    h("label", { htmlFor: id }, p.label),
    input,
    s.description ? h("small", {}, s.description) : null,
    nullable && !disabled
      ? h(
          "button",
          {
            type: "button",
            className: "fpl-ap-link",
            onClick: () =>
              onChange(value === null ? schemaDefault(s, root) : null),
          },
          value === null ? "设置此参数" : "设为未指定",
        )
      : null,
  );
}

export const approvalDefinition = {
  kind: "fpl-visual-approval",
  target: "chat",
  match(event: any) {
    return event.type === "fpl-visual/approval-start" ||
      event.type === "fpl-visual/approval-update"
      ? {
          id: event.data.id,
          role: event.type.endsWith("start") ? "start" : "update",
        }
      : null;
  },
  start(_context: any, match: any) {
    return match.event.data;
  },
  update(context: any, match: any) {
    return { ...context.state, ...match.event.data };
  },
  buildViewNode(context: any) {
    return context.start
      ? {
          key: context.key,
          kind: "fpl-visual-approval",
          id: context.id,
          target: "chat",
          anchorSeq: context.start.event.seq,
          location: context.start.location,
          visibility: "visible",
          groupTree: "turn",
          data: context.state,
        }
      : null;
  },
};
const statuses: Record<string, string> = {
  pending: "待你确认",
  executing: "正在执行",
  completed: "已完成",
  rejected: "已拒绝",
  cancelled: "已取消",
  failed: "执行未确认",
  expired: "已失效",
};
export function ApprovalCard({ node, sessionId }: any) {
  const [view, setView] = useState<any>(null),
    [args, setArgs] = useState<any>(null),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  const [expired, setExpired] = useState(false);
  const endpoint =
    "/api/fpl-visual-approvals?" +
    new URLSearchParams({ id: node.data.id, session: sessionId });
  const terminal = !["pending", "executing"].includes(node.data.status);
  useEffect(() => {
    let live = true;
    void fetch(endpoint)
      .then(async (response) => {
        const value = await response.json();
        if (!live) return;
        if (!response.ok) {
          if (response.status === 410) setExpired(true);
          throw new Error(value.error || "载入审批失败");
        }
        setView(value);
        setArgs(value.args);
        setError("");
      })
      .catch((e) => {
        if (live) setError(e.message);
      });
    return () => {
      live = false;
    };
  }, [endpoint, node.data.version, node.data.status]);
  const status = terminal
    ? node.data.status
    : expired
      ? "expired"
      : view?.status || node.data.status;
  const pending = status === "pending" && !!args && !busy;
  const decide = async (action: string) => {
    if (!pending) return;
    setBusy(true);
    setError("");
    try {
      const response = await fetch(endpoint, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ action, version: view.version, args }),
      });
      const result = await response.json();
      if (result.id) {
        setView(result);
        setArgs(result.args);
      }
      if (!response.ok)
        throw new Error(result.message || result.error || "提交失败");
    } catch (e: any) {
      setError(e.message);
    } finally {
      setBusy(false);
    }
  };
  const schema = view?.schema,
    bodySchema = schema?.properties?.body;
  const summary =
    view && args
      ? operationSummary({ name: view.tool, title: view.title }, args, {
          nodes: view.targets,
          edges: view.affectedEdges,
        })
      : node.data.summary || [];
  return h(
    "section",
    { className: "fpl-ap", "aria-label": node.data.title },
    h("style", {}, approvalStyles),
    h(
      "header",
      { className: "fpl-ap-header" },
      h(
        "div",
        {},
        h(
          "div",
          { className: "fpl-ap-heading" },
          h("h3", {}, node.data.title),
          h(
            "span",
            { className: "fpl-ap-status", "data-status": status },
            statuses[status] || status,
          ),
        ),
        h("p", { className: "fpl-ap-muted" }, "视觉创作工坊 · 当前操作"),
      ),
      h(
        "span",
        { className: "fpl-ap-notice" },
        status === "pending" ? "尚未执行 · 同意后写入工坊" : statuses[status],
      ),
    ),
    h(
      "form",
      {
        onSubmit: (e: any) => {
          e.preventDefault();
          void decide("approve");
        },
      },
      args && bodySchema
        ? h(SchemaField, {
            schema: bodySchema,
            root: schema,
            value: args.body,
            onChange: (body: any) => setArgs({ ...args, body }),
            path: "body",
            label: "",
            disabled: !pending,
          })
        : null,
      !args && !terminal && !expired ? h("p", {}, "正在载入操作参数…") : null,
      h(
        "div",
        { className: "fpl-ap-summary" },
        h("span", { className: "fpl-ap-muted" }, "操作影响"),
        h(
          "ul",
          {},
          summary.map((line: string, i: number) => h("li", { key: i }, line)),
        ),
      ),
      view?.note ? h("p", { className: "fpl-ap-muted" }, view.note) : null,
      error && !terminal
        ? h("p", { role: "alert", className: "fpl-ap-error" }, error)
        : null,
      view?.message || node.data.message
        ? h("p", { role: "status" }, node.data.message || view.message)
        : null,
      status === "pending"
        ? h(
            "footer",
            {},
            h(
              "button",
              {
                type: "button",
                disabled: !pending,
                onClick: () => void decide("reject"),
              },
              "拒绝",
            ),
            h("small", {}, "可直接修改上方参数，按最终内容执行。"),
            h(
              "button",
              {
                type: "submit",
                className: "fpl-ap-primary",
                disabled: !pending,
              },
              busy ? "正在核对…" : "同意并执行",
            ),
          )
        : null,
    ),
  );
}
