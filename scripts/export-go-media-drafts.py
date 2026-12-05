"""Original pure media draft validators, isolated by an explicit AST allowlist."""
import argparse
import ast
import __future__
from copy import deepcopy
from collections import deque
import hashlib
import json
from pathlib import Path
import re


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--source", type=Path, required=True)
    parser.add_argument("--input-versions", action="store_true")
    parser.add_argument("--output-inputs", action="store_true")
    args = parser.parse_args()
    studio = args.source / "backend/studio"
    root = studio / "apps/visual_workshop"
    namespace = {"__name__": "fpl_pure_media_draft_oracle", "re": re, "deepcopy": deepcopy, "deque": deque}
    sources = {}

    def load(path, names=None, relative=()):
        raw = path.read_bytes()
        sources[str(path.relative_to(studio))] = hashlib.sha256(raw).hexdigest()
        tree = ast.parse(raw)
        body = []

        def symbol(node):
            if isinstance(node, (ast.ClassDef, ast.FunctionDef)):
                return node.name
            if isinstance(node, ast.Assign) and len(node.targets) == 1 and isinstance(node.targets[0], ast.Name):
                return node.targets[0].id
            return None

        for node in tree.body:
            if isinstance(node, ast.ImportFrom):
                if node.module in {"typing", "pydantic", "__future__"} and not node.level:
                    body.append(node)
                elif node.module in relative:
                    continue
                elif names is None:
                    raise ValueError("pure declarations gained a runtime import")
            elif isinstance(node, ast.Import):
                if names is None:
                    raise ValueError("unexpected runtime import")
            elif names is None or symbol(node) in names:
                body.append(node)
        if names is not None and {symbol(node) for node in body if symbol(node) is not None} != names:
            raise ValueError("selected pure validator missing")

        class RemovePreloadedImport(ast.NodeTransformer):
            def visit_ImportFrom(self, node):
                if node.module == "studio.apps.visual_workshop.reference_subjects" or args.output_inputs and node.module == "studio.apps.visual_workshop.schemas.workshop":
                    return None
                return node

        module = ast.fix_missing_locations(RemovePreloadedImport().visit(ast.Module(body=body, type_ignores=[])))
        for node in ast.walk(module):
            if isinstance(node, ast.Import) or isinstance(node, ast.ImportFrom) and node.module not in {"typing", "pydantic", "__future__"}:
                raise ValueError("selected code retained a runtime import")
        exec(compile(module, str(path.relative_to(studio)), "exec", flags=__future__.annotations.compiler_flag), namespace)

    load(root / "schemas/input_references.py")
    load(root / "schemas/prompts.py", relative={"input_references"})
    load(studio / "contracts/model_service/workflow_video.py", {"WorkflowVideoParameters"})
    load(root / "reference_subjects.py", {"clean_subjects"})
    classes = {"VisualCanvasImageGenerationDraft", "VisualCanvasVideoGenerationDraft", "VisualCanvasAudioGenerationDraft", "VisualDesignReference", "_clean_prompt_reference_names"}
    load(root / "schemas/workshop.py", classes)
    models = {kind: namespace["VisualCanvas" + kind.title() + "GenerationDraft"] for kind in ("image", "video", "audio")}
    for model in list(namespace.values()):
        if isinstance(model, type) and model is not namespace["BaseModel"] and issubclass(model, namespace["BaseModel"]):
            model.model_rebuild(_types_namespace=namespace, force=True)
    if args.output_inputs:
        namespace["REFERENCE_FIELDS"] = tuple(key for key in namespace["VisualInputReferenceSnapshot"].model_fields if key not in {"incoming_edges", "legacy_subject"})
        namespace["new_id"] = lambda: "frozen-input"
        load(root / "input_versions.py", {"capture_references"})
        load(root / "schemas/output_inputs.py", {"VisualOutputInputRevision"})
        load(root / "outputs/input_revision.py", {"freeze_input"})
        namespace["VisualOutputInputRevision"].model_rebuild(_types_namespace=namespace, force=True)
        export_output_inputs(namespace, sources)
        return
    if args.input_versions:
        load(root / "schemas/workshop.py", {"VisualCanvasPosition", "VisualCanvasNodeBase", "VisualCanvasTextNode",
            "VisualCanvasImageNode", "VisualCanvasVideoNode", "VisualCanvasAudioNode", "VisualCanvasNode", "VisualCanvasEdge",
            "VisualMaterialCategory", "VisualCanvasGroup", "VisualCanvasDocumentPutIn", "_validate_canvas_edges"})
        load(root / "prompt_versions.py", {"preserve_legacy_prompt_versions"})
        namespace["REFERENCE_FIELDS"] = tuple(key for key in namespace["VisualInputReferenceSnapshot"].model_fields
            if key not in {"incoming_edges", "legacy_subject"})
        load(root / "input_versions.py", {"capture_references", "normalize_input_versions"})
        for model in list(namespace.values()):
            if isinstance(model, type) and model is not namespace["BaseModel"] and issubclass(model, namespace["BaseModel"]):
                model.model_rebuild(_types_namespace=namespace, force=True)
        export_input_versions(namespace, sources)
        return
    cases = []

    def add(kind, name, value):
        try:
            expected = models[kind].model_validate(deepcopy(value)).model_dump(mode="json")
            cases.append({"kind": kind, "name": name, "input": value, "valid": True, "expected": expected})
        except ValueError:
            cases.append({"kind": kind, "name": name, "input": value, "valid": False})

    for kind in models:
        add(kind, "defaults", {})
        add(kind, "legacy prompt", {"prompt": "原始提示词"})
        add(kind, "explicit trimmed version", {"prompt": "P", "prompt_versions": [{"id": " v1 ", "name": " 输入 ", "prompt": "P"}], "active_prompt_version_id": "v1"})
        add(kind, "only versions", {"prompt_versions": [{"id": "v1", "name": "v1"}]})
        add(kind, "only active", {"active_prompt_version_id": "v1"})
        add(kind, "active prompt mismatch", {"prompt": "new", "prompt_versions": [{"id": "v1", "name": "v1", "prompt": "old"}], "active_prompt_version_id": "v1"})
        add(kind, "duplicate trimmed version IDs", {"prompt_versions": [{"id": "v1", "name": "one"}, {"id": " v1 ", "name": "two"}], "active_prompt_version_id": "v1"})
        add(kind, "empty trimmed version name", {"prompt_versions": [{"id": "v1", "name": "　"}], "active_prompt_version_id": "v1"})
        add(kind, "duplicate material", {"reference_asset_ids": ["same", "same"]})
        add(kind, "unknown keys ignored", {"unknown": "ignore"})
        add(kind, "snapshot duplicate refs", {"prompt_versions": [{"id": "v1", "name": "v1", "references": {"audio_asset_ids": ["same", "same"]}}], "active_prompt_version_id": "v1"})
    for kind in ("image", "video"):
        add(kind, "reference name trimming", {"prompt_reference_names": {" image ": " 中文参考 "}})
        add(kind, "trim collision last original key wins", {"prompt_reference_names": {" image ": "first", "image": "last"}})
        add(kind, "trim collision reversed", {"prompt_reference_names": {"image": "first", " image ": "last"}})
        add(kind, "blank reference name", {"prompt_reference_names": {"image": "　"}})
        add(kind, "reference name bound", {"prompt_reference_names": {"image": "x" * 256}})
    add("image", "image prompt too long", {"prompt": "x" * 6001})
    add("video", "long video prompt", {"prompt": "x" * 7000})
    add("video", "subject normalized", {"reference_subjects": {"asset:image": " The original actor "}})
    add("video", "subject punctuation", {"reference_subjects": {"asset:image": "Actor-one's coat"}})
    add("video", "subject backslash forbidden", {"reference_subjects": {"asset:image": "actor\\name"}})
    add("video", "subject non-English", {"reference_subjects": {"asset:image": "人物"}})
    add("video", "subject without letter", {"reference_subjects": {"asset:image": "123"}})
    add("video", "subject malformed binding", {"reference_subjects": {"image": "actor"}})
    add("video", "reference order", {"reference_order": ["asset:image", "edge:edge-1"]})
    add("video", "duplicate order", {"reference_order": ["asset:image", "asset:image"]})
    add("video", "invalid order key", {"reference_order": ["image"]})
    design = {"card_id": "card", "card_revision": 1, "asset_id": "image", "title": "角色"}
    add("video", "design must be selected", {"design_references": [design]})
    add("video", "selected design", {"reference_asset_ids": ["image"], "design_references": [design]})
    add("video", "duplicate design", {"reference_asset_ids": ["image"], "design_references": [design, design]})
    add("video", "same first last frame", {"first_frame_asset_id": "same", "last_frame_asset_id": "same"})
    add("video", "empty first with null last", {"first_frame_asset_id": ""})
    add("video", "workflow dimensions", {"workflow_parameters": {"width": 512, "height": 768, "megapixels": 0.5}})
    add("video", "workflow invalid multiple", {"workflow_parameters": {"width": 513}})
    add("video", "workflow extra forbidden", {"workflow_parameters": {"not-a-parameter": 1}})
    duplicate_raw = '{"prompt_reference_names":{" image ":"early","image":"middle"," image ":"last-first-key"}}'
    expected = models["image"].model_validate(json.loads(duplicate_raw)).model_dump(mode="json")
    cases.append({"kind": "image", "name": "exact duplicate key preserves first position last value", "input_raw": duplicate_raw, "valid": True, "expected": expected})
    target = Path(__file__).resolve().parents[1] / "internal/project/testdata/python-media-drafts.json"
    target.write_text(json.dumps({"sources": sources, "cases": cases}, ensure_ascii=False, indent=2) + "\n")
    print(json.dumps({"cases": len(cases), "source_files": len(sources)}))


def export_input_versions(namespace, sources):
    body_type = namespace["VisualCanvasDocumentPutIn"]
    cases = []

    def node(kind, identity="target", draft=None):
        result = {"id": identity, "kind": kind, "title": identity, "position": {"x": 0, "y": 1}}
        if draft is not None:
            result["generation_draft"] = draft
        return result

    def edge(identity, source="source", target="target"):
        return {"id": identity, "source_node_id": source, "target_node_id": target}

    def add(name, value, current_nodes=(), current_edges=()):
        current = {"nodes": deepcopy(list(current_nodes)), "edges": deepcopy(list(current_edges))}
        try:
            current_body = body_type.model_validate({"expected_revision": 0, **current})
            stored = current_body.model_dump(mode="json")
            current = {"nodes": stored["nodes"], "edges": stored["edges"]}
            body = body_type.model_validate(deepcopy(value))
            namespace["normalize_input_versions"](body, deepcopy(current["nodes"]), deepcopy(current["edges"]))
            cases.append({"name": name, "input": value, "current": current, "valid": True, "expected": body.model_dump(mode="json")})
        except ValueError:
            cases.append({"name": name, "input": value, "current": current, "valid": False})

    for kind in ("image", "video", "audio"):
        add(kind + " new legacy input", {"expected_revision": 0, "nodes": [node(kind, draft={"prompt": "新输入"})]})
        versions = [{"id": "v1", "name": "第一版", "prompt": "原始提示"}, {"id": "v2", "name": "第二版", "prompt": "另版提示"}]
        old = {"prompt": "原始提示", "prompt_versions": deepcopy(versions), "active_prompt_version_id": "v1", "reference_asset_ids": ["old-reference"]}
        old_nodes = [node(kind, draft=old), node(kind, "source"), node(kind, "source2")]
        old_edges = [edge("old-edge")]
        add(kind + " legacy prompt update retains all versions", {"expected_revision": 0, "nodes": [node(kind, draft={"prompt": "编辑正文"}), node(kind, "source"), node(kind, "source2")]}, old_nodes, old_edges)
        restored = {"reference_asset_ids": ["saved-reference"], "incoming_edges": [edge("saved-edge", "source2")]}
        saved = deepcopy(versions)
        saved[1]["references"] = restored
        stored_nodes = [node(kind, draft={**old, "prompt_versions": saved}), node(kind, "source"), node(kind, "source2")]
        switching = {"prompt": "另版提示", "prompt_versions": deepcopy(versions), "active_prompt_version_id": "v2", "reference_asset_ids": ["unsaved-new-input"]}
        incoming = {"expected_revision": 0, "nodes": [node(kind, draft=switching), node(kind, "source"), node(kind, "source2")], "edges": [edge("temporary-edge")]}
        add(kind + " restore saved references and edges", incoming, stored_nodes, old_edges)
        add(kind + " departing legacy version captures old live input", incoming, old_nodes, old_edges)
        invalid_saved = deepcopy(saved)
        invalid_saved[1]["references"]["incoming_edges"] = [edge("foreign-target", target="source2")]
        invalid_nodes = [node(kind, draft={**old, "prompt_versions": invalid_saved}), node(kind, "source"), node(kind, "source2")]
        add(kind + " cannot restore another node input", incoming, invalid_nodes, old_edges)
        cycle_input = deepcopy(incoming)
        cycle_input["edges"] = [edge("back", "target", "source2")]
        add(kind + " restored edges still reject cycles", cycle_input, stored_nodes, old_edges)
        refs_with_mode = deepcopy(restored)
        refs_with_mode["mode"] = None
        saved_with_mode = deepcopy(saved)
        saved_with_mode[1]["references"] = refs_with_mode
        add(kind + " null saved mode preserves current draft mode", incoming,
            [node(kind, draft={**old, "prompt_versions": saved_with_mode}), node(kind, "source"), node(kind, "source2")], old_edges)
    add("text draft unaffected", {"expected_revision": 0, "nodes": [node("text")]})
    add("media to text context rejected", {"expected_revision": 0, "nodes": [node("text"), node("image", "source")], "edges": [edge("bad-kind")]})
    add("audio sfx rejects upstream audio", {"expected_revision": 0, "nodes": [node("audio", draft={"mode": "sfx"}), node("audio", "source")], "edges": [edge("bad-audio")]})
    add("audio sfx accepts text context", {"expected_revision": 0, "nodes": [node("audio", draft={"mode": "sfx"}), node("text", "source")], "edges": [edge("text-context")]})
    target = Path(__file__).resolve().parents[1] / "internal/project/testdata/python-input-versions.json"
    target.write_text(json.dumps({"sources": sources, "cases": cases}, ensure_ascii=False, indent=2) + "\n")
    print(json.dumps({"input_version_cases": len(cases), "source_files": len(sources)}))


def export_output_inputs(namespace, sources):
    cases = []
    for kind in ("image", "video", "audio"):
        for mode in ("empty", "selected version", "resolved edge", "partial edge", "null options", "foreign edge", "big integer extension"):
            node = {"id": "node", "kind": kind}
            edges, resolved = [], []
            if mode == "selected version":
                node["generation_draft"] = {"prompt": "原始提示", "active_prompt_version_id": "v2", "prompt_versions": [{"id": "v2", "name": "输入二", "prompt": "原始提示"}], "reference_asset_ids": ["reference"]}
            if mode in {"resolved edge", "partial edge", "foreign edge", "big integer extension"}:
                edges = [{"id": "edge", "source_node_id": "source", "target_node_id": "node" if mode != "foreign edge" else "other"}]
                resolved = [{"edge_id": "edge", "node_id": "source", "output_id": "exact-output" if mode != "partial edge" else None, "asset_id": "original", "text": "原正文", "version": 2}]
                if mode == "big integer extension":
                    resolved[0]["opaque_id"] = 9007199254740993
            if mode == "null options":
                node["generation_draft"] = {"prompt": "原始提示", **({"duration": None} if kind == "video" else {"prompt_influence": None} if kind == "audio" else {"size": None})}
            try:
                result = namespace["freeze_input"](deepcopy(node), deepcopy(edges), resolved_inputs=deepcopy(resolved))
                cases.append(dict(name=kind + " " + mode, node=node, edges=edges, resolved=resolved, valid=True, expected=result))
            except ValueError:
                cases.append(dict(name=kind + " " + mode, node=node, edges=edges, resolved=resolved, valid=False))
    target = Path(__file__).resolve().parents[1] / "internal/project/testdata/python-output-inputs.json"
    target.write_text(json.dumps(dict(sources=sources, cases=cases), ensure_ascii=False, indent=2) + "\n")
    print(json.dumps(dict(output_input_cases=len(cases), source_files=len(sources))))


if __name__ == "__main__":
    main()
