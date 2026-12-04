/** Provider schemas describe capabilities; these labels only improve presentation. */
export type JsonSchema = Record<string, any>;
export const labels: Record<string, string> = {
  title: "名称",
  kind: "类型",
  prompt: "提示词",
  model_id: "生成模型",
  ratio: "画面比例",
  size: "尺寸",
  position: "画布位置",
  x: "横坐标",
  y: "纵坐标",
  generation_draft: "生成参数",
  duration: "时长（秒）",
  resolution: "分辨率",
  generate_audio: "生成音频",
  text: "文本",
  content: "内容",
  group: "分组",
  tags: "标签",
  action: "操作",
  entity: "对象类型",
  id: "对象 ID",
  value: "操作参数",
  index: "顺序位置",
  parent_id: "父级对象",
  operations: "变更列表",
  output_id: "选定输出",
  canvas_node_id: "目标节点",
  mode: "模式",
  seed: "随机种子",
  reference_asset_ids: "参考素材",
  approved: "人工验收通过",
  source: "来源",
  target: "目标",
};
export const names: Record<string, string> = {
  image: "图片",
  video: "视频",
  audio: "音频",
  text: "文本",
  canvas: "画布",
  node: "节点",
  edge: "连线",
  insert: "新增",
  update: "修改",
  remove: "删除",
  move: "移动",
  duplicate: "复制",
};
export const internalFields = new Set([
  "expected_revision",
  "expected_canvas_revision",
  "request_id",
]);
export function resolveSchema(
  schema: JsonSchema = {},
  root: JsonSchema,
): JsonSchema {
  const seen = new Set<string>();
  while (schema.$ref) {
    if (seen.has(schema.$ref)) return {};
    seen.add(schema.$ref);
    const target =
      schema.$ref.startsWith("#/$defs/") && root.$defs?.[schema.$ref.slice(8)];
    if (!target) return {};
    schema = {
      ...target,
      ...Object.fromEntries(
        Object.entries(schema).filter(([key]) => key !== "$ref"),
      ),
    };
  }
  return schema;
}
export function variantsOf(schema: JsonSchema, root: JsonSchema): JsonSchema[] {
  const s = resolveSchema(schema, root);
  return (s.oneOf || s.anyOf || [s])
    .map((v: JsonSchema) => resolveSchema(v, root))
    .filter((v: JsonSchema) => v.type !== "null");
}
export function selectedSchema(
  schema: JsonSchema,
  root: JsonSchema,
  value: any,
): JsonSchema {
  const choices = variantsOf(schema, root);
  return (
    choices.find((s) =>
      Object.entries(s.properties || {}).some(
        ([key, field]: any) =>
          field.const !== undefined && value?.[key] === field.const,
      ),
    ) ||
    choices.find(
      (s) => s.type === (Array.isArray(value) ? "array" : typeof value),
    ) ||
    choices[0] ||
    {}
  );
}
export function schemaDefault(schema: JsonSchema, root: JsonSchema): any {
  const s = selectedSchema(schema, root, undefined);
  if (s.const !== undefined) return s.const;
  if (s.default !== undefined) return structuredClone(s.default);
  if (s.enum) return s.enum[0];
  if (s.type === "object")
    return Object.fromEntries(
      (s.required || []).map((key: string) => [
        key,
        schemaDefault(s.properties?.[key] || {}, root),
      ]),
    );
  if (s.type === "array") return [];
  if (s.type === "boolean") return false;
  if (s.type === "integer" || s.type === "number") return s.minimum ?? 0;
  return "";
}
export function canvasEntitySchema(
  canvasSchema: JsonSchema,
  entity: string,
): JsonSchema {
  const doc = resolveSchema(canvasSchema, canvasSchema);
  return (
    doc.properties?.[
      entity === "node" ? "nodes" : entity === "edge" ? "edges" : entity
    ]?.items || {}
  );
}
/** Adapt the open operation.value bag to provider-owned node/edge contracts. */
export function editorSchema(
  spec: any,
  args: any,
  snapshot: any,
  canvasSchema: JsonSchema,
): JsonSchema {
  const root = structuredClone(spec.inputSchema);
  if (spec.name !== "fpl_visual_edit_canvas") return root;
  root.$defs = { ...canvasSchema.$defs, ...root.$defs };
  const body = resolveSchema(root.properties.body, root);
  const operation = resolveSchema(body.properties.operations.items, root);
  const items = (args.body.operations || []).map((op: any) => {
    const entity = canvasEntitySchema(canvasSchema, op.entity);
    const bindId = (s: JsonSchema) => ({
      ...s,
      properties: {
        ...s.properties,
        ...(s.properties?.id
          ? { id: { ...s.properties.id, const: op.id } }
          : {}),
      },
    });
    let value: JsonSchema = {
      ...resolveSchema(entity, root),
      oneOf: variantsOf(entity, root).map(bindId),
    };
    if (op.action !== "insert") {
      const previous =
        snapshot?.nodes?.find((n: any) => n.id === op.id) ||
        snapshot?.edges?.find((n: any) => n.id === op.id);
      value = {
        ...bindId(selectedSchema(entity, root, { ...previous, ...op.value })),
        required: [],
      };
    }
    return {
      ...operation,
      properties: { ...operation.properties, value },
      title: `${names[op.action] || op.action}${names[op.entity] || op.entity}`,
    };
  });
  root.properties.body = {
    ...body,
    properties: {
      ...body.properties,
      operations: {
        ...body.properties.operations,
        prefixItems: items,
        items: operation,
      },
    },
  };
  return root;
}
export function operationSummary(
  spec: any,
  args: any,
  snapshot: any,
): string[] {
  if (spec.name === "fpl_visual_edit_canvas")
    return (args.body.operations || []).map((op: any) => {
      const old =
        snapshot?.nodes?.find((n: any) => n.id === op.id) ||
        snapshot?.edges?.find((n: any) => n.id === op.id);
      const links =
        op.entity === "node" && op.action === "remove"
          ? (snapshot?.edges || []).filter(
              (e: any) =>
                e.source === op.id ||
                e.target === op.id ||
                e.source_node_id === op.id ||
                e.target_node_id === op.id,
            ).length
          : 0;
      return `${names[op.action] || op.action}${names[op.entity] || op.entity}「${op.value?.title || old?.title || op.id}」${links ? ` · 影响 ${links} 条连线` : ""}`;
    });
  return [spec.title];
}
