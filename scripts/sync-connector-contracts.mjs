/** Consume only the provider's published HTTP contract and curated tool declarations. */
import { readFile, writeFile } from "node:fs/promises";
import { resolve } from "node:path";
const provider = resolve(
  process.argv.slice(2).find((arg) => arg !== "--") || ".",
);
const read = async (path) =>
  JSON.parse(await readFile(resolve(provider, path), "utf8"));
const rows = await read("src/native-tools.json");
const spec = await read("contracts/source-openapi.json");
const media = await read("contracts/agent-preview-openapi.json");
await writeFile(
  "src/connector/media-contract.json",
  JSON.stringify(media, null, 2) + "\n",
);
const definitions = spec.components.schemas;
function bundled(schema) {
  const defs = {};
  function visit(v) {
    if (Array.isArray(v)) return v.map(visit);
    if (!v || typeof v !== "object") return v;
    if (v.$ref) {
      const name = v.$ref.split("/").at(-1);
      if (!(name in defs)) {
        defs[name] = {};
        defs[name] = visit(definitions[name]);
      }
      return { ...v, $ref: "#/$defs/" + name };
    }
    return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, visit(x)]));
  }
  const result = visit(schema);
  return Object.keys(defs).length ? { ...result, $defs: defs } : result;
}
const extra = [
  [
    "fpl_visual_generation_options",
    "查询生成模型与参数",
    "GET",
    "/v1/visual-workshop/generation-options",
  ],
  [
    "fpl_visual_list_outputs",
    "列出节点候选输出",
    "GET",
    "/v1/visual-workshop/projects/{project_id}/nodes/{node_id}/outputs",
  ],
  [
    "fpl_visual_get_output",
    "读取节点输出",
    "GET",
    "/v1/visual-workshop/projects/{project_id}/nodes/{node_id}/outputs/{output_id}",
  ],
  [
    "fpl_visual_select_output",
    "选用节点最终输出",
    "PUT",
    "/v1/visual-workshop/projects/{project_id}/nodes/{node_id}/final-output",
  ],
];
for (const [name, title, method, path] of extra) {
  const op = spec.paths[path][method.toLowerCase()];
  const properties = {},
    required = [];
  for (const loc of ["path", "query"]) {
    const params = (op.parameters || []).filter((p) => p.in === loc);
    if (params.length) {
      properties[loc] = {
        type: "object",
        properties: Object.fromEntries(params.map((p) => [p.name, p.schema])),
        required: params.filter((p) => p.required).map((p) => p.name),
        additionalProperties: false,
      };
      if (properties[loc].required.length) required.push(loc);
    }
  }
  if (op.requestBody) {
    properties.body = op.requestBody.content["application/json"].schema;
    if (op.requestBody.required) required.push("body");
  }
  rows.push({
    name,
    title,
    description: title,
    method,
    path,
    inputSchema: bundled({
      type: "object",
      properties,
      required,
      additionalProperties: false,
    }),
    outputSchema: bundled(
      op.responses["200"].content["application/json"].schema,
    ),
  });
}
await writeFile(
  "src/connector/tools.json",
  JSON.stringify(rows, null, 2) + "\n",
);
