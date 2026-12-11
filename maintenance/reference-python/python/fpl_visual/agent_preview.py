"""Gateway-owned output preview using authenticated public component HTTP operations."""
import asyncio
import io
import warnings
from urllib.parse import quote

import httpx
from fastapi import HTTPException, Request
from fastapi.responses import Response, StreamingResponse
from pydantic import BaseModel
from PIL import Image, ImageOps, UnidentifiedImageError

class OutputMedia(BaseModel):
    project_id: str
    node_id: str
    output_id: str
    kind: str
    filename: str | None = None
    mime_type: str | None = None
    byte_size: int | None = None
    duration_seconds: float | None = None
    preview_path: str
    content_path: str
    open_path: str


MAX_BYTES = 32 * 1024 * 1024


def node_preview_source(node):
    """Match the canvas: current media, then generation reference media."""
    kind = node.get('kind')
    if kind not in {'image', 'video'}:
        return None
    if node.get('asset_id'):
        return node['asset_id'], kind
    draft = node.get('generation_draft') or {}
    if kind == 'image':
        asset = draft.get('reference_asset_id')
        return (asset, 'image') if asset else None
    asset = (draft.get('first_frame_asset_id') or (draft.get('reference_asset_ids') or [None])[0]
             or draft.get('last_frame_asset_id'))
    if asset:
        return asset, 'image'
    asset = (draft.get('video_asset_ids') or [None])[0]
    return (asset, 'video') if asset else None


def raster_preview(data):
    try:
        with warnings.catch_warnings():
            warnings.simplefilter("error", Image.DecompressionBombWarning)
            with Image.open(io.BytesIO(data)) as source:
                if source.width * source.height > 40_000_000:
                    raise ValueError("image too large")
                source = ImageOps.exif_transpose(source)
                source.thumbnail((1024, 1024))
                target = io.BytesIO()
                source.convert("RGB").save(target, "JPEG", quality=85)
                return target.getvalue()
    except (UnidentifiedImageError, OSError, ValueError, Image.DecompressionBombError,
            Image.DecompressionBombWarning) as exc:
        raise HTTPException(422, {"code": "preview_unsupported"}) from exc


def install_agent_preview(app, actor, access, transport):
    @app.get('/v1/visual-workshop/projects/{project_id}/nodes/{node_id}/preview',
             response_class=Response, responses={200: {'content': {'image/jpeg': {}}},
                                                204: {'description': 'No preview media'}})
    async def node_preview(request: Request, project_id: str, node_id: str):
        current = actor(request)
        canvas_path = '/v1/visual-workshop/projects/' + quote(project_id, safe='') + '/canvas'
        async with httpx.AsyncClient(transport=transport, timeout=30) as client:
            canvas = await client.get('http://visual:8080' + canvas_path, headers={
                'X-Fpl-Context': access.assertion(current, 'visual', 'GET', canvas_path)})
            if canvas.status_code != 200:
                raise HTTPException(canvas.status_code, {'code': 'preview_project_unavailable'})
            node = next((item for item in canvas.json()['nodes'] if item['id'] == node_id), None)
            if node is None:
                raise HTTPException(404, {'code': 'preview_node_unavailable'})
            source = node_preview_source(node)
            if not source:
                return Response(status_code=204, headers={'Cache-Control': 'private, no-store'})
            asset, kind = source
            service = 'rendering' if kind == 'video' else 'assets'
            path = '/v1/files/' + quote(asset, safe='') + ('/thumbnail' if kind == 'video' else '/content')
            async with client.stream('GET', 'http://' + service + ':8080' + path, headers={
                    'X-Fpl-Context': access.assertion(current, service, 'GET', path)}) as response:
                if response.status_code != 200:
                    raise HTTPException(response.status_code, {'code': 'preview_asset_unavailable'})
                if not response.headers.get('content-type', '').startswith('image/'):
                    raise HTTPException(422, {'code': 'preview_requires_image'})
                data = bytearray()
                async for chunk in response.aiter_bytes():
                    data.extend(chunk)
                    if len(data) > MAX_BYTES:
                        raise HTTPException(413, {'code': 'preview_too_large'})
        rendered = await asyncio.to_thread(raster_preview, bytes(data))
        return Response(rendered, media_type='image/jpeg', headers={
            'Cache-Control': 'private, no-store', 'X-Content-Type-Options': 'nosniff'})

    @app.get("/v1/visual-workshop/projects/{project_id}/nodes/{node_id}/outputs/{output_id}/preview",
             response_class=Response, responses={200: {"content": {"image/jpeg": {}}}})
    async def preview(request: Request, project_id: str, node_id: str, output_id: str):
        current = actor(request)
        base = "/v1/visual-workshop/projects/" + quote(project_id, safe="")
        output_path = base + "/nodes/" + quote(node_id, safe="") + "/outputs/" + quote(output_id, safe="")

        async def get(client, service, path):
            assertion = access.assertion(current, service, "GET", path)
            return await client.get(f"http://{service}:8080{path}", headers={"X-Fpl-Context": assertion})

        async with httpx.AsyncClient(transport=transport, timeout=30) as client:
            output = await get(client, "visual", output_path)
            if output.status_code != 200:
                raise HTTPException(output.status_code, {"code": "preview_output_unavailable"})
            record = output.json()
            if record["kind"] not in {"image", "video"} or not record.get("asset_id"):
                raise HTTPException(422, {"code": "preview_requires_image_output"})
            path = "/v1/files/" + quote(record["asset_id"], safe="") + ("/thumbnail" if record["kind"] == "video" else "/content")
            service = "rendering" if record["kind"] == "video" else "assets"
            assertion = access.assertion(current, service, "GET", path)
            async with client.stream("GET", f"http://{service}:8080" + path,
                                     headers={"X-Fpl-Context": assertion}) as response:
                if response.status_code != 200:
                    raise HTTPException(response.status_code, {"code": "preview_asset_unavailable"})
                if not response.headers.get("content-type", "").startswith("image/"):
                    raise HTTPException(422, {"code": "preview_requires_image"})
                data = bytearray()
                async for chunk in response.aiter_bytes():
                    data.extend(chunk)
                    if len(data) > MAX_BYTES:
                        raise HTTPException(413, {"code": "preview_too_large"})
        rendered = await asyncio.to_thread(raster_preview, bytes(data))
        return Response(rendered, media_type="image/jpeg", headers={
            "Cache-Control": "private, no-store", "X-Content-Type-Options": "nosniff"})

    async def owned(request, project_id, node_id, output_id):
        current = actor(request)
        root = "/v1/visual-workshop/projects/" + quote(project_id, safe="")
        path = root + "/nodes/" + quote(node_id, safe="") + "/outputs/" + quote(output_id, safe="")
        async with httpx.AsyncClient(transport=transport, timeout=30) as client:
            response = await client.get("http://visual:8080" + path, headers={
                "X-Fpl-Context": access.assertion(current, "visual", "GET", path)})
        if response.status_code != 200:
            raise HTTPException(response.status_code, {"code": "output_unavailable"})
        record = response.json()
        if record.get("kind") not in {"image", "video"} or not record.get("asset_id"):
            raise HTTPException(422, {"code": "output_media_unsupported"})
        return current, path, record

    @app.get("/v1/visual-workshop/projects/{project_id}/nodes/{node_id}/outputs/{output_id}/media", response_model=OutputMedia)
    async def describe(request: Request, project_id: str, node_id: str, output_id: str):
        current, path, record = await owned(request, project_id, node_id, output_id)
        metadata = {}
        async with httpx.AsyncClient(transport=transport, timeout=30) as client:
            files_path = "/v1/files"
            files = await client.get("http://assets:8080" + files_path, params={"project_id": project_id}, headers={
                "X-Fpl-Context": access.assertion(current, "assets", "GET", files_path)})
            if files.status_code == 200:
                asset = next((row for row in files.json()["items"] if row["id"] == record["asset_id"]), {})
                metadata = {"filename": asset.get("original_filename"), "mime_type": asset.get("mime_type"), "byte_size": asset.get("byte_size")}
        return OutputMedia(project_id=project_id, node_id=node_id, output_id=output_id,
                           kind=record["kind"], **metadata, preview_path=path + "/preview",
                           content_path=path + "/content",
                           open_path="/apps/visual-workshop/projects/" + quote(project_id, safe="") + "/canvas")

    @app.get("/v1/visual-workshop/projects/{project_id}/nodes/{node_id}/outputs/{output_id}/content",
             response_class=StreamingResponse, responses={206: {"description": "Partial media content"}})
    async def content(request: Request, project_id: str, node_id: str, output_id: str):
        current, _, record = await owned(request, project_id, node_id, output_id)
        path = "/v1/files/" + quote(record["asset_id"], safe="") + "/content"
        headers = {"X-Fpl-Context": access.assertion(current, "assets", "GET", path)}
        if request.headers.get("range"):
            headers["Range"] = request.headers["range"]
        client = httpx.AsyncClient(transport=transport, timeout=60)
        try:
            response = await client.send(client.build_request("GET", "http://assets:8080" + path, headers=headers), stream=True)
        except BaseException:
            await client.aclose()
            raise
        if response.status_code not in {200, 206, 416}:
            await response.aclose()
            await client.aclose()
            raise HTTPException(response.status_code, {"code": "output_content_unavailable"})
        async def chunks():
            try:
                async for chunk in response.aiter_bytes():
                    yield chunk
            finally:
                await response.aclose()
                await client.aclose()
        forwarded = {key: response.headers[key] for key in
                     ("content-type", "content-length", "content-range", "accept-ranges") if key in response.headers}
        forwarded.update({"Cache-Control": "private, no-store", "X-Content-Type-Options": "nosniff"})
        return StreamingResponse(chunks(), status_code=response.status_code, headers=forwarded)
