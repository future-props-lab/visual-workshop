import json
from uuid import uuid4
import httpx
import pytest
from fpl_visual.install_authorization import apply_authorization
APP = "dsh-visual-workshop"

def grant(tmp_path):
    account = str(uuid4())
    value = {"version": 1, "origin": "http://127.0.0.1:19310", "application_origin": "http://127.0.0.1:19362", "account_id": account,
        "client": {"id": APP, "token": "isolated-client-" + "a" * 40, "origin": "http://127.0.0.1:19362", "callback": "/apps/test"},
        "bridge": {"id": "isolated-bridge", "token": "b" * 48}}
    path = tmp_path / "grant.json"
    path.write_text(json.dumps(value)); path.chmod(0o600)
    return account, value, path

@pytest.mark.asyncio
async def test_grant_idempotent_and_rejects_account_transfer(tmp_path, monkeypatch):
    account, value, path = grant(tmp_path)
    root = tmp_path / "state"; root.mkdir()
    client_token = value["client"]["token"]
    original = httpx.AsyncClient
    def request(req):
        assert req.headers["authorization"] == "Bearer " + client_token
        assert "cookie" not in req.headers
        assert json.loads(req.content)["owner_user_id"] == account
        return httpx.Response(200, json={"caller": {"id": account}})
    monkeypatch.setattr("fpl_visual.install_authorization.httpx.AsyncClient", lambda **kw: original(**kw, transport=httpx.MockTransport(request)))
    await apply_authorization(root, path, APP, 19362)
    initial = (root / "identity.json").read_bytes()
    value["client"] = None; path.write_text(json.dumps(value))
    await apply_authorization(root, path, APP, 19362)
    assert (root / "identity.json").read_bytes() == initial
    assert (root / "identity.json").stat().st_mode & 0o077 == 0
    assert json.loads((root / "account-core" / account / "core.json").read_text())["id"] == "isolated-bridge"
    value["account_id"] = str(uuid4()); path.write_text(json.dumps(value))
    with pytest.raises(ValueError, match="其他 Core 账号"):
        await apply_authorization(root, path, APP, 19362)
    assert (root / "identity.json").read_bytes() == initial

@pytest.mark.asyncio
async def test_bad_grant_leaves_configuration_untouched(tmp_path):
    _, value, path = grant(tmp_path)
    root = tmp_path / "untouched"
    path.chmod(0o644)
    with pytest.raises(ValueError, match="所有者"):
        await apply_authorization(root, path, APP, 19362)
    path.chmod(0o600)
    with pytest.raises(ValueError, match="地址不匹配"):
        await apply_authorization(root, path, APP, 19363)
    value["client"] = None; path.write_text(json.dumps(value))
    with pytest.raises(ValueError, match="恢复配对"):
        await apply_authorization(root, path, APP, 19362)
    assert not root.exists()
