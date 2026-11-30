"""Immutable input records carried by tasks and their published outputs.

Kept separately from the provider payload: editor history must never change the
paid request, and completion must not capture a newer canvas draft.
"""

from copy import deepcopy
from typing import Literal

from pydantic import BaseModel, Field, ValidationError, model_validator
from sqlalchemy import select

from fpl_visual.runtime.ids import new_id
from fpl_visual.workshop.input_versions import capture_references
from fpl_visual.workshop.schemas.input_references import VisualInputReferenceSnapshot


class VisualOutputInputRevision(BaseModel):
    id: str = Field(min_length=1, max_length=64)
    kind: Literal["image", "video", "audio"]
    status: Literal["complete", "recovered", "partial"] = "complete"
    prompt_version_id: str | None = None
    prompt_version_name: str | None = None
    draft: dict = Field(default_factory=dict)
    references: VisualInputReferenceSnapshot
    submitted_prompt: str = ""
    resolved_inputs: list[dict] = Field(default_factory=list)

    @model_validator(mode="after")
    def valid_editor_draft(self):
        from fpl_visual.workshop.schemas.workshop import (
            VisualCanvasImageGenerationDraft, VisualCanvasVideoGenerationDraft, VisualCanvasAudioGenerationDraft,
        )
        model = {"image": VisualCanvasImageGenerationDraft, "video": VisualCanvasVideoGenerationDraft,
                 "audio": VisualCanvasAudioGenerationDraft}[self.kind]
        draft = {key: value for key, value in self.draft.items() if key not in {"prompt_versions", "active_prompt_version_id"}}
        # Providers use null for unspecified options. The editor uses concrete
        # defaults; leave the original request untouched and label recovered inputs.
        for key, field in model.model_fields.items():
            if key in draft and draft[key] is None and not field.is_required() and field.default is not None:
                draft.pop(key)
        self.draft = model.model_validate(draft).model_dump(mode="json", exclude={"prompt_versions", "active_prompt_version_id"})
        return self


def freeze_input(node, edges, *, arguments=None, resolved_inputs=()):
    draft = deepcopy(node.get("generation_draft") or {})
    if arguments is not None:
        requested = arguments.model_dump(mode="json")
        # The request owns the raw prompt; the resolved payload can append context.
        raw_prompt = draft.get("prompt")
        draft.update({key: value for key, value in requested.items()
                      if key not in {"kind", "canvas_node_id", "expected_canvas_revision"}})
        if raw_prompt is not None and raw_prompt.strip() == arguments.prompt.strip():
            draft["prompt"] = raw_prompt
    active_id = draft.get("active_prompt_version_id")
    active = next((v for v in draft.get("prompt_versions", []) if v["id"] == active_id), {})
    draft.pop("prompt_versions", None)
    draft.pop("active_prompt_version_id", None)
    refs = capture_references(draft, edges, node["id"])
    by_edge = {item["edge_id"]: item for item in resolved_inputs if item.get("edge_id")}
    complete = True
    for edge in refs.incoming_edges:
        item = by_edge.get(edge.id)
        if item and item.get("output_id"):
            edge.binding, edge.output_id = "fixed", item["output_id"]
        else:
            # A legacy upstream without an output record cannot be restored exactly.
            complete = False
    return VisualOutputInputRevision(
        id=new_id(), kind=node["kind"], status="complete" if complete else "partial",
        prompt_version_id=active_id, prompt_version_name=active.get("name"),
        draft=draft, references=refs, resolved_inputs=deepcopy(list(resolved_inputs)),
    ).model_dump(mode="json")


async def freeze_upload(session, project_id, node, edges):
    from fpl_visual.workshop.outputs.models import VisualNodeOutput

    inputs = []
    for edge in edges:
        if edge["target_node_id"] != node["id"]:
            continue
        output_id = edge.get("output_id")
        if edge.get("binding", "final") == "final":
            output_id = await session.scalar(select(VisualNodeOutput.id).where(
                VisualNodeOutput.project_id == project_id,
                VisualNodeOutput.node_id == edge["source_node_id"], VisualNodeOutput.is_final.is_(True)))
        output = await session.get(VisualNodeOutput, output_id) if output_id else None
        inputs.append(dict(edge_id=edge["id"], node_id=edge["source_node_id"],
                           output_id=output_id, asset_id=output.asset_id if output else None,
                           text=output.text if output else None, version=output.version if output else None))
    return freeze_input(node, edges, resolved_inputs=inputs)


def input_asset_ids(revision):
    if not revision:
        return set()
    refs = revision.get("references") or {}
    result = {refs[key] for key in ("reference_asset_id", "first_frame_asset_id", "last_frame_asset_id") if refs.get(key)}
    for key in ("reference_asset_ids", "audio_asset_ids", "video_asset_ids"):
        result.update(refs.get(key) or [])
    result.update(item["asset_id"] for item in refs.get("design_references", []) if item.get("asset_id"))
    result.update(item["asset_id"] for item in revision.get("resolved_inputs", []) if item.get("asset_id"))
    return result


def bind_input_to_node(revision, node_id):
    """Batch children own separate restored edges, never the parent's graph IDs."""
    if not revision:
        return None
    value = deepcopy(revision)
    replacements = {}
    for edge in value["references"].get("incoming_edges", []):
        if edge["target_node_id"] != node_id:
            identity = new_id()
            replacements[edge["id"]] = identity
            edge.update(id=identity, target_node_id=node_id)
    if replacements:
        value["id"] = new_id()
        refs = value["references"]
        def key(item):
            return "edge:" + replacements[item[5:]] if item.startswith("edge:") and item[5:] in replacements else item
        for data in (refs, value["draft"]):
            if data.get("reference_order") is not None:
                data["reference_order"] = [key(item) for item in data["reference_order"]]
            if data.get("reference_subjects") is not None:
                data["reference_subjects"] = {key(k): v for k, v in data["reference_subjects"].items()}
        for item in value.get("resolved_inputs", []):
            if item.get("edge_id") in replacements:
                item["edge_id"] = replacements[item["edge_id"]]
    return value


def legacy_input(task, node=None):
    if task.input_revision:
        return task.input_revision
    payload = task.request_payload or {}
    if not isinstance(payload.get("prompt"), str):
        return None
    from fpl_visual.workshop.outputs.input_recovery import recover_task_input
    recovered = recover_task_input(task, node)
    if recovered is not None:
        return recovered
    # Incomplete requests remain readable without pretending to know all inputs.
    try:
        value = freeze_input(dict(id=task.canvas_node_id or task.id, kind=task.generation_kind,
                                  generation_draft=payload), [], resolved_inputs=payload.get("input_snapshot", []))
    except (ValidationError, ValueError, TypeError):
        return None
    value.update(id=f"legacy:{task.id}", status="partial", submitted_prompt=payload["prompt"])
    return value


async def hydrate_output_inputs(session, rows):
    from fpl_visual.workshop.storage.models import VisualGenerationTask, VisualCanvasDocument

    ids = {row.generation_task_id for row in rows if not row.input_revision and row.generation_task_id}
    tasks = {task.id: task for task in await session.scalars(select(VisualGenerationTask).where(VisualGenerationTask.id.in_(ids)))} if ids else {}
    projects = {row.project_id for row in rows if row.generation_task_id in tasks}
    nodes = {(canvas.project_id, node["id"]): node
             for canvas in await session.scalars(select(VisualCanvasDocument).where(VisualCanvasDocument.project_id.in_(projects)))
             for node in canvas.nodes or []} if projects else {}
    return {row.id: row.input_revision or (
        legacy_input(tasks[row.generation_task_id], nodes.get((row.project_id, row.node_id)))
        if row.generation_task_id in tasks and tasks[row.generation_task_id].project_id == row.project_id else None
    ) for row in rows}
