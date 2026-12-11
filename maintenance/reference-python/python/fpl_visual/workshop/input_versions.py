"""Normalize input versions before the single Canvas CAS/retention transaction."""

from copy import deepcopy

from .prompt_versions import preserve_legacy_prompt_versions
from .schemas.input_references import VisualInputReferenceSnapshot
from .schemas.workshop import VisualCanvasEdge

REFERENCE_FIELDS = tuple(key for key in VisualInputReferenceSnapshot.model_fields if key not in {"incoming_edges", "legacy_subject"})


def capture_references(draft, edges, node_id):
    return VisualInputReferenceSnapshot.model_validate({
        **{key: deepcopy(draft[key]) for key in REFERENCE_FIELDS if key in draft},
        "incoming_edges": [deepcopy(edge) for edge in edges if edge["target_node_id"] == node_id],
        "legacy_subject": (draft.get("workflow_parameters") or {}).get("video_subject_to_replace") or "",
    })


def normalize_input_versions(body, current_nodes, current_edges):
    preserve_legacy_prompt_versions(body.nodes, current_nodes)
    old_nodes = {node["id"]: node for node in current_nodes}
    edges = [edge.model_dump(mode="json") for edge in body.edges]
    for node in body.nodes:
        if node.kind == "text" or node.generation_draft is None:
            continue
        draft = node.generation_draft
        stored = old_nodes.get(node.id, {}).get("generation_draft") or {}
        previous = {item["id"]: item for item in stored.get("prompt_versions", [])}
        for version in draft.prompt_versions:
            old = previous.get(version.id, {})
            # Older clients serialize prompt variants without the new reference field.
            if version.references is None and old.get("references") is not None:
                version.references = VisualInputReferenceSnapshot.model_validate(old["references"])
            if (version.references is None and version.id == stored.get("active_prompt_version_id")
                    and version.id != draft.active_prompt_version_id):
                version.references = capture_references(stored, current_edges, node.id)
        active = next(item for item in draft.prompt_versions if item.id == draft.active_prompt_version_id)
        switching = draft.active_prompt_version_id != stored.get("active_prompt_version_id")
        if switching and active.references is not None:
            refs = active.references.model_dump(mode="json")
            if any(edge["target_node_id"] != node.id for edge in refs["incoming_edges"]):
                raise ValueError("输入版本引用必须属于当前节点")
            data = draft.model_dump(mode="json")
            data.update({key: refs[key] for key in REFERENCE_FIELDS
                         if key in type(draft).model_fields and (key != "mode" or refs[key] is not None)})
            if node.kind == "video":
                data["workflow_parameters"] = {**(data.get("workflow_parameters") or {}),
                    "video_subject_to_replace": refs["legacy_subject"]}
            node.generation_draft = draft = type(draft).model_validate(data)
            edges = [edge for edge in edges if edge["target_node_id"] != node.id] + refs["incoming_edges"]
            active = next(item for item in draft.prompt_versions if item.id == draft.active_prompt_version_id)
        # Legacy variants acquire references only when actually saved as the active input.
        active.references = capture_references(draft.model_dump(mode="json"), edges, node.id)
    body.edges = [VisualCanvasEdge.model_validate(edge) for edge in edges]
    # A restored historical graph must still satisfy current graph limits and cycle checks.
    type(body).model_validate(body.model_dump(mode="json"))


def reference_versions(draft):
    """Visit top-level and inactive references for validation, retention and exports."""
    yield draft
    for version in draft.get("prompt_versions", []):
        if isinstance(version.get("references"), dict):
            yield version["references"]
