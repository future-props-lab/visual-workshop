import hashlib
import hmac
import sys
from contextlib import AsyncExitStack
from pathlib import Path

import httpx
import pytest_asyncio

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "python"))
sys.path.insert(0, str(Path(__file__).resolve().parent))
from authority import Authority
from fpl_visual.gateway import create_app
from fpl_visual.owner_access import OwnerAccess, atomic_json
from fpl_visual.service import initialize


@pytest_asyncio.fixture
async def paired_application(tmp_path):
    root = tmp_path / "application"
    initialize(root)
    authority = Authority()
    config = {
        "id": "dsh-visual-workshop",
        "token": "isolated-client-token",
        "origin": "http://127.0.0.1:19310",
        "account_id": authority.profiles[0]["id"],
    }
    if "visual" in {"visual", "video"}:
        config["legacy_owner_id"] = OwnerAccess(root).owner_id
    atomic_json(root / "identity.json", config)
    app = create_app(root, run_worker=False, port=9360)
    access = app.state.owner_access
    access.call = authority.call
    async with AsyncExitStack() as stack:
        await stack.enter_async_context(app.router.lifespan_context(app))
        clients = []
        for token in authority.tokens:
            current = await access.resolve(token)
            client = await stack.enter_async_context(
                httpx.AsyncClient(
                    transport=httpx.ASGITransport(app=app),
                    base_url="http://127.0.0.1:9360",
                    headers={"Origin": "http://127.0.0.1:9360"},
                )
            )
            client.cookies.set(access.cookie, token)
            csrf = hmac.new(
                access.state["session_secret"].encode(), current.session_id.encode(), hashlib.sha256
            ).hexdigest()
            client.cookies.set("dsh_visual_workshop_csrf", csrf)
            client.headers["X-CSRF-Token"] = csrf
            clients.append(client)
        yield app, clients, root, authority


@pytest_asyncio.fixture
async def paired_clients(paired_application):
    return paired_application[1]


@pytest_asyncio.fixture
async def application(paired_application):
    app, clients, root, _ = paired_application
    return app, clients[0], root
