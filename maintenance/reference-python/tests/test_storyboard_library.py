"""Reusable storyboard cards retain stable media and ordinary revision protection."""

from test_project_deletion import CARDS, create_card, upload
from test_project_settings import link, project, setting


async def test_storyboard_library_roundtrip_and_conflict(application):
    _, client, _ = application
    image, content = await upload(client)
    card = await create_card(client, image, kind="storyboard", title="腾空斜劈",
                             design="低机位仰拍，前景架剑，远处斜劈")
    assert card["kind"] == "storyboard"
    assert card["media_projects"] == {image["id"]: None}
    body = {key: value for key, value in card.items()
            if key not in {"id", "revision", "media_projects", "source_project_id"}}
    body.update(design="俯拍错身，保留双方动作轮廓", expected_revision=card["revision"])
    saved = await client.put(CARDS + "/" + card["id"], json=body)
    assert saved.is_success, saved.text
    assert saved.json()["revision"] == card["revision"] + 1
    assert (await client.put(CARDS + "/" + card["id"], json=body)).status_code == 409
    fresh = (await client.get(CARDS)).json()
    assert next(item for item in fresh if item["id"] == card["id"])["design"] == body["design"]
    assert (await client.get(f"/v1/files/{image['id']}/content")).content == content


async def test_storyboards_cannot_replace_project_entities(application):
    _, client, _ = application
    root = await project(client)
    image, _ = await upload(client)
    card = await create_card(client, image, kind="storyboard")
    subject = await setting(client, root)
    response = await link(client, root, subject, card)
    assert response.status_code == 422
