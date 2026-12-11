"""Record actual Source freeze_input results for submitted generation requests."""
import argparse
import hashlib
import json
import platform
import sys
from pathlib import Path

import pydantic
import pydantic_core

ROOT = Path(__file__).resolve().parents[1]
if (platform.python_version(), pydantic.__version__, pydantic_core.__version__) != ("3.13.15", "2.14.4", "2.50.5"):
    raise SystemExit("Use pinned Source Python/Pydantic")
sys.path.insert(0, str(ROOT / "maintenance/reference-python/python"))
from fpl_visual.workshop.outputs.input_revision import freeze_input
from fpl_visual.contracts.model_service.generation_tasks import (
    ImageGenerationTaskCreateIn, VideoGenerationTaskCreateIn, AudioGenerationTaskCreateIn,
)

models = {"image": ImageGenerationTaskCreateIn, "video": VideoGenerationTaskCreateIn, "audio": AudioGenerationTaskCreateIn}
source = json.loads((ROOT / "internal/project/testdata/python-output-inputs.json").read_text())
cases = []
for base in source["cases"]:
    node = base["node"]
    kind = node["kind"]
    for variant, prompt in [("different", "submitted request"), ("same-trim", "  hello  "), ("unicode", "  中文\u3000正文  ")]:
        request = models[kind](kind=kind, model_id="model-fixture", prompt=prompt)
        case = {"name": base["name"] + "/" + variant, "node": node, "edges": base["edges"], "resolved": base["resolved"], "arguments": request.model_dump(mode="json")}
        try:
            expected = freeze_input(node, base["edges"], arguments=request, resolved_inputs=base["resolved"])
            expected["id"] = "frozen-input"
            case.update(valid=True, expected=expected)
        except (ValueError, TypeError, KeyError):
            case.update(valid=False, expected=None)
        cases.append(case)
paths = ["maintenance/reference-python/python/fpl_visual/workshop/outputs/input_revision.py", "maintenance/reference-python/python/fpl_visual/contracts/model_service/generation_tasks.py", "internal/project/testdata/python-output-inputs.json"]
value = {"python": platform.python_version(), "pydantic": pydantic.__version__, "source_sha256": {p: hashlib.sha256((ROOT / p).read_bytes()).hexdigest() for p in paths}, "cases": cases}
data = json.dumps(value, ensure_ascii=False, indent=2) + "\n"
target = ROOT / "internal/project/testdata/python-generation-revisions.json"
parser = argparse.ArgumentParser(); parser.add_argument("--check", action="store_true"); args = parser.parse_args()
if args.check:
    if target.read_text() != data: raise SystemExit("Source generation input revisions changed")
else: target.write_text(data)
print(json.dumps({"cases": len(cases), "valid": sum(c["valid"] for c in cases)}))
