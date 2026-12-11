"""Refresh card schemas from their provider models, preserving other contracts."""

import json
import sys
from pathlib import Path

root = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(root / "maintenance/reference-python/python"))
from fpl_visual.workshop.schemas.creative_workflow import CardData, CardOut, CardUpdate

def without_null_defaults(value):
    if isinstance(value, list):
        return [without_null_defaults(item) for item in value]
    if isinstance(value, dict):
        return {key: without_null_defaults(item) for key, item in value.items()
                if key != "default" or item is not None}
    return value


schemas = {}
for model in (CardData, CardUpdate, CardOut):
    schema = model.model_json_schema(ref_template="#/components/schemas/{model}")
    schemas.update(schema.pop("$defs", {}))
    schemas[model.__name__] = schema
schemas = without_null_defaults(schemas)

for path in (root / "contracts/source-openapi.json", root / "src/schemas.json"):
    document = json.loads(path.read_text())
    target = document["components"]["schemas"] if path.name == "source-openapi.json" else document
    target.update(schemas)
    path.write_text(json.dumps(document, ensure_ascii=False,
                               indent=2 if path.name == "source-openapi.json" else None,
                               separators=None if path.name == "source-openapi.json" else (",", ":")) + "\n")
