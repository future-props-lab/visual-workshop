"""Exercise persisted groups and the card-only project collection."""

from uuid import uuid4

import pytest


@pytest.mark.asyncio
async def test_groups_and_project_cards_round_trip_through_canvas_cas(application):
    app, client, _ = application
    base = "/v1/visual-workshop"
    project = await client.post(f"{base}/projects", json={"title": "编组验收", "kind": "canvas"})
    assert project.is_success, project.text
    path = f"{base}/projects/{project.json()['id']}/canvas"
    card = await client.post(f"{base}/asset-cards", json={"title": "雨夜便利店", "kind": "scene"})
    assert card.is_success, card.text
    card_id = card.json()["id"]
    nodes = [
        {"id": key, "kind": "text", "title": key, "position": {"x": index * 500, "y": 80}}
        for index, key in enumerate(("first", "second", "third"))
    ]
    group = {"id": "group-one", "title": "雨夜来信", "node_ids": ["first", "second"]}
    body = {
        "expected_revision": 0,
        "nodes": nodes,
        "groups": [group],
        "project_card_ids": [card_id],
    }
    stored = await client.put(path, json=body)
    assert stored.is_success, stored.text
    reread = await client.get(path)
    assert reread.json()["groups"] == [group]
    assert reread.json()["project_card_ids"] == [card_id]
    stale = await client.put(path, json=body)
    assert stale.status_code == 409
    overlapping = {"id": "group-two", "title": "重叠", "node_ids": ["first", "third"]}
    invalid = await client.put(
        path, json={**body, "expected_revision": 1, "groups": [group, overlapping]}
    )
    assert invalid.status_code == 422
    missing = await client.put(
        path, json={**body, "expected_revision": 1, "project_card_ids": [str(uuid4())]}
    )
    assert missing.status_code == 422
    older_client = await client.put(path, json={"expected_revision": 1, "nodes": nodes})
    assert older_client.is_success, older_client.text
    assert older_client.json()["groups"] == [group]
    assert older_client.json()["project_card_ids"] == [card_id]
    removed = await client.put(path, json={"expected_revision": 2, "nodes": nodes[1:]})
    assert removed.is_success, removed.text
    assert removed.json()["groups"] == []
    assert removed.json()["project_card_ids"] == [card_id]


@pytest.mark.asyncio
async def test_canvas_rejects_new_raw_nodes_in_reserved_design_categories(application):
    app, client, _ = application
    base = "/v1/visual-workshop/projects"
    project = await client.post(base, json={"title": "分类验收", "kind": "canvas"})
    assert project.is_success, project.text
    path = f"{base}/{project.json()['id']}/canvas"
    for category in ("character", "scene", "prop"):
        invalid = await client.put(
            path,
            json={
                "expected_revision": 0,
                "categories": [{"id": category, "name": "素材", "groups": []}],
                "nodes": [
                    {
                        "id": "raw",
                        "kind": "image",
                        "title": "旧式直接归类",
                        "category_id": category,
                        "position": {"x": 0, "y": 0},
                    }
                ],
            },
        )
        assert invalid.status_code == 422, invalid.text
        assert "design_card_required" in invalid.text
    assert (await client.get(path)).json()["revision"] == 0
