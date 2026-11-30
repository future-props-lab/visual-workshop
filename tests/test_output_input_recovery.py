from copy import deepcopy
from io import BytesIO
from types import SimpleNamespace

from PIL import Image
from sqlalchemy import select

from fpl_visual.workshop.outputs.input_recovery import recover_task_input
from fpl_visual.workshop.outputs.models import VisualNodeOutput
from fpl_visual.workshop.storage.models import VisualGenerationTask


def test_recovers_submitted_media_and_compiled_prompt_without_reusing_current_references():
    payload = dict(prompt="actual prompt\n\n【context】\nfrozen text", mode="reference", duration=10,
        resolution=None, ratio="16:9", watermark=None, generate_audio=None,
        reference_asset_ids=["old-actor", "old-scene"], video_asset_ids=["old-video"], audio_asset_ids=["old-voice"],
        first_frame_asset_id=None, last_frame_asset_id=None,
        workflow_parameters={"video_subject_to_replace": "original subject"},
        input_snapshot=[dict(edge_id="old-edge", node_id="source", output_id="old-output", asset_id="old-actor")])
    before = deepcopy(payload)
    task = SimpleNamespace(id="task", canvas_node_id="shot", generation_kind="video", request_payload=payload)
    node = dict(generation_draft=dict(prompt="current", prompt_versions=[
        dict(id="unique", name="原任务版本", prompt=payload["prompt"], references=dict(reference_asset_ids=["new-actor"]))]))
    value = recover_task_input(task, node)
    assert value["status"] == "recovered"
    assert value["prompt_version_name"] == "原任务版本"
    assert value["draft"]["prompt"] == before["prompt"]
    assert value["references"]["reference_asset_ids"] == ["old-actor", "old-scene"]
    assert value["references"]["video_asset_ids"] == ["old-video"]
    assert value["references"]["audio_asset_ids"] == ["old-voice"]
    assert value["references"]["incoming_edges"] == []  # context is already in submitted prompt
    assert value["references"]["reference_order"] == ["asset:old-actor", "asset:old-scene"]
    assert value["references"]["legacy_subject"] == "original subject"
    assert payload == before
    node["generation_draft"]["prompt_versions"].append(dict(id="duplicate", name="重名输入", prompt=payload["prompt"]))
    assert recover_task_input(task, node)["prompt_version_id"] is None


def test_incomplete_requests_do_not_become_replayable_by_inheriting_current_state():
    task = SimpleNamespace(id="task", canvas_node_id="shot", generation_kind="video", request_payload=dict(
        prompt="old", reference_asset_ids=["old-image"]))
    assert recover_task_input(task, dict(generation_draft=dict(video_asset_ids=["current-video"]))) is None


async def test_legacy_uploaded_output_can_bind_its_original_task_with_cas_and_scope(application):
    app, client, _ = application
    created = await client.post("/v1/visual-workshop/projects", json=dict(title="旧输出恢复", kind="canvas"))
    project = created.json()["id"]
    root = "/v1/visual-workshop/projects/" + project
    image = BytesIO(); Image.new("RGB", (8, 8), "red").save(image, "PNG")
    response = await client.post(root + "/node-uploads", data=dict(expected_revision=0), files={"file": ("reference.png", image.getvalue(), "image/png")})
    assert response.status_code == 200, response.text
    canvas = response.json()
    source = canvas["nodes"][0]
    target = dict(id="target", kind="image", title="镜头", position=dict(x=100, y=0), generation_draft=dict(prompt="current working draft"))
    response = await client.put(root + "/canvas", json=dict(expected_revision=canvas["revision"], nodes=[source, target], edges=[]))
    assert response.status_code == 200, response.text
    canvas = response.json()
    response = await client.post(root + "/nodes/target/output-uploads", data=dict(expected_revision=canvas["revision"]), files={"file": ("recovered.png", image.getvalue(), "image/png")})
    assert response.status_code == 200, response.text
    canvas = response.json()
    output_id = canvas["nodes"][1]["final_output_id"]
    access = app.state.owner_access
    owner = access.session(client.cookies.get(access.cookie)).user_id
    database = app.state.components["visual"].state.database
    async with database.sessions(info=dict(owner_user_id=owner)) as session:
        row = await session.get(VisualNodeOutput, output_id)
        row.input_revision = None  # historical upload predating captured input versions
        for task_id, node_id in (("original-task", "target"), ("other-task", "target"), ("wrong-node", source["id"]), ("copied-task", source["id"])):
            session.add(VisualGenerationTask(id=task_id, project_id=project, owner_user_id=owner,
                provider_kind="fixture", provider_name="fixture", model_slug="fixture", generation_kind="image",
                canvas_node_id=node_id, request_payload=dict(prompt="original submitted prompt", reference_asset_ids=[source["asset_id"]]), status="failed"))
        session.add(VisualNodeOutput(project_id=project, node_id=source["id"], version=2, kind="image",
            source="generated", source_key="copied-original", asset_id=row.asset_id, generation_task_id="copied-task"))
        session.add(VisualNodeOutput(project_id=project, node_id=source["id"], version=3, kind="image",
            source="generated", source_key="unrelated-original", asset_id=None, generation_task_id="wrong-node"))
        await session.commit()
    path = root + "/nodes/target/outputs/" + output_id
    candidates = await client.get(path + "/input-candidates")
    assert candidates.status_code == 200, candidates.text
    assert {item["generation_task_id"] for item in candidates.json()["items"]} == {"original-task", "other-task", "copied-task"}
    assert candidates.json()["items"][0]["input_revision"]["status"] == "recovered"
    wrong = await client.put(path + "/input-binding", json=dict(expected_revision=canvas["revision"], generation_task_id="wrong-node"))
    assert wrong.status_code == 404
    stale = await client.put(path + "/input-binding", json=dict(expected_revision=canvas["revision"] - 1, generation_task_id="original-task"))
    assert stale.status_code == 409
    response = await client.put(path + "/input-binding", json=dict(expected_revision=canvas["revision"], generation_task_id="original-task"))
    assert response.status_code == 200, response.text
    current = response.json()
    assert current["nodes"] == canvas["nodes"]
    assert current["revision"] == canvas["revision"] + 1
    bound = (await client.get(path)).json()
    assert bound["source"] == "uploaded"
    assert bound["generation_task_id"] == "original-task"
    assert bound["input_revision"]["status"] == "recovered"
    assert bound["input_revision"]["draft"]["prompt"] == "original submitted prompt"
    assert bound["input_revision"]["references"]["reference_asset_ids"] == [source["asset_id"]]
    rebind = await client.put(path + "/input-binding", json=dict(expected_revision=current["revision"], generation_task_id="other-task"))
    assert rebind.status_code == 409
    assert "input_already_bound" in rebind.text

    # A historical imported copy on a new shot can use its proven original task.
    response = await client.post(root + "/nodes/target/outputs", json=dict(expected_revision=current["revision"], asset_id=bound["asset_id"]))
    assert response.status_code == 200, response.text
    canvas = response.json()
    copied_id = (await client.get(root + "/nodes/target/outputs")).json()["items"][0]["id"]
    async with database.sessions(info=dict(owner_user_id=owner)) as session:
        row = await session.get(VisualNodeOutput, copied_id)
        row.input_revision = None
        await session.commit()
    copied_path = root + "/nodes/target/outputs/" + copied_id
    response = await client.put(copied_path + "/input-binding", json=dict(expected_revision=canvas["revision"], generation_task_id="copied-task"))
    assert response.status_code == 200, response.text
    assert response.json()["nodes"] == canvas["nodes"]
    copied = (await client.get(copied_path)).json()
    assert copied["generation_task_id"] == "copied-task"
    assert copied["input_revision"]["draft"]["prompt"] == "original submitted prompt"
    assert copied["input_revision"]["references"]["reference_asset_ids"] == [source["asset_id"]]
