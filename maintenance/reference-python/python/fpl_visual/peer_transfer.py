"""Account-mapped segment transfer through an explicitly paired application endpoint."""

import secrets
from urllib.parse import urlsplit

import httpx
from fastapi import HTTPException, Request
from fastapi.responses import StreamingResponse
from starlette.responses import Response

from fpl_visual.contracts.identity.claims import Actor
from fpl_visual.contracts.identity.permissions import role_scopes
from fpl_visual.contracts.video_editor.video_segment_handoff import (
    TARGETS,
    VISUAL_HANDOFFS,
    SegmentHandoff,
    visual_peer,
)
from fpl_visual.contracts.video_editor.video_segments import SegmentBatchManifest
from fpl_visual.media.video.video_segment_files import SegmentBody
from fpl_visual.peer_store import PeerStore


def endpoint(value):
    parsed = urlsplit(value)
    if (
        parsed.scheme != "http"
        or parsed.hostname != "127.0.0.1"
        or not parsed.port
        or not 1024 <= parsed.port <= 65535
        or parsed.path not in {"", "/"}
        or parsed.username
        or parsed.query
        or parsed.fragment
    ):
        raise ValueError("peer_endpoint_invalid")
    return f"http://127.0.0.1:{parsed.port}"


class PeerTransfer:
    def __init__(self, root, application, service, access, transport):
        self.store = PeerStore(root / "peers.db")
        self.application, self.service = application, service
        self.access, self.transport = access, transport

    def authenticate(self, request):
        supplied = request.headers.get("authorization", "")
        for peer in self.store.all():
            if secrets.compare_digest(supplied, "Bearer " + peer["inbound_token"]):
                return peer
        raise HTTPException(403, {"code": "peer_authorization_required"})

    async def external(self, request):
        if request.url.host != "visual" or self.service != "video":
            return None
        path = request.url.path
        if not (
            (request.method == "GET" and path.startswith(TARGETS + "/"))
            or (request.method == "POST" and path.startswith(VISUAL_HANDOFFS + "/"))
        ):
            return None
        peer = self.store.get("dsh-visual-workshop")
        if not peer:
            return None
        # The original source is authenticated before crossing the process boundary.
        token = request.headers.get("x-fpl-context")
        if token:
            self.access.verify(token, "visual", request.method, path)
        else:
            owner = visual_peer(self.access.state["peers"]["segment"]).owner(
                request.method, path, request.headers
            )
            if owner != self.access.owner_id:
                raise ValueError("peer_owner_mismatch")
        content = await request.aread()
        async with httpx.AsyncClient(trust_env=False, follow_redirects=False, timeout=60) as client:
            response = await client.request(
                request.method,
                peer["endpoint"] + "/__app_peer/visual" + path,
                headers={
                    "Authorization": "Bearer " + peer["outbound_token"],
                    "Content-Type": request.headers.get("content-type", "application/json"),
                },
                content=content,
            )
        return httpx.Response(
            response.status_code,
            headers=response.headers,
            content=response.content,
            request=request,
        )

    def install(self, app):
        @app.post("/__app_peer/pair")
        async def pair(request: Request):
            if "origin" in request.headers or "cookie" in request.headers:
                raise HTTPException(403)
            body = await request.json()
            expected = "dsh-video-editor" if self.service == "visual" else "dsh-visual-workshop"
            if (
                body.get("application") != expected
                or not isinstance(body.get("token"), str)
                or len(body["token"]) < 32
                or not isinstance(body.get("owner"), str)
                or len(body["owner"]) > 36
            ):
                raise HTTPException(422, "invalid_peer_pairing")
            try:
                body["endpoint"] = endpoint(body["endpoint"])
                return self.store.accept(body, self.application, self.access.owner_id)
            except (ValueError, KeyError):
                raise HTTPException(403, {"code": "pairing_invitation_invalid"}) from None

        @app.post("/__app_peer/segments")
        async def segments(request: Request):
            peer = self.authenticate(request)
            if self.service != "video" or peer["application"] != "dsh-visual-workshop":
                raise HTTPException(403)
            scope = SegmentHandoff.model_validate(await request.json())
            files = app.state.components["assets"].state.video_segment_handoffs
            manifest, paths = await files.export_transfer(self.access.owner_id, scope)
            raw = manifest.model_dump_json().encode()

            async def stream():
                yield raw
                for path, size in paths:
                    with path.open("rb") as handle:
                        while chunk := handle.read(1024 * 1024):
                            yield chunk

            return StreamingResponse(
                stream(),
                media_type="application/octet-stream",
                headers={
                    "X-App-Manifest-Length": str(len(raw)),
                    "Content-Length": str(len(raw) + manifest.byte_size),
                    "Cache-Control": "no-store",
                },
            )

        @app.api_route("/__app_peer/visual/{path:path}", methods=["GET", "POST"])
        async def visual(request: Request, path: str):
            paired = self.authenticate(request)
            if self.service != "visual" or paired["application"] != "dsh-video-editor":
                raise HTTPException(403)
            internal = "/" + path
            allowed = (request.method == "GET" and internal.startswith(TARGETS + "/")) or (
                request.method == "POST" and internal.startswith(VISUAL_HANDOFFS + "/")
            )
            if not allowed:
                raise HTTPException(403)
            content = await request.body()
            headers = [(b"host", b"visual:8080")]
            if internal.startswith(VISUAL_HANDOFFS + "/"):
                scope = SegmentHandoff.model_validate_json(content)
                if internal != scope.path(VISUAL_HANDOFFS, internal.rsplit("/", 1)[-1]):
                    raise HTTPException(403)
                if internal.endswith("/prepare"):
                    await self.receive_segment_files(app, paired, scope)
                signed = visual_peer(self.access.state["peers"]["segment"]).headers(
                    request.method, internal, self.access.owner_id
                )
                headers.extend((k.lower().encode(), v.encode()) for k, v in signed.items())
            else:
                actor = Actor(
                    self.access.owner_id,
                    "user",
                    "management_api_key",
                    tuple(role_scopes("user")),
                    api_key_id="peer:" + paired["application"],
                )
                token = self.access.assertion(actor, "visual", request.method, internal)
                headers.append((b"x-fpl-context", token.encode()))
            headers.extend(
                [
                    (b"content-type", b"application/json"),
                    (b"content-length", str(len(content)).encode()),
                ]
            )
            component = app.state.components["visual"]
            scope = {
                **request.scope,
                "path": internal,
                "raw_path": internal.encode(),
                "headers": headers,
                "app": component,
            }
            consumed = False

            async def receive():
                nonlocal consumed
                if consumed:
                    return {"type": "http.disconnect"}
                consumed = True
                return {"type": "http.request", "body": content, "more_body": False}

            class Forward(Response):
                async def __call__(self, _scope, _receive, send):
                    await component(scope, receive, send)

            return Forward()

    async def receive_segment_files(self, app, peer, scope):
        files = app.state.components["assets"].state.video_segment_handoffs
        # A replay keeps the already-staged immutable originals and generated IDs.
        prior = await files.prior(
            self.access.owner_id,
            scope.source_project_id,
            scope.task_id,
            scope.manifest_sha256,
        )
        if prior is not None:
            return
        async with httpx.AsyncClient(
            trust_env=False, follow_redirects=False, timeout=300
        ) as client:
            async with client.stream(
                "POST",
                peer["endpoint"] + "/__app_peer/segments",
                headers={"Authorization": "Bearer " + peer["outbound_token"]},
                json=scope.model_dump(mode="json"),
            ) as response:
                if response.status_code != 200:
                    raise HTTPException(503, {"code": "segment_source_unavailable"})
                body = SegmentBody(response.aiter_bytes(1024 * 1024))
                try:
                    length = int(response.headers["X-App-Manifest-Length"])
                    manifest = SegmentBatchManifest.model_validate_json(
                        await body.manifest_bytes(length)
                    )
                    if manifest.digest != scope.manifest_sha256 or manifest.target != scope.target:
                        raise ValueError("segment_manifest_changed")

                    async def active():
                        if self.store.get(peer["application"]) != peer:
                            raise HTTPException(403, "peer_revoked")

                    await files.stage(
                        self.access.owner_id,
                        scope.source_project_id,
                        scope.task_id,
                        manifest,
                        body,
                        active,
                        external=True,
                    )
                finally:
                    await body.close()
