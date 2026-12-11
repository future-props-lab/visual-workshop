"""Refresh input-version contracts from provider-owned models, preserving other schemas."""
import json
import sys
from pathlib import Path

root = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(root / "maintenance/reference-python/python"))
from fpl_visual.workshop.schemas.prompts import VisualPromptVersion, VisualVideoPromptVersion

# Match the existing contract convention: null defaults are optional fields.
def clean(value):
    if isinstance(value, list):
        return [clean(item) for item in value]
    if not isinstance(value, dict):
        return value
    return {key: clean(item) for key, item in value.items() if not (key == "default" and item is None)}

schemas = {}
for model in (VisualPromptVersion, VisualVideoPromptVersion):
    schema = model.model_json_schema(ref_template="#/components/schemas/{model}")
    schemas.update(schema.pop("$defs", {}))
    schemas[model.__name__] = schema
for path in (root / "contracts/source-openapi.json", root / "src/schemas.json"):
    document = json.loads(path.read_text())
    target = document["components"]["schemas"] if path.name == "source-openapi.json" else document
    target.update(clean(schemas))
    path.write_text(json.dumps(document, ensure_ascii=False, indent=2 if path.name == "source-openapi.json" else None, separators=None if path.name == "source-openapi.json" else (",", ":")) + "\n")
