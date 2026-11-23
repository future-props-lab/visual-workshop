async def test_canvas_save_conflict_keeps_original_document(application):
    app, client, _ = application
    created = await client.post(
        "/v1/visual-workshop/projects", json={"title": "画布验收", "kind": "canvas"}
    )
    project = "/v1/visual-workshop/projects/" + created.json()["id"]
    state = app.state.components["visual"].state
    await state.reference_delivery.process_once()
    body = {
        "expected_revision": 0,
        "nodes": [
            {
                "id": "text-1",
                "kind": "text",
                "title": "台词",
                "text": "迁移后保留内容",
                "position": {"x": 10, "y": 20},
            }
        ],
        "edges": [],
    }
    saved = await client.put(project + "/canvas", json=body)
    assert saved.status_code == 200, saved.text
    assert saved.json()["revision"] == 1
    conflict = await client.put(project + "/canvas", json={**body, "nodes": []})
    assert conflict.status_code == 409, conflict.text
    current = (await client.get(project + "/canvas")).json()
    assert current["nodes"][0]["text"] == "迁移后保留内容"


async def test_card_library_and_script_are_owned_and_available(application):
    _, client, _ = application
    listed = await client.get("/v1/visual-workshop/asset-cards")
    assert listed.status_code == 200, listed.text
    created = await client.post(
        "/v1/visual-workshop/asset-cards",
        json={"title": "独立角色", "kind": "character", "design": "红色外套", "archived": False},
    )
    assert created.status_code == 201, created.text
