import httpx
import pytest
from fpl_visual.gateway import create_app
from fpl_visual.owner_access import create_ticket
from fpl_visual.service import initialize


@pytest.fixture
async def application(tmp_path):
    root = tmp_path / "application"
    initialize(root)
    app = create_app(root, port=9360, run_worker=False)
    async with app.router.lifespan_context(app):
        async with httpx.AsyncClient(
            transport=httpx.ASGITransport(app=app),
            base_url="http://127.0.0.1:9360",
            headers={"Origin": "http://127.0.0.1:9360"},
        ) as client:
            ticket = create_ticket(root)
            response = await client.post("/v1/app/session", json={"ticket": ticket})
            assert response.status_code == 200, response.text
            client.headers["X-CSRF-Token"] = client.cookies["dsh_visual_workshop_csrf"]
            yield app, client, root
