"""Authenticated Core identities translated into app-owned scoped assertions."""

import base64
import hashlib
import json
import time
from contextlib import contextmanager
from urllib.parse import urlencode, urlsplit

import httpx
from cryptography.fernet import Fernet
from fastapi import HTTPException

from fpl_visual.contracts.identity.claims import Actor, verify_context
from fpl_visual.contracts.identity.permissions import role_scopes
from fpl_visual.owner_access import OwnerAccess
from fpl_visual.runtime.database.migrations import Migration, apply

MIGRATIONS = (
    Migration(
        "core-identities-v1",
        """
CREATE TABLE core_session (id TEXT PRIMARY KEY, token BLOB NOT NULL, profile TEXT NOT NULL, expires INTEGER NOT NULL);
""",
    ),
)


class CoreAccess(OwnerAccess):
    def __init__(self, root):
        super().__init__(root)
        self.root = root
        self.identity_file = root / "identity.json"
        self.profile_cache = {}
        self.peer_authorities = {}
        self.cipher = Fernet(
            base64.urlsafe_b64encode(hashlib.sha256(self.state["session_secret"].encode()).digest())
        )

    def canonical_id(self, identity):
        config = self.config()
        return config["account_id"] if identity == config.get("legacy_owner_id") else identity

    def local_profile(self, profile):
        config = self.config()
        if profile["id"] == config["account_id"] and config.get("legacy_owner_id"):
            return {**profile, "core_account_id": profile["id"], "id": config["legacy_owner_id"]}
        return profile

    def config(self):
        if not self.identity_file.is_file():
            raise HTTPException(
                503, {"code": "core_identity_required", "message": "请先连接 Core 统一账号服务。"}
            )
        if self.identity_file.is_symlink() or self.identity_file.stat().st_mode & 0o077:
            raise HTTPException(503, {"code": "unsafe_identity_configuration"})
        value = json.loads(self.identity_file.read_text())
        parsed = urlsplit(value["origin"])
        if (
            parsed.scheme != "http"
            or parsed.hostname != "127.0.0.1"
            or not parsed.port
            or value["origin"] != f"http://127.0.0.1:{parsed.port}"
        ):
            raise HTTPException(503, {"code": "invalid_core_origin"})
        return value

    async def call(self, path, body):
        config = self.config()
        try:
            async with httpx.AsyncClient(
                base_url=config["origin"], trust_env=False, follow_redirects=False, timeout=5
            ) as client:
                response = await client.post(
                    "/v1/identity/" + path,
                    json={"application_id": config["id"], **body},
                    headers={"Authorization": "Bearer " + config["token"]},
                )
            if response.status_code in {401, 403}:
                raise HTTPException(response.status_code, {"code": "core_identity_revoked"})
            if response.status_code != 200 or len(response.content) > 2 * 1024**2:
                raise ValueError("invalid identity response")
            return response.json()
        except (httpx.HTTPError, ValueError, KeyError):
            raise HTTPException(
                503,
                {
                    "code": "core_identity_unavailable",
                    "message": "Core 账号服务暂不可用，请保留草稿后重试。",
                },
            ) from None

    @contextmanager
    def database(self):
        import sqlite3

        db = sqlite3.connect(self.root / "core-identities.db", timeout=5)
        try:
            with db:
                yield db
        finally:
            db.close()

    def remember(self, token, profile, sid, expires):
        with self.database() as db:
            db.execute(
                "INSERT INTO core_session VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET token=excluded.token,profile=excluded.profile,expires=excluded.expires",
                (sid, self.cipher.encrypt(token.encode()), json.dumps(profile), expires),
            )
        self.profile_cache[sid] = (self.local_profile(profile), time.monotonic() + 5)

    async def resolve(self, token):
        if not token or len(token) > 256:
            raise HTTPException(401, {"code": "studio_auth_required"})
        result = await self.call("introspect", {"session": token})
        profile = result["account"]
        self.remember(token, profile, result["session_id"], result["expires"])
        return self.actor_for(self.local_profile(profile), result["session_id"])

    @staticmethod
    def actor_for(profile, sid, kind="session"):
        return Actor(
            profile["id"],
            profile["role"],
            kind,
            tuple(role_scopes(profile["role"])),
            session_id=sid if kind == "session" else None,
            api_key_id=sid if kind != "session" else None,
            local=False,
        )

    def profile(self, actor):
        item = self.profile_cache.get(actor.session_id or actor.api_key_id)
        if not item or item[1] < time.monotonic():
            raise HTTPException(401, {"code": "core_identity_refresh_required"})
        return item[0]

    def session(self, token):
        sid = hashlib.sha256(token.encode()).hexdigest()
        profile = self.profile_cache.get(sid)
        if not profile or profile[1] < time.monotonic():
            raise HTTPException(401, {"code": "studio_auth_required"})
        return self.actor_for(profile[0], sid)

    def active(self, actor):
        item = self.profile_cache.get(actor.session_id or actor.api_key_id)
        return bool(
            item
            and item[0]["id"] == actor.user_id
            and item[0]["active"]
            and item[1] >= time.monotonic()
        )

    def verify(self, token, service, method, path, *, durable=False):
        actor = verify_context(
            token,
            service=service,
            method=method,
            path=path,
            public_key=self.public_key,
            allow_expired=durable,
        )
        if not durable and not self.active(actor):
            raise HTTPException(401, {"code": "core_identity_refresh_required"})
        return actor

    async def active_async(self, actor):
        if actor.auth_kind == "management_api_key" and actor.api_key_id.startswith("peer:"):
            token = self.peer_authorities.get(actor.api_key_id)
            if not token:
                return False
            try:
                result = await self.call("peer-verify", {"grant": token})
                profile = self.local_profile(result["account"])
                self.profile_cache[actor.api_key_id] = (profile, time.monotonic() + 5)
                return profile["id"] == actor.user_id
            except HTTPException:
                return False
        if actor.auth_kind == "management_api_key":
            result = await self.call(
                "task-account", {"owner_user_id": self.canonical_id(actor.user_id)}
            )
            self.profile_cache[actor.api_key_id] = (
                self.local_profile(result["account"]),
                time.monotonic() + 5,
            )
            return bool(result["account"]["active"])
        with self.database() as db:
            row = db.execute(
                "SELECT token FROM core_session WHERE id=? AND expires>?",
                (actor.session_id, int(time.time())),
            ).fetchone()
        if not row:
            return False
        try:
            value = await self.resolve(self.cipher.decrypt(row[0]).decode())
            return value.user_id == actor.user_id
        except HTTPException:
            return False

    async def task_account(self, owner, permission):
        result = await self.call(
            "task-account", {"owner_user_id": self.canonical_id(owner), "permission": permission}
        )
        return result["allowed"]

    async def directory(self, actor, query):
        with self.database() as db:
            row = db.execute(
                "SELECT token FROM core_session WHERE id=?", (actor.session_id,)
            ).fetchone()
        if not row:
            raise HTTPException(401, {"code": "studio_auth_required"})
        return await self.call(
            "directory", {"session": self.cipher.decrypt(row[0]).decode(), **query}
        )

    async def exchange(self, code):
        value = await self.call("exchange", {"code": code})
        token = value["token"]
        result = await self.call("introspect", {"session": token})
        self.remember(token, result["account"], result["session_id"], result["expires"])
        return token

    async def logout(self, actor):
        with self.database() as db:
            row = db.execute(
                "SELECT token FROM core_session WHERE id=?", (actor.session_id,)
            ).fetchone()
            if row:
                await self.call("revoke", {"session": self.cipher.decrypt(row[0]).decode()})
            db.execute("DELETE FROM core_session WHERE id=?", (actor.session_id,))
        self.profile_cache.pop(actor.session_id, None)

    async def plugin_identity(self):
        config = self.config()
        result = await self.call("task-account", {"owner_user_id": config["account_id"]})
        sid = "dsh-plugin-v1"
        self.profile_cache[sid] = (self.local_profile(result["account"]), time.monotonic() + 5)
        return self.actor_for(self.local_profile(result["account"]), sid, "management_api_key")

    def login_url(self, state):
        config = self.config()
        return (
            config["origin"]
            + "/login?"
            + urlencode({"application_id": config["id"], "state": state})
        )


def initialize(root):
    apply(root / "core-identities.db", "core-app-identities", MIGRATIONS)
