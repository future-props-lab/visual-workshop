"""Regenerate output/input models without replacing unrelated in-progress routes."""

import json
import sys
from pathlib import Path

root = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(root / "maintenance/reference-python/python"))
from fpl_visual.workshop.outputs.schemas import VisualNodeOutputOut, VisualNodeOutputListOut
from fpl_visual.workshop.schemas.prompts import VisualPromptVersion, VisualVideoPromptVersion
from fpl_visual.workshop.transport.outputs_http import router
from fastapi import FastAPI

app = FastAPI()
app.include_router(router)
contract = app.openapi()
routes = {path: item for path, item in contract["paths"].items()
          if path.endswith(("/input-binding", "/input-candidates"))}


def clean(value):
    if isinstance(value, list):
        return [clean(item) for item in value]
    if not isinstance(value, dict):
        return value
    return {key: clean(item) for key, item in value.items() if not (key == "default" and item is None)}


schemas = {}
schemas.update(contract["components"]["schemas"])
for model in (VisualNodeOutputOut, VisualNodeOutputListOut, VisualPromptVersion, VisualVideoPromptVersion):
    schema = model.model_json_schema(ref_template="#/components/schemas/{model}")
    schemas.update(schema.pop("$defs", {}))
    schemas[model.__name__] = schema
for path in (root / "contracts/source-openapi.json", root / "src/schemas.json"):
    document = json.loads(path.read_text())
    target = document["components"]["schemas"] if path.name == "source-openapi.json" else document
    target.update(clean(schemas))
    if path.name == "source-openapi.json":
        document["paths"].update(routes)
    path.write_text(json.dumps(document, ensure_ascii=False,
        indent=2 if path.name == "source-openapi.json" else None,
        separators=None if path.name == "source-openapi.json" else (",", ":")) + "\n")

for filename in ("contracts/ownership.json", "src/operations.json"):
    path = root / filename
    document = json.loads(path.read_text())
    operations = document["operations"] if isinstance(document, dict) else document
    for route, methods in routes.items():
        for method, operation in methods.items():
            if method.upper() not in {"GET", "PUT"}:
                continue
            if not any(item["path"] == route and item["method"] == method.upper() for item in operations):
                operations.append(dict(service="visual", method=method.upper(), path=route, operation_id=operation["operationId"]))
    path.write_text(json.dumps(document, ensure_ascii=False, indent=2) + "\n")
