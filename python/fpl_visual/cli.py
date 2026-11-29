"""Explicit maintenance and independent application process entrypoints."""

import argparse
import asyncio
import json
import sys
import webbrowser
from pathlib import Path
from urllib.parse import parse_qs, urlsplit

from fpl_visual.owner_access import OwnerAccess, atomic_json
from fpl_visual.service import APP_ID, PORT, PROJECT_ROOT, initialize


def main():
    if len(sys.argv) > 1 and sys.argv[1].startswith("storage-"):
        from .storage_maintenance import main as storage_main

        storage_main(PROJECT_ROOT, APP_ID, "fpl_visual", PORT)
        return
    parser = argparse.ArgumentParser(description="视觉创作工坊 独立服务")
    parser.add_argument("command", choices=["init", "serve", "desktop", "open", "connect-core", "status", "connect-agent"])
    parser.add_argument("--state-root", type=Path)
    parser.add_argument("--web-root", type=Path)
    parser.add_argument("--port", type=int, default=PORT)
    parser.add_argument("--no-open", action="store_true")
    parser.add_argument("--launch-file", type=Path)
    parser.add_argument("--authorization-file", type=Path)
    parser.add_argument("--output", type=Path)
    parser.add_argument(
        "--renew-identity", action="store_true", help="显式撤销旧应用身份并重新配对；原业务数据保留"
    )
    options = parser.parse_args()
    from .storage_location import new_application_root, root_for

    candidate = (
        new_application_root(APP_ID)
        if options.command == "init" and options.state_root is None
        else None
    )
    root = candidate or root_for(APP_ID, PROJECT_ROOT / ".runtime/application", options.state_root)
    if not 1024 <= options.port <= 65535:
        parser.error("端口必须在 1024–65535 之间")
    if options.command == "connect-agent":
        import hashlib
        import hmac
        if options.output is None or not (root / "owner.json").is_file():
            parser.error("connect-agent 需要已初始化的 --state-root 和私有 --output 路径")
        access = OwnerAccess(root)
        token = hmac.new(access.state["session_secret"].encode(), b"dsh-plugin-v1", hashlib.sha256).hexdigest()
        options.output.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
        atomic_json(options.output, {"endpoint": f"http://127.0.0.1:{options.port}", "token": token})
        print("Agent 连接凭据已写入指定私有文件；服务与项目保持运行。")
    elif options.command == "desktop":
        import os
        from .embedded import prepare
        from .gateway import create_app
        import uvicorn

        secret = os.environ.get("FPL_DESKTOP_LAUNCH_SECRET", "")
        if len(secret) < 32 or options.state_root is None:
            parser.error("桌面入口需要独立数据目录和启动凭据")
        from .runtime.lifecycle.locking import service_lock

        with service_lock(root / "application"):
            host = prepare(root, options.port)
            uvicorn.run(create_app(root, port=options.port, web_root=options.web_root,
                embedded_core=host, launch_secret=secret, lock_held=True), host="127.0.0.1", port=options.port,
                proxy_headers=False, access_log=False)
    elif options.command == "init":
        initialize(root)
        import hashlib
        import hmac

        access = OwnerAccess(root)
        token = hmac.new(
            access.state["session_secret"].encode(), b"dsh-plugin-v1", hashlib.sha256
        ).hexdigest()
        atomic_json(
            root / "plugin.json", {"endpoint": f"http://127.0.0.1:{options.port}", "token": token}
        )
        print("应用状态已初始化；旧 FPL 状态未导入。")
    elif options.command == "serve":
        import uvicorn

        from fpl_visual.gateway import create_app

        from .runtime.lifecycle.locking import service_lock

        with service_lock(root / "application"):
            uvicorn.run(
                create_app(root, port=options.port, web_root=options.web_root, lock_held=True),
                host="127.0.0.1",
                port=options.port,
                proxy_headers=False,
                access_log=False,
            )
    elif options.command == "open":
        url = f"http://127.0.0.1:{options.port}/apps/visual-workshop"
        if options.output:
            options.output.parent.mkdir(parents=True, exist_ok=True, mode=448)
            atomic_json(options.output, {"url": url})
        if not options.no_open:
            webbrowser.open(url)
        print("应用链接已写入指定文件。" if options.no_open else "已打开应用。")
    elif options.command == "connect-core":
        if options.authorization_file is not None:
            if options.launch_file is not None or options.renew_identity:
                parser.error("安装授权与旧配对恢复参数不能混用")
            from .install_authorization import apply_authorization

            asyncio.run(apply_authorization(root, options.authorization_file, APP_ID, options.port, legacy_owner=True))
            print("已核验并保存 Core 安装授权。")
            return
        if options.launch_file is None:
            parser.error("请用 --launch-file 指定 Core 生成的受保护登录链接")
        asyncio.run(
            connect_core(
                root, options.launch_file, port=options.port, renew_identity=options.renew_identity
            )
        )
        print("已连接 Core 统一账号与公共能力。")
    else:
        print(
            json.dumps(
                {
                    "application": APP_ID,
                    "state_root": str(root),
                    "initialized": (root / "owner.json").is_file(),
                    "core_paired": (root / "core.json").is_file(),
                },
                ensure_ascii=False,
            )
        )


async def connect_core(root, launch_file, *, port=PORT, renew_identity=False):
    import httpx

    if launch_file.is_symlink() or launch_file.stat().st_mode & 63:
        raise ValueError("Core 登录链接文件必须仅所有者可读")
    value = json.loads(launch_file.read_text())
    url = urlsplit(value["url"])
    if (
        url.scheme != "http"
        or url.hostname != "127.0.0.1"
        or (not url.port)
        or url.username
        or url.query
    ):
        raise ValueError("仅支持本机 Core 正常启动入口")
    ticket = parse_qs(url.fragment).get("ticket", [""])[0]
    if not ticket:
        raise ValueError("Core 登录链接缺少单次票据")
    origin = f"http://127.0.0.1:{url.port}"
    async with httpx.AsyncClient(
        base_url=origin, headers={"Origin": origin}, trust_env=False, follow_redirects=False
    ) as client:
        response = await client.post("/v1/session", json={"ticket": ticket})
        response.raise_for_status()
        csrf = response.json()["csrf"]
        core_owner = response.json()["owner"]["id"]
        identity_file = root / "identity.json"
        if identity_file.is_file():
            existing = json.loads(identity_file.read_text())
            if existing["account_id"] != core_owner or existing["origin"] != origin:
                raise ValueError(
                    "应用已属于另一个 Core 账号或服务；请使用原 Core 恢复配置，不会自动移交私人数据。"
                )
            if renew_identity:
                response = await client.delete(
                    "/v1/identity/applications/" + existing["id"], headers={"X-Core-CSRF": csrf}
                )
                response.raise_for_status()
                import time

                recovery = root / "identity-recovery"
                recovery.mkdir(exist_ok=True, mode=0o700)
                atomic_json(recovery / (str(time.time_ns()) + ".json"), existing)
                identity_file.unlink()

        if (root / "core.json").is_file():
            pair = json.loads((root / "core.json").read_text())
        else:
            pair_response = await client.post(
                "/v1/bridges", headers={"X-Core-CSRF": csrf}, json={"name": "视觉创作工坊"}
            )
            pair_response.raise_for_status()
            pair = pair_response.json()
            atomic_json(
                root / "core.json",
                {
                    "url": f"ws://127.0.0.1:{url.port}/v1/bridge",
                    "id": pair["id"],
                    "token": pair["token"],
                },
            )
        if not (root / "identity.json").is_file():
            response = await client.post(
                "/v1/identity/applications",
                headers={"X-Core-CSRF": csrf},
                json={
                    "id": "dsh-visual-workshop",
                    "origin": f"http://127.0.0.1:{port}",
                    "callback": "/apps/visual-workshop",
                    "bridge_id": pair["id"],
                },
            )
            response.raise_for_status()
            value = response.json()
            atomic_json(
                root / "identity.json",
                {
                    **value,
                    "application_origin": value["origin"],
                    "origin": origin,
                    "legacy_owner_id": OwnerAccess(root).owner_id,
                },
            )
        else:
            value = json.loads((root / "identity.json").read_text())
        account_root = root / "account-core" / value["account_id"]
        account_root.mkdir(parents=True, exist_ok=True, mode=448)
        atomic_json(
            account_root / "core.json",
            {
                "url": f"ws://127.0.0.1:{url.port}/v1/bridge",
                "id": pair["id"],
                "token": pair["token"],
            },
        )


if __name__ == "__main__":
    main()
