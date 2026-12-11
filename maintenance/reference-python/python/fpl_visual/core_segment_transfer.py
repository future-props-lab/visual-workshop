"""Move immutable video originals into the receiving app under one Core account grant."""

import httpx
from fastapi import HTTPException, Request
from fastapi.responses import StreamingResponse

from fpl_visual.contracts.video_editor.video_segment_handoff import VISUAL_HANDOFFS, SegmentHandoff
from fpl_visual.contracts.video_editor.video_segments import SegmentBatchManifest
from fpl_visual.media.video.video_segment_files import SegmentBody

ORIGINALS = "/_internal/v1/core-segment-originals"


def install(transport, access, service):
    if service != "video":
        return
    app = transport.components["video"]

    @app.post(ORIGINALS, include_in_schema=False)
    async def originals(request: Request):
        actor = access.verify(
            request.headers.get("x-fpl-context", ""), "video", "POST", ORIGINALS, durable=True
        )
        if not await access.active_async(actor):
            raise HTTPException(403, "source_grant_revoked")
        scope = SegmentHandoff.model_validate(await request.json())
        files = transport.components["assets"].state.video_segment_handoffs
        manifest, paths = await files.export_transfer(actor.user_id, scope)
        raw = manifest.model_dump_json().encode()

        async def stream():
            yield raw
            for path, size in paths:
                remaining = size
                with path.open("rb") as file:
                    while chunk := file.read(min(1024**2, remaining)):
                        if not await access.active_async(actor):
                            raise HTTPException(403, "source_grant_revoked")
                        remaining -= len(chunk)
                        yield chunk
                    if remaining:
                        raise RuntimeError("Immutable segment source changed")

        return StreamingResponse(
            stream(),
            media_type="application/octet-stream",
            headers={
                "X-App-Manifest-Length": str(len(raw)),
                "Content-Length": str(len(raw) + manifest.byte_size),
                "Cache-Control": "no-store",
            },
        )


async def before_dispatch(peer, actor, value, file):
    path = value["path"].split("?", 1)[0]
    if (
        peer.service != "visual"
        or not path.startswith(VISUAL_HANDOFFS + "/")
        or not path.endswith("/prepare")
    ):
        return
    if value["source"] != "dsh-video-editor":
        raise HTTPException(403, "video_source_required")
    raw = file.read(128 * 1024 + 1)
    file.seek(0)
    if len(raw) > 128 * 1024:
        raise HTTPException(413, "segment_descriptor_too_large")
    scope = SegmentHandoff.model_validate_json(raw)
    if scope.path(VISUAL_HANDOFFS, "prepare") != path:
        raise HTTPException(403, "segment_descriptor_changed")
    files = peer.transport.components["assets"].state.video_segment_handoffs
    if (
        await files.prior(
            actor.user_id, scope.source_project_id, scope.task_id, scope.manifest_sha256
        )
        is not None
    ):
        return
    signed = peer.access.assertion(actor, "video", "POST", ORIGINALS)
    outgoing = httpx.Request(
        "POST",
        "http://video:8080" + ORIGINALS,
        headers={"X-Fpl-Context": signed, "Content-Type": "application/json"},
        content=scope.model_dump_json().encode(),
    )
    response = await peer.external(outgoing)
    try:
        if response is None or response.status_code != 200:
            raise HTTPException(503, "segment_source_unavailable")
        body = SegmentBody(response.aiter_bytes(1024**2))
        try:
            manifest = SegmentBatchManifest.model_validate_json(
                await body.manifest_bytes(int(response.headers["x-app-manifest-length"]))
            )
            if manifest.digest != scope.manifest_sha256 or manifest.target != scope.target:
                raise HTTPException(409, "segment_originals_changed")

            async def active():
                if not await peer.access.active_async(actor):
                    raise HTTPException(403, "segment_grant_revoked")

            await files.stage(
                actor.user_id,
                scope.source_project_id,
                scope.task_id,
                manifest,
                body,
                active,
                external=True,
            )
        finally:
            await body.close()
    finally:
        if response is not None:
            await response.aclose()
