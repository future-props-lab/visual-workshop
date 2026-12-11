"""Delete through authenticated APIs, inspecting real card rows and original bytes."""

from io import BytesIO
from uuid import uuid4

import pytest
from PIL import Image
from test_project_settings import project, setting, link

pytestmark = pytest.mark.twp("project-deletion.persistence")

CARDS = "/v1/visual-workshop/asset-cards"


async def upload(client, root=None, color="blue"):
    stream = BytesIO()
    Image.new("RGB", (8, 8), color).save(stream, format="PNG")
    response = await client.post("/v1/files",
        data={"project_id": root.rsplit("/", 1)[-1]} if root else {},
        files={"upload": ("reference.png", stream.getvalue(), "image/png")})
    assert response.is_success, response.text
    return response.json(), stream.getvalue()


async def create_card(client, asset, **extra):
    response = await client.post(CARDS, json={"kind": "character", "title": "设定卡",
        "adopted_asset_id": asset["id"], **extra})
    assert response.is_success, response.text
    return response.json()


async def preview(client, root):
    response = await client.get(root + "/deletion-impact")
    assert response.is_success, response.text
    return response.json()


async def remove(client, root, impact, deleting=(), replacements=None):
    return await client.request("DELETE", root,
        params={"expected_revision": impact["project_revision"]},
        json={"confirmation": impact["confirmation"], "delete_card_ids": list(deleting),
              "main_card_replacements": replacements or {}})


@pytest.mark.parametrize("delete_count", [0, 1, 2])
async def test_card_choices_preserve_stable_originals_and_delete_only_selected(application, delete_count):
    app, client, _ = application
    root = await project(client)
    asset, content = await upload(client, root)
    unused, _ = await upload(client, root, "red")
    cards = [await create_card(client, asset, title=f"卡片{i}") for i in range(2)]
    legacy = await client.delete(root, params={"expected_revision": 0})
    assert legacy.status_code == 409 and "visual_card_media_in_use" in legacy.text
    impact = await preview(client, root)
    assert len(impact["cards"]) == 2
    assert all(item["originals"][0]["available"] for item in impact["cards"])
    response = await remove(client, root, impact, [card["id"] for card in cards[:delete_count]])
    assert response.is_success, response.text
    assert (await client.get(root)).status_code == 404
    for index, card in enumerate(cards):
        response = await client.get(CARDS + "/" + card["id"])
        if index < delete_count:
            assert response.status_code == 404
        else:
            assert response.json()["media_projects"] == {asset["id"]: None}
            assert response.json()["revision"] == card["revision"] + 1
    response = await client.get(f'/v1/files/{asset["id"]}/content')
    assert response.status_code == (404 if delete_count == 2 else 200)
    if delete_count != 2:
        assert response.content == content
        files = (await client.get("/v1/files", params={"scope": "library"})).json()["items"]
        assert len([item for item in files if item["id"] == asset["id"]]) == 1
    assert (await client.get(f'/v1/files/{unused["id"]}/content')).status_code == 404
    await app.state.components["assets"].state.file_cleanup.run_once()
    if delete_count != 2:
        assert (await client.get(f'/v1/files/{asset["id"]}/content')).content == content


async def test_other_project_card_is_protected_and_new_reference_invalidates_preview(application):
    _, client, _ = application
    root, other = await project(client), await project(client, "引用项目")
    asset, _ = await upload(client, root)
    card = await create_card(client, asset)
    stale = await preview(client, root)
    subject = await setting(client, other)
    assert (await link(client, other, subject, card)).is_success
    assert (await remove(client, root, stale, [card["id"]])).status_code == 409
    fresh = await preview(client, root)
    assert fresh["cards"][0]["used_by"][0]["title"] == "引用项目"
    assert (await remove(client, root, fresh, [card["id"]])).status_code == 409
    assert (await remove(client, root, fresh)).is_success
    assert (await client.get(other + "/settings")).json()[0]["card_id"] == card["id"]


async def test_main_card_successor_reparents_preserved_variants_including_context(application):
    _, client, _ = application
    root = await project(client)
    asset, _ = await upload(client, root)
    library_asset, library_bytes = await upload(client)
    main = await create_card(client, asset, title="旧主卡")
    first = await create_card(client, library_asset, title="新主卡",
        parent_id=main["id"], parent_asset_id=asset["id"])
    second = await create_card(client, library_asset, title="保留变体",
        parent_id=main["id"], parent_asset_id=asset["id"])
    impact = await preview(client, root)
    assert (await remove(client, root, impact, [main["id"]])).status_code == 409
    response = await remove(client, root, impact, [main["id"]], {main["id"]: first["id"]})
    assert response.is_success, response.text
    first = (await client.get(CARDS + "/" + first["id"])).json()
    second = (await client.get(CARDS + "/" + second["id"])).json()
    assert first["parent_id"] is None and first["parent_asset_id"] is None
    assert second["parent_id"] == first["id"] and second["parent_asset_id"] == library_asset["id"]
    assert second["title"] == "保留变体"
    assert first["media_projects"] == second["media_projects"] == {library_asset["id"]: None}
    assert (await client.get(f'/v1/files/{asset["id"]}/content')).status_code == 404
    assert (await client.get(f'/v1/files/{library_asset["id"]}/content')).content == library_bytes


async def test_scope_conflict_and_unknown_cards_never_mutate(paired_clients):
    client, foreign = paired_clients
    root = await project(client)
    asset, _ = await upload(client, root)
    card = await create_card(client, asset)
    impact = await preview(client, root)
    assert (await foreign.get(root + "/deletion-impact")).status_code == 404
    assert (await remove(foreign, root, impact, [card["id"]])).status_code == 404
    assert (await remove(client, root, impact, [str(uuid4())])).status_code == 409
    saved = await client.patch(root, json={"title": "改名", "expected_revision": 0})
    assert saved.is_success
    assert (await remove(client, root, impact)).status_code == 409
    assert (await client.get(CARDS + "/" + card["id"])).is_success


async def test_failed_copy_leaves_project_cards_and_original_intact(application, monkeypatch):
    from fpl_visual.media.visual import visual_project_removal
    _, client, _ = application
    root = await project(client)
    asset, content = await upload(client, root)
    card = await create_card(client, asset)
    impact = await preview(client, root)
    def fail(*_args):
        raise OSError("isolated copy failure")
    monkeypatch.setattr(visual_project_removal, "copy_original", fail)
    response = await remove(client, root, impact)
    assert response.status_code == 503, response.text
    assert (await client.get(root)).is_success
    assert (await client.get(CARDS + "/" + card["id"])).json()["revision"] == 0
    assert (await client.get(f'/v1/files/{asset["id"]}/content')).content == content


async def test_prepared_copy_is_aborted_if_a_new_card_appears_before_commit(application, monkeypatch):
    from fpl_visual.workshop.project_deletion import ProjectDeletion
    app, client, _ = application
    root = await project(client)
    asset, content = await upload(client, root)
    original_card = await create_card(client, asset)
    impact = await preview(client, root)
    prepare = ProjectDeletion._prepare
    async def prepare_then_add(self, *args):
        prepared = await prepare(self, *args)
        await create_card(client, asset, title="并发新增卡")
        return prepared
    monkeypatch.setattr(ProjectDeletion, "_prepare", prepare_then_add)
    response = await remove(client, root, impact)
    assert response.status_code == 409, response.text
    assert (await client.get(root)).is_success
    assert (await client.get(CARDS + "/" + original_card["id"])).is_success
    await app.state.components["assets"].state.file_cleanup.run_once()
    assert (await client.get(f'/v1/files/{asset["id"]}/content')).content == content


async def test_committed_deletion_resumes_the_same_receipt_after_lost_delivery(application, monkeypatch):
    from sqlalchemy import select
    from fpl_visual.workshop.storage.service_models import VisualCanvasReferenceMutation
    from fpl_visual.runtime.http.capability_client import CapabilityUnavailable
    app, client, _ = application
    root = await project(client)
    asset, content = await upload(client, root)
    card = await create_card(client, asset)
    impact = await preview(client, root)
    state = app.state.components["visual"].state
    deliver = state.reference_delivery.deliver
    async def unavailable(owner, request_id):
        async with state.database.sessions(info={"owner_user_id": owner}) as session:
            row = await session.get(VisualCanvasReferenceMutation, (owner, request_id))
            deleting = row is not None and row.deleted
        if deleting:
            raise CapabilityUnavailable("isolated disconnect after source commit")
        return await deliver(owner, request_id)
    monkeypatch.setattr(state.reference_delivery, "deliver", unavailable)
    response = await remove(client, root, impact)
    assert response.status_code == 503 and "project_deletion_committed_pending" in response.text
    assert (await client.get(root)).status_code == 404
    assert (await client.get(CARDS + "/" + card["id"])).json()["media_projects"] == {asset["id"]: None}
    async with state.database.sessions(info={"allow_system_reads": True}) as session:
        rows = list(await session.scalars(select(VisualCanvasReferenceMutation)
            .where(VisualCanvasReferenceMutation.state == "commit")))
        deletion = next(row for row in rows if row.change.get("visual_project_removal") == [])
        owner, request_id = deletion.owner_user_id, deletion.request_id
    monkeypatch.setattr(state.reference_delivery, "deliver", deliver)
    await deliver(owner, request_id)
    await deliver(owner, request_id)
    assert (await client.get(f'/v1/files/{asset["id"]}/content')).content == content
    await app.state.components["assets"].state.file_cleanup.run_once()
    assert (await client.get(f'/v1/files/{asset["id"]}/content')).content == content


async def test_library_only_variants_are_context_and_can_succeed_a_deleted_main(application):
    _, client, _ = application
    root = await project(client)
    library, _ = await upload(client)
    main = await create_card(client, library)
    child = await create_card(client, library, parent_id=main["id"], parent_asset_id=library["id"])
    project_asset, _ = await upload(client, root)
    body = {key: value for key, value in main.items()
        if key not in {"id", "revision", "media_projects", "source_project_id"}}
    response = await client.put(CARDS + "/" + main["id"], json={**body,
        "expected_revision": main["revision"], "adopted_asset_id": project_asset["id"]})
    assert response.is_success, response.text
    impact = await preview(client, root)
    assert {item["card"]["id"]: item["in_scope"] for item in impact["cards"]} == {
        main["id"]: True, child["id"]: False}
    response = await remove(client, root, impact, [main["id"]], {main["id"]: child["id"]})
    assert response.is_success, response.text
    assert (await client.get(CARDS + "/" + child["id"])).json()["parent_id"] is None


@pytest.mark.parametrize("surface", ["canvas", "script", "storyboard", "creation-links"])
async def test_protects_cards_referenced_by_every_project_document(application, surface):
    from fpl_visual.workshop.storage.models import VisualCanvasDocument, VisualScript
    from fpl_visual.workshop.storyboard.models import VisualStoryboard
    from fpl_visual.workshop.creation_links.models import VisualCreationLinks
    _, client, _ = application
    root, peer = await project(client), await project(client, "引用方")
    asset, _ = await upload(client, root)
    card = await create_card(client, asset)
    stale = await preview(client, root)
    # Seed legacy documents too: an unlisted card must still be protected.
    app = application[0]
    async with app.state.components["visual"].state.database.sessions(info={"allow_system_reads": True}) as session:
        identity = peer.rsplit("/", 1)[-1]
        if surface == "canvas":
            row = await session.get(VisualCanvasDocument, identity)
            row.nodes = [{"design_card_id": card["id"]}]
        elif surface == "script":
            session.add(VisualScript(project_id=identity, episodes=[{"speaker_card_id": card["id"]}], revision=1))
        elif surface == "storyboard":
            session.add(VisualStoryboard(project_id=identity, shots=[{"card_ids": [card["id"]]}]))
        else:
            session.add(VisualCreationLinks(project_id=identity, scenes=[{"card_id": card["id"]}], objects=[]))
        await session.commit()
    assert (await remove(client, root, stale)).status_code == 409
    fresh = await preview(client, root)
    assert fresh["cards"][0]["used_by"][0]["title"] == "引用方"
    assert (await remove(client, root, fresh, [card["id"]])).status_code == 409


def test_retention_extension_keeps_legacy_digest_and_rejects_unscoped_retention():
    import hashlib
    import json
    from pydantic import ValidationError
    from fpl_visual.contracts.asset_library.references import PrepareReferenceChange
    from fpl_visual.contracts.asset_library.retention_authority import change_digest
    payload = {"request_id": "legacy", "resource_kind": "canvas", "resource_id": "project",
               "expected_resource_revision": 0, "asset_ids": [], "visual_project_removal": []}
    change = PrepareReferenceChange(**payload)
    assert change.model_dump(mode="json", exclude_none=True) == payload
    expected = hashlib.sha256(json.dumps(payload, sort_keys=True, separators=(",", ":")).encode()).hexdigest()
    assert change_digest(change) == expected
    with pytest.raises(ValidationError):
        PrepareReferenceChange(**{key: value for key, value in payload.items() if key != "visual_project_removal"},
            visual_project_retained_asset_ids=["image"])
