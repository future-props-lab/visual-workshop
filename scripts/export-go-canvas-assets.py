"""Extract pure historical Canvas reference functions for offline Go oracles.

Only selected function AST nodes execute. No backend module, SQL, HTTP service,
configuration or user data is imported. This is a maintenance tool, not runtime.
"""
import argparse
import ast
from copy import deepcopy
import hashlib
import json
from pathlib import Path
from types import SimpleNamespace
import uuid


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--source", type=Path, required=True)
    args = parser.parse_args()
    source = args.source / "backend/studio/apps/visual_workshop"
    selected = {
        "input_versions.py": {"reference_versions"},
        "canvas_asset_values.py": {"reference_assets", "expected_assets", "existing_assets"},
        "outputs/input_revision.py": {"input_asset_ids"},
    }
    namespace = {"VisualCanvasNode": SimpleNamespace}
    fingerprints = {}
    for name, functions in selected.items():
        raw = (source / name).read_bytes()
        fingerprints[name] = hashlib.sha256(raw).hexdigest()
        tree = ast.parse(raw, filename=name)
        body = [node for node in tree.body if isinstance(node, ast.FunctionDef) and node.name in functions]
        if {node.name for node in body} != functions:
            raise ValueError("frozen pure reference functions missing")
        exec(compile(ast.Module(body=body, type_ignores=[]), name, "exec"), namespace)

    def identity(value):
        return str(uuid.uuid5(uuid.NAMESPACE_URL, "fpl-canvas-reference-oracle:" + value))

    class Draft:
        def __init__(self, value):
            self.value = value

        def model_dump(self, *, mode):
            assert mode == "json"
            return deepcopy(self.value)

    cases = []

    def add(name, nodes):
        normalized = [SimpleNamespace(kind=node["kind"], asset_id=node.get("asset_id"),
            generation_draft=Draft(node["generation_draft"]) if node.get("generation_draft") is not None else None)
            for node in nodes]
        cases.append({"name": name, "nodes": nodes,
            "expected": [{"id": asset, "kind": kind} for asset, kind in namespace["expected_assets"](normalized)],
            "existing": sorted(namespace["existing_assets"](nodes))})

    singles = ["reference_asset_id", "first_frame_asset_id", "last_frame_asset_id"]
    arrays = ["reference_asset_ids", "audio_asset_ids", "video_asset_ids"]
    for kind in ("image", "video", "audio"):
        add(kind + " bare", [{"kind": kind, "asset_id": identity("direct")}])
        for field in singles + arrays:
            refs = {field: identity(field) if field in singles else [identity(field), identity(field + "2")]}
            for archived in (False, True):
                draft = {"prompt_versions": [{"id": "old", "references": refs}]} if archived else refs
                add(f"{kind} {field} {'inactive' if archived else 'active'}", [{"kind": kind, "generation_draft": draft}])
        all_refs = {field: identity(field) for field in singles}
        all_refs.update({field: [identity(field), identity("duplicate")] for field in arrays})
        add(kind + " overlapping all versions", [{"kind": kind, "asset_id": identity("duplicate"),
            "generation_draft": {**all_refs, "prompt_versions": [{"references": deepcopy(all_refs)}, {"references": None}, {}]}}])
    add("text ignores expected media but stored union preserves it", [{"kind": "text", "asset_id": identity("legacy"),
        "generation_draft": {"audio_asset_ids": [identity("legacy-audio")]}}])
    add("multiple nodes stable duplicates", [{"kind": "image", "asset_id": identity("same")},
        {"kind": "video", "asset_id": identity("same")}, {"kind": "text"}])
    add("null references and empty lists", [{"kind": "audio", "asset_id": None,
        "generation_draft": {"reference_asset_id": None, "reference_asset_ids": [], "audio_asset_ids": None,
        "prompt_versions": [{"references": None}, {"references": []}, {"references": "legacy"}, {"references": {}}]}}])
    add("no nodes", [])
    revisions = []

    def add_revision(name, value):
        revisions.append({"name": name, "input": value, "assets": sorted(namespace["input_asset_ids"](value))})

    add_revision("null revision", None)
    add_revision("empty revision", {})
    for field in singles + arrays:
        value = identity(field) if field in singles else [identity(field), identity("duplicate")]
        add_revision(field, {"references": {field: value}})
    add_revision("design and resolved inputs", {"references": {"design_references": [{"asset_id": identity("design")}, {}]},
        "resolved_inputs": [{"asset_id": identity("upstream")}, {"text": "上下文"}, {"asset_id": None}]})
    add_revision("overlapping immutable inputs", {"references": {"reference_asset_ids": [identity("same")],
        "design_references": [{"asset_id": identity("same")}]}, "resolved_inputs": [{"asset_id": identity("same")}]})
    add_revision("flat draft never replaces revision references", {"draft": {"reference_asset_id": identity("wrong")},
        "references": {"reference_asset_id": identity("frozen")}})
    add_revision("empty and null materials", {"references": {"reference_asset_id": "", "audio_asset_ids": None},
        "resolved_inputs": []})
    target = Path(__file__).resolve().parents[1] / "internal/project/testdata/python-canvas-assets.json"
    target.write_text(json.dumps({"sources": fingerprints, "cases": cases, "revisions": revisions}, ensure_ascii=False, indent=2) + "\n")
    print(json.dumps({"cases": len(cases), "revision_cases": len(revisions), "source_files": len(fingerprints)}))


if __name__ == "__main__":
    main()
