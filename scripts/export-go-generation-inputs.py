"""Exact pinned Source generation DTO and actual async-reference pure oracles."""

import argparse
import ast
import asyncio
import hashlib
import json
import platform
import types
from copy import deepcopy
from pathlib import Path

import pydantic
import pydantic_core

ROOT = Path(__file__).resolve().parents[1]
SOURCE = ROOT / "maintenance/reference-python/python/fpl_visual"
TARGET = ROOT / "internal/generationinput"


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--check", action="store_true")
    args = parser.parse_args()
    versions = (platform.python_version(), pydantic.__version__, pydantic_core.__version__)
    if versions != ("3.13.15", "2.14.4", "2.50.5"):
        raise RuntimeError("oracle requires Source Python/Pydantic lock: " + str(versions))
    ns = {"__name__": "pure_visual_generation_oracle"}
    sources = {}

    def load(relative, names=None, skipped=()):
        path = SOURCE / relative
        raw = path.read_bytes()
        sources[relative] = hashlib.sha256(raw).hexdigest()
        tree = ast.parse(raw)
        nodes = []
        for node in tree.body:
            if isinstance(node, (ast.Import, ast.ImportFrom)):
                if isinstance(node, ast.ImportFrom) and node.module in {
                    "typing",
                    "pydantic",
                    "__future__",
                }:
                    nodes.append(node)
                elif isinstance(node, ast.Import) and all(i.name == "re" for i in node.names):
                    nodes.append(node)
                elif (
                    names is not None or isinstance(node, ast.ImportFrom) and node.module in skipped
                ):
                    continue
                else:
                    raise ValueError("unreviewed Source runtime import")
            elif (
                names is None
                or isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef, ast.ClassDef))
                and node.name in names
            ):
                nodes.append(node)
        exec(compile(ast.Module(body=nodes, type_ignores=[]), relative, "exec"), ns)

    load("contracts/model_service/workflow_video.py")
    load(
        "contracts/model_service/generation_tasks.py",
        skipped={"fpl_visual.contracts.model_service.workflow_video"},
    )
    models = {
        kind: ns[kind.title() + "GenerationTaskCreateIn"] for kind in ("image", "video", "audio")
    }
    for model in [*models.values(), ns["WorkflowVideoParameters"]]:
        model.model_rebuild(_types_namespace=ns, force=True)
    adapter = pydantic.TypeAdapter(ns["GenerationTaskCreateIn"])
    schema = {"$defs": {}, "x-fpl-python-numeric-types": True}
    for model in [*models.values(), ns["WorkflowVideoParameters"]]:
        declared = model.model_json_schema(ref_template="#/$defs/{model}")
        schema["$defs"].update(declared.pop("$defs", {}))
        if model.model_config.get("extra") != "forbid":
            declared["x-fpl-extra"] = "ignore"
        for name, field in model.model_fields.items():
            if field.default_factory:
                declared["properties"][name]["default"] = field.get_default(
                    call_default_factory=True
                )
        schema["$defs"][model.__name__] = declared
    cases = []

    def add(name, value, raw=None):
        raw = raw or json.dumps(value, ensure_ascii=False, separators=(",", ":"))
        case = {"name": name, "raw": raw}
        try:
            body = adapter.validate_python(json.loads(raw))
            case.update(
                valid=True,
                expected=body.model_dump(mode="json"),
                fields=sorted(body.model_fields_set),
                workflow_fields=sorted(body.workflow_parameters.model_fields_set)
                if getattr(body, "workflow_parameters", None)
                else [],
            )
        except (ValueError, TypeError):
            case["valid"] = False
        cases.append(case)

    bases = {kind: {"kind": kind, "model_id": "model", "prompt": "  提示词  "} for kind in models}
    for kind, base in bases.items():
        add(kind + " base", base)
        add(kind + " ignored extra", {**base, "unknown": {"seed": "unchanged"}})
        for field in models[kind].model_fields:
            candidate = dict(base)
            candidate.pop(field, None)
            add(kind + " absent " + field, candidate)
            values = [None, True, False, 0, 1, 1.0, 1.5, "", " ", "中文", [], {}]
            if field in {"seed", "duration", "expected_canvas_revision", "prompt_influence"}:
                values += [
                    " 1 ",
                    "1_024",
                    "1.0",
                    "1e1",
                    "+0",
                    "0.5",
                    -1,
                    30,
                    31,
                    600,
                    601,
                    9007199254740993,
                ]
            if field.endswith("asset_ids"):
                values += [["a"], ["a", "a"], [""], [1], [None], [str(i) for i in range(31)]]
            for i, value in enumerate(values):
                add(f"{kind} {field} typed {i}", {**base, field: value})
        for raw_number in [
            "9007199254740993",
            "9007199254740993.0",
            "9223372036854775807",
            "9223372036854775807.0",
            "1e300",
            "1.0000000000000001",
            "-0.0",
        ]:
            add(
                kind + " numeric token " + raw_number,
                None,
                json.dumps(base)[:-1]
                + ',"expected_canvas_revision":'
                + raw_number
                + ',"canvas_node_id":"target"}',
            )
        for text in ["x" * (6001 if kind != "video" else 20001), " \u001c \u00a0 ", "a\u001cb"]:
            add(kind + " prompt boundary " + str(len(text)), {**base, "prompt": text})
    video = bases["video"]
    for field in ns["WorkflowVideoParameters"].model_fields:
        for i, value in enumerate(
            [
                None,
                True,
                False,
                "1",
                "1.0",
                "1e0",
                "1_024",
                "1__0",
                "1_.5",
                "NaN",
                "Infinity",
                0,
                0.1,
                0.0999,
                1,
                2,
                2.001,
                255,
                256,
                257,
                2048,
                2080,
                1125899906842624,
                1125899906842625,
                [],
                {},
            ]
        ):
            add(f"workflow {field} typed {i}", {**video, "workflow_parameters": {field: value}})
    add("workflow unknown forbidden", {**video, "workflow_parameters": {"unknown": 1}})
    add("workflow absent versus null", {**video, "workflow_parameters": {"seed": None}})
    for mode in ["text", "frames", "reference"]:
        for fields in [
            {},
            {"first_frame_asset_id": "first"},
            {"last_frame_asset_id": "last"},
            {"reference_asset_ids": ["image"]},
            {"canvas_node_id": "target", "expected_canvas_revision": 0},
            {"reference_asset_ids": ["same"], "audio_asset_ids": ["same"]},
        ]:
            add("video mode " + mode + str(fields), {**video, "mode": mode, **fields})
    for fields in [
        {"mode": "sfx"},
        {"mode": "sfx", "smart_duration": False},
        {"mode": "sfx", "smart_duration": False, "duration": 10},
        {"mode": "sfx", "duration": 11},
        {"mode": "sfx", "reference_asset_ids": ["audio"]},
        {"mode": "sfx", "prompt": "x" * 2001},
    ]:
        add("audio content " + str(len(cases)), {**bases["audio"], **fields})

    class OutputError(Exception):
        def __init__(self, message, code="invalid_output", status=422):
            self.code, self.status = code, status

    class Canvas:
        pass

    class Output:
        pass

    class Session:
        def __init__(self, facts):
            self.facts = facts

        async def get(self, model, identity):
            if model is Canvas:
                canvas = self.facts.get("canvas")
                return types.SimpleNamespace(**canvas) if canvas else None
            value = self.facts.get("outputs", {}).get(identity)
            return types.SimpleNamespace(**value) if value else None

    async def design(session, project, node):
        value = session.facts["design"]
        if not value["checked"] or value["project_id"] != project or value["node_id"] != node:
            raise OutputError("design facts missing", code="design_check_required", status=503)
        if not value["allowed"]:
            raise OutputError("design rejected", code="project_card_required")

    ns.update(
        AsyncSession=object,
        VisualNodeOutput=Output,
        VisualCanvasDocument=Canvas,
        OutputError=OutputError,
        require_project_design_references=design,
    )
    load("workshop/reference_subjects.py")
    load("workshop/outputs/references.py", {"resolve_references"})
    graphs = []

    def graph(
        name, kind="video", body_changes=None, canvas_changes=None, facts_changes=None, rules=None
    ):
        body = {
            **bases[kind],
            "canvas_node_id": "target",
            "expected_canvas_revision": 2,
            **(body_changes or {}),
        }
        canvas = {
            "project_id": "project",
            "revision": 2,
            "nodes": [
                {"id": "target", "kind": kind, "title": "目标"},
                {"id": "source", "kind": "image", "title": "参考", "asset_id": "asset"},
            ],
            "edges": [{"id": "edge", "source_node_id": "source", "target_node_id": "target"}],
            **(canvas_changes or {}),
        }
        facts = {
            "project_id": "project",
            "canvas": canvas,
            "outputs": {},
            "design": {
                "checked": True,
                "allowed": True,
                "project_id": "project",
                "node_id": "target",
            },
            **(facts_changes or {}),
        }
        rules = rules or {
            "frame_constraints": True,
            "frame_reference_slots": False,
            "supports_subject": False,
        }
        item = {"name": name, "body": body, "facts": facts, "rules": rules}
        try:
            dto = adapter.validate_python(deepcopy(body))
            result, titles, inputs = asyncio.run(
                ns["resolve_references"](Session(deepcopy(facts)), "project", dto, **rules)
            )
            item.update(
                valid=True,
                expected=result.model_dump(mode="json"),
                fields=sorted(result.model_fields_set),
                workflow_fields=sorted(result.workflow_parameters.model_fields_set)
                if getattr(result, "workflow_parameters", None)
                else [],
                titles=titles,
                inputs=inputs,
            )
        except OutputError as err:
            item.update(valid=False, code=err.code, status=err.status)
        except (ValueError, TypeError):
            item.update(valid=False, code="validation_error", status=422)
        graphs.append(item)

    graph("legacy final image")
    graph(
        "image merges old and singular",
        "image",
        {"reference_asset_ids": ["asset", "first"], "reference_asset_id": "single"},
    )
    graph(
        "audio merges linked",
        "audio",
        canvas_changes={
            "nodes": [
                {"id": "target", "kind": "audio", "title": "目标"},
                {"id": "source", "kind": "audio", "title": "声音", "asset_id": "audio"},
            ]
        },
    )
    graph("CAS", canvas_changes={"revision": 3})
    graph("missing canvas", facts_changes={"canvas": None})
    graph("kind mismatch", canvas_changes={"nodes": [{"id": "target", "kind": "audio"}]})
    graph(
        "design denied",
        facts_changes={
            "design": {
                "checked": True,
                "allowed": False,
                "project_id": "project",
                "node_id": "target",
            }
        },
    )
    graph(
        "design unchecked",
        facts_changes={
            "design": {
                "checked": False,
                "allowed": True,
                "project_id": "project",
                "node_id": "target",
            }
        },
    )
    for binding in ["fixed", "final"]:
        for valid in ["good", "foreign-project", "foreign-node", "missing"]:
            output = {
                "project_id": "other" if valid == "foreign-project" else "project",
                "node_id": "other" if valid == "foreign-node" else "source",
                "version": 7,
                "asset_id": "new",
                "text": None,
            }
            nodes = [
                {"id": "target", "kind": "video", "title": "目标"},
                {
                    "id": "source",
                    "kind": "image",
                    "title": "参考",
                    "asset_id": "old",
                    "final_output_id": "output",
                },
            ]
            edges = [
                {
                    "id": "edge",
                    "source_node_id": "source",
                    "target_node_id": "target",
                    "binding": binding,
                    **({"output_id": "output"} if binding == "fixed" else {}),
                }
            ]
            graph(
                binding + " output " + valid,
                canvas_changes={"nodes": nodes, "edges": edges},
                facts_changes={"outputs": {} if valid == "missing" else {"output": output}},
            )
    for kind in ["image", "audio", "video"]:
        for text in ["上下文正文", "", None]:
            nodes = [
                {"id": "target", "kind": kind, "title": "目标"},
                {
                    "id": "source",
                    "kind": "text",
                    "title": "剧本",
                    "asset_id": None,
                    "final_output_id": "output",
                },
            ]
            graph(
                kind + " text " + str(text),
                kind,
                canvas_changes={"nodes": nodes},
                facts_changes={
                    "outputs": {
                        "output": {
                            "project_id": "project",
                            "node_id": "source",
                            "version": 2,
                            "asset_id": None,
                            "text": text,
                        }
                    }
                },
            )
    for purpose in ["first_frame", "last_frame", "reference"]:
        for constraints in [True, False]:
            edges = [
                {
                    "id": "edge",
                    "source_node_id": "source",
                    "target_node_id": "target",
                    "purpose": purpose,
                }
            ]
            graph(
                purpose + str(constraints),
                canvas_changes={"edges": edges},
                rules={
                    "frame_constraints": constraints,
                    "frame_reference_slots": False,
                    "supports_subject": False,
                },
            )
    graph(
        "frame conflict",
        body_changes={"mode": "frames", "first_frame_asset_id": "different"},
        canvas_changes={
            "edges": [
                {
                    "id": "edge",
                    "source_node_id": "source",
                    "target_node_id": "target",
                    "purpose": "first_frame",
                }
            ]
        },
    )
    graph(
        "slots two",
        body_changes={"reference_asset_ids": ["first", "last"], "mode": "reference"},
        rules={"frame_constraints": True, "frame_reference_slots": True, "supports_subject": False},
        canvas_changes={"edges": []},
    )
    graph(
        "slots too many",
        body_changes={"reference_asset_ids": ["first", "last", "third"], "mode": "reference"},
        rules={"frame_constraints": True, "frame_reference_slots": True, "supports_subject": False},
        canvas_changes={"edges": []},
    )
    graph(
        "self reference",
        canvas_changes={
            "nodes": [
                {"id": "target", "kind": "video", "title": "目标", "asset_id": "asset"},
                {"id": "source", "kind": "image", "title": "参考", "asset_id": "asset"},
            ]
        },
    )
    graph(
        "subject and stable order",
        body_changes={
            "reference_asset_ids": ["other", "asset"],
            "mode": "reference",
            "workflow_parameters": {"seed": None},
        },
        canvas_changes={
            "nodes": [
                {
                    "id": "target",
                    "kind": "video",
                    "title": "目标",
                    "generation_draft": {
                        "reference_order": ["edge:edge", "asset:other"],
                        "reference_subjects": {
                            "edge:edge": "main person",
                            "asset:other": "background person",
                        },
                    },
                },
                {"id": "source", "kind": "image", "title": "参考", "asset_id": "asset"},
            ]
        },
        rules={"frame_constraints": True, "frame_reference_slots": False, "supports_subject": True},
    )
    graph(
        "no canvas skips graph",
        body_changes={"canvas_node_id": None, "expected_canvas_revision": None},
        facts_changes={"canvas": None},
    )

    for upstream in ["image", "video", "audio"]:
        for kind in ["image", "video", "audio"]:
            graph(
                kind + " linked " + upstream,
                kind,
                canvas_changes={
                    "nodes": [
                        {"id": "target", "kind": kind, "title": "目标"},
                        {"id": "source", "kind": upstream, "title": "输入", "asset_id": "media"},
                    ]
                },
            )
    graph(
        "legacy pending image",
        canvas_changes={
            "nodes": [
                {"id": "target", "kind": "video"},
                {"id": "source", "kind": "image", "title": "未完成"},
            ]
        },
    )
    graph(
        "first frame rejects audio",
        canvas_changes={
            "nodes": [
                {"id": "target", "kind": "video"},
                {"id": "source", "kind": "audio", "title": "声音", "asset_id": "audio"},
            ],
            "edges": [
                {
                    "id": "edge",
                    "source_node_id": "source",
                    "target_node_id": "target",
                    "purpose": "first_frame",
                }
            ],
        },
    )
    graph(
        "same first last frame",
        body_changes={"mode": "frames", "first_frame_asset_id": "asset"},
        canvas_changes={
            "edges": [
                {
                    "id": "edge",
                    "source_node_id": "source",
                    "target_node_id": "target",
                    "purpose": "last_frame",
                }
            ]
        },
    )
    graph(
        "cross-kind duplicate introduced by graph",
        body_changes={"mode": "reference", "audio_asset_ids": ["asset"]},
    )
    graph(
        "reference loses all inputs",
        body_changes={"mode": "reference"},
        canvas_changes={"edges": []},
    )
    graph(
        "duplicate linked identities preserve snapshots",
        canvas_changes={
            "edges": [
                {"id": "edge", "source_node_id": "source", "target_node_id": "target"},
                {
                    "id": "again",
                    "source_node_id": "source",
                    "target_node_id": "target",
                    "purpose": "context",
                },
            ]
        },
    )
    graph(
        "audio sfx cannot gain reference",
        "audio",
        {"mode": "sfx"},
        canvas_changes={
            "nodes": [
                {"id": "target", "kind": "audio"},
                {"id": "source", "kind": "audio", "title": "声音", "asset_id": "audio"},
            ]
        },
    )
    for kind, limit in [("image", 6000), ("audio", 6000), ("video", 20000)]:
        for extra in [0, 1]:
            text = "x" * (limit - len("提示词\n\n【剧本】\n") + extra) + "\u001c"
            graph(
                kind + " context prompt boundary " + str(extra),
                kind,
                canvas_changes={
                    "nodes": [
                        {"id": "target", "kind": kind},
                        {
                            "id": "source",
                            "kind": "text",
                            "title": "剧本",
                            "final_output_id": "text",
                        },
                    ]
                },
                facts_changes={
                    "outputs": {
                        "text": {
                            "project_id": "project",
                            "node_id": "source",
                            "version": 1,
                            "asset_id": None,
                            "text": text,
                        }
                    }
                },
            )
    graph(
        "subject priority is incoming edge order",
        body_changes={"mode": "reference", "reference_asset_ids": ["other"]},
        canvas_changes={
            "nodes": [
                {
                    "id": "target",
                    "kind": "video",
                    "generation_draft": {
                        "reference_order": ["unknown", "edge:second", "edge:first", "asset:other"],
                        "reference_subjects": {
                            "asset:asset": "asset fallback",
                            "edge:first": "first edge",
                            "edge:second": "second edge",
                            "asset:other": "other person",
                        },
                    },
                },
                {"id": "source", "kind": "image", "title": "source", "asset_id": "asset"},
            ],
            "edges": [
                {"id": "first", "source_node_id": "source", "target_node_id": "target"},
                {"id": "second", "source_node_id": "source", "target_node_id": "target"},
            ],
        },
        rules={"frame_constraints": True, "frame_reference_slots": False, "supports_subject": True},
    )
    graph(
        "empty subjects explicitly clear legacy parameter",
        body_changes={"workflow_parameters": {"video_subject_to_replace": "legacy"}},
        canvas_changes={
            "nodes": [
                {"id": "target", "kind": "video", "generation_draft": {"reference_subjects": {}}},
                {"id": "source", "kind": "image", "title": "source", "asset_id": "asset"},
            ]
        },
        rules={"frame_constraints": True, "frame_reference_slots": False, "supports_subject": True},
    )

    document = {
        "python": versions[0],
        "pydantic": versions[1],
        "pydantic_core": versions[2],
        "sources": sources,
        "normalization": cases,
        "resolution": graphs,
    }
    for path, value in [
        (TARGET / "schema.json", schema),
        (TARGET / "testdata/python-generation-inputs.json", document),
    ]:
        raw = json.dumps(value, ensure_ascii=False, indent=2) + "\n"
        if args.check:
            if path.read_text() != raw:
                raise RuntimeError("generated Source contract differs: " + str(path))
        else:
            path.write_text(raw)
    print(
        json.dumps({"normalization": len(cases), "resolution": len(graphs), "versions": versions})
    )


if __name__ == "__main__":
    main()
