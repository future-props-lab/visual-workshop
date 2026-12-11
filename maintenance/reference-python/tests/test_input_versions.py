from copy import deepcopy

import pytest
from pydantic import ValidationError

from fpl_visual.workshop.input_versions import capture_references, normalize_input_versions
from fpl_visual.workshop.schemas.workshop import VisualCanvasDocumentPutIn
from fpl_visual.workshop.canvas_asset_values import expected_assets
from fpl_visual.workshop.snapshot_values import canvas_asset_ids, remap_canvas
from fpl_visual.workshop.outputs.snapshots import import_outputs


def video(draft, identity="target"):
    return dict(id=identity, kind="video", title=identity, position=dict(x=0, y=0), generation_draft=draft)


def body(nodes, edges=()):
    return VisualCanvasDocumentPutIn.model_validate(dict(expected_revision=0, nodes=nodes, edges=list(edges)))


def version(identity, prompt, references=None):
    return dict(id=identity, name=identity, prompt=prompt, references=references)


def test_switch_restores_complete_inputs_and_only_target_edges():
    edge = dict(id="old", source_node_id="a", target_node_id="target", binding="final")
    another = dict(id="another", source_node_id="a", target_node_id="other", binding="final")
    newer = dict(id="new", source_node_id="b", target_node_id="target", binding="final")
    old_draft = dict(prompt="old", active_prompt_version_id="v1", reference_asset_ids=["image-old"],
                     prompt_versions=[version("v1", "old"), version("v2", "new", capture_references(dict(mode="reference", reference_asset_ids=["image-new"]), [newer], "target").model_dump())])
    sources = [video({}, key) for key in ("a", "b", "other")]
    stored = [*sources, video(old_draft)]
    changed = deepcopy(old_draft)
    changed.update(prompt="new", active_prompt_version_id="v2")
    incoming = body([*sources, video(changed)], [edge, another])
    normalize_input_versions(incoming, stored, [edge, another])
    target = incoming.nodes[-1].generation_draft
    assert target.reference_asset_ids == ["image-new"]
    assert {item.id for item in incoming.edges} == {"new", "another"}
    assert target.prompt_versions[0].references.reference_asset_ids == ["image-old"]
    assert target.prompt_versions[0].references.incoming_edges[0].binding == "final"


def test_edit_and_legacy_client_do_not_destroy_inactive_references():
    a = capture_references(dict(reference_asset_ids=["a"]), [], "target").model_dump()
    b = capture_references(dict(reference_asset_ids=["b"]), [], "target").model_dump()
    stored = [video(dict(prompt="A", reference_asset_ids=["a"], active_prompt_version_id="v1", prompt_versions=[version("v1", "A", a), version("v2", "B", b)]))]
    # Old clients can still send variants without the new field.
    request = body([video(dict(prompt="edit", reference_asset_ids=["c"], active_prompt_version_id="v1", prompt_versions=[dict(id="v1", name="v1", prompt="edit"), dict(id="v2", name="v2", prompt="B")]))])
    normalize_input_versions(request, stored, [])
    versions = request.nodes[0].generation_draft.prompt_versions
    assert versions[0].references.reference_asset_ids == ["c"]
    assert versions[1].references.reference_asset_ids == ["b"]
    assert stored[0]["generation_draft"]["reference_asset_ids"] == ["a"]


def test_unknown_legacy_history_inherits_current_without_backfilling_other_versions():
    stored = [video(dict(prompt="A", reference_asset_ids=["current"], active_prompt_version_id="v1", prompt_versions=[version("v1", "A"), version("v2", "B"), version("v3", "C")]))]
    data = deepcopy(stored)
    data[0]["generation_draft"].update(prompt="B", active_prompt_version_id="v2")
    request = body(data)
    normalize_input_versions(request, stored, [])
    draft = request.nodes[0].generation_draft
    assert draft.reference_asset_ids == ["current"]
    assert draft.prompt_versions[1].references.reference_asset_ids == ["current"]
    assert draft.prompt_versions[2].references is None


def test_restored_graph_is_validated_before_any_write():
    edge = dict(id="cycle", source_node_id="b", target_node_id="a", binding="final")
    refs = capture_references({}, [edge], "a").model_dump()
    original = [video(dict(prompt="old", active_prompt_version_id="v1", prompt_versions=[version("v1", "old"), version("v2", "new", refs)]), "a"), video({}, "b")]
    request_nodes = deepcopy(original)
    request_nodes[0]["generation_draft"].update(prompt="new", active_prompt_version_id="v2")
    request = body(request_nodes, [dict(id="other", source_node_id="a", target_node_id="b")])
    with pytest.raises(ValidationError, match="依赖环"):
        normalize_input_versions(request, original, [])


def test_inactive_materials_are_retained_and_exported():
    refs = capture_references(dict(reference_asset_ids=["historical"]), [], "target").model_dump()
    request = body([video(dict(prompt="A", prompt_versions=[version("v1", "A"), version("v2", "B", refs)], active_prompt_version_id="v1"))])
    assert ("historical", "image") in expected_assets(request.nodes)
    assert "historical" in canvas_asset_ids([node.model_dump() for node in request.nodes])
    nodes, _, _ = remap_canvas(request, {"historical": "copied"}, {}, {})
    assert nodes[0]["generation_draft"]["prompt_versions"][1]["references"]["reference_asset_ids"] == ["copied"]


def test_inactive_frame_and_legacy_subject_defaults_are_preserved():
    refs = capture_references(dict(first_frame_asset_id="frame", workflow_parameters={"video_subject_to_replace": None}), [], "target")
    assert refs.legacy_subject == ""
    data = [video(dict(prompt_versions=[version("v1", "", refs.model_dump())], active_prompt_version_id="v1"))]
    assert "frame" in canvas_asset_ids(data)


def test_project_import_remaps_inactive_edge_ids_and_binding_keys():
    edge = dict(id="historical", source_node_id="source", target_node_id="target", binding="final")
    refs = capture_references({}, [edge], "target").model_dump()
    refs["reference_order"] = ["edge:historical"]
    refs["reference_subjects"] = {"edge:historical": "person"}
    nodes = [video({}, "source"), video(dict(prompt="A", prompt_versions=[version("v1", "A", refs)], active_prompt_version_id="v1"))]
    import_outputs([], nodes, [], {}, "project")
    saved = nodes[1]["generation_draft"]["prompt_versions"][0]["references"]
    restored_edge = saved["incoming_edges"][0]
    assert restored_edge["source_node_id"] == nodes[0]["id"]
    assert restored_edge["target_node_id"] == nodes[1]["id"]
    assert restored_edge["id"] != "historical"
    assert saved["reference_order"] == ["edge:" + restored_edge["id"]]


async def test_canvas_input_version_cas_is_atomic(application):
    _, client, _ = application
    created = await client.post("/v1/visual-workshop/projects", json={"title": "输入版本验收", "kind": "canvas"})
    path = "/v1/visual-workshop/projects/" + created.json()["id"] + "/canvas"
    saved = await client.put(path, json=dict(expected_revision=0, nodes=[video(dict(prompt="A"))], edges=[]))
    assert saved.status_code == 200, saved.text
    draft = saved.json()["nodes"][0]["generation_draft"]
    assert draft["prompt_versions"][0]["references"]["incoming_edges"] == []
    conflict = await client.put(path, json=dict(expected_revision=0, nodes=[video(dict(prompt="B"))], edges=[]))
    assert conflict.status_code == 409
    current = (await client.get(path)).json()
    assert current["nodes"][0]["generation_draft"]["prompt"] == "A"
