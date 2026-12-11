"""Authenticated management against separate Visual and Assets databases."""

from uuid import uuid4

import pytest
from test_project_deletion import CARDS, create_card, upload
from test_project_settings import link, project, setting


async def archive(client, cards, archived=True):
    response = await client.post(
        CARDS + "/archive",
        json={
            "expected_revisions": {card["id"]: card["revision"] for card in cards},
            "archived": archived,
        },
    )
    assert response.is_success, response.text
    return response.json()


async def preview(client, cards):
    response = await client.post(
        CARDS + "/deletion-impact", json={"card_ids": [card["id"] for card in cards]}
    )
    assert response.is_success, response.text
    return response.json()


async def remove(client, cards, impact, **extra):
    body = {
        "request_id": str(uuid4()),
        "card_ids": [card["id"] for card in cards],
        "preview_card_ids": [item["card"]["id"] for item in impact["cards"] if item["in_scope"]],
        "confirmation": impact["confirmation"],
        "main_card_replacements": {},
        "delete_files": False,
        "file_revisions": {file["id"]: file["revision"] for file in impact["files"]},
        **extra,
    }
    return await client.post(CARDS + "/deletions", json=body), body


@pytest.mark.parametrize("kind", ["character", "scene", "prop"])
async def test_archive_restore_and_delete_keeps_files_by_default(application, kind):
    _, client, _ = application
    asset, content = await upload(client)
    card = await create_card(client, asset, kind=kind)
    p = await preview(client, [card])
    assert p["cards"][0]["blocked_reason"] == "请先归档卡片"
    assert (await remove(client, [card], p))[0].status_code == 409
    card = (await archive(client, [card]))[0]
    restored = (await archive(client, [card], False))[0]
    assert not restored["archived"]
    card = (await archive(client, [restored]))[0]
    p = await preview(client, [card])
    assert not p["files_error"], p
    response, body = await remove(client, [card], p)
    assert response.is_success, response.text
    assert response.json()["files"] == []
    assert (await client.get(CARDS + "/" + card["id"])).status_code == 404
    assert (await client.get(f"/v1/files/{asset['id']}/content")).content == content
    assert (await client.post(CARDS + "/deletions", json=body)).json() == response.json()


async def test_batch_archive_is_atomic_and_needs_no_media_revalidation(application):
    _, client, _ = application
    asset, _ = await upload(client)
    a, b = [await create_card(client, asset, title=str(index)) for index in range(2)]
    changed = (await archive(client, [a]))[0]
    response = await client.post(
        CARDS + "/archive",
        json={
            "expected_revisions": {a["id"]: a["revision"], b["id"]: b["revision"]},
            "archived": True,
        },
    )
    assert response.status_code == 409
    assert not (await client.get(CARDS + "/" + b["id"])).json()["archived"]
    assert (
        await client.delete(
            f"/v1/files/{asset['id']}", params={"expected_revision": asset["revision"]}
        )
    ).is_success
    assert (await archive(client, [changed], False))[0]["archived"] is False


async def test_project_use_and_concurrent_new_reference_block_delete(application):
    _, client, _ = application
    root = await project(client)
    asset, _ = await upload(client)
    card = (await archive(client, [await create_card(client, asset)]))[0]
    stale = await preview(client, [card])
    card = (await archive(client, [card], False))[0]
    subject = await setting(client, root)
    assert (await link(client, root, subject, card)).is_success
    card = (await archive(client, [card]))[0]
    assert (await remove(client, [card], stale))[0].status_code == 409
    fresh = await preview(client, [card])
    uses = fresh["cards"][0]["uses"]
    assert any("项目设定" in use["location"] for use in uses)
    assert any("工作台" in use["location"] for use in uses)
    assert (await remove(client, [card], fresh))[0].status_code == 409


async def test_successor_preserves_identity_and_shared_file(application):
    _, client, _ = application
    old, _ = await upload(client)
    new, new_bytes = await upload(client, color="red")
    main = await create_card(client, old)
    a = await create_card(
        client, new, title="接任", parent_id=main["id"], parent_asset_id=old["id"]
    )
    b = await create_card(
        client, new, title="保留变体", parent_id=main["id"], parent_asset_id=old["id"]
    )
    main = (await archive(client, [main]))[0]
    p = await preview(client, [main])
    assert (await remove(client, [main], p))[0].status_code == 409
    response, _ = await remove(
        client, [main], p, main_card_replacements={main["id"]: a["id"]}, delete_files=True
    )
    assert response.is_success, response.text
    assert len(response.json()["changed_cards"]) == 2
    assert (await client.get(CARDS + "/" + a["id"])).json()["parent_id"] is None
    assert (await client.get(CARDS + "/" + b["id"])).json()["parent_id"] == a["id"]
    assert (await client.get(f"/v1/files/{old['id']}/content")).status_code == 404
    assert (await client.get(f"/v1/files/{new['id']}/content")).content == new_bytes


async def test_optional_cleanup_retains_shared_files(application):
    app, client, _ = application
    shared, content = await upload(client)
    unused, _ = await upload(client, color="red")
    await create_card(client, shared)
    card = await create_card(client, unused, candidate_asset_ids=[shared["id"], unused["id"]])
    card = (await archive(client, [card]))[0]
    p = await preview(client, [card])
    response, _ = await remove(client, [card], p, delete_files=True)
    assert response.is_success, response.text
    files = {file["id"]: file for file in response.json()["files"]}
    assert files[unused["id"]]["status"] == "deleted", response.text
    assert files[shared["id"]]["status"] == "skipped"
    await app.state.components["assets"].state.file_cleanup.run_once()
    assert (await client.get(f"/v1/files/{unused['id']}/content")).status_code == 404
    assert (await client.get(f"/v1/files/{shared['id']}/content")).content == content


async def test_lost_ack_is_resumable_and_fences_stale_writers(application, monkeypatch):
    from fpl_visual.runtime.project_errors import ProjectResourceError
    from fpl_visual.workshop.card_management import CardManagement

    _, client, _ = application
    asset, _ = await upload(client)
    card = (await archive(client, [await create_card(client, asset)]))[0]
    p = await preview(client, [card])
    original = CardManagement.asset_action

    async def lost(self, action, files):
        if action == "delete":
            response = await client.post(
                CARDS,
                json={"kind": "character", "title": "并发关联", "adopted_asset_id": asset["id"]},
            )
            assert response.status_code == 409, response.text
            await original(self, action, files)
            raise ProjectResourceError("ack lost", "unavailable", 503)
        return await original(self, action, files)

    monkeypatch.setattr(CardManagement, "asset_action", lost)
    response, body = await remove(client, [card], p, delete_files=True)
    assert response.is_success, response.text
    assert response.json()["files"][0]["status"] == "pending"
    assert (await client.get(CARDS + "/cleanups")).json()[0]["request_id"] == body["request_id"]
    assert (await client.post(CARDS + "/deletions", json=body)).is_success
    monkeypatch.setattr(CardManagement, "asset_action", original)
    retry = await client.post(CARDS + "/cleanups/" + body["request_id"] + "/retry")
    assert retry.is_success, retry.text
    assert retry.json()["files"][0]["status"] == "deleted"
    assert (await client.get(CARDS + "/cleanups")).json() == []


async def test_foreign_account_cannot_read_cleanup(paired_clients):
    client, foreign = paired_clients
    asset, _ = await upload(client)
    card = (await archive(client, [await create_card(client, asset)]))[0]
    p = await preview(client, [card])
    assert (
        await foreign.post(CARDS + "/deletion-impact", json={"card_ids": [card["id"]]})
    ).status_code == 404
    response, _ = await remove(client, [card], p)
    request_id = response.json()["request_id"]
    assert (await foreign.get(CARDS + "/cleanups/" + request_id)).status_code == 404
    assert (await foreign.post(CARDS + "/cleanups/" + request_id + "/retry")).status_code == 404


@pytest.mark.parametrize("surface", ["prop_bindings", "character_bindings"])
async def test_legacy_script_maps_are_references(application, surface):
    from fpl_visual.workshop.storage.models import VisualScript

    app, client, _ = application
    root = await project(client)
    asset, _ = await upload(client)
    card = (await archive(client, [await create_card(client, asset)]))[0]
    async with app.state.components["visual"].state.database.sessions(
        info={"allow_system_reads": True}
    ) as session:
        session.add(
            VisualScript(
                project_id=root.rsplit("/", 1)[-1],
                episodes=[{surface: {"旧名称": card["id"]}}],
                revision=1,
            )
        )
        await session.commit()
    p = await preview(client, [card])
    assert p["cards"][0]["uses"]
    assert (await remove(client, [card], p))[0].status_code == 409


async def test_running_candidate_tasks_block_deletion_and_history_protects_files(application):
    from fpl_visual.workshop.storage.models import VisualAssetCard, VisualGenerationTask

    app, client, _ = application
    root = await project(client)
    asset, content = await upload(client)
    card = (await archive(client, [await create_card(client, asset)]))[0]
    state = app.state.components["visual"].state
    async with state.database.sessions(info={"allow_system_reads": True}) as session:
        row = await session.get(VisualAssetCard, card["id"])
        session.info["owner_user_id"] = row.owner_user_id
        task = VisualGenerationTask(
            owner_user_id=row.owner_user_id,
            project_id=root.rsplit("/", 1)[-1],
            provider_kind="fixture",
            generation_kind="image",
            provider_name="fixture",
            model_slug="fixture",
            status="queued",
            result_asset_id=asset["id"],
        )
        session.add(task)
        await session.flush()
        row.data = {**row.data, "candidate_task_ids": [task.id]}
        row.revision += 1
        task_id = task.id
        await session.commit()
    p = await preview(client, [card])
    assert "任务尚未结束" in p["cards"][0]["blocked_reason"]
    assert (await remove(client, [card], p))[0].status_code == 409
    async with state.database.sessions(info={"allow_system_reads": True}) as session:
        task = await session.get(VisualGenerationTask, task_id)
        session.info["owner_user_id"] = task.owner_user_id
        task.status = "completed"
        await session.commit()
    p = await preview(client, [card])
    response, _ = await remove(client, [card], p, delete_files=True)
    assert response.is_success, response.text
    assert response.json()["files"][0]["status"] == "skipped"
    assert (await client.get(f"/v1/files/{asset['id']}/content")).content == content


async def test_asset_version_changed_after_preview_is_kept(application):
    _, client, _ = application
    asset, _ = await upload(client)
    card = (await archive(client, [await create_card(client, asset)]))[0]
    p = await preview(client, [card])
    renamed = await client.patch(
        f"/v1/files/{asset['id']}",
        json={"display_name": "已改名", "expected_revision": asset["revision"]},
    )
    assert renamed.is_success, renamed.text
    response, _ = await remove(client, [card], p, delete_files=True)
    assert response.is_success, response.text
    assert response.json()["files"][0]["status"] == "skipped"
    assert response.json()["files"][0]["reason"] == "文件版本已变化"
    assert (await client.get(f"/v1/files/{asset['id']}/content")).is_success


async def test_two_tabs_serialize_the_file_outcome_before_releasing_a_fence(
    application, monkeypatch
):
    import asyncio

    from fpl_visual.runtime.project_errors import ProjectResourceError
    from fpl_visual.workshop.card_management import CardManagement

    _, client, _ = application
    asset, _ = await upload(client)
    card = (await archive(client, [await create_card(client, asset)]))[0]
    p = await preview(client, [card])
    original = CardManagement.asset_action

    async def unavailable(self, action, files):
        if action == "delete":
            raise ProjectResourceError("offline", "unavailable", 503)
        return await original(self, action, files)

    monkeypatch.setattr(CardManagement, "asset_action", unavailable)
    response, body = await remove(client, [card], p, delete_files=True)
    assert response.json()["files"][0]["status"] == "pending"
    calls = 0

    async def once(self, action, files):
        nonlocal calls
        if action == "delete" and files:
            calls += 1
            await asyncio.sleep(0.02)
        return await original(self, action, files)

    monkeypatch.setattr(CardManagement, "asset_action", once)
    path = CARDS + "/cleanups/" + body["request_id"] + "/retry"
    responses = await asyncio.gather(client.post(path), client.post(path))
    assert all(response.is_success for response in responses), [
        response.text for response in responses
    ]
    assert calls == 1
    assert all(response.json()["files"][0]["status"] == "deleted" for response in responses)


async def test_negative_file_version_cannot_bypass_cleanup_cas(application):
    _, client, _ = application
    asset, _ = await upload(client)
    card = (await archive(client, [await create_card(client, asset)]))[0]
    p = await preview(client, [card])
    response, _ = await remove(
        client, [card], p, delete_files=True, file_revisions={asset["id"]: -1}
    )
    assert response.status_code == 422
    assert (await client.get(CARDS + "/" + card["id"])).is_success
