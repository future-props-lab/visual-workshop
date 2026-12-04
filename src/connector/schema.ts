/** Project provider JSON Schema to the Harness dialect; Ajv retains full validation. */
export function hostSchema(schema: any): any {
  function visit(node: any, seen = new Set<string>()): any {
    if (!node || typeof node !== "object") return {};
    if (node.$ref) {
      if (!node.$ref.startsWith("#/$defs/"))
        throw new Error("外部 Schema 引用不可用");
      if (seen.has(node.$ref))
        return { description: "递归 JSON；由工坊完整契约验证" };
      const target = schema.$defs?.[node.$ref.slice(8)];
      if (!target) throw new Error("缺少 Schema 引用");
      return visit(target, new Set([...seen, node.$ref]));
    }
    const result: any = {};
    for (const key of [
      "type",
      "description",
      "title",
      "enum",
      "const",
      "default",
    ])
      if (key in node) result[key] = node[key];
    if (node.oneOf || node.anyOf) {
      const variants = (node.oneOf || node.anyOf).map((v: any) =>
        visit(v, seen),
      );
      if (
        node.oneOf ||
        new Set(variants.map((v: any) => v.type)).size === variants.length
      )
        result.oneOf = variants;
      else result.description = "JSON 可选结构；由工坊完整契约验证";
    }
    if (node.properties)
      result.properties = Object.fromEntries(
        Object.entries(node.properties).map(([k, v]) => [k, visit(v, seen)]),
      );
    if (node.required) result.required = node.required;
    if ("additionalProperties" in node)
      result.additionalProperties = node.additionalProperties !== false;
    if (node.items) result.items = visit(node.items, seen);
    return result;
  }
  return visit(schema);
}
