"""Loopback HTTP boundary. No private component endpoints are publicly routable."""

import hashlib
import hmac
import json
from contextlib import AsyncExitStack, asynccontextmanager

from fastapi import FastAPI, HTTPException, Request
from fastapi.responses import FileResponse, JSONResponse, RedirectResponse
from starlette.staticfiles import StaticFiles

from fpl_visual.contracts.identity.permissions import ADMIN_PERMISSIONS
from fpl_visual.runtime.lifecycle.locking import service_lock
from fpl_visual.service import APP_ID, PORT, PROJECT_ROOT, SERVICE, create_components


def create_app(root, *, port=PORT, run_worker=True, web_root=None):
    root = root.resolve()
    access, catalog, transport = create_components(root, run_worker=run_worker)
    web = web_root or PROJECT_ROOT / ".runtime/web"

    @asynccontextmanager
    async def lifespan(app):
        with service_lock(root / "application"):
            async with AsyncExitStack() as stack:
                await stack.enter_async_context(transport.core.lifespan())
                for component in transport.components.values():
                    await stack.enter_async_context(component.router.lifespan_context(component))
                yield

    app = FastAPI(
        title="视觉创作工坊",
        version="0.1.0",
        lifespan=lifespan,
        docs_url=None,
        redoc_url=None,
        openapi_url=None,
    )
    app.state.owner_access = access
    app.state.core = getattr(transport, "core", None)
    app.state.components = transport.components
    app.state.catalog = catalog
    app.state.peers = transport.peer_transfer
    transport.peer_transfer.install(app)
    origin = f"http://127.0.0.1:{port}"

    def csrf(actor):
        return hmac.new(
            access.state["session_secret"].encode(),
            actor.session_id.encode(),
            hashlib.sha256,
        ).hexdigest()

    def plugin_actor(request):
        prefix = "/v1/visual-workshop"
        if request.url.path != prefix and not request.url.path.startswith(prefix + "/"):
            return None
        expected = hmac.new(
            access.state["session_secret"].encode(), b"dsh-plugin-v1", hashlib.sha256
        ).hexdigest()
        if not hmac.compare_digest(request.headers.get("authorization", ""), "Bearer " + expected):
            return None
        from fpl_visual.contracts.identity.claims import Actor
        from fpl_visual.contracts.identity.permissions import role_scopes

        return Actor(
            access.owner_id,
            "user",
            "management_api_key",
            tuple(role_scopes("user")),
            api_key_id="dsh-plugin-v1",
            local=False,
        )

    def actor(request):
        if current := plugin_actor(request):
            return current
        return access.session(request.cookies.get(access.cookie, ""))

    @app.middleware("http")
    async def boundary(request: Request, call_next):
        if request.headers.get("host") != f"127.0.0.1:{port}":
            return JSONResponse({"code": "host_not_allowed"}, status_code=403)
        if request.headers.get("sec-fetch-site") == "cross-site":
            return JSONResponse({"code": "origin_not_allowed"}, status_code=403)
        peer_request = request.url.path.startswith("/__app_peer/")
        if peer_request and ("origin" in request.headers or "cookie" in request.headers):
            return JSONResponse({"code": "peer_request_required"}, status_code=403)
        if (
            request.method not in {"GET", "HEAD", "OPTIONS"}
            and plugin_actor(request) is None
            and not peer_request
        ):
            if request.headers.get("origin") != origin:
                return JSONResponse({"code": "origin_not_allowed"}, status_code=403)
            if request.url.path != "/v1/app/session":
                try:
                    current = actor(request)
                    if not hmac.compare_digest(
                        request.headers.get("x-csrf-token", ""), csrf(current)
                    ):
                        raise HTTPException(403, "csrf_required")
                except HTTPException as exc:
                    return JSONResponse(
                        {"code": "session_or_csrf_required"},
                        status_code=exc.status_code,
                    )
        response = await call_next(request)
        response.headers["X-Content-Type-Options"] = "nosniff"
        response.headers["Referrer-Policy"] = "no-referrer"
        response.headers["X-Frame-Options"] = "DENY"
        if request.url.path.startswith("/v1/"):
            response.headers["Cache-Control"] = "no-store"
        return response

    @app.get("/health")
    async def health():
        return {"status": "ok", "application": APP_ID, "version": "0.1.0"}

    @app.get("/ready")
    async def ready():
        # Honest aggregate readiness: editing services plus background runners and browser build.
        from sqlalchemy import text

        if not (web / "index.html").is_file():
            raise HTTPException(503, {"code": "web_build_missing"})
        for name in ("assets", "rendering", SERVICE):
            component = transport.components[name]
            async with component.state.database.sessions() as session:
                await session.execute(text("SELECT 1"))
        if run_worker:
            state = transport.components[SERVICE].state
            for path in [
                "project_certifications",
                "reference_delivery",
                "snapshot_imports.delivery",
                "generation_runner",
                "composition_runner",
            ]:
                runner = state
                for part in path.split("."):
                    runner = getattr(runner, part, None)
                if runner is not None and not runner.is_healthy:
                    raise HTTPException(503, {"code": "application_runner_unavailable"})
        return {
            "status": "ready",
            "application": APP_ID,
            "editing": True,
            "core_connected": transport.core.connected.is_set(),
            "cross_app_connected": bool(transport.peer_transfer.store.all()),
        }

    @app.post("/v1/app/session")
    async def exchange(request: Request):
        body = await request.json()
        ticket = body.get("ticket")
        if not isinstance(ticket, str) or len(ticket) > 256:
            raise HTTPException(422, {"code": "invalid_ticket"})
        token = await access.exchange(ticket)
        current = access.session(token)
        response = JSONResponse({"signed_in": True})
        response.set_cookie(access.cookie, token, httponly=True, samesite="strict", max_age=86400)
        response.set_cookie(
            APP_ID.replace("-", "_") + "_csrf",
            csrf(current),
            samesite="strict",
            max_age=86400,
        )
        return response

    @app.get("/v1/auth/me")
    async def me(request: Request):
        current = actor(request)
        return {
            "user": {
                "id": current.user_id,
                "username": "local-owner",
                "display_name": "本机所有者",
                "email": None,
                "avatar_url": None,
                "is_platform_admin": True,
                "platform_role": "admin",
                "revision": 0,
            },
            "must_change_password": False,
            "storage_upgrade_required": False,
            "session_expires_at": None,
            "permission_keys": sorted(ADMIN_PERMISSIONS),
        }

    @app.post("/v1/auth/logout")
    async def logout(request: Request):
        await access.logout(actor(request))
        response = JSONResponse({"logged_out": True})
        response.delete_cookie(access.cookie)
        response.delete_cookie(APP_ID.replace("-", "_") + "_csrf")
        return response

    @app.post("/v1/app/core-reconcile")
    async def reconcile(request: Request):
        current = actor(request)
        if current.auth_kind != "session":
            raise HTTPException(403, "owner_session_required")
        body = await request.json()
        identity, core_id = body.get("task_id"), body.get("core_task_id")
        if not isinstance(identity, str) or not isinstance(core_id, str):
            raise HTTPException(422, "invalid_task_identity")
        models = transport.components["models"].state
        ledger = models.ledger
        local = ledger.local_task(identity)
        plan = ledger.plan(local["plan"])
        if plan is None or plan["owner"] != current.user_id:
            raise HTTPException(404, "generation_task_not_found")
        try:
            value = await transport.core.call("task.get", {"id": core_id})
        except Exception:
            raise HTTPException(503, {"code": "core_task_unconfirmed"}) from None
        expected = json.loads(plan["executions"])[identity]
        actual = value.get("request", {})
        if any(actual.get(k) != v for k, v in expected.items() if k != "application_id"):
            raise HTTPException(409, {"code": "core_request_mismatch"})
        if not actual.get("application_id", "").endswith("-" + expected["application_id"]):
            raise HTTPException(409, {"code": "core_application_mismatch"})
        ledger.bind_task(identity, core_id)
        return {"reconciled": True}

    @app.get("/v1/automation/runtime")
    async def runtime(request: Request):
        actor(request)
        return {"local_browser": True}

    @app.get("/v1/app/appearance")
    async def appearance():
        return {"loading_art": (public / "brand/loading/kurisu-run.webm").is_file()}

    @app.api_route("/v1/{path:path}", methods=["GET", "POST", "PUT", "PATCH", "DELETE", "HEAD"])
    async def dispatch(path: str, request: Request):
        current = actor(request)
        operation = catalog.match(request.method, request.url.path)
        if operation is None:
            raise HTTPException(404, {"code": "operation_not_found"})
        component = transport.components.get(operation.service)
        if component is None:
            raise HTTPException(
                503,
                {
                    "code": "capability_not_connected",
                    "message": "所需的应用或 Core 能力尚未连接。",
                },
            )
        # Stream the original body and response. Request-bound assertions are minted only here.
        assertion = access.assertion(current, operation.service, request.method, request.url.path)
        headers = [
            (k, v)
            for k, v in request.scope["headers"]
            if k.lower() not in {b"x-fpl-context", b"authorization", b"cookie"}
        ]
        headers.append((b"x-fpl-context", assertion.encode()))
        scope = {**request.scope, "headers": headers, "app": component}

        async def forward(send):
            await component(scope, request.receive, send)

        # Returning an ASGI callable preserves streaming/cancellation without buffering media.
        from starlette.responses import Response

        class ComponentResponse(Response):
            async def __call__(self, _scope, _receive, send):
                await forward(send)

        return ComponentResponse()

    if (web / "assets").is_dir():
        app.mount("/assets", StaticFiles(directory=web / "assets"), name="assets")
    public = PROJECT_ROOT / ".runtime/assets"

    @app.get("/brand/{asset:path}")
    async def brand_asset(asset: str):
        directory = (public / "brand").resolve()
        target = (directory / asset).resolve()
        if directory not in target.parents:
            raise HTTPException(404)
        return FileResponse(target if target.is_file() else PROJECT_ROOT / "src/icon.svg")

    providers = PROJECT_ROOT / ".runtime/assets/providers"
    if providers.is_dir():
        app.mount("/providers", StaticFiles(directory=providers), name="provider-icons")

    @app.get("/app-icon.svg")
    async def application_icon():
        personal = PROJECT_ROOT / ".runtime/assets/brand/visual-workshop-mark.png"
        return FileResponse(personal if personal.is_file() else PROJECT_ROOT / "src/icon.svg")

    @app.get("/")
    async def home():
        return RedirectResponse("/apps/visual-workshop")

    @app.get("/apps/visual-workshop")
    @app.get("/apps/visual-workshop/{page:path}")
    async def browser(page: str = ""):
        if not (web / "index.html").is_file():
            raise HTTPException(503, {"code": "web_build_missing", "message": "请先构建应用界面。"})
        return FileResponse(web / "index.html", headers={"Cache-Control": "no-cache"})

    return app
