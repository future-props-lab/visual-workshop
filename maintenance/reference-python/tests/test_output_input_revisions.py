from copy import deepcopy
from io import BytesIO
from types import SimpleNamespace

from PIL import Image

from fpl_visual.workshop.outputs.input_revision import freeze_input, input_asset_ids, bind_input_to_node, legacy_input
from fpl_visual.workshop.outputs.snapshots import import_outputs


def png(color="red"):
    image = BytesIO()
    Image.new("RGB", (8, 8), color).save(image, "PNG")
    return (color + ".png", image.getvalue(), "image/png")


async def test_uploaded_outputs_freeze_prompt_and_exact_upstream_and_keep_history(application):
    _, client, _ = application
    project = (await client.post("/v1/visual-workshop/projects", json={"title": "输入绑定", "kind": "canvas"})).json()
    root = "/v1/visual-workshop/projects/" + project["id"]
    response = await client.post(root + "/node-uploads", data={"expected_revision": 0}, files={"file": png()})
    assert response.status_code == 200, response.text
    canvas = response.json()
    source = canvas["nodes"][0]
    first = source["final_output_id"]
    canvas["nodes"].append(dict(id="target", title="镜头", kind="image", position=dict(x=400, y=0),
        generation_draft=dict(prompt="first prompt", active_prompt_version_id="v1",
            prompt_versions=[dict(id="v1", name="原输入", prompt="first prompt")], prompt_reference_names={source["asset_id"]: "演员"})))
    edge = dict(id="upstream", source_node_id=source["id"], target_node_id="target", binding="final")
    response = await client.put(root + "/canvas", json=dict(expected_revision=canvas["revision"], nodes=canvas["nodes"], edges=[edge]))
    assert response.status_code == 200, response.text
    canvas = response.json()
    response = await client.post(root + "/nodes/target/output-uploads", data={"expected_revision": canvas["revision"]}, files={"file": png("blue")})
    assert response.status_code == 200, response.text
    canvas = response.json()
    outputs = (await client.get(root + "/nodes/target/outputs")).json()["items"]
    bound = outputs[0]
    snapshot = bound["input_revision"]
    assert snapshot["status"] == "complete"
    assert snapshot["draft"]["prompt"] == "first prompt"
    assert snapshot["prompt_version_name"] == "原输入"
    assert snapshot["references"]["incoming_edges"][0]["output_id"] == first
    assert snapshot["references"]["incoming_edges"][0]["binding"] == "fixed"
    assert source["asset_id"] in input_asset_ids(snapshot)

    response = await client.post(root + "/nodes/" + source["id"] + "/output-uploads",
                                data={"expected_revision": canvas["revision"]}, files={"file": png("green")})
    assert response.status_code == 200, response.text
    canvas = response.json()
    draft = canvas["nodes"][-1]["generation_draft"]
    draft["prompt"] = draft["prompt_versions"][0]["prompt"] = "modified later"
    response = await client.put(root + "/canvas", json=dict(expected_revision=canvas["revision"], nodes=canvas["nodes"], edges=[]))
    assert response.status_code == 200, response.text
    canvas = response.json()
    again = (await client.get(root + "/nodes/target/outputs/" + bound["id"])).json()
    assert again["input_revision"] == snapshot

    # A historical input protects the upstream output even after the live edge is removed.
    response = await client.delete(root + "/nodes/" + source["id"] + "/outputs/" + first,
                                   params={"expected_revision": canvas["revision"]})
    assert response.status_code == 409, response.text
    assert "output_in_use" in response.text

    # Copy/import gives all identities independent values, including historical edges.
    all_outputs = (await client.get(root + "/nodes/" + source["id"] + "/outputs")).json()["items"] + [bound]
    assets = {item["asset_id"]: "copy-" + item["asset_id"] for item in all_outputs}
    nodes = deepcopy(canvas["nodes"])
    for node in nodes:
        if node.get("asset_id"):
            node["asset_id"] = assets[node["asset_id"]]
    rows = import_outputs(all_outputs, nodes, [], assets, "copied-project")
    copied = next(row for row in rows if row.node_id == nodes[-1]["id"])
    assert copied.input_revision["id"] != snapshot["id"]
    restored = copied.input_revision["references"]["incoming_edges"][0]
    assert restored["source_node_id"] == nodes[0]["id"]
    assert restored["target_node_id"] == nodes[-1]["id"]
    assert restored["output_id"] in {row.id for row in rows}
    assert assets[source["asset_id"]] in input_asset_ids(copied.input_revision)
    archive = await client.get(root + "/snapshot")
    assert archive.status_code == 200, archive.text
    imported = await client.post("/v1/visual-workshop/projects/snapshot-imports",
        files={"file": ("history.zip", archive.content, "application/zip")})
    assert imported.status_code == 200, imported.text
    imported_root = "/v1/visual-workshop/projects/" + imported.json()["project"]["id"]
    imported_nodes = (await client.get(imported_root + "/canvas")).json()["nodes"]
    target = next(node for node in imported_nodes if node["title"] == "镜头")
    imported_history = (await client.get(imported_root + "/nodes/" + target["id"] + "/outputs")).json()["items"]
    assert imported_history[0]["input_revision"]["draft"]["prompt"] == "first prompt"
    imported_ref = imported_history[0]["input_revision"]["references"]["incoming_edges"][0]
    assert imported_ref["target_node_id"] == target["id"]
    assert (await client.get(imported_root + "/nodes/" + imported_ref["source_node_id"] + "/outputs/" + imported_ref["output_id"])).status_code == 200


def test_snapshot_keeps_raw_prompt_order_subject_maps_and_direct_media():
    draft = dict(prompt="raw prompt", mode="reference", active_prompt_version_id="custom",
                 prompt_versions=[dict(id="custom", name="take A", prompt="raw prompt")],
                 reference_asset_ids=["image"], video_asset_ids=["video"], audio_asset_ids=["audio"],
                 first_frame_asset_id="frame", reference_order=["asset:image", "edge:e"],
                 reference_subjects={"edge:e": "subject"}, prompt_reference_names={"image": "actor"})
    node = dict(id="target", kind="video", generation_draft=draft)
    edge = dict(id="e", source_node_id="upstream", target_node_id="target", binding="final")
    frozen = freeze_input(node, [edge], resolved_inputs=[dict(edge_id="e", output_id="old-output", asset_id="old-asset")])
    draft["prompt"] = "new prompt"
    edge["binding"] = "fixed"
    assert frozen["draft"]["prompt"] == "raw prompt"
    assert frozen["references"]["reference_order"] == ["asset:image", "edge:e"]
    assert frozen["references"]["reference_subjects"] == {"edge:e": "subject"}
    assert input_asset_ids(frozen) == {"image", "video", "audio", "frame", "old-asset"}


def test_unversioned_upstream_is_never_claimed_as_complete():
    snapshot = freeze_input(dict(id="target", kind="video"), [
        dict(id="e", source_node_id="legacy", target_node_id="target")])
    assert snapshot["status"] == "partial"


def test_batch_children_restore_their_own_edges_and_order_keys():
    snapshot = freeze_input(dict(id="parent", kind="video", generation_draft=dict(
        reference_order=["edge:e"], reference_subjects={"edge:e": "actor"})),
        [dict(id="e", source_node_id="source", target_node_id="parent")],
        resolved_inputs=[dict(edge_id="e", node_id="source", output_id="source-output")])
    bound = bind_input_to_node(snapshot, "child")
    edge = bound["references"]["incoming_edges"][0]
    assert edge["target_node_id"] == "child"
    assert edge["id"] != "e"
    assert bound["references"]["reference_order"] == ["edge:" + edge["id"]]
    assert bound["references"]["reference_subjects"] == {"edge:" + edge["id"]: "actor"}
    assert bound["resolved_inputs"][0]["edge_id"] == edge["id"]
    assert snapshot["references"]["incoming_edges"][0]["target_node_id"] == "parent"


def test_legacy_requests_only_supply_provable_partial_history():
    task = SimpleNamespace(id="task", canvas_node_id="target", generation_kind="image", input_revision=None,
                           request_payload=dict(prompt="compiled prompt", reference_asset_ids=["image"]))
    snapshot = legacy_input(task)
    assert snapshot["status"] == "recovered"
    assert snapshot["submitted_prompt"] == "compiled prompt"
    assert snapshot["prompt_version_id"] is None
    task.request_payload["prompt"] = "x" * 100_000
    assert legacy_input(task) is None
