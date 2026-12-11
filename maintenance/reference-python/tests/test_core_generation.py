"""Verify the real Visual transaction/projection against deterministic public Core receipts."""

import base64
import hashlib
import time
from io import BytesIO

import pytest
from fpl_visual.core_models import model_id
from fpl_visual.core_port import CoreUnavailable
from PIL import Image


@pytest.mark.parametrize(
    "lost_reply,cancel_before_send", [(False, False), (True, False), (False, True)]
)
async def test_core_generation_publishes_bytes_and_explicitly_reconciles_lost_receipt(
    application, monkeypatch, lost_reply, cancel_before_send
):
    app, client, _ = application
    image = BytesIO()
    Image.new("RGB", (24, 24), "red").save(image, "PNG")
    data = image.getvalue()
    resource = {
        "id": "resource-1",
        "name": "generated.png",
        "mime_type": "image/png",
        "byte_size": len(data),
        "sha256": hashlib.sha256(data).hexdigest(),
        "application_id": "visual-workshop",
    }
    calls = []
    tasks = {}

    async def call(method, params, **kwargs):
        calls.append((method, params))
        if method == "capabilities":
            return {
                "generation_options": {
                    "models": [
                        {
                            "id": model_id("provider-1", "test-image"),
                            "provider_id": "provider-1",
                            "provider_name": "隔离图片模型",
                            "provider_kind": "volcengine_image",
                            "kind": "image",
                            "slug": "test-image",
                            "label": "验收模型",
                            "description": "隔离协议夹具",
                            "sizes": ["1024x1024"],
                        }
                    ]
                },
                "temporary_upload_configured": False,
            }
        if method == "task.submit":
            identity = params["request_id"]
            tasks.setdefault(
                identity,
                {
                    "id": identity,
                    "status": "completed",
                    "progress": 100,
                    "updated_at": time.time(),
                    "result": {"resources": [resource]},
                    "error": None,
                    "provider_task_id": "provider-task-1",
                    "request": {**params, "application_id": "b-test-visual-workshop"},
                },
            )
            if lost_reply:
                raise CoreUnavailable("验收：丢失提交回执")
            return tasks[identity]
        if method == "task.get":
            return tasks[params["id"]]
        if method == "resource.chunk":
            return {
                **resource,
                "offset": 0,
                "next_offset": len(data),
                "eof": True,
                "data_base64": base64.b64encode(data).decode(),
            }
        raise AssertionError(method)

    port = app.state.core.port(app.state.owner_access.config()["account_id"])

    async def for_actor(actor):
        return port

    monkeypatch.setattr(app.state.core, "for_actor", for_actor)
    monkeypatch.setattr(port, "call", call)
    port.connected.set()
    models = (
        await app.state.components["models"].state.for_owner(app.state.owner_access.owner_id)
    ).state
    created = await client.post(
        "/v1/visual-workshop/projects", json={"title": "Core 生成验收", "kind": "canvas"}
    )
    assert created.status_code == 200, created.text
    project = "/v1/visual-workshop/projects/" + created.json()["id"]
    state = app.state.components["visual"].state
    await state.reference_delivery.process_once()
    options = await client.get("/v1/visual-workshop/generation-options")
    assert options.status_code == 200, options.text
    identity = model_id("provider-1", "test-image")
    initial = await client.put(project + "/canvas", json={"expected_revision": 0, "edges": [], "nodes": [
        {"id": "generated-node", "kind": "image", "title": "生成镜头", "position": {"x": 0, "y": 0},
         "generation_draft": {"prompt": "一张红色图片", "active_prompt_version_id": "take-a", "prompt_versions": [
             {"id": "take-a", "name": "原输入", "prompt": "一张红色图片"}]}}]})
    assert initial.status_code == 200, initial.text
    submitted = await client.post(
        project + "/generation-tasks",
        json={"kind": "image", "model_id": identity, "prompt": "一张红色图片", "size": "1024x1024",
              "canvas_node_id": "generated-node", "expected_canvas_revision": initial.json()["revision"]},
    )
    assert submitted.status_code == 200, submitted.text
    changed = (await client.get(project + "/canvas")).json()
    changed["nodes"][0]["generation_draft"]["prompt"] = "later edit"
    changed["nodes"][0]["generation_draft"]["prompt_versions"][0]["prompt"] = "later edit"
    saved = await client.put(project + "/canvas", json={"expected_revision": changed["revision"], "nodes": changed["nodes"], "edges": changed["edges"]})
    assert saved.status_code == 200, saved.text
    if cancel_before_send:
        await state.reference_delivery.process_once()
        await state.generation_runner.process_once()
        listing = await client.get("/v1/visual-workshop/generation-tasks")
        assert listing.status_code == 200, listing.text
        current = next(
            row for row in listing.json()["items"] if row["id"] == submitted.json()["id"]
        )
        cancelled = await client.post(
            "/v1/visual-workshop/generation-tasks/" + current["id"] + "/cancel",
            json={"expected_revision": current["revision"]},
        )
        assert cancelled.status_code == 200, cancelled.text
        await models.dispatcher.process_once()
        await state.generation_runner.process_once()
        assert not any(method == "task.submit" for method, _ in calls), calls
        return
    for _ in range(5):
        await state.reference_delivery.process_once()
        await state.generation_runner.process_once()
        await models.dispatcher.process_once()
        if lost_reply and tasks:
            # The dispatcher must not submit again while its original outcome is unknown.
            await models.dispatcher.process_once()
            assert len([m for m, _ in calls if m == "task.submit"]) == 1
            identity = next(iter(tasks))
            response = await client.post(
                "/v1/app/core-reconcile", json={"task_id": identity, "core_task_id": identity}
            )
            assert response.status_code == 200, response.text
    canvas = await client.get(project + "/canvas")
    assert canvas.status_code == 200, canvas.text
    nodes = canvas.json()["nodes"]
    assert len(nodes) == 1, nodes
    assert nodes[0]["kind"] == "image"
    assert nodes[0]["generation_draft"]["prompt"] == "later edit"
    history = (await client.get(project + "/nodes/generated-node/outputs")).json()["items"]
    assert len(history) == 1
    assert history[0]["input_revision"]["status"] == "complete"
    assert history[0]["input_revision"]["draft"]["prompt"] == "一张红色图片"
    assert history[0]["input_revision"]["prompt_version_id"] == "take-a"
    assert len([m for m, _ in calls if m == "task.submit"]) == 1, calls
