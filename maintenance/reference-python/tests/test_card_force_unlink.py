"""Forced deletion detaches live references atomically without rewriting history."""

from copy import deepcopy
from uuid import uuid4

import pytest
from fpl_visual.workshop.creation_links.models import VisualCreationLinks
from fpl_visual.workshop.outputs.models import VisualNodeOutput
from fpl_visual.workshop.schemas.workshop import VisualCanvasVideoGenerationDraft
from fpl_visual.workshop.storage.models import (
    VisualAssetCard,
    VisualCanvasDocument,
    VisualGenerationTask,
    VisualPrevisScene,
    VisualScript,
)
from fpl_visual.workshop.storyboard.models import VisualStoryboard
from sqlalchemy import select
from test_card_management import archive, remove
from test_project_deletion import CARDS, create_card, upload
from test_project_settings import link, project, setting


async def preview(client, cards, force=True):
    response = await client.post(
        CARDS + "/deletion-impact",
        json={"card_ids": [card["id"] for card in cards], "force_unlink": force},
    )
    assert response.is_success, response.text
    return response.json()


@pytest.mark.parametrize("kind", ["character", "scene", "prop"])
async def test_force_unlinks_settings_and_workbench_preserving_project_text(application, kind):
    _, client, _ = application
    root = await project(client)
    asset, content = await upload(client, root)
    card = await create_card(client, asset, kind=kind)
    subject = await setting(client, root, kind=kind)
    assert (await link(client, root, subject, card)).is_success
    card = (await archive(client, [card]))[0]
    normal = await preview(client, [card], False)
    assert normal["cards"][0]["can_force_unlink"]
    assert normal["cards"][0]["blocked_reason"]
    impact = await preview(client, [card])
    assert not impact["cards"][0]["blocked_reason"]
    before = (await client.get(root + "/settings")).json()[0]
    response, body = await remove(client, [card], impact, force_unlink=True)
    assert response.is_success, response.text
    assert response.json()["pending_reference_updates"] == 0
    assert len(response.json()["detached_documents"]) == 2
    after = (await client.get(root + "/settings")).json()[0]
    assert after["card_id"] is None
    assert (
        after["id"] == before["id"]
        and after["title"] == before["title"]
        and after["design"] == before["design"]
    )
    canvas = (await client.get(root + "/canvas")).json()
    assert card["id"] not in canvas["project_card_ids"]
    # The advanced canvas must still support normal CAS/retention saves.
    saved = await client.put(
        root + "/canvas",
        json={
            **{
                key: canvas[key]
                for key in ("nodes", "edges", "categories", "groups", "project_card_ids")
            },
            "expected_revision": canvas["revision"],
        },
    )
    assert saved.is_success, saved.text
    assert (await client.get(f"/v1/files/{asset['id']}/content")).content == content
    assert (await client.post(CARDS + "/deletions", json=body)).json() == response.json()


async def seed_all_surfaces(application):
    app, client, _ = application
    root = await project(client)
    asset, content = await upload(client, root)
    card = await create_card(client, asset)
    subject = await setting(client, root)
    assert (await link(client, root, subject, card)).is_success
    card = (await archive(client, [card]))[0]
    identity = root.rsplit("/", 1)[-1]
    ref = {
        "card_id": card["id"],
        "card_revision": card["revision"],
        "asset_id": asset["id"],
        "title": card["title"],
    }
    draft = VisualCanvasVideoGenerationDraft(
        reference_asset_ids=[asset["id"]], design_references=[ref]
    ).model_dump(mode="json")
    draft["prompt_versions"][0]["references"] = {"design_references": [ref]}
    nodes = [
        dict(
            id="image",
            kind="image",
            title="保留图片",
            position={"x": 0, "y": 0},
            asset_id=asset["id"],
            design_card_id=card["id"],
            design_card_revision=card["revision"],
        ),
        dict(
            id="video",
            kind="video",
            title="保留视频节点",
            position={"x": 100, "y": 0},
            generation_draft=draft,
        ),
    ]
    episodes = [
        {
            "id": str(uuid4()),
            "title": "第一集",
            "scenes": [
                {
                    "id": str(uuid4()),
                    "title": "场景",
                    "character_card_ids": [card["id"]],
                    "character_bindings": {"角色": card["id"]},
                    "props": "正文保留",
                    "shots": [
                        {
                            "id": str(uuid4()),
                            "title": "镜头",
                            "blocks": [
                                {
                                    "id": str(uuid4()),
                                    "kind": "dialogue",
                                    "text": f"原正文包含 {card['id']}",
                                    "speaker_name": "角色",
                                    "speaker_card_id": card["id"],
                                    "speaker_setting_id": subject["id"],
                                    "mentions": [],
                                }
                            ],
                        }
                    ],
                }
            ],
        }
    ]
    stage_id = str(uuid4())
    async with app.state.components["visual"].state.database.sessions(
        info={"allow_system_reads": True}
    ) as session:
        canvas = await session.get(VisualCanvasDocument, identity)
        canvas.nodes = nodes
        canvas.revision += 1
        session.add(VisualScript(project_id=identity, episodes=episodes, revision=5))
        session.add(
            VisualStoryboard(
                project_id=identity,
                shots=[
                    {
                        "id": str(uuid4()),
                        "title": "保留分镜",
                        "card_ids": [card["id"]],
                        "dialogue": "保留对白",
                    }
                ],
                revision=3,
            )
        )
        session.add(
            VisualPrevisScene(
                id=stage_id,
                project_id=identity,
                title="保留3D场景",
                format_version=1,
                document={"objects": [{"id": "obj", "card_id": card["id"], "position": [1, 2, 3]}]},
                revision=2,
            )
        )
        session.add(
            VisualCreationLinks(
                project_id=identity,
                scenes=[],
                objects=[{"card_id": card["id"], "previs_scene_id": stage_id, "object_id": "obj"}],
                revision=7,
            )
        )
        session.add(
            VisualNodeOutput(
                project_id=identity,
                node_id="image",
                version=1,
                kind="image",
                asset_id=asset["id"],
                source="legacy",
                source_key="history",
                input_revision={"references": {"design_references": [ref]}},
            )
        )
        await session.commit()
    return root, card, asset, content, nodes, episodes, stage_id, ref


async def test_all_live_surfaces_detach_once_and_history_remains_immutable(application):
    root, card, asset, content, nodes, episodes, stage_id, ref = await seed_all_surfaces(
        application
    )
    app, client, _ = application
    impact = await preview(client, [card])
    response, _ = await remove(client, [card], impact, force_unlink=True, delete_files=True)
    assert response.is_success, response.text
    result = response.json()
    assert result["pending_reference_updates"] == 0
    assert len(result["detached_documents"]) == 6
    identity = root.rsplit("/", 1)[-1]
    async with app.state.components["visual"].state.database.sessions(
        info={"allow_system_reads": True}
    ) as session:
        canvas = await session.get(VisualCanvasDocument, identity)
        assert len(canvas.nodes) == 2 and canvas.nodes[0]["asset_id"] == asset["id"]
        assert (
            canvas.nodes[0]["design_card_id"] is None
            and canvas.nodes[0]["design_card_revision"] is None
        )
        assert canvas.nodes[1]["generation_draft"]["design_references"] == []
        assert (
            canvas.nodes[1]["generation_draft"]["prompt_versions"][0]["references"][
                "design_references"
            ]
            == []
        )
        script = await session.get(VisualScript, identity)
        scene = script.episodes[0]["scenes"][0]
        assert (
            script.revision == 6
            and scene["character_card_ids"] == []
            and scene["character_bindings"] == {}
        )
        block = scene["shots"][0]["blocks"][0]
        assert block["speaker_card_id"] is None and block["speaker_setting_id"] is not None
        assert block["text"] == episodes[0]["scenes"][0]["shots"][0]["blocks"][0]["text"]
        storyboard = await session.get(VisualStoryboard, identity)
        assert (
            storyboard.revision == 4
            and storyboard.shots[0]["card_ids"] == []
            and storyboard.shots[0]["dialogue"] == "保留对白"
        )
        stage = await session.get(VisualPrevisScene, stage_id)
        assert stage.revision == 3 and stage.document["objects"][0]["position"] == [1, 2, 3]
        assert stage.document["objects"][0]["card_id"] is None
        bindings = await session.get(VisualCreationLinks, identity)
        assert bindings.revision == 8 and bindings.objects == []
        output = await session.scalar(
            select(VisualNodeOutput).where(VisualNodeOutput.project_id == identity)
        )
        assert output.input_revision["references"]["design_references"] == [ref]
    assert result["files"][0]["status"] == "skipped"
    assert (await client.get(f"/v1/files/{asset['id']}/content")).content == content
    # Restoring a frozen input to a new mutable draft cannot revive a deleted card.
    canvas = (await client.get(root + "/canvas")).json()
    body = {
        key: deepcopy(canvas[key])
        for key in ("nodes", "edges", "categories", "groups", "project_card_ids")
    }
    body["nodes"][1]["generation_draft"]["design_references"] = [ref]
    body["nodes"][1]["generation_draft"]["prompt_versions"][0]["references"][
        "design_references"
    ] = [ref]
    saved = await client.put(
        root + "/canvas", json={**body, "expected_revision": canvas["revision"]}
    )
    assert saved.is_success, saved.text
    assert saved.json()["nodes"][1]["generation_draft"]["design_references"] == []


async def test_changed_document_rejects_preview_even_if_reference_positions_match(application):
    root, card, *_ = await seed_all_surfaces(application)
    app, client, _ = application
    impact = await preview(client, [card])
    async with app.state.components["visual"].state.database.sessions(
        info={"allow_system_reads": True}
    ) as session:
        script = await session.get(VisualScript, root.rsplit("/", 1)[-1])
        script.revision += 1
        await session.commit()
    response, _ = await remove(client, [card], impact, force_unlink=True)
    assert response.status_code == 409
    assert (await client.get(CARDS + "/" + card["id"])).is_success


async def test_lost_reference_delivery_can_resume_without_repeating_detachment(
    application, monkeypatch
):
    root, card, *_ = await seed_all_surfaces(application)
    app, client, _ = application
    state = app.state.components["visual"].state
    impact = await preview(client, [card])
    original = state.reference_delivery.deliver
    from fpl_visual.runtime.http.capability_client import CapabilityUnavailable
    from fpl_visual.workshop.storage.service_models import VisualCanvasReferenceMutation

    async def lose(owner, request_id):
        async with state.database.sessions(info={"owner_user_id": owner}) as session:
            receipt = await session.get(VisualCanvasReferenceMutation, (owner, request_id))
            force = (
                receipt.change.get("request_id") == request_id
                and receipt.change.get("expected_resource_revision")
                == impact["detached_documents"][0]["revision"] - 1
            )
        if force:
            raise CapabilityUnavailable("lost cleanup delivery")
        return await original(owner, request_id)

    monkeypatch.setattr(state.reference_delivery, "deliver", lose)
    response, body = await remove(client, [card], impact, force_unlink=True)
    assert response.is_success, response.text
    assert response.json()["pending_reference_updates"] == 1
    assert (await client.get(CARDS + "/cleanups")).json()[0]["pending_reference_updates"] == 1
    assert (await client.post(CARDS + "/deletions", json=body)).json()[
        "pending_reference_updates"
    ] == 1
    revision = (await client.get(root + "/canvas")).json()["revision"]
    monkeypatch.setattr(state.reference_delivery, "deliver", original)
    retry = await client.post(CARDS + "/cleanups/" + body["request_id"] + "/retry")
    assert retry.is_success, retry.text
    assert retry.json()["pending_reference_updates"] == 0
    assert (await client.get(root + "/canvas")).json()["revision"] == revision
    assert (await client.get(CARDS + "/cleanups")).json() == []


async def test_conflict_after_preparing_rolls_back_detachment_and_aborts_all_intents(
    application, monkeypatch
):
    from fpl_visual.workshop.card_management import CardManagement
    from fpl_visual.workshop.storage.service_models import VisualCanvasReferenceMutation

    root, card, *_ = await seed_all_surfaces(application)
    app, client, _ = application
    state = app.state.components["visual"].state
    impact = await preview(client, [card])
    original = CardManagement.prepare_unlinks

    async def prepare_then_edit(self, changes):
        prepared = await original(self, changes)
        async with state.database.sessions(info={"allow_system_reads": True}) as session:
            script = await session.get(VisualScript, root.rsplit("/", 1)[-1])
            script.revision += 1
            await session.commit()
        return prepared

    monkeypatch.setattr(CardManagement, "prepare_unlinks", prepare_then_edit)
    response, _ = await remove(client, [card], impact, force_unlink=True)
    assert response.status_code == 409, response.text
    assert (await client.get(CARDS + "/" + card["id"])).is_success
    canvas = (await client.get(root + "/canvas")).json()
    assert card["id"] in canvas["project_card_ids"]
    assert canvas["nodes"][0]["design_card_id"] == card["id"]
    async with state.database.sessions(info={"allow_system_reads": True}) as session:
        receipts = list(await session.scalars(select(VisualCanvasReferenceMutation)))
        assert any(row.state == "abort" for row in receipts)
    monkeypatch.setattr(CardManagement, "prepare_unlinks", original)
    fresh = await preview(client, [card])
    assert (await remove(client, [card], fresh, force_unlink=True))[0].is_success


async def test_force_cannot_bypass_active_project_tasks(application):
    app, client, _ = application
    root = await project(client)
    asset, _ = await upload(client, root)
    card = await create_card(client, asset)
    subject = await setting(client, root)
    assert (await link(client, root, subject, card)).is_success
    card = (await archive(client, [card]))[0]
    async with app.state.components["visual"].state.database.sessions(
        info={"allow_system_reads": True}
    ) as session:
        row = await session.get(VisualAssetCard, card["id"])
        session.info["owner_user_id"] = row.owner_user_id
        session.add(
            VisualGenerationTask(
                owner_user_id=row.owner_user_id,
                project_id=root.rsplit("/", 1)[-1],
                provider_kind="fixture",
                generation_kind="image",
                provider_name="fixture",
                model_slug="fixture",
                status="queued",
            )
        )
        await session.commit()
    impact = await preview(client, [card])
    assert "运行中的生成任务" in impact["cards"][0]["blocked_reason"]
    assert not impact["cards"][0]["can_force_unlink"]
    response, _ = await remove(client, [card], impact, force_unlink=True)
    assert response.status_code == 409


async def test_ordinary_delete_receipt_keeps_legacy_fingerprint_and_defaults(application):
    import hashlib
    import json

    from fpl_visual.workshop.storage.card_cleanup import VisualCardCleanup

    app, client, _ = application
    asset, _ = await upload(client)
    card = (await archive(client, [await create_card(client, asset)]))[0]
    impact = await preview(client, [card], False)
    response, body = await remove(client, [card], impact)
    assert response.is_success
    expected = hashlib.sha256(
        json.dumps(body, sort_keys=True, ensure_ascii=False).encode()
    ).hexdigest()
    async with app.state.components["visual"].state.database.sessions(
        info={"allow_system_reads": True}
    ) as session:
        row = await session.scalar(
            select(VisualCardCleanup).where(VisualCardCleanup.request_id == body["request_id"])
        )
        assert row.fingerprint == expected
        assert row.reference_request_ids == row.detached_documents == []
    replay = await client.post(CARDS + "/deletions", json={**body, "force_unlink": False})
    assert replay.is_success and replay.json() == response.json()


async def test_force_removes_only_selected_cards_across_projects(application, paired_clients):
    app, client, _ = application
    root, other = await project(client), await project(client, "另一项目")
    asset, _ = await upload(client)
    chosen, kept = (
        await create_card(client, asset, title="删除卡"),
        await create_card(client, asset, title="保留卡"),
    )
    for scope in (root, other):
        for card in (chosen, kept):
            subject = await setting(client, scope, title=card["title"])
            assert (await link(client, scope, subject, card)).is_success
    chosen = (await archive(client, [chosen]))[0]
    impact = await preview(client, [chosen])
    foreign = paired_clients[1]
    response, body = await remove(foreign, [chosen], impact, force_unlink=True)
    assert response.status_code == 404
    response, _ = await remove(client, [chosen], impact, force_unlink=True)
    assert response.is_success, response.text
    assert len({doc["project_id"] for doc in response.json()["detached_documents"]}) == 2
    for scope in (root, other):
        canvas = (await client.get(scope + "/canvas")).json()
        assert canvas["project_card_ids"] == [kept["id"]]
        definitions = (await client.get(scope + "/settings")).json()
        assert [item["card_id"] for item in definitions if item["title"] == "保留卡"] == [
            kept["id"]
        ]
