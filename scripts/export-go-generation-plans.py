"""Regenerate pure plans by executing the actual maintained Source method."""

# Source imports follow explicit repository-path and interpreter validation.
# ruff: noqa: E402

import ast
import asyncio
import hashlib
import json
import platform
import sys
import types
from pathlib import Path
from uuid import uuid4

import pydantic
import pydantic_core

repo = Path(__file__).resolve().parents[1]
if (platform.python_version(), pydantic.__version__, pydantic_core.__version__) != (
    "3.13.15",
    "2.14.4",
    "2.50.5",
):
    raise SystemExit("Use pinned Source Python/Pydantic")
sys.path.insert(0, str(repo / "maintenance/reference-python/python"))
from fpl_visual.contracts.model_service.generation_tasks import (
    AudioGenerationTaskCreateIn,
    ImageGenerationTaskCreateIn,
    VideoGenerationTaskCreateIn,
)
from fpl_visual.contracts.visual_workshop.visual_generation import (
    GenerationAssets,
    VisualModelSelection,
)
from fpl_visual.contracts.visual_workshop.visual_generation_plan import (
    GenerationPlan,
    TaskPlan,
    reference_ids,
)

source = repo / "maintenance/reference-python/python/fpl_visual/workshop/generation/generation_intake.py"
klass = next(
    n
    for n in ast.parse(source.read_bytes()).body
    if isinstance(n, ast.ClassDef) and n.name == "GenerationIntake"
)
method = next(n for n in klass.body if isinstance(n, ast.AsyncFunctionDef) and n.name == "plan")
scope = {
    "uuid4": uuid4,
    "TaskPlan": TaskPlan,
    "GenerationPlan": GenerationPlan,
    "reference_ids": reference_ids,
}
exec(compile(ast.Module(body=[method], type_ignores=[]), str(source), "exec"), scope)
selection = VisualModelSelection(
    model_id="model",
    provider_id="provider",
    provider_kind="provider-kind",
    provider_name="provider",
    model_slug="slug",
    temporary_upload_configured=False,
    reference_rules={
        "frame_constraints": True,
        "supports_subject": False,
        "frame_reference_slots": False,
    },
)
inputs = [
    {
        "kind": "image",
        "model_id": "model",
        "prompt": "  Original 中文  ",
        "reference_asset_ids": ["asset-b", "asset-a"],
    },
    {
        "kind": "image",
        "model_id": "model",
        "prompt": "Original",
        "seed": 9007199254740993,
        "reference_asset_id": "asset-a",
    },
    {
        "kind": "video",
        "model_id": "model",
        "prompt": "  Video  ",
        "mode": "frames",
        "first_frame_asset_id": "asset-a",
        "last_frame_asset_id": "asset-b",
        "workflow_parameters": {"seed": 1125899906842624},
    },
    {
        "kind": "video",
        "model_id": "model",
        "prompt": "Video",
        "mode": "reference",
        "reference_asset_ids": ["asset-b", "asset-a"],
        "audio_asset_ids": ["audio-a"],
        "video_asset_ids": ["video-a"],
    },
    {
        "kind": "audio",
        "model_id": "model",
        "prompt": "Sfx",
        "mode": "sfx",
        "duration": 5,
        "smart_duration": False,
    },
    {
        "kind": "audio",
        "model_id": "model",
        "prompt": "Music",
        "theme": "theme",
        "style": "style",
        "output_format": "wav",
        "reference_asset_ids": ["audio-a"],
    },
]


async def main():
    out = []
    for raw in inputs:
        original = {
            "image": ImageGenerationTaskCreateIn,
            "video": VideoGenerationTaskCreateIn,
            "audio": AudioGenerationTaskCreateIn,
        }[raw["kind"]].model_validate(raw)
        for count in [1, 4, 9] if raw["kind"] == "image" else [1]:
            resolved = original.model_copy(deep=True)
            provenance = []

            class Store:
                async def resolve(self, project, args, rules):
                    return (
                        resolved,
                        {"asset-a": "A", "asset-b": "B", "foreign": "hidden"},
                        provenance,
                    )

            class Peer:
                async def assets(self, project, identity, refs):
                    return GenerationAssets(
                        items=[
                            {
                                "id": id,
                                "original_filename": id + ".png",
                                "mime_type": "image/png",
                                "media_kind": "image",
                                "byte_size": 1,
                                "revision": 0,
                            }
                            for id in sorted(refs)
                        ],
                        max_video_bytes=1,
                    )

            plan = await scope["plan"](
                types.SimpleNamespace(store=Store(), peer=Peer()),
                "project",
                original,
                selection,
                types.SimpleNamespace(grid_size=count) if count > 1 else None,
            )
            out.append(
                {
                    "input": raw,
                    "count": count,
                    "tasks": [
                        {
                            "arguments": t.arguments.model_dump(mode="json"),
                            "explicit_fields": t.explicit_fields,
                            "titles": t.reference_titles,
                            "inputs": t.input_snapshot,
                        }
                        for t in plan.tasks
                    ],
                    "references": sorted(reference_ids(plan.tasks[0].arguments)),
                }
            )
    sources = [
        source,
        repo / "maintenance/reference-python/python/fpl_visual/contracts/visual_workshop/visual_generation_plan.py",
        repo / "maintenance/reference-python/python/fpl_visual/contracts/model_service/generation_tasks.py",
    ]
    data = (
        json.dumps(
            {
                "python": platform.python_version(),
                "pydantic": pydantic.__version__,
                "source_sha256": {
                    str(p.relative_to(repo)): hashlib.sha256(p.read_bytes()).hexdigest()
                    for p in sources
                },
                "cases": out,
            },
            ensure_ascii=False,
            indent=2,
        )
        + "\n"
    )
    target = repo / "internal/generation/source-plans.json"
    if "--check" in sys.argv:
        if target.read_text() != data:
            raise SystemExit("Source generation plans changed")
    else:
        target.write_text(data)
    print(json.dumps({"actual_pydantic_plan_vectors": len(out), "paid_calls": 0}))


asyncio.run(main())
