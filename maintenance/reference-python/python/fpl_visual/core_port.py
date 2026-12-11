"""Application-scoped public Core bridge; no imports from the Core implementation."""

import asyncio
import json
from contextlib import asynccontextmanager, suppress
from urllib.parse import urlsplit
from uuid import uuid4

from websockets.asyncio.client import connect


class CoreUnavailable(RuntimeError):
    pass


class CorePort:
    def __init__(self, root, application_id, name):
        self.path = root / "core.json"
        self.application_id, self.name = application_id, name
        self.socket = None
        self.pending = {}
        self.send_lock = asyncio.Lock()
        self.connected = asyncio.Event()

    async def call(self, method, params, *, timeout=30):
        if self.socket is None:
            raise CoreUnavailable("Core 尚未连接，请在应用连接设置中完成配对。")
        identity = uuid4().hex
        future = asyncio.get_running_loop().create_future()
        self.pending[identity] = future
        try:
            async with self.send_lock:
                await self.socket.send(
                    json.dumps(
                        {"jsonrpc": "2.0", "id": identity, "method": method, "params": params}
                    )
                )
            async with asyncio.timeout(timeout):
                return await future
        except (OSError, TimeoutError) as exc:
            raise CoreUnavailable("Core 调用结果未确认；保留原请求 ID 核对。") from exc
        finally:
            self.pending.pop(identity, None)

    async def read(self):
        try:
            async for message in self.socket:
                body = json.loads(message)
                if "method" in body:
                    # No native model callbacks are advertised by this independent consumer.
                    if "id" in body:
                        await self.socket.send(
                            json.dumps(
                                {
                                    "jsonrpc": "2.0",
                                    "id": body["id"],
                                    "error": {
                                        "code": "unsupported_callback",
                                        "message": "此连接仅使用 Core 公共能力。",
                                    },
                                }
                            )
                        )
                    continue
                future = self.pending.get(body.get("id"))
                if future is None or future.done():
                    continue
                if "error" in body:
                    error = CoreUnavailable(body["error"].get("message", "Core 请求失败"))
                    error.code = body["error"].get("code", "core_error")
                    status = body["error"].get("data", {}).get("status", 503)
                    error.status = (
                        status if status in {401, 403, 404, 409, 413, 422, 502, 503} else 503
                    )
                    future.set_exception(error)
                else:
                    future.set_result(body["result"])
        finally:
            self.connected.clear()
            for future in self.pending.values():
                if not future.done():
                    future.set_exception(CoreUnavailable("Core 连接已中断，结果需要核对。"))

    async def run(self):
        while True:
            if not self.path.is_file():
                await asyncio.sleep(1)
                continue
            try:
                if self.path.is_symlink() or self.path.stat().st_mode & 0o077:
                    raise CoreUnavailable("Core 配对配置必须为仅所有者可读的普通文件。")
                options = json.loads(self.path.read_text())
                url = urlsplit(options["url"])
                if (
                    url.scheme != "ws"
                    or url.hostname != "127.0.0.1"
                    or url.path != "/v1/bridge"
                    or url.username
                    or url.query
                    or url.fragment
                ):
                    raise CoreUnavailable("Core 连接需要本机受限 WS 地址。")
                async with connect(
                    options["url"],
                    additional_headers={"Authorization": "Bearer " + options["token"]},
                    proxy=None,
                    max_size=64 * 1024**2,
                ) as socket:
                    self.socket = socket
                    reader = asyncio.create_task(self.read())
                    try:
                        await self.call("hello", {"protocol": 1})
                        await self.call(
                            "applications.sync",
                            {
                                "applications": [
                                    {
                                        "id": self.application_id,
                                        "name": self.name,
                                        "tools": [],
                                        **(
                                            {"dashboard": options["dashboard"]}
                                            if options.get("dashboard")
                                            else {}
                                        ),
                                    }
                                ]
                            },
                        )
                        self.connected.set()
                        await reader
                    finally:
                        reader.cancel()
                        with suppress(asyncio.CancelledError):
                            await reader
            except asyncio.CancelledError:
                raise
            except (OSError, ValueError, KeyError, CoreUnavailable, Exception):
                # Never print credentials or provider errors. Reconnect does not submit tasks.
                pass
            finally:
                self.socket = None
                self.connected.clear()
            await asyncio.sleep(2)

    @asynccontextmanager
    async def lifespan(self):
        worker = asyncio.create_task(self.run())
        try:
            yield self
        finally:
            worker.cancel()
            with suppress(asyncio.CancelledError):
                await worker
