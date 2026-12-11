"""Refresh script contract components from the provider-owned Pydantic models."""
import json
import sys
from pathlib import Path

root = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(root / 'maintenance/reference-python/python'))
from fpl_visual.workshop.schemas.creative_workflow import ScriptOut, ScriptUpdate

schemas = {}
for model in (ScriptOut, ScriptUpdate):
    schema = model.model_json_schema(ref_template='#/components/schemas/{model}', mode='serialization' if model is ScriptOut else 'validation')
    definitions = schema.pop('$defs', {})
    if model is ScriptOut:
        names = set(definitions)
        def rename(value):
            if isinstance(value, list): return [rename(v) for v in value]
            if not isinstance(value, dict): return value
            return {k: (v + 'Read' if k == '$ref' and v.rsplit('/', 1)[-1] in names else rename(v)) for k, v in value.items()}
        schemas.update({name + 'Read': rename(value) for name, value in definitions.items()})
        schema = rename(schema)
    else:
        schemas.update(definitions)
    schemas[model.__name__] = schema
for path in (root / 'contracts/source-openapi.json', root / 'src/schemas.json'):
    document = json.loads(path.read_text())
    target = document['components']['schemas'] if path.name == 'source-openapi.json' else document
    target.update(schemas)
    path.write_text((json.dumps(document, ensure_ascii=False, indent=2)
                     if path.name == 'source-openapi.json'
                     else json.dumps(document, ensure_ascii=False, separators=(',', ':'))) + '\n')
