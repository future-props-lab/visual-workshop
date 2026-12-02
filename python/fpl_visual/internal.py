"""Private component transport and bounded owner authorization; never HTTP-mounted."""

import secrets
import time

import httpx
import jwt
from fastapi import FastAPI, HTTPException, Request
from fastapi.responses import JSONResponse

from fpl_visual.contracts.asset_library.retention_authority import (
    RetentionRequest,
    issue_retention,
    verify_retention,
)
from fpl_visual.contracts.identity.delegation import RequestGrant, permitted
from fpl_visual.contracts.identity.principal import StudioPrincipal
from fpl_visual.route_permissions import route_permission
from fpl_visual.workshop.copy_permissions import copy_grant, copy_source


class ComponentTransport(httpx.AsyncBaseTransport):
    """Logical compatibility hosts resolve only to explicitly assembled ASGI components."""

    def __init__(self):
        self.components = {}
        self.peer_transfer = None

    async def handle_async_request(self, request):
        component = self.components.get(request.url.host)
        if component is None and getattr(self, "peer", None) is not None:
            response = await self.peer.external(request)
            if response is not None:
                return response
        if component is None:
            return httpx.Response(
                503,
                json={
                    "code": "component_unavailable",
                    "message": "所需的应用或 Core 能力尚未连接。",
                },
                request=request,
            )
        return await httpx.ASGITransport(app=component).handle_async_request(request)


def create_identity(access, catalog):
    app = FastAPI(docs_url=None, redoc_url=None, openapi_url=None)

    def component(request, service):
        expected = access.state["credentials"].get(service)
        if not expected or not secrets.compare_digest(
            request.headers.get("authorization", ""), "Bearer " + expected
        ):
            raise HTTPException(403, "component_credential_required")

    def verified(body, *, durable=False):
        try:
            actor = access.verify(
                body["assertion"],
                body["service"],
                body["method"],
                body["path"],
                durable=durable,
            )
        except jwt.InvalidTokenError:
            raise HTTPException(401, "invalid_or_expired_context") from None
        require_permission(actor, body["method"], body["path"])
        return actor

    def require_permission(actor, method, path):
        permission = route_permission(method, path)
        principal = StudioPrincipal(
            actor.user_id,
            False,
            actor.auth_kind,
            frozenset(actor.scopes),
            actor.platform_role,
            actor.session_id,
        )
        if permission is None or not principal.allows(permission):
            raise HTTPException(403, "insufficient_permission")

    def current_copy_actor(actor, method, path):
        current = access.actor_for(
            access.profile(actor),
            actor.session_id or actor.api_key_id,
            actor.auth_kind,
        )
        if current.user_id != actor.user_id:
            raise HTTPException(401, "account_changed")
        require_permission(current, method, path)
        return current

    @app.post("/_internal/v1/authorization/delegate")
    async def delegate(request: Request):
        body = await request.json()
        assertion = body.pop("assertion")
        grant = RequestGrant(**body)
        component(request, grant.caller)
        from fpl_visual.card_cleanup_protocol import cleanup_grant
        copying = copy_grant(grant)
        if not (permitted(grant, catalog) or copying or cleanup_grant(grant)):
            raise HTTPException(403, "delegation_denied")
        actor = verified(
            dict(
                assertion=assertion,
                service=grant.caller,
                method=grant.source_method,
                path=grant.source_path,
            ),
            # Only the authenticated copy component can continue its signed
            # operation. Every step checks the live session and current role;
            # public routes still reject expiry and target tokens remain 20s.
            durable=copying,
        )
        if not await access.active_async(actor):
            raise HTTPException(401, "account_revoked")
        if copying:
            actor = current_copy_actor(actor, grant.source_method, grant.source_path)
        return {
            "assertion": access.assertion(
                actor, grant.target_service, grant.target_method, grant.target_path
            )
        }

    @app.post("/_internal/v1/authorization/live")
    async def live(request: Request):
        body = await request.json()
        component(request, body["service"])
        try:
            if body["path"].startswith("/_internal/v1/"):
                actor = access.verify(
                    body["assertion"],
                    body["service"],
                    body["method"],
                    body["path"],
                    durable=True,
                )
            else:
                actor = verified(body, durable=True)
            active = await access.active_async(actor)
            if active and body["service"] == "visual" and copy_source(body["method"], body["path"]):
                current_copy_actor(actor, body["method"], body["path"])
            return {"active": active}
        except Exception:
            return {"active": False}

    @app.post("/_internal/v1/tasks/authorize")
    async def task_authority(request: Request):
        body = await request.json()
        component(request, body["service"])
        return {
            "allowed": await access.task_account(body.get("owner_user_id"), body.get("permission")),
            "revision": 1,
        }

    @app.post("/_internal/v1/asset-retention/authorize")
    async def retention(request: Request):
        body = RetentionRequest.model_validate(await request.json())
        component(request, body.caller)
        if body.caller not in {"visual", "video"} or body.community is not None:
            raise HTTPException(403, "retention_scope_denied")
        actor = verified(
            dict(
                assertion=body.assertion,
                service=body.caller,
                method=body.source_method,
                path=body.source_path,
            ),
            durable=body.change.visual_upload is not None,
        )
        if not await access.active_async(actor):
            raise HTTPException(401, "account_revoked")
        body.change.validate_service(body.caller)
        # Enforce the original source-to-mutation binding in the owned policy port.
        from fpl_visual.retention_policy import valid_source

        if not valid_source(body):
            raise HTTPException(403, "retention_source_mismatch")
        return {
            "authority": issue_retention(
                actor,
                caller=body.caller,
                change=body.change,
                private_key=access.private_key,
                key_id="owner-v1",
            )
        }

    @app.post("/_internal/v1/asset-retention/check")
    async def retention_check(request: Request):
        component(request, "assets")
        body = await request.json()
        try:
            authority = verify_retention(body["authority"], public_key=access.public_key)
            active = (
                await access.active_async(authority.actor)
                and time.time() <= authority.prepare_before
            )
            return {"active": active}
        except Exception:
            return {"active": False}

    @app.exception_handler(ValueError)
    async def invalid(request, exc):
        return JSONResponse({"code": "invalid_component_request"}, status_code=422)

    return app
