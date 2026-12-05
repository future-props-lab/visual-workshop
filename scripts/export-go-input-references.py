"""Maintenance-only original snapshot/capture oracles, without backend imports."""
import argparse
import ast
from copy import deepcopy
import hashlib
import json
from pathlib import Path


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--source", type=Path, required=True)
    args = parser.parse_args()
    source = args.source / "backend/studio/apps/visual_workshop"
    declarations = (source / "schemas/input_references.py").read_bytes()
    tree = ast.parse(declarations)
    for node in tree.body:
        if isinstance(node, (ast.Import, ast.ImportFrom)):
            if not isinstance(node, ast.ImportFrom) or node.module not in {"typing", "pydantic"}:
                raise ValueError("snapshot declarations gained a runtime dependency")
    namespace = {"__name__": "fpl_pure_input_reference_oracle"}
    exec(compile(tree, "schemas/input_references.py", "exec"), namespace)
    model = namespace["VisualInputReferenceSnapshot"]
    versions = (source / "input_versions.py").read_bytes()
    functions = [node for node in ast.parse(versions).body if isinstance(node, ast.FunctionDef) and node.name == "capture_references"]
    if len(functions) != 1:
        raise ValueError("pure input capture function missing")
    namespace.update(deepcopy=deepcopy, REFERENCE_FIELDS=tuple(key for key in model.model_fields if key not in {"incoming_edges", "legacy_subject"}))
    exec(compile(ast.Module(body=functions, type_ignores=[]), "input_versions.py", "exec"), namespace)

    def edge(identity="edge", target="target", **changes):
        return {"id": identity, "source_node_id": "source", "target_node_id": target, **changes}

    cases = []

    def add(name, value):
        try:
            expected = model.model_validate(deepcopy(value)).model_dump(mode="json")
            cases.append({"name": name, "input": value, "valid": True, "expected": expected})
        except ValueError:
            cases.append({"name": name, "input": value, "valid": False})

    add("defaults", {})
    add("unknown fields ignored", {"not_an_input": "ignore"})
    add("all reference kinds", {"mode": "reference", "reference_asset_id": "still", "reference_asset_ids": ["image"],
        "first_frame_asset_id": "first", "last_frame_asset_id": "last", "audio_asset_ids": ["audio"], "video_asset_ids": ["video"],
        "design_references": [{"card_id": "card", "card_revision": 2, "asset_id": "image", "title": "角色"}],
        "reference_subjects": {"image": "character"}, "reference_order": ["image"], "prompt_reference_names": {"image": "参考"}})
    for key in ("reference_asset_ids", "audio_asset_ids", "video_asset_ids", "reference_order"):
        add("duplicate " + key, {key: ["same", "same"]})
    add("dynamic edge", {"incoming_edges": [edge()]})
    add("fixed edge", {"incoming_edges": [edge(binding="fixed", output_id="output")]})
    add("fixed missing output", {"incoming_edges": [edge(binding="fixed")]})
    add("dynamic cannot carry fixed output", {"incoming_edges": [edge(output_id="output")]})
    add("duplicate incoming edge", {"incoming_edges": [edge(), edge()]})
    add("unknown mode", {"mode": "unknown"})
    add("legacy subject length", {"legacy_subject": "x" * 6001})
    add("missing design revision", {"design_references": [{"card_id": "card", "asset_id": "image", "title": "角色"}]})
    add("null optional fields", {"mode": None, "reference_subjects": None, "reference_order": None})
    captures = []
    for name, draft, edges in [
        ("empty input", {}, []),
        ("capture declared fields only", {"prompt": "not a binding", "size": "1024x1024", "reference_asset_ids": ["first"]}, []),
        ("capture music", {"mode": "music", "reference_asset_ids": ["audio"]}, []),
        ("only incoming target", {}, [edge("kept"), edge("foreign", "other")]),
        ("fixed and final stay distinct", {}, [edge("dynamic"), edge("fixed", binding="fixed", output_id="output")]),
        ("legacy workflow subject", {"workflow_parameters": {"video_subject_to_replace": "原片人物"}}, []),
        ("null workflow subject", {"workflow_parameters": {"video_subject_to_replace": None}}, []),
        ("saved versions are not copied", {"prompt_versions": [{"references": {"audio_asset_ids": ["not current"]}}]}, []),
        ("duplicate input rejected", {"video_asset_ids": ["same", "same"]}, []),
        ("invalid incoming binding", {}, [edge(binding="fixed")]),
    ]:
        try:
            expected = namespace["capture_references"](deepcopy(draft), deepcopy(edges), "target").model_dump(mode="json")
            captures.append({"name": name, "draft": draft, "edges": edges, "valid": True, "expected": expected})
        except ValueError:
            captures.append({"name": name, "draft": draft, "edges": edges, "valid": False})
    target = Path(__file__).resolve().parents[1] / "internal/project/testdata/python-input-references.json"
    target.write_text(json.dumps({"sources": {"schemas/input_references.py": hashlib.sha256(declarations).hexdigest(),
        "input_versions.py": hashlib.sha256(versions).hexdigest()}, "normalization": cases, "capture": captures}, ensure_ascii=False, indent=2) + "\n")
    print(json.dumps({"normalization": len(cases), "capture": len(captures)}))


if __name__ == "__main__":
    main()
