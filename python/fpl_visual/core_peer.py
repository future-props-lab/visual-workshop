"""Controlled, account-mapped byte transfer through Core-issued exact request grants."""

import asyncio
import hashlib
import tempfile
from dataclasses import asdict, replace
from urllib.parse import urlsplit

import httpx
import jwt
from fastapi import HTTPException, Request
from starlette.responses import Response

from fpl_visual.contracts.identity.claims import Actor, issue_context, verify_request_context
from fpl_visual.contracts.identity.permissions import role_scopes

SERVICES = {
    "visual": "dsh-visual-workshop",
    "video": "dsh-video-editor",
    "galgame": "dsh-galgame-workshop",
    "annotation": "dsh-audio-annotation",
    "thought": "dsh-thought-workshop",
    "presentation": "dsh-presentation-workshop",
}


class BodyStream(httpx.AsyncByteStream):
    def __init__(self, file):
        self.file = file

    async def __aiter__(self):
        while chunk := await asyncio.to_thread(self.file.read, 1024**2):
            yield chunk


async def spool(root, chunks):
    directory = root / "peer-spool"
    directory.mkdir(exist_ok=True, mode=0o700)
    file = tempfile.TemporaryFile(dir=directory)
    digest = hashlib.sha256()
    size = 0
    try:
        async for chunk in chunks:
            size += len(chunk)
            if size > 8 * 1024**3:
                raise HTTPException(413, "peer_body_too_large")
            digest.update(chunk)
            await asyncio.to_thread(file.write, chunk)
        file.seek(0)
        return file, digest.hexdigest(), size
    except BaseException:
        file.close()
        raise


class RemoteStream(httpx.AsyncByteStream):
    def __init__(self, response, client, file):
        self.response, self.client, self.file = response, client, file

    async def __aiter__(self):
        try:
            async for chunk in self.response.aiter_raw():
                yield chunk
        finally:
            await self.aclose()

    async def aclose(self):
        await self.response.aclose()
        await self.client.aclose()
        self.file.close()


class CorePeer:
    def __init__(self, root, access, transport, service):
        self.root, self.access, self.transport, self.service = root, access, transport, service

    async def external(self, request):
        target = request.url.host
        if target not in SERVICES or target == self.service:
            return None
        primary = request.headers.get("x-fpl-context")
        path = request.url.path
        timed = False
        if not primary:
            from fpl_visual.contracts.video_editor.video_segment_handoff import (
                VISUAL_HANDOFFS,
                visual_peer,
            )

            if (
                self.service != "video"
                or target != "visual"
                or request.method != "POST"
                or not path.startswith(VISUAL_HANDOFFS + "/")
            ):
                return None
            owner = visual_peer(self.access.state["peers"]["segment"]).owner(
                request.method, path, request.headers
            )
            result = await self.access.call(
                "task-account",
                {"owner_user_id": self.access.canonical_id(owner), "permission": "content.write"},
            )
            if not result["allowed"]:
                raise HTTPException(403, "source_account_revoked")
            actor = Actor(
                owner,
                result["account"]["role"],
                "management_api_key",
                tuple(role_scopes(result["account"]["role"])),
                api_key_id="dsh-plugin-v1",
                local=False,
            )
            timed = True
        else:
            actor = self.access.verify(primary, target, request.method, path, durable=True)
        if not await self.access.active_async(actor):
            raise HTTPException(401, "source_account_revoked")
        assertions = []
        if timed:
            assertions.append(
                {
                    "name": "x-fpl-context",
                    "service": target,
                    "method": request.method,
                    "path": path,
                    "request_sha256": None,
                    "segment_peer": True,
                }
            )
        for name, token in request.headers.items():
            if not name.lower().startswith("x-fpl-") or token.count(".") != 2:
                continue
            try:
                # Unverified fields are used only to select expected scope; full verification follows.
                value = jwt.decode(token, options={"verify_signature": False})
                other, checksum = verify_request_context(
                    token,
                    service=value["aud"],
                    method=value["method"],
                    path=value["path"],
                    public_key=self.access.public_key,
                    allow_expired=True,
                )
                if other != actor:
                    raise HTTPException(403, "peer_actor_mismatch")
                assertions.append(
                    {
                        "name": name.lower(),
                        "service": value["aud"],
                        "method": value["method"],
                        "path": value["path"],
                        "request_sha256": checksum,
                    }
                )
            except (jwt.InvalidTokenError, KeyError, TypeError, ValueError):
                raise HTTPException(403, "peer_assertion_invalid") from None
        file, checksum, size = await spool(self.root, request.stream)
        try:
            canonical = replace(actor, user_id=self.access.canonical_id(actor.user_id))
            grant = await self.access.call(
                "peer-grant",
                {
                    "actor": asdict(canonical),
                    "target_service": target,
                    "method": request.method,
                    "path": request.url.raw_path.decode(),
                    "body_sha256": checksum,
                    "assertions": assertions,
                    "parent_grant": self.access.peer_authorities.get(actor.api_key_id),
                    "headers": {
                        name: value
                        for name, value in request.headers.items()
                        if (
                            name.startswith("x-fpl-")
                            and not name.startswith("x-fpl-peer-")
                            and value.count(".") != 2
                        )
                        or name in {"range", "if-none-match", "if-modified-since", "accept"}
                    },
                },
            )
            client = httpx.AsyncClient(
                trust_env=False, follow_redirects=False, timeout=httpx.Timeout(3600, connect=5)
            )
            headers = {
                "Authorization": "Bearer " + grant["token"],
                "Content-Type": request.headers.get("content-type", "application/octet-stream"),
                "Content-Length": str(size),
                "X-Core-Peer-Path": request.url.raw_path.decode(),
            }
            response = await client.send(
                client.build_request(
                    "POST", grant["endpoint"], content=BodyStream(file), headers=headers
                ),
                stream=True,
            )
            return httpx.Response(
                response.status_code,
                headers=response.headers,
                stream=RemoteStream(response, client, file),
                request=request,
            )
        except BaseException:
            file.close()
            if "client" in locals():
                await client.aclose()
            raise

    def install(self, app):
        @app.post("/__core_peer")
        async def incoming(request: Request):
            if "origin" in request.headers or "cookie" in request.headers:
                raise HTTPException(403, "peer_service_required")
            token = request.headers.get("authorization", "").removeprefix("Bearer ")
            value = await self.access.call("peer-verify", {"grant": token})
            if value["target_service"] != self.service or value["path"] != request.headers.get(
                "x-core-peer-path"
            ):
                raise HTTPException(403, "peer_scope_mismatch")
            file, checksum, size = await spool(self.root, request.stream())
            try:
                value = await self.access.call("peer-verify", {"grant": token})
                if checksum != value["body_sha256"]:
                    raise HTTPException(403, "peer_body_changed")
                profile = self.access.local_profile(value["account"])
                identity = "peer:" + value["id"]
                actor = Actor(
                    profile["id"],
                    profile["role"],
                    "management_api_key",
                    tuple(role_scopes(profile["role"])),
                    api_key_id=identity,
                    local=False,
                )
                self.access.peer_authorities[identity] = token
                self.access.profile_cache[identity] = (profile, __import__("time").monotonic() + 5)
                parsed = urlsplit(value["path"])
                headers = [
                    (
                        b"content-type",
                        request.headers.get("content-type", "application/octet-stream").encode(),
                    ),
                    (b"content-length", str(size).encode()),
                ]
                primary = None
                headers.extend(
                    (name.encode(), value.encode())
                    for name, value in value.get("headers", {}).items()
                )
                for item in value["assertions"]:
                    if item["service"] not in self.transport.components or not item[
                        "name"
                    ].startswith("x-fpl-"):
                        raise HTTPException(403, "peer_component_denied")
                    if item["name"] == "x-fpl-context":
                        primary = item
                    signed = issue_context(
                        actor,
                        service=item["service"],
                        method=item["method"],
                        path=item["path"],
                        private_key=self.access.private_key,
                        key_id="owner-v1",
                        request_sha256=item["request_sha256"],
                    )
                    headers.append((item["name"].encode(), signed.encode()))
                    if item.get("segment_peer"):
                        from fpl_visual.contracts.video_editor.video_segment_handoff import (
                            VISUAL_HANDOFFS,
                            visual_peer,
                        )

                        if (
                            self.service != "visual"
                            or value["source"] != "dsh-video-editor"
                            or not parsed.path.startswith(VISUAL_HANDOFFS + "/")
                        ):
                            raise HTTPException(403, "invalid_segment_peer")
                        headers.extend(
                            (name.lower().encode(), header.encode())
                            for name, header in visual_peer(self.access.state["peers"]["segment"])
                            .headers(value["method"], parsed.path, actor.user_id)
                            .items()
                        )
                if (
                    not primary
                    or primary["path"] != parsed.path
                    or primary["method"] != value["method"]
                ):
                    raise HTTPException(403, "peer_primary_required")
                from fpl_visual.core_segment_transfer import before_dispatch

                await before_dispatch(self, actor, value, file)
                component = self.transport.components[primary["service"]]
                scope = {
                    **request.scope,
                    "method": value["method"],
                    "path": parsed.path,
                    "raw_path": parsed.path.encode(),
                    "query_string": parsed.query.encode(),
                    "headers": headers,
                    "app": component,
                }
                finished = False

                async def receive():
                    nonlocal finished
                    if finished:
                        return await request.receive()
                    chunk = await asyncio.to_thread(file.read, 1024**2)
                    if not chunk:
                        finished = True
                    return {"type": "http.request", "body": chunk, "more_body": bool(chunk)}

                class Forward(Response):
                    async def __call__(self, _scope, _receive, send):
                        try:
                            await component(scope, receive, send)
                        finally:
                            file.close()
                            self_access.peer_authorities.pop(identity, None)
                            self_access.profile_cache.pop(identity, None)

                self_access = self.access
                return Forward()
            except BaseException:
                file.close()
                raise
