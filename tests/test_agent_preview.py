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

async def test_output_media_description_and_range(paired_application):
    app, clients, _, _ = paired_application
    client, other = clients[:2]
    project = (await client.post('/v1/visual-workshop/projects', json={'title':'Media','kind':'canvas'})).json()['id']
    await app.state.components['visual'].state.reference_delivery.process_once()
    base = f'/v1/visual-workshop/projects/{project}'
    data = png()
    uploaded = await client.post(base+'/node-uploads', data={'expected_revision':'0'}, files={'file':('test.png',data,'image/png')})
    node = uploaded.json()['nodes'][0]['id']
    output = (await client.get(base+f'/nodes/{node}/outputs')).json()['items'][0]['id']
    path = base+f'/nodes/{node}/outputs/{output}'
    description = await client.get(path+'/media')
    assert description.status_code == 200, description.text
    assert description.json()['kind'] == 'image'
    assert description.json()['content_path'] == path+'/content'
    assert (await other.get(path+'/media')).status_code == 404
    full = await client.get(path+'/content')
    assert full.status_code == 200 and full.content == data
    partial = await client.get(path+'/content', headers={'Range':'bytes=0-15'})
    assert partial.status_code == 206
    assert partial.content == data[:16]
    assert partial.headers['content-range'].startswith('bytes 0-15/')
    assert (await other.get(path+'/content')).status_code == 404
    assert (await client.get(path+'/content', headers={'Range':'bytes=99999999-'})).status_code == 416

async def test_video_preview_and_seek(paired_application, tmp_path):
    import subprocess
    video = tmp_path / 'sample.mp4'
    subprocess.run(['ffmpeg','-v','error','-f','lavfi','-i','color=c=blue:s=320x180:d=1','-c:v','libx264','-pix_fmt','yuv420p',str(video)],check=True)
    app, clients, _, _ = paired_application
    client, other = clients[:2]
    project = (await client.post('/v1/visual-workshop/projects',json={'title':'Video','kind':'canvas'})).json()['id']
    await app.state.components['visual'].state.reference_delivery.process_once()
    base = f'/v1/visual-workshop/projects/{project}'
    response = await client.post(base+'/node-uploads',data={'expected_revision':'0'},files={'file':('sample.mp4',video.read_bytes(),'video/mp4')})
    assert response.status_code == 200, response.text
    node = response.json()['nodes'][0]['id']
    output = (await client.get(base+f'/nodes/{node}/outputs')).json()['items'][0]['id']
    path = base+f'/nodes/{node}/outputs/{output}'
    description = await client.get(path+'/media')
    assert description.status_code == 200, description.text
    assert description.json()['kind'] == 'video'
    preview = await client.get(path+'/preview')
    assert preview.status_code == 200, preview.text
    assert preview.headers['content-type'] == 'image/jpeg'
    assert (await other.get(path+'/preview')).status_code == 404
    partial = await client.get(path+'/content',headers={'Range':'bytes=0-31'})
    assert partial.status_code == 206
    assert partial.content == video.read_bytes()[:32]
