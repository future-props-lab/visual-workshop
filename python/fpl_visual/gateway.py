"""Loopback HTTP boundary. No private component endpoints are publicly routable."""

import hashlib
import hmac
import json
from contextlib import AsyncExitStack, asynccontextmanager, nullcontext
from pathlib import Path

from fastapi import FastAPI, HTTPException, Request
from fastapi.responses import FileResponse, JSONResponse, RedirectResponse
from starlette.staticfiles import StaticFiles

from fpl_visual.runtime.lifecycle.locking import service_lock
from fpl_visual.service import APP_ID, PORT, PROJECT_ROOT, SERVICE, create_components


def create_app(root, *, port=PORT, run_worker=True, web_root=None, embedded_core=None, launch_secret=None, lock_held=False):
    root = root.resolve()
    access, catalog, transport = create_components(root, run_worker=run_worker, embedded_core=embedded_core)
    web = web_root or PROJECT_ROOT / ".runtime/web"

    @asynccontextmanager
    async def lifespan(app):
        with nullcontext() if lock_held else service_lock(root / "application"):
            async with AsyncExitStack() as stack:
                if embedded_core is not None:
                    await stack.enter_async_context(embedded_core)
                await stack.enter_async_context(transport.core.lifespan())
                for component in transport.components.values():
                    await stack.enter_async_context(component.router.lifespan_context(component))
                yield

    app = FastAPI(
        title="视觉创作工坊",
        version="0.2.0",
        lifespan=lifespan,
        docs_url=None,
        redoc_url=None,
        openapi_url=None,
    )
    app.state.owner_access = access
    app.state.core = getattr(transport, "core", None)
    app.state.components = transport.components
    app.state.catalog = catalog
    transport.peer.install(app)
    origin = f"http://127.0.0.1:{port}"
    project_file_copies = None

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
        return getattr(request.state, "plugin_actor", None)

    def actor(request):
        if current := plugin_actor(request):
            return current
        return access.session(request.cookies.get(access.cookie, ""))

    @app.middleware("http")
    async def boundary(request: Request, call_next):
        if request.method not in {"GET", "HEAD", "OPTIONS"} and (root / ".storage-paused").exists():
            return JSONResponse(
                {"code": "storage_migrating", "detail": "存储迁移中，请稍后重试"},
                503,
                headers={"Retry-After": "5"},
            )
        if request.headers.get("host") != f"127.0.0.1:{port}":
            return JSONResponse({"code": "host_not_allowed"}, status_code=403)
        if request.headers.get("sec-fetch-site") == "cross-site":
            return JSONResponse({"code": "origin_not_allowed"}, status_code=403)
        try:
            if request.url.path.startswith("/v1/") and request.url.path not in {
                "/v1/app/session",
                "/v1/app/login",
                "/v1/app/password-session",
                "/v1/app/local-session",
                "/v1/app/appearance",
            }:
                if request.headers.get("authorization"):
                    expected = hmac.new(
                        access.state["session_secret"].encode(), b"dsh-plugin-v1", hashlib.sha256
                    ).hexdigest()
                    if not hmac.compare_digest(
                        request.headers["authorization"], "Bearer " + expected
                    ):
                        raise HTTPException(401, {"code": "plugin_credential_required"})
                    request.state.plugin_actor = await access.plugin_identity()
                else:
                    await access.resolve(request.cookies.get(access.cookie, ""))
        except HTTPException as exc:
            return JSONResponse(exc.detail, status_code=exc.status_code)
        peer_request = (
            request.url.path.startswith("/__app_peer/") or request.url.path == "/__core_peer"
        )
        if peer_request and ("origin" in request.headers or "cookie" in request.headers):
            return JSONResponse({"code": "peer_request_required"}, status_code=403)
        if (
            request.method not in {"GET", "HEAD", "OPTIONS"}
            and plugin_actor(request) is None
            and not peer_request
            and not (embedded_core is not None and request.url.path == "/__desktop/session")
            and request.url.path != "/__desktop/interaction"
        ):
            if request.headers.get("origin") != origin:
                return JSONResponse({"code": "origin_not_allowed"}, status_code=403)
            if request.url.path not in {"/v1/app/session", "/v1/app/login", "/v1/app/password-session", "/v1/app/local-session"}:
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

    if embedded_core is not None:
        from fpl_core.desktop import install_routes

        def active_tasks():
            from .storage_models import models_for
            from .storage_records import active_jobs
            return sum(active_jobs(root / name / "service.db", models_for(name))
                       for name in ["visual", "assets", "rendering"])

        from fpl_core.project_files import install_project_files
        project_file_copies = install_project_files(app, embedded_core, access, catalog, transport, APP_ID)

        install_routes(app, embedded_core, access, csrf, application_id=APP_ID,
            title="视觉创作工坊", path="/core/", port=port,
            launch_secret=launch_secret, active_tasks=active_tasks)

    from .interaction import install_interactions
    install_interactions(app, actor, launch_secret)

    @app.post("/v1/app/core-reconcile")
    async def reconcile(request: Request):
        current = actor(request)
        if current.auth_kind != "session":
            raise HTTPException(403, "owner_session_required")
        body = await request.json()
        identity, core_id = body.get("task_id"), body.get("core_task_id")
        if not isinstance(identity, str) or not isinstance(core_id, str):
            raise HTTPException(422, "invalid_task_identity")
        models = (await transport.components["models"].state.for_owner(current.user_id)).state
        ledger = models.ledger
        local = ledger.local_task(identity)
        if local is None:
            raise HTTPException(404, "generation_task_not_found")
        plan = ledger.plan(local["plan"])
        if plan is None or plan["owner"] != current.user_id:
            raise HTTPException(404, "generation_task_not_found")
        try:
            value = await transport.core.call(current, "task.get", {"id": core_id})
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

    @app.get("/v1/app/core")
    async def open_core(request: Request, target: str = "models"):
        actor(request)
        paths = {
            "models": "/model-service",
            "assistant": "/model-test",
            "account": "/account",
            "home": "/",
        }
        if target not in paths:
            raise HTTPException(404, "core_target_not_found")
        return RedirectResponse(access.config()["origin"] + ("/core" if embedded_core is not None else "") + paths[target], 303)

    @app.get("/health")
    async def health():
        return {
            "status": "ok",
            "application": APP_ID,
            "storage_root_id": hashlib.sha256(str(root).encode()).hexdigest(),
            "version": "0.2.0",
        }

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
            "storage_root_id": hashlib.sha256(str(root).encode()).hexdigest(),
            "editing": True,
            "core_connected": any(
                port.connected.is_set() for port in transport.core.ports.values()
            ),
            "cross_app_connected": any(
                port.connected.is_set() for port in transport.core.ports.values()
            ),
        }

    @app.post("/v1/app/login")
    async def login():
        import secrets

        state = secrets.token_urlsafe(32)
        response = JSONResponse({"url": access.login_url(state)})
        response.set_cookie(
            APP_ID.replace("-", "_") + "_login_state",
            state,
            httponly=True,
            samesite="lax",
            max_age=120,
        )
        return response

    @app.post("/v1/app/session")
    async def exchange(request: Request):
        body = await request.json()
        ticket = body.get("ticket")
        if not isinstance(ticket, str) or len(ticket) > 256:
            raise HTTPException(422, {"code": "invalid_ticket"})
        if not hmac.compare_digest(
            str(body.get("state", "")),
            request.cookies.get(APP_ID.replace("-", "_") + "_login_state", ""),
        ) or not body.get("state"):
            raise HTTPException(403, {"code": "login_state_invalid"})
        token = await access.exchange(ticket)
        current = access.session(token)
        import asyncio

        try:
            await asyncio.wait_for(transport.core.for_actor(current), 2)
        except (Exception, asyncio.TimeoutError):
            pass
        response = JSONResponse({"signed_in": True})
        response.delete_cookie(APP_ID.replace("-", "_") + "_login_state")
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
        profile = access.profile(current)
        from fpl_visual.contracts.identity.permissions import role_permissions

        return {
            "user": {
                "id": current.user_id,
                "username": profile["username"],
                "display_name": profile["display_name"],
                "email": None,
                "avatar_url": None,
                "is_platform_admin": current.platform_role == "admin",
                "platform_role": current.platform_role,
                "revision": profile["revision"],
            },
            "must_change_password": False,
            "storage_upgrade_required": False,
            "session_expires_at": None,
            "permission_keys": sorted(role_permissions(current.platform_role)),
        }

    @app.post("/v1/auth/logout")
    async def logout(request: Request):
        await access.logout(actor(request))
        response = JSONResponse({"logged_out": True})
        response.delete_cookie(access.cookie)
        response.delete_cookie(APP_ID.replace("-", "_") + "_csrf")
        return response

    @app.get("/v1/automation/runtime")
    async def runtime(request: Request):
        actor(request)
        return {"local_browser": True}

    @app.get("/v1/app/appearance")
    async def appearance():
        return {"loading_art": (public / "brand/loading/kurisu-run.webm").is_file()}

    from fpl_visual.agent_preview import install_agent_preview
    install_agent_preview(app, actor, access, transport)

    @app.api_route("/v1/{path:path}", methods=["GET", "POST", "PUT", "PATCH", "DELETE", "HEAD"])
    async def dispatch(path: str, request: Request):
        current = actor(request)
        operation = catalog.match(request.method, request.url.path)
        if operation is None:
            raise HTTPException(404, {"code": "operation_not_found"})
        component = transport.components.get(operation.service)
        if embedded_core is not None and request.method == "POST":
            import re
            copy_source = re.fullmatch(r"/v1/visual-workshop/projects/([^/]+)/copies", request.url.path)
            if copy_source is not None:
                import httpx
                from fpl_visual.workshop.schemas.workshop import VisualProjectCopyIn
                try:
                    body = VisualProjectCopyIn.model_validate_json(await request.body())
                except ValueError:
                    raise HTTPException(422, "invalid_copy_request") from None
                source, request_id = copy_source[1], str(body.request_id)
                assertion = access.assertion(current, operation.service, "POST", request.url.path)
                async with httpx.AsyncClient(transport=transport, timeout=None) as client:
                    response = await client.post(
                        "http://visual:8080" + request.url.path,
                        headers={"X-Fpl-Context": assertion}, json=body.model_dump(mode="json"),
                    )
                if response.is_success and response.json().get("copy_scope") == "full":
                    if project_file_copies is None:
                        raise HTTPException(503, {"code": "copy_core_unavailable", "message": "请更新内嵌 Core 后恢复原复制请求。"})
                    await project_file_copies.prepare(request, source, request_id)
                    await project_file_copies.complete(request, source, response.json()["project"]["id"], request_id)
                return JSONResponse(response.json(), status_code=response.status_code)
        if component is None:
            import httpx

            assertion = access.assertion(
                current, operation.service, request.method, request.url.path
            )
            outbound = httpx.Request(
                request.method,
                "http://"
                + operation.service
                + ":8080"
                + request.url.path
                + ("?" + request.url.query if request.url.query else ""),
                headers={
                    "X-Fpl-Context": assertion,
                    "Content-Type": request.headers.get("content-type", "application/octet-stream"),
                },
                content=request.stream(),
            )
            response = await transport.handle_async_request(outbound)
            from fastapi.responses import StreamingResponse

            return StreamingResponse(
                response.aiter_raw(),
                status_code=response.status_code,
                headers=dict(response.headers),
                background=__import__(
                    "starlette.background", fromlist=["BackgroundTask"]
                ).BackgroundTask(response.aclose),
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

    if (web / "core-assets").is_dir():
        app.mount("/core-assets", StaticFiles(directory=web / "core-assets"), name="core-assets")

    if (web / "assets").is_dir():
        app.mount("/assets", StaticFiles(directory=web / "assets"), name="assets")
    import os
    public = PROJECT_ROOT / ".runtime/assets"
    bundled_assets = Path(os.environ["FPL_APP_RESOURCES"]) if os.environ.get("FPL_APP_RESOURCES") else None

    @app.get("/brand/{asset:path}")
    async def brand_asset(asset: str):
        directory = (web / "brand").resolve()
        target = (directory / asset).resolve()
        if directory not in target.parents:
            raise HTTPException(404)
        if not target.is_file():
            legacy_directory = (public / "brand").resolve()
            legacy = (legacy_directory / asset).resolve()
            if legacy_directory in legacy.parents and legacy.is_file():
                target = legacy
            else:
                target = bundled_assets / "icon.svg" if bundled_assets is not None else PROJECT_ROOT / "src/icon.svg"
        return FileResponse(target, headers={"Cache-Control":"no-cache"})

    providers = web / "providers"
    if not providers.is_dir():
        providers = public / "providers"
    if providers.is_dir():
        app.mount("/providers", StaticFiles(directory=providers), name="provider-icons")

    @app.get("/app-icon.svg")
    async def application_icon():
        if bundled_assets is not None:
            mark = bundled_assets / "brand-icon.png"
            return FileResponse(mark if mark.is_file() else bundled_assets / "icon.svg")
        personal = PROJECT_ROOT / ".runtime/assets/brand/visual-workshop-mark.png"
        return FileResponse(personal if personal.is_file() else PROJECT_ROOT / "src/icon.svg")

    @app.get("/")
    async def home():
        return RedirectResponse("/core/" if embedded_core is not None else "/apps/visual-workshop")

    @app.get("/core/{page:path}")
    @app.get("/apps/visual-workshop")
    @app.get("/apps/visual-workshop/{page:path}")
    async def browser(page: str = ""):
        if not (web / "index.html").is_file():
            raise HTTPException(503, {"code": "web_build_missing", "message": "请先构建应用界面。"})
        return FileResponse(web / "index.html", headers={"Cache-Control": "no-cache"})

    return app
