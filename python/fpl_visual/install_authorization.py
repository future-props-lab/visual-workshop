"""Consume a browser-approved Core grant through the provider's own CLI."""
import json
import stat
from pathlib import Path
from urllib.parse import urlsplit
from uuid import UUID

import httpx

from .owner_access import OwnerAccess, atomic_json


async def apply_authorization(root, path, application_id, port, *, legacy_owner=False):
    path = Path(path)
    info = path.lstat()
    if not stat.S_ISREG(info.st_mode) or info.st_mode & 0o077 or info.st_size > 65536:
        raise ValueError("安装授权必须为仅所有者可读的普通文件")
    value = json.loads(path.read_text())
    if value.get("version") != 1:
        raise ValueError("安装授权版本无效")
    origin = value["origin"]
    url = urlsplit(origin)
    if (url.scheme != "http" or url.hostname != "127.0.0.1" or not url.port
        or origin != f"http://127.0.0.1:{url.port}"
        or value.get("application_origin") != f"http://127.0.0.1:{port}"):
        raise ValueError("安装授权服务地址不匹配")
    account = str(UUID(value["account_id"]))
    existing = root / "identity.json"
    if existing.exists():
        if existing.is_symlink() or existing.stat().st_mode & 0o077:
            raise ValueError("现有身份配置不安全")
        identity = json.loads(existing.read_text())
        if identity["account_id"] != account or identity["origin"] != origin:
            raise ValueError("应用已属于其他 Core 账号，不会转移私人数据")
    else:
        client = value.get("client")
        if not isinstance(client, dict) or client.get("id") != application_id or not isinstance(client.get("token"), str) or len(client["token"]) < 32:
            raise ValueError("应用身份已登记但本机缺少凭据，请显式恢复配对")
        identity = {**client, "application_origin": value["application_origin"], "origin": origin, "account_id": account}
        if legacy_owner:
            identity["legacy_owner_id"] = OwnerAccess(root).owner_id
    if identity["id"] != application_id:
        raise ValueError("安装授权属于其他应用")
    async with httpx.AsyncClient(base_url=origin, trust_env=False, follow_redirects=False, timeout=10) as client:
        response = await client.post("/v1/identity/directory", headers={"Authorization": "Bearer " + identity["token"]},
            json={"application_id": application_id, "owner_user_id": account})
        response.raise_for_status()
        if response.json()["caller"]["id"] != account:
            raise ValueError("Core 账号核验失败")
    bridge = value.get("bridge")
    if not isinstance(bridge, dict) or not isinstance(bridge.get("token"), str) or len(bridge["token"]) < 32 or not isinstance(bridge.get("id"), str):
        raise ValueError("安装授权缺少 Core 连接回执")
    config = {"url": origin.replace("http://", "ws://", 1) + "/v1/bridge", "id": bridge["id"], "token": bridge["token"]}
    # Own files only. Repeating the same receipt never creates projects or model tasks.
    root.mkdir(parents=True, exist_ok=True, mode=0o700)
    (root / "account-core" / account).mkdir(parents=True, exist_ok=True, mode=0o700)
    atomic_json(root / "core.json", config)
    atomic_json(root / "account-core" / account / "core.json", config)
    atomic_json(existing, identity)
