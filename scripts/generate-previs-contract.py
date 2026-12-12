"""Sync snapshot scene inputs into the Go read bundle from the provider OpenAPI."""

import argparse
import json
from pathlib import Path

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--check", action="store_true", help="Report a stale bundle without writing to it")
args = parser.parse_args()
root = Path(__file__).resolve().parents[1]
schemas = json.loads((root / "contracts/source-openapi.json").read_text())["components"]["schemas"]
path = root / "internal/contracts/reads-schema.json"
bundle = json.loads(path.read_text())
definitions = bundle["$defs"]


def local_references(node):
    if "$ref" in node:
        prefix = "#/components/schemas/"
        if not node["$ref"].startswith(prefix):
            raise ValueError(f"unexpected OpenAPI reference: {node['$ref']}")
        name = node["$ref"].removeprefix(prefix)
        if name not in definitions or schemas[name] != definitions[name]:
            raise ValueError(f"missing or incompatible Go read definition: {name}")
        node["$ref"] = f"#/$defs/{name}"
    return node


# Snapshot exports contain a create payload, not the response's id and revision.
definitions["PrevisSceneCreate"] = json.loads(
    json.dumps(schemas["PrevisSceneCreate"]), object_hook=local_references
)
output = json.dumps(bundle, ensure_ascii=False, indent=2) + "\n"
if args.check:
    if path.read_text() != output:
        raise SystemExit("Stale scene definition. Run python3 scripts/generate-previs-contract.py")
else:
    path.write_text(output)
