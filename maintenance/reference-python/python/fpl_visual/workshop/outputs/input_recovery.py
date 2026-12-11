"""Recover replayable inputs from actual requests, never from the current draft."""

from copy import deepcopy

from pydantic import ValidationError

from fpl_visual.workshop.input_versions import capture_references
from fpl_visual.workshop.outputs.input_revision import VisualOutputInputRevision


def recover_task_input(task, node=None):
    payload = task.request_payload or {}
    kind = task.generation_kind
    if not isinstance(payload.get("prompt"), str) or not payload["prompt"].strip():
        return None
    required = {"image": ("reference_asset_ids",), "audio": ("reference_asset_ids",),
                "video": ("reference_asset_ids", "video_asset_ids", "audio_asset_ids", "first_frame_asset_id", "last_frame_asset_id")}.get(kind)
    if required is None or any(key not in payload for key in required):
        return None
    # These arrays already include resolved upstream media in provider order.
    # The submitted prompt already includes upstream text; do not append it again.
    draft = deepcopy(payload)
    draft.pop("prompt_versions", None)
    draft.pop("active_prompt_version_id", None)
    for key in ("reference_subjects", "reference_order", "prompt_reference_names", "design_references"):
        draft.pop(key, None)
    if kind == "video":
        draft["reference_order"] = ["asset:" + identity for identity in payload.get("reference_asset_ids", [])]
    try:
        refs = capture_references(draft, [], task.canvas_node_id or task.id)
        # A saved editor label is useful only when the request text identifies it uniquely.
        matches = [version for version in ((node or {}).get("generation_draft") or {}).get("prompt_versions", [])
                   if version.get("prompt", "").strip() == payload["prompt"].strip()]
        version = matches[0] if len(matches) == 1 else {}
        return VisualOutputInputRevision(
            id="legacy:" + task.id, kind=kind, status="recovered", draft=draft, references=refs,
            prompt_version_id=version.get("id"), prompt_version_name=version.get("name"),
            submitted_prompt=payload["prompt"], resolved_inputs=deepcopy(payload.get("input_snapshot") or []),
        ).model_dump(mode="json")
    except (ValidationError, ValueError, TypeError):
        return None
