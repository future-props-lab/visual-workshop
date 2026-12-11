"""Generate the real Source batch DTO and batch-to-image request boundary."""

import ast
import hashlib
import json
import platform
import sys
from pathlib import Path
from typing import Literal

import pydantic
import pydantic_core
from pydantic import BaseModel, Field, field_validator, model_validator

ROOT = Path(__file__).resolve().parents[1]
if (platform.python_version(), pydantic.__version__, pydantic_core.__version__) != (
    "3.13.15", "2.14.4", "2.50.5"
):
    raise SystemExit("Use pinned Source Python/Pydantic")
sys.path.insert(0, str(ROOT / "maintenance/reference-python/python"))
# Source package has no runtime application imports.
from fpl_visual.contracts.model_service.generation_tasks import (  # noqa: E402
    ImageGenerationTaskCreateIn,
)

path = ROOT / "maintenance/reference-python/python/fpl_visual/workshop/schemas/generation.py"
source = path.read_bytes()
tree = ast.parse(source)
node = next(n for n in tree.body if isinstance(n, ast.ClassDef)
            and n.name == "ImageGenerationBatchCreateIn")
future = ast.ImportFrom(module="__future__", names=[ast.alias(name="annotations")], level=0)
scope = {"BaseModel": BaseModel, "Field": Field, "Literal": Literal,
         "field_validator": field_validator, "model_validator": model_validator}
exec(compile(ast.fix_missing_locations(ast.Module(body=[future, node], type_ignores=[])),
             str(path), "exec"), scope)
model = scope["ImageGenerationBatchCreateIn"]
model.model_rebuild(_types_namespace=scope)
declared = model.model_json_schema()
declared["x-fpl-extra"] = "ignore"
for name, field in model.model_fields.items():
    if field.default_factory:
        declared["properties"][name]["default"] = field.get_default(call_default_factory=True)
schema = {"$defs": {model.__name__: declared}, "x-fpl-python-numeric-types": True}
cases = []
base = {"model_id": "model", "prompt": "  中文 prompt  ", "grid_size": 4}
changes = [{}, {"grid_size": 9}, {"grid_size": 4.0}, {"grid_size": "4"},
           {"grid_size": True}, {"grid_size": 1}, {"grid_output": "composite"},
           {"grid_output": "invalid"}, {"seed": 9007199254740993}, {"seed": "9"},
           {"seed": True}, {"seed": -1}, {"seed": 1.5}, {"prompt": " \t\n"},
           {"prompt": "\u00a0内容\u00a0"}, {"prompt": "x" * 6001},
           {"canvas_node_id": "node"}, {"expected_canvas_revision": 0},
           {"canvas_node_id": "node", "expected_canvas_revision": "0"},
           {"canvas_node_id": "node", "expected_canvas_revision": False},
           {"reference_asset_ids": ["asset"] * 2}, {"reference_asset_ids": []},
           {"reference_asset_ids": [f"asset-{i}" for i in range(14)]},
           {"reference_asset_ids": [f"asset-{i}" for i in range(15)]},
           {"reference_asset_id": "asset"}, {"extra": "ignored"}, {"size": None},
           {"size": ""}, {"seed": "9007199254740993"}, {"model_id": 12}]
for index, change in enumerate(changes):
    value = {**base, **change}
    raw = json.dumps(value, ensure_ascii=False, separators=(",", ":"))
    case = {"name": f"batch-{index}", "raw": raw}
    try:
        batch = model.model_validate_json(raw)
        task_values = {k: getattr(batch, k) for k in (
            "model_id", "prompt", "size", "seed", "reference_asset_id",
            "reference_asset_ids", "omitted_asset_ids", "canvas_node_id", "expected_canvas_revision")}
        task = ImageGenerationTaskCreateIn(kind="image", **task_values)
        case.update(valid=True, arguments=task.model_dump(),
                    fields=sorted(task.model_fields_set),
                    grid_size=batch.grid_size, grid_output=batch.grid_output)
    except pydantic.ValidationError:
        case["valid"] = False
    cases.append(case)
document = {"python": platform.python_version(), "pydantic": pydantic.__version__,
            "source_sha256": hashlib.sha256(source).hexdigest(), "cases": cases}
for relative, value in (("batch-schema.json", schema), ("testdata/python-batches.json", document)):
    target = ROOT / "internal/generationinput" / relative
    data = json.dumps(value, ensure_ascii=False, indent=2).encode() + b"\n"
    if "--check" in sys.argv:
        if target.read_bytes() != data:
            raise SystemExit(f"Source batch contract drifted: {relative}")
    else:
        target.write_bytes(data)
print(json.dumps({"actual_source_batches": len(cases), "model_calls": 0}))
