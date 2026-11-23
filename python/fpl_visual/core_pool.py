"""Per-account public Core bridges. Credentials never cross account boundaries."""

import asyncio
import json
from contextlib import asynccontextmanager

from fpl_visual.core_port import CorePort
from fpl_visual.owner_access import atomic_json


class CorePool:
    def __init__(self, root, access, application_id, title):
        self.root, self.access, self.application_id, self.title = (
            root,
            access,
            application_id,
            title,
        )
        self.ports = {}
        self.workers = {}
        self.lock = asyncio.Lock()

    def descriptor(self):
        config = self.access.config()
        origin = config.get("application_origin", "http://127.0.0.1:9360")
        return {
            "description": "视觉创作工坊独立应用服务。",
            "category": "visual",
            "capabilities": ["图像", "视频", "画布"],
            "package_name": "@dsh-plugin-fpl/dsh-visual-workshop",
            "version": "0.2.0",
            "url": origin + "/apps/visual-workshop",
            "icon": "image",
            "icon_url": origin + "/app-icon.svg",
        }

    def port(self, owner):
        from uuid import UUID

        UUID(owner)
        if owner not in self.ports:
            root = self.root / "account-core" / owner
            root.mkdir(parents=True, exist_ok=True, mode=0o700)
            self.ports[owner] = CorePort(root, self.application_id, self.title)
        return self.ports[owner]

    def start(self, owner):
        port = self.port(owner)
        if port.path.is_file():
            value = json.loads(port.path.read_text())
            descriptor = self.descriptor()
            if value.get("dashboard") != descriptor:
                atomic_json(port.path, {**value, "dashboard": descriptor})
        if owner not in self.workers or self.workers[owner].done():
            self.workers[owner] = asyncio.create_task(port.run())
        return port

    @asynccontextmanager
    async def lifespan(self):
        try:
            if self.access.identity_file.is_file():
                for directory in (self.root / "account-core").glob("*"):
                    if (directory / "core.json").is_file():
                        self.start(directory.name)
            yield self
        finally:
            for worker in self.workers.values():
                worker.cancel()
            await asyncio.gather(*self.workers.values(), return_exceptions=True)

    async def for_actor(self, actor):
        owner = self.access.canonical_id(actor.user_id)
        # Core IDs are UUIDs; reject all path-shaped identity values.
        from uuid import UUID

        UUID(owner)
        async with self.lock:
            if owner not in self.workers or self.workers[owner].done():
                root = self.root / "account-core" / owner
                root.mkdir(parents=True, exist_ok=True, mode=0o700)
                config = self.access.config()
                if not (root / "core.json").exists():
                    with self.access.database() as db:
                        row = db.execute(
                            "SELECT token FROM core_session WHERE id=?", (actor.session_id,)
                        ).fetchone()
                    if not row:
                        raise RuntimeError("请通过 Core 重新登录后连接公共能力。")
                    pair = await self.access.call(
                        "bridge", {"session": self.access.cipher.decrypt(row[0]).decode()}
                    )
                    if pair["account_id"] != owner:
                        raise RuntimeError("Core 连接账号不一致。")
                    atomic_json(
                        root / "core.json",
                        {
                            "url": config["origin"].replace("http://", "ws://", 1) + "/v1/bridge",
                            "id": pair["id"],
                            "token": pair["token"],
                        },
                    )
                port = self.start(owner)
            port = self.ports[owner]
        await asyncio.wait_for(port.connected.wait(), 10)
        return port

    async def call(self, actor, method, params, **options):
        port = await self.for_actor(actor)
        return await port.call(method, {"application_id": self.application_id, **params}, **options)
