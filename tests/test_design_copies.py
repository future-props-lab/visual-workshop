"""Design inputs, result exclusion, long-running authorization and old receipts."""

import asyncio
import time
from copy import deepcopy
from io import BytesIO
from uuid import uuid4

import httpx
import pytest
from fpl_visual.contracts.identity.claims import issue_context
from fpl_visual.workshop.design_copies import design_snapshot
from fpl_visual.workshop.outputs.models import VisualNodeOutput
from fpl_visual.workshop.snapshots.snapshot_exports import SnapshotExports
from fpl_visual.workshop.storage.service_models import VisualProjectCopy
from PIL import Image
from sqlalchemy import select
from test_project_copies import PROJECTS, duplicate
from test_project_settings import project


async def upload_node(client, root, color, revision):
    image = BytesIO()
    Image.new("RGB", (8, 8), color).save(image, format="PNG")
    response = await client.post(
        root + "/node-uploads",
        data={"expected_revision": revision, "x": revision * 400, "y": 0},
        files={"file": (color + ".png", image.getvalue(), "image/png")},
    )
    assert response.is_success, response.text
    return response.json()


async def test_design_copy_preserves_inputs_but_not_generated_results(application):
    app, client, _ = application
    root = await project(client)
    for revision, color in enumerate(["blue", "green", "red"]):
        canvas = await upload_node(client, root, color, revision)
    material, generated, unused = canvas["nodes"]
    target = {
        "id": "target",
        "kind": "image",
        "title": "下游镜头",
        "position": {"x": 0, "y": 500},
        "generation_draft": {
            "prompt": "新版提示词",
            "reference_asset_ids": [generated["asset_id"]],
            "active_prompt_version_id": "v1",
            "prompt_versions": [
                {"id": "v1", "name": "当前", "prompt": "新版提示词"},
                {
                    "id": "v2",
                    "name": "备用",
                    "prompt": "备用提示词",
                    "references": {
                        "reference_asset_ids": [material["asset_id"]],
                        "incoming_edges": [
                            {
                                "id": "historical",
                                "source_node_id": generated["id"],
                                "target_node_id": "target",
                                "binding": "fixed",
                                "output_id": generated["final_output_id"],
                            }
                        ],
                    },
                },
            ],
        },
    }
    generated["generation_draft"] = {
        "prompt": "生成设计",
        "reference_asset_ids": [material["asset_id"]],
    }
    edge = {
        "id": "fixed-edge",
        "source_node_id": generated["id"],
        "target_node_id": "target",
        "binding": "fixed",
        "output_id": generated["final_output_id"],
    }
    saved = await client.put(
        root + "/canvas",
        json={
            "expected_revision": canvas["revision"],
            "nodes": [material, generated, unused, target],
            "edges": [edge],
        },
    )
    assert saved.is_success, saved.text
    state = app.state.components["visual"].state
    access = app.state.owner_access
    owner = access.session(client.cookies.get(access.cookie)).user_id
    async with state.database.sessions(info={"owner_user_id": owner}) as session:
        rows = await session.scalars(
            select(VisualNodeOutput).where(
                VisualNodeOutput.node_id.in_([generated["id"], unused["id"]])
            )
        )
        for row in rows:
            row.source = "generated"
        await session.commit()
    result = await duplicate(client, root)
    assert result["copy_scope"] == "design-v1"
    assert result["warnings"][0]["code"] == "design_bindings_follow_nodes"
    copied = PROJECTS + "/" + result["project"]["id"]
    copied_canvas = (await client.get(copied + "/canvas")).json()
    a, b, c, d = copied_canvas["nodes"]
    assert a["asset_id"] and a["asset_id"] != material["asset_id"]
    assert b["asset_id"] is c["asset_id"] is d["asset_id"] is None
    assert all(node["approved"] is False for node in copied_canvas["nodes"])
    draft = d["generation_draft"]
    assert draft["prompt"] == "新版提示词"
    assert draft["reference_asset_ids"][0] != generated["asset_id"]
    assert b["generation_draft"]["reference_asset_ids"] == [a["asset_id"]]
    assert draft["prompt_versions"][1]["references"]["reference_asset_ids"] == [a["asset_id"]]
    assert copied_canvas["edges"][0]["binding"] == "final"
    historical = draft["prompt_versions"][1]["references"]["incoming_edges"][0]
    assert historical["binding"] == "final" and historical["output_id"] is None
    assert historical["source_node_id"] == b["id"]
    for node in [b, c, d]:
        assert (await client.get(copied + "/nodes/" + node["id"] + "/outputs")).json()[
            "items"
        ] == []
    files = (await client.get("/v1/files", params={"project_id": result["project"]["id"]})).json()[
        "items"
    ]
    assert len(files) == 2  # blue input + green used as a reference; never red result.
    assert set(draft["reference_asset_ids"]).issubset({item["id"] for item in files})
    assert (await client.get(root + "/canvas")).json() == saved.json()
    # Export/import remains a complete snapshot with real generated history.
    exported = await client.get(root + "/snapshot")
    assert exported.is_success, exported.text
    imported = await client.post(
        PROJECTS + "/snapshot-imports",
        files={"file": ("full.zip", exported.content, "application/zip")},
    )
    assert imported.is_success, imported.text
    full = (await client.get(PROJECTS + "/" + imported.json()["project"]["id"] + "/canvas")).json()
    assert full["nodes"][1]["asset_id"] and full["nodes"][2]["asset_id"]


@pytest.mark.parametrize("ended", [None, "revoked", "permission"])
async def test_copy_continues_expired_context_only_for_live_authorized_session(
    paired_application, monkeypatch, ended
):
    app, clients, _, authority = paired_application
    client = clients[0]
    root = await project(client)
    await upload_node(client, root, "blue", 0)
    access = app.state.owner_access
    original = SnapshotExports.export

    async def after_expiry(exporter, project_id):
        exported = await original(exporter, project_id)
        if ended is None:
            # Exercise the real 20-second expiry and the five-second profile
            # cache boundary, rather than merely stubbing authorization.
            await asyncio.sleep(23)
            return exported
        actor = access.verify(exporter.assertion, "visual", "POST", exporter.source, durable=True)
        expired = issue_context(
            actor,
            service="visual",
            method="POST",
            path=exporter.source,
            private_key=access.private_key,
            key_id="owner-v1",
            now=int(time.time()) - 30,
        )
        exporter.request.state.service_assertion = expired
        if ended == "revoked":
            authority.tokens.pop("alpha-token")
        elif ended == "permission":
            from dataclasses import replace

            original_actor = access.actor_for
            monkeypatch.setattr(
                access,
                "actor_for",
                lambda *args, **kwargs: replace(
                    original_actor(*args, **kwargs), scopes=("studio:read", "studio:private_read")
                ),
            )
        return exported

    monkeypatch.setattr(SnapshotExports, "export", after_expiry)
    response = await client.post(root + "/copies", json={"request_id": str(uuid4())})
    if ended is None:
        assert response.is_success, response.text
        assert response.json()["copy_scope"] == "design-v1"
    else:
        assert response.status_code in {401, 403}, response.text


async def test_old_uncommitted_full_archive_is_reprepared_as_design(application, monkeypatch):
    app, client, _ = application
    root = await project(client, "旧失败请求")
    from fpl_visual.workshop.project_copies import copy_path

    state = app.state.components["visual"].state
    access = app.state.owner_access
    owner = access.session(client.cookies.get(access.cookie)).user_id
    request_id = str(uuid4())
    async with state.database.sessions(info={"owner_user_id": owner}) as session:
        session.add(
            VisualProjectCopy(
                owner_user_id=owner,
                request_id=request_id,
                source_project_id=root.split("/")[-1],
                batch_id=uuid4().hex,
                copy_scope="full",
            )
        )
        await session.commit()
    path = copy_path(state, owner, request_id)
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_bytes(b"old full copy must not be reused")
    result = await duplicate(client, root, request_id)
    assert result["copy_scope"] == "design-v1"
    assert not path.exists()
    assert await duplicate(client, root, request_id) == result


def test_design_keeps_review_rules_but_removes_runs_evidence_and_repairs():
    payload = {
        "project": {"status": "completed"},
        "canvas": {"nodes": [], "edges": []},
        "outputs": [],
        "acceptance": {
            "draft": {"criteria": [{"reference_asset_ids": ["reference"]}]},
            "versions": [],
            "runs": [{"evidence": [{"asset_id": "result"}]}],
            "repairs": [{"text": "old"}],
        },
    }
    original = deepcopy(payload)
    used = design_snapshot(payload)
    assert used == {"reference"}
    assert payload["acceptance"]["draft"] == original["acceptance"]["draft"]
    assert payload["acceptance"]["runs"] == payload["acceptance"]["repairs"] == []
    assert payload["project"]["status"] == "draft"


async def test_expired_copy_context_still_cannot_enter_public_service(application):
    app, client, _ = application
    root = await project(client)
    access = app.state.owner_access
    actor = access.session(client.cookies.get(access.cookie))
    path = root + "/copies"
    expired = issue_context(
        actor,
        service="visual",
        method="POST",
        path=path,
        private_key=access.private_key,
        key_id="owner-v1",
        now=int(time.time()) - 30,
    )
    async with httpx.AsyncClient(
        transport=httpx.ASGITransport(app=app.state.components["visual"]),
        base_url="http://visual:8080",
    ) as direct:
        response = await direct.post(
            path, headers={"X-Fpl-Context": expired}, json={"request_id": str(uuid4())}
        )
    assert response.status_code == 401
