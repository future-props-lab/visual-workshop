"""Gateway-owned output preview using authenticated public component HTTP operations."""
import asyncio
import io
import warnings
from urllib.parse import quote

import httpx
from fastapi import HTTPException, Request
from fastapi.responses import Response
from PIL import Image, ImageOps, UnidentifiedImageError

MAX_BYTES = 32 * 1024 * 1024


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
            if record["kind"] != "image" or not record.get("asset_id"):
                raise HTTPException(422, {"code": "preview_requires_image_output"})
            path = "/v1/files/" + quote(record["asset_id"], safe="") + "/content"
            assertion = access.assertion(current, "assets", "GET", path)
            async with client.stream("GET", "http://assets:8080" + path,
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
