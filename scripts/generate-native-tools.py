"""Generate the provider-owned curated tool schemas from its public HTTP contract."""
import copy
import json
from pathlib import Path

root = Path(__file__).resolve().parents[1]
spec = json.loads((root / "contracts/source-openapi.json").read_text())
allowed = {(r["method"], r["path"]) for r in json.loads((root / "src/operations.json").read_text())}
ownership = {(r["method"], r["path"]): r["service"] for r in json.loads((root / "contracts/ownership.json").read_text())["operations"]}
source_schemas = spec.get("components", {}).get("schemas", {})


def bundled(schema):
    definitions = {}

    def visit(value):
        if isinstance(value, list):
            return [visit(v) for v in value]
        if not isinstance(value, dict):
            return value
        result = {}
        for key, item in value.items():
            if key == "$ref" and item.startswith("#/components/schemas/"):
                name = item.removeprefix("#/components/schemas/")
                if name not in definitions:
                    definitions[name] = {}
                    definitions[name] = visit(source_schemas[name])
                result[key] = "#/$defs/" + name
            else:
                result[key] = visit(item)
        return result

    result = visit(copy.deepcopy(schema))
    if definitions:
        result["$defs"] = definitions
    return result


rows = []
for tool in json.loads((root / "native-tools.config.json").read_text()):
    method, path = tool["method"], tool["path"]
    public_owned = (method, path) in ownership and (path.startswith("/v1/" + root.name.removeprefix("dsh-") + "/") or tool.get("service") == ownership[(method, path)] == "assets" and (method, path) in {("POST", "/v1/files"), ("GET", "/v1/files/{asset_id}/content")})
    if (method, path) not in allowed and not public_owned:
        raise ValueError("Tool is outside provider's public operation allowlist: " + path)
    operation = spec["paths"][path][method.lower()]
    properties, required = {}, []
    for where in ["path", "query"]:
        parameters = [p for p in operation.get("parameters", []) if p["in"] == where]
        if parameters:
            names = {p["name"]: p.get("schema", {}) for p in parameters}
            properties[where] = {"type": "object", "properties": names,
                "required": [p["name"] for p in parameters if p.get("required")], "additionalProperties": False}
            if properties[where]["required"]:
                required.append(where)
    content = operation.get("requestBody", {}).get("content", {})
    if "application/json" in content:
        properties["body"] = content["application/json"].get("schema", {})
        if operation["requestBody"].get("required"):
            required.append("body")
    elif "multipart/form-data" in content:
        shape = content["multipart/form-data"]["schema"]
        if "$ref" in shape:
            shape = source_schemas[shape["$ref"].rsplit("/", 1)[1]]
        fields, files, body_required, files_required = {}, {}, [], []
        for name, schema in shape.get("properties", {}).items():
            if schema.get("format") == "binary" or schema.get("contentMediaType") == "application/octet-stream":
                files[name] = {"type": "string", "minLength": 1, "description": "当前账号可读取的 Core 资源 ID"}
                if name in shape.get("required", []):
                    files_required.append(name)
            else:
                fields[name] = schema
                if name in shape.get("required", []):
                    body_required.append(name)
        if fields:
            properties["body"] = {"type": "object", "properties": fields, "required": body_required, "additionalProperties": False}
            if body_required:
                required.append("body")
        if files:
            properties["files"] = {"type": "object", "properties": files, "required": files_required, "additionalProperties": False}
            if files_required:
                required.append("files")
    input_schema = bundled({"type": "object", "properties": properties, "required": required, "additionalProperties": False})
    response = next((value for status, value in operation.get("responses", {}).items() if status.startswith("2")), {})
    json_response = response.get("content", {}).get("application/json")
    if json_response and json_response.get("schema", {}).get("format") == "binary":
        json_response = None
    output = bundled(json_response.get("schema", {})) if json_response else {"type": "object", "properties": {"resource": {"type": "object", "properties": {"id": {"type": "string"}, "name": {"type": "string"}, "mime_type": {"type": "string"}, "byte_size": {"type": "integer"}, "sha256": {"type": "string"}}, "required": ["id"], "additionalProperties": True}}, "required": ["resource"], "additionalProperties": False}
    rows.append({**tool, "description": tool["title"] + "。" + ("编辑前读取当前版本，使用原请求 ID 核对未知结果；不自动重提付费任务。" if method != "GET" else "返回所属服务的当前持久状态。"), "inputSchema": input_schema, "outputSchema": output})
(root / "src/native-tools.json").write_text(json.dumps(rows, ensure_ascii=False, indent=2) + "\n")
print("Generated", len(rows), "native tools for", root.name)
