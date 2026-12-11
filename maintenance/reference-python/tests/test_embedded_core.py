"""The product runs with in-process capabilities and no external Core listener."""

from fastapi.testclient import TestClient

from fpl_visual.embedded import prepare
from fpl_visual.gateway import create_app


def test_embedded_bootstrap_identity_and_generation_catalog(tmp_path, monkeypatch):
    assets = tmp_path / 'packaged-assets'
    assets.mkdir()
    (assets / 'icon.svg').write_text('<svg xmlns="http://www.w3.org/2000/svg" width="32" height="32"/>')
    monkeypatch.setenv('FPL_APP_RESOURCES', str(assets))
    root = tmp_path / "visual"
    secret = "isolated-launch-secret-for-test-only"
    host = prepare(root, 19360)
    app = create_app(root, port=19360, run_worker=False, embedded_core=host, launch_secret=secret)
    headers = {"Origin": "http://127.0.0.1:19360"}
    with TestClient(app, base_url="http://127.0.0.1:19360", headers=headers) as client:
        assert client.post("/__desktop/session", headers={"x-fpl-launch": "wrong"}).status_code == 401
        assert client.post("/__desktop/session", headers={"x-fpl-launch": secret}).status_code == 200
        assert client.post("/__desktop/session", headers={"x-fpl-launch": secret}).status_code == 401
        identity = client.get("/v1/auth/me")
        assert identity.status_code == 200, identity.text
        assert identity.json()["user"]["is_platform_admin"]
        projects = client.get('/v1/visual-workshop/projects')
        assert projects.status_code == 200, projects.text
        assert client.get('/v1/app/storage').json()['path'] == str(root)
        assert client.get('/v1/core/storage').status_code == 403
        assert client.get("/ready").status_code == 200
        assert client.get("/", follow_redirects=False).headers["location"] == "/core/"
        assert client.get('/app-icon.svg').status_code == 200
        assert client.get('/brand/absent.png').status_code == 200
        assert client.get("/__desktop/status").status_code == 401
        status = client.get("/__desktop/status", headers={"x-fpl-control": secret})
        assert status.status_code == 200, status.text
        assert status.json()["active_tasks"] == 0
        core_identity = client.get("/v1/core/identity/me")
        assert core_identity.status_code == 200, core_identity.text
        assert core_identity.json()["account"]["id"] == host.accounts.initial["id"]
        assert client.post("/v1/core/session/local").status_code == 403


def test_external_state_requires_explicit_migration(tmp_path):
    import json
    import pytest

    (tmp_path / "identity.json").write_text(json.dumps({"origin": "http://127.0.0.1:9310"}))
    with pytest.raises(ValueError, match="迁移"):
        prepare(tmp_path, 19360)


def test_embedded_password_login_and_account_revocation(tmp_path):
    from urllib.parse import parse_qs, urlsplit

    host = prepare(tmp_path / 'visual', 19360)
    user = host.accounts.create('reader', 'Reader', 'isolated-password-123')
    app = create_app(tmp_path/'visual',port=19360,run_worker=False,embedded_core=host,
                     launch_secret='isolated-launch-secret-for-test-only')
    with TestClient(app,base_url='http://127.0.0.1:19360',headers={'Origin':'http://127.0.0.1:19360'}) as client:
        login = client.post('/v1/app/login')
        assert login.status_code == 200,login.text
        url = login.json()['url']
        assert client.get(url).status_code == 200
        state = parse_qs(urlsplit(url).query)['state'][0]
        assert client.post('/v1/app/password-session',json={'username':'reader','password':'isolated-password-123','state':'wrong'}).status_code == 403
        result = client.post('/v1/app/password-session',json={'username':'reader','password':'isolated-password-123','state':state})
        assert result.status_code == 200,result.text
        assert client.get('/v1/auth/me').json()['user']['id'] == user['id']
        assert client.get('/v1/core/identity/accounts').status_code == 403
        host.accounts.update(user['id'],active=False,expected_revision=user['revision'])
        assert client.get('/v1/auth/me').status_code == 401
