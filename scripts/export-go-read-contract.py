"""One-time legacy compatibility export; not a Go runtime dependency.

Only imports this provider's schema declarations. No application, database or
engine is started. Re-run explicitly while maintaining the archived contract.
"""
from __future__ import annotations

import json
import hashlib
import inspect
from pathlib import Path
from typing import get_args

from pydantic import BaseModel, TypeAdapter

from fpl_visual.workshop.schemas.workshop import GenerationTaskOut, GenerationTaskListOut, VisualCanvasDocumentPutIn
from fpl_visual.workshop.schemas.generation import GenerationBatchOut, GenerationBatchListOut
from fpl_visual.workshop.schemas.creative_workflow import CardOut, ScriptOut
from fpl_visual.workshop.schemas.project_settings import ProjectSettingOut
from fpl_visual.workshop.storyboard.schemas import StoryboardOut
from fpl_visual.workshop.outputs.schemas import VisualNodeOutputOut, VisualNodeOutputListOut
from fpl_visual.workshop.previs_scenes import PrevisSceneSummary, PrevisSceneOut
from fpl_visual.workshop.creation_links.schemas import CreationLinksOut

def export(*, canvas=False) -> dict:
    models: dict[str, type[BaseModel]] = {}

    def collect(annotation):
        if isinstance(annotation, type) and issubclass(annotation, BaseModel):
            if annotation.__name__ in models:
                if models[annotation.__name__] is not annotation:
                    raise ValueError("ambiguous schema name")
                return
            models[annotation.__name__] = annotation
            for field in annotation.model_fields.values():
                collect(field.annotation)
        else:
            for child in get_args(annotation):
                collect(child)

    roots = (VisualCanvasDocumentPutIn,) if canvas else (GenerationTaskOut, GenerationTaskListOut, GenerationBatchOut, GenerationBatchListOut, CardOut, ScriptOut, ProjectSettingOut, StoryboardOut, VisualNodeOutputOut, VisualNodeOutputListOut, PrevisSceneSummary, PrevisSceneOut, CreationLinksOut)
    for model in roots:
        collect(model)
    definitions = {}
    for name, model in sorted(models.items()):
        schema = model.model_json_schema(mode="serialization", ref_template="#/$defs/{model}")
        definitions.update(schema.pop("$defs", {}))
        definitions[name] = schema
    defaults = 0
    for name, model in models.items():
        schema = definitions[name]
        if model.model_config.get("extra", "ignore") == "ignore":
            schema["x-fpl-extra"] = "ignore"
        properties = schema.get("properties", {})
        for name, field in model.model_fields.items():
            if field.default_factory is None:
                continue
            adapter = TypeAdapter(field.annotation)
            first = adapter.dump_python(field.get_default(call_default_factory=True), mode="json", by_alias=True)
            second = adapter.dump_python(field.get_default(call_default_factory=True), mode="json", by_alias=True)
            if json.dumps(first, sort_keys=True) != json.dumps(second, sort_keys=True):
                raise ValueError(f"dynamic factory requires an explicit Go implementation: {model.__name__}.{name}")
            properties[field.alias or name]["default"] = first
            defaults += 1
    root = Path(__file__).resolve().parents[1]
    source_files = sorted({Path(inspect.getfile(model)).resolve() for model in models.values()})
    provenance = {str(path.relative_to(root)): hashlib.sha256(path.read_bytes()).hexdigest() for path in source_files}
    return {
        "x-fpl-source-sha256": provenance,
        "x-fpl-generator-sha256": hashlib.sha256(Path(__file__).read_bytes()).hexdigest(),
        "$schema": "https://json-schema.org/draft/2020-12/schema",
        "title": "Visual canvas write structural contract" if canvas else "Visual public read projection structural contract",
        "x-fpl-source": "python-baseline-2026-12-03; provider schema declarations only",
        "x-fpl-static-factories": defaults,
        "$defs": definitions,
    }


if __name__ == "__main__":
    import argparse
    parser = argparse.ArgumentParser()
    parser.add_argument("--canvas", action="store_true")
    args = parser.parse_args()
    result = export(canvas=args.canvas)
    filename = "canvas-schema.json" if args.canvas else "reads-schema.json"
    destination = Path(__file__).resolve().parents[1] / "internal/contracts" / filename
    destination.parent.mkdir(parents=True, exist_ok=True)
    destination.write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n")
    print(json.dumps({"definitions": len(result["$defs"]), "static_defaults": result["x-fpl-static-factories"]}))
