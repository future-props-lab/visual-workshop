"""Exercise the plugin-authenticated gateway preview with real owned outputs."""
import hashlib
import hmac
import io
from PIL import Image


def png():
    out = io.BytesIO()
    Image.new("RGB", (1600, 800), "#336699").save(out, "PNG")
    return out.getvalue()


async def test_output_preview_is_bounded_and_owned(paired_application):
    app, clients, _, _ = paired_application
    client, other = clients[:2]
    project = (await client.post("/v1/visual-workshop/projects", json={"title": "Preview", "kind": "canvas"})).json()["id"]
    await app.state.components["visual"].state.reference_delivery.process_once()
    base = f"/v1/visual-workshop/projects/{project}"
    uploaded = await client.post(base + "/node-uploads", data={"expected_revision": "0"}, files={"file": ("sample.png", png(), "image/png")})
    assert uploaded.status_code == 200, uploaded.text
    node = uploaded.json()["nodes"][0]["id"]
    outputs = (await client.get(base + f"/nodes/{node}/outputs")).json()["items"]
    assert outputs
    path = base + f"/nodes/{node}/outputs/{outputs[0]['id']}/preview"
    token = hmac.new(app.state.owner_access.state["session_secret"].encode(), b"dsh-plugin-v1", hashlib.sha256).hexdigest()
    response = await client.get(path, headers={"Authorization": "Bearer " + token})
    assert response.status_code == 200, response.text
    assert response.headers["content-type"] == "image/jpeg"
    assert "no-store" in response.headers["cache-control"]
    with Image.open(io.BytesIO(response.content)) as image:
        assert image.size == (1024, 512)
    assert (await other.get(path)).status_code == 404
    assert (await client.get(path.replace(outputs[0]["id"], "missing"))).status_code == 404
    assert (await client.get(path, headers={"Authorization": "Bearer invalid"})).status_code == 401
