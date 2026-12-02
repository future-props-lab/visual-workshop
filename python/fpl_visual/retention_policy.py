"""Owned pure source binding policy, preserved from FPL Identity retention rules."""

import re

from fpl_visual.contracts.asset_library.retention_authority import canvas_metadata
from fpl_visual.contracts.video_editor.video_assets import SOURCE as VIDEO
from fpl_visual.contracts.video_editor.video_handoff import handoff_target

_GENERATED_PROJECT_ID = re.compile(
    r"[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}"
)


def _create_projection(body, path):
    change = body.change
    return (
        body.source_method == "POST"
        and body.source_path == path
        and (_GENERATED_PROJECT_ID.fullmatch(change.resource_id) is not None)
        and (not change.asset_ids)
        and (change.metadata_asset_ids is None)
        and (change.carried_asset_ids is None)
    )


def _visual_canvas_source(body):
    change = body.change
    path = "/v1/visual-workshop/projects"
    if change.expected_resource_revision == -1:
        return _create_projection(body, path)
    project = f"{path}/{change.resource_id}"
    if change.visual_upload is not None:
        return change.visual_upload.matches_source(
            body.source_method, body.source_path, change.resource_id
        )
    if change.visual_project_removal is not None:
        return (body.source_method, body.source_path) == ("DELETE", project)
    canvas = project + "/canvas"
    outputs = re.fullmatch(re.escape(project) + "/nodes/[^/]{1,64}/outputs", body.source_path)
    output = re.fullmatch(
        re.escape(project) + "/nodes/[^/]{1,64}/outputs/[^/]{1,128}", body.source_path
    )
    binding = re.fullmatch(re.escape(project) + "/nodes/[^/]{1,64}/outputs/[^/]{1,128}/input-binding", body.source_path)
    return canvas_metadata(body.caller, change) and (
        (body.source_method == "POST" and body.source_path == "/v1/visual-workshop/asset-cards/deletions")
        or
        (body.source_method, body.source_path)
        in {("PUT", canvas), ("POST", canvas + "/operations")}
        or (body.source_method == "POST" and outputs is not None)
        or (body.source_method == "DELETE" and output is not None)
        or (body.source_method == "PUT" and binding is not None)
    )


def _project_file_scope_source(body, prefix):
    change = body.change
    if prefix == VIDEO and (rename := change.video_file_rename) is not None:
        path = f"{prefix}/projects/{rename.project_id}/assets/{change.resource_id}"
        return body.source_method == "PATCH" and body.source_path == path
    if prefix == VIDEO and (removal := change.video_file_removal) is not None:
        project = f"{prefix}/projects/{removal.project_id}"
        path = (
            f"{project}/renders/{removal.render_id}"
            if removal.render_id is not None
            else f"{project}/assets/{change.resource_id}"
        )
        return body.source_method == "DELETE" and body.source_path == path
    if change.resource_kind != "project" or change.asset_ids:
        return False
    projects = prefix + "/projects"
    if prefix == VIDEO and (handoff := handoff_target(body.source_method, body.source_path)):
        return (
            handoff[5] == "new"
            and handoff[4] == change.resource_id
            and (change.expected_resource_revision == -1)
        )
    if change.expected_resource_revision == -1:
        return (
            body.source_method == "POST"
            and body.source_path == projects
            and (_GENERATED_PROJECT_ID.fullmatch(change.resource_id) is not None)
        )
    return body.source_method == "DELETE" and body.source_path == f"{projects}/{change.resource_id}"


def valid_source(body):
    if body.caller == "visual":
        return body.change.resource_kind == "canvas" and _visual_canvas_source(body)
    return body.caller == "video" and _project_file_scope_source(body, VIDEO)
