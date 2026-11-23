"""Per-account instances of the existing generation adapter preserve each durable ledger."""

import asyncio
from contextlib import AsyncExitStack, asynccontextmanager
from uuid import UUID

from fastapi import FastAPI, HTTPException, Request
from starlette.responses import Response

from fpl_visual.contracts.identity.claims import Actor
from fpl_visual.contracts.identity.permissions import role_scopes
from fpl_visual.contracts.visual_workshop.visual_generation import PEER_DOMAIN
from fpl_visual.core_models import create_models as create_owned_models
from fpl_visual.model_ledger import MIGRATIONS
from fpl_visual.runtime.database.migrations import apply
from fpl_visual.runtime.messaging.timed_peer import TimedPeer


class OwnerView:
    def __init__(self, access, owner):
        self.access, self.owner_id = access, owner

    def __getattr__(self, name):
        return getattr(self.access, name)

    def verify(self, *args, **kwargs):
        actor = self.access.verify(*args, **kwargs)
        if actor.user_id != self.owner_id:
            raise HTTPException(403, "generation_account_mismatch")
        return actor


def create_models(root, access, pool, transport, *, run_worker=True):
    children = {}
    lock = asyncio.Lock()
    stack = None

    def current_owner(owner):
        UUID(access.canonical_id(owner))
        return root if owner == access.owner_id else root / "accounts" / owner

    async def child(owner):
        async with lock:
            if owner in children:
                return children[owner]
            directory = current_owner(owner)
            directory.mkdir(parents=True, exist_ok=True, mode=0o700)
            apply(directory / "core-adapter.db", "core-adapter", MIGRATIONS)
            port = pool.port(access.canonical_id(owner))
            app = create_owned_models(
                directory, OwnerView(access, owner), port, transport, run_worker=run_worker
            )
            await stack.enter_async_context(app.router.lifespan_context(app))
            children[owner] = app
            return app

    @asynccontextmanager
    async def lifespan(app):
        nonlocal stack
        async with AsyncExitStack() as stack:
            # Resume only previously registered account bridges and their own ledgers.
            if access.identity_file.is_file():
                config = access.config()
                for directory in (root / "account-core").glob("*"):
                    if not (directory / "core.json").is_file():
                        continue
                    owner = (
                        config.get("legacy_owner_id")
                        if directory.name == config["account_id"] and config.get("legacy_owner_id")
                        else directory.name
                    )
                    await child(owner)
                    pool.start(directory.name)
            yield

    app = FastAPI(lifespan=lifespan, docs_url=None, redoc_url=None, openapi_url=None)

    @app.api_route("/{path:path}", methods=["GET", "POST", "PUT", "PATCH", "DELETE"])
    async def dispatch(path: str, request: Request):
        token = request.headers.get("x-fpl-context")
        if token:
            actor = access.verify(token, "models", request.method, request.url.path, durable=True)
            if not await access.active_async(actor):
                raise HTTPException(401, "account_revoked")
        else:
            owner = TimedPeer(access.state["peers"]["generation"], domain=PEER_DOMAIN).owner(
                request.method, request.url.path, request.headers
            )
            if not await access.task_account(owner, "content.write"):
                raise HTTPException(403, "account_revoked")
            actor = Actor(
                owner,
                "user",
                "management_api_key",
                tuple(role_scopes("user")),
                api_key_id="dsh-plugin-v1",
                local=False,
            )
        await pool.for_actor(actor)
        component = await child(actor.user_id)

        class Forward(Response):
            async def __call__(self, scope, receive, send):
                await component(scope, receive, send)

        return Forward()

    app.state.for_owner = child
    return app
