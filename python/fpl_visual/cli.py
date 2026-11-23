"""Explicit maintenance and independent application process entrypoints."""

import argparse
import asyncio
import json
import webbrowser
from pathlib import Path
from urllib.parse import parse_qs, urlsplit

from fpl_visual.owner_access import OwnerAccess, atomic_json, create_ticket
from fpl_visual.service import APP_ID, PORT, PROJECT_ROOT, SERVICE, initialize


def main():
    parser = argparse.ArgumentParser(description="视觉创作工坊 独立服务")
    parser.add_argument(
        "command",
        choices=[
            "init",
            "serve",
            "open",
            "connect-core",
            "status",
            "pair-invitation",
            "link-app",
            "reconcile",
        ],
    )
    parser.add_argument("--state-root", type=Path, default=PROJECT_ROOT / ".runtime/application")
    parser.add_argument("--web-root", type=Path)
    parser.add_argument("--port", type=int, default=PORT)
    parser.add_argument("--no-open", action="store_true")
    parser.add_argument("--launch-file", type=Path)
    parser.add_argument("--output", type=Path)
    parser.add_argument("--task-id")
    parser.add_argument("--core-task-id")
    parser.add_argument("--pair-file", type=Path)
    parser.add_argument("--core-origin", default="http://127.0.0.1:9310")
    options = parser.parse_args()
    root = options.state_root.resolve()
    if not 1024 <= options.port <= 65535:
        parser.error("端口必须在 1024–65535 之间")
    if options.command == "init":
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

        uvicorn.run(
            create_app(root, port=options.port, web_root=options.web_root),
            host="127.0.0.1",
            port=options.port,
            proxy_headers=False,
            access_log=False,
        )
    elif options.command == "open":
        ticket = create_ticket(root)
        url = f"http://127.0.0.1:{options.port}/apps/visual-workshop#ticket={ticket}"
        if options.output:
            options.output.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
            atomic_json(options.output, {"url": url})
        if not options.no_open:
            webbrowser.open(url)
        print("已创建单次登录链接。" if options.no_open else "已打开应用。")
    elif options.command == "pair-invitation":
        if options.output is None:
            parser.error("请用 --output 指定受保护的配对邀请文件")
        from fpl_visual.peer_store import PeerStore

        access = OwnerAccess(root)
        token = PeerStore(root / "peers.db").invitation()
        atomic_json(
            options.output,
            {
                "application": APP_ID,
                "endpoint": f"http://127.0.0.1:{options.port}",
                "owner": access.owner_id,
                "invitation": token,
            },
        )
        print("已生成两分钟有效的工坊配对邀请。")
    elif options.command == "link-app":
        if options.launch_file is None:
            parser.error("请用 --launch-file 指定另一工坊生成的配对邀请文件")
        asyncio.run(link_app(root, options.port, options.launch_file))
        print("两个工坊已建立受限片段交接连接。")
    elif options.command == "reconcile":
        if not options.task_id or not options.core_task_id:
            parser.error("请提供原视觉任务 ID --task-id 和已核对的 Core 回执 ID --core-task-id")
        asyncio.run(reconcile(root, options.port, options.task_id, options.core_task_id))
        print("已核对原 Core 任务回执；没有提交新请求。")
    elif options.command == "connect-core":
        if options.pair_file:
            from fpl_visual.peer_transfer import endpoint

            if options.pair_file.is_symlink() or options.pair_file.stat().st_mode & 0o077:
                raise ValueError("Core 配对文件必须仅所有者可读")
            pair = json.loads(options.pair_file.read_text())
            origin = endpoint(options.core_origin)
            if not isinstance(pair.get("token"), str) or len(pair["token"]) < 32:
                raise ValueError("Core 配对文件无效")
            atomic_json(
                root / "core.json",
                {
                    "url": origin.replace("http://", "ws://", 1) + "/v1/bridge",
                    "id": pair["id"],
                    "token": pair["token"],
                },
            )
        else:
            if options.launch_file is None:
                parser.error("请提供 Core 配对文件 --pair-file 或受保护登录链接 --launch-file")
            asyncio.run(connect_core(root, options.launch_file))
        print("已创建仅供本应用使用的 Core 配对，可在 Core 集成中心撤销。")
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


async def connect_core(root, launch_file):
    import httpx

    if launch_file.is_symlink() or launch_file.stat().st_mode & 0o077:
        raise ValueError("Core 登录链接文件必须仅所有者可读")
    value = json.loads(launch_file.read_text())
    url = urlsplit(value["url"])
    if (
        url.scheme != "http"
        or url.hostname != "127.0.0.1"
        or not url.port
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
        pair = await client.post(
            "/v1/bridges", headers={"X-Core-CSRF": csrf}, json={"name": "视觉创作工坊"}
        )
        pair.raise_for_status()
        pair = pair.json()
        atomic_json(
            root / "core.json",
            {
                "url": f"ws://127.0.0.1:{url.port}/v1/bridge",
                "id": pair["id"],
                "token": pair["token"],
            },
        )


async def link_app(root, port, descriptor_file):
    import hashlib
    import secrets
    from uuid import uuid4

    import httpx

    from fpl_visual.peer_store import PeerStore
    from fpl_visual.peer_transfer import endpoint

    if descriptor_file.is_symlink() or descriptor_file.stat().st_mode & 0o077:
        raise ValueError("配对邀请必须为仅所有者可读的普通文件")
    descriptor = json.loads(descriptor_file.read_text())
    expected = "dsh-video-editor" if SERVICE == "visual" else "dsh-visual-workshop"
    if descriptor["application"] != expected:
        raise ValueError("配对邀请不属于目标工坊")
    target = endpoint(descriptor["endpoint"])
    key = hashlib.sha256(descriptor["invitation"].encode()).hexdigest()
    pending = root / ("pair-pending-" + key + ".json")
    access = OwnerAccess(root)
    if pending.exists():
        body = json.loads(pending.read_text())
    else:
        body = {
            "id": str(uuid4()),
            "invitation": descriptor["invitation"],
            "application": APP_ID,
            "endpoint": f"http://127.0.0.1:{port}",
            "owner": access.owner_id,
            "token": secrets.token_urlsafe(48),
        }
        atomic_json(pending, body)
    async with httpx.AsyncClient(trust_env=False, follow_redirects=False, timeout=10) as client:
        response = await client.post(target + "/__app_peer/pair", json=body)
        response.raise_for_status()
        result = response.json()
    if result["application"] != expected or result["owner"] != descriptor["owner"]:
        raise ValueError("配对回执与已核对的邀请不符")
    PeerStore(root / "peers.db").remember(
        {
            "application": expected,
            "endpoint": target,
            "remote_owner": result["owner"],
            "inbound_token": body["token"],
            "outbound_token": result["token"],
        }
    )
    pending.unlink()


async def reconcile(root, port, task_id, core_task_id):
    import httpx

    origin = f"http://127.0.0.1:{port}"
    ticket = create_ticket(root)
    async with httpx.AsyncClient(
        base_url=origin, headers={"Origin": origin}, trust_env=False
    ) as client:
        response = await client.post("/v1/app/session", json={"ticket": ticket})
        response.raise_for_status()
        csrf = client.cookies["dsh_visual_workshop_csrf"]
        response = await client.post(
            "/v1/app/core-reconcile",
            json={"task_id": task_id, "core_task_id": core_task_id},
            headers={"X-CSRF-Token": csrf},
        )
        response.raise_for_status()


if __name__ == "__main__":
    main()
