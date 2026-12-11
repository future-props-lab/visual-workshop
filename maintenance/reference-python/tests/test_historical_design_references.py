"""Restoring saved inputs must not require re-adopting a changed shared card."""
from copy import deepcopy
from io import BytesIO

from PIL import Image

from test_project_settings import project

BASE = "/v1/visual-workshop"


async def history_with_updated_card(client):
    root = await project(client, "历史输入恢复")
    for revision, color in enumerate(["red", "blue"]):
        image = BytesIO()
        Image.new("RGB", (8, 8), color).save(image, format="PNG")
        response = await client.post(root + "/node-uploads", data={"expected_revision": revision},
                                     files={"file": (color + ".png", image.getvalue(), "image/png")})
        assert response.is_success, response.text
    canvas = response.json()
    old_asset, new_asset = [node["asset_id"] for node in canvas["nodes"]]
    response = await client.post(BASE + "/asset-cards", json={
        "kind": "character", "title": "角色", "adopted_asset_id": old_asset})
    assert response.is_success, response.text
    card = response.json()
    ref = dict(card_id=card["id"], card_revision=card["revision"], asset_id=old_asset, title=card["title"])
    canvas["nodes"].append(dict(id="shot", kind="video", title="镜头", position=dict(x=0, y=500),
        generation_draft=dict(prompt="original", mode="reference", reference_asset_ids=[old_asset], design_references=[ref],
            active_prompt_version_id="v1", prompt_versions=[dict(id="v1", name="历史输入", prompt="original",
                references=dict(mode="reference", reference_asset_ids=[old_asset], design_references=[ref])),
                dict(id="v2", name="新版输入", prompt="new")])))
    response = await client.put(root + "/canvas", json={"expected_revision": canvas["revision"],
        "nodes": canvas["nodes"], "project_card_ids": [card["id"]]})
    assert response.is_success, response.text
    canvas = response.json()
    draft = canvas["nodes"][-1]["generation_draft"]
    draft.update(prompt="new", reference_asset_ids=[], design_references=[], active_prompt_version_id="v2")
    response = await client.put(root + "/canvas", json={"expected_revision": canvas["revision"], "nodes": canvas["nodes"]})
    assert response.is_success, response.text
    canvas = response.json()
    impact = (await client.get(BASE + "/asset-cards/" + card["id"] + "/settings/impact")).json()
    body = {key: value for key, value in card.items() if key not in {"id", "revision", "source_project_id", "media_projects"}}
    response = await client.put(BASE + "/asset-cards/" + card["id"], json={**body,
        "expected_revision": card["revision"], "adopted_asset_id": new_asset, "sync_confirmation": impact["confirmation"]})
    assert response.is_success, response.text
    return root, canvas, ref, new_asset


async def test_restore_saved_design_snapshot_after_card_adoption_changes(application):
    _, client, _ = application
    root, canvas, ref, _ = await history_with_updated_card(client)
    original = deepcopy(canvas)
    draft = canvas["nodes"][-1]["generation_draft"]
    draft.update(prompt="original", reference_asset_ids=[ref["asset_id"]], design_references=[ref], active_prompt_version_id="v1")
    body = {"expected_revision": canvas["revision"], "nodes": canvas["nodes"]}
    response = await client.put(root + "/canvas", json=body)
    assert response.is_success, response.text
    restored = response.json()["nodes"][-1]["generation_draft"]
    assert restored["design_references"] == [ref]
    assert restored["reference_asset_ids"] == [ref["asset_id"]]
    assert restored["prompt_versions"][1] == original["nodes"][-1]["generation_draft"]["prompt_versions"][1]
    # Historical restoration still uses the canvas CAS and never rewrites the shared card.
    stale = await client.put(root + "/canvas", json=body)
    assert stale.status_code == 409
    card = (await client.get(BASE + "/asset-cards/" + ref["card_id"])).json()
    assert card["adopted_asset_id"] != ref["asset_id"]


async def test_unseen_stale_reference_cannot_be_smuggled_in_as_an_inactive_version(application):
    _, client, _ = application
    root, canvas, ref, new_asset = await history_with_updated_card(client)
    draft = canvas["nodes"][-1]["generation_draft"]
    forged = {**ref, "asset_id": new_asset}
    draft["prompt_versions"].append(dict(id="forged", name="伪装历史", prompt="",
        references=dict(mode="reference", reference_asset_ids=[new_asset], design_references=[forged])))
    response = await client.put(root + "/canvas", json={"expected_revision": canvas["revision"], "nodes": canvas["nodes"]})
    assert response.status_code == 422
    assert "design_card_changed" in response.text
    assert (await client.get(root + "/canvas")).json()["revision"] == canvas["revision"]
