"""Local owner sessions. Browser tickets are single use; state survives restart."""

import asyncio
import json
import os
import secrets
from uuid import uuid4

import jwt
from cryptography.hazmat.primitives import serialization
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
from fastapi import HTTPException

from fpl_visual.contracts.identity.claims import Actor, issue_context, verify_context
from fpl_visual.contracts.identity.permissions import role_scopes


def atomic_json(path, value):
    temporary = path.with_name(path.name + "." + secrets.token_hex(8) + ".tmp")
    descriptor = os.open(temporary, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    try:
        with os.fdopen(descriptor, "w") as stream:
            json.dump(value, stream, ensure_ascii=False, indent=2)
            stream.flush()
            os.fsync(stream.fileno())
        os.replace(temporary, path)
    finally:
        temporary.unlink(missing_ok=True)


def initialize_auth(root):
    root.mkdir(parents=True, exist_ok=True, mode=0o700)
    from fpl_visual import auth_store

    auth_store.initialize(root / "owner-auth.db")
    path = root / "owner.json"
    if path.exists():
        return
    key = Ed25519PrivateKey.generate()
    value = {
        "version": 1,
        "owner_id": str(uuid4()),
        "session_secret": secrets.token_urlsafe(48),
        "private_key": key.private_bytes(
            serialization.Encoding.PEM,
            serialization.PrivateFormat.PKCS8,
            serialization.NoEncryption(),
        ).decode(),
        "credentials": {
            name: secrets.token_urlsafe(48) for name in ("visual", "video", "assets", "rendering")
        },
        "peers": {
            name: secrets.token_urlsafe(48)
            for name in (
                "archive",
                "generation",
                "segment",
                "segment_assets",
                "media",
                "originals",
            )
        },
        "sessions": {},
        "tickets": {},
    }
    # Maintenance CLI is single-process; never overwrite an existing owner.
    descriptor = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(descriptor, "w") as stream:
        json.dump(value, stream)


class OwnerAccess:
    def __init__(self, root):
        self.path = root / "owner.json"
        self.state = json.loads(self.path.read_text())
        self.lock = asyncio.Lock()
        self.private_key = serialization.load_pem_private_key(
            self.state["private_key"].encode(), None
        )
        self.public_key = self.private_key.public_key()
        self.owner_id = self.state["owner_id"]
        self.cookie = "dsh_visual_workshop_session"

    def actor(self, session_id):
        return Actor(
            self.owner_id,
            "admin",
            "session",
            tuple(role_scopes("admin")),
            session_id=session_id,
            local=True,
        )

    def active(self, actor):
        from fpl_visual import auth_store

        if actor.user_id == self.owner_id and actor.auth_kind == "management_api_key":
            if actor.api_key_id == "dsh-plugin-v1":
                return True
            if actor.api_key_id and actor.api_key_id.startswith("peer:"):
                from fpl_visual.peer_store import PeerStore

                return (
                    PeerStore(self.path.parent / "peers.db").get(actor.api_key_id[5:]) is not None
                )
            return False
        return (
            actor.user_id == self.owner_id
            and actor.auth_kind == "session"
            and auth_store.active(self.path.parent / "owner-auth.db", actor.session_id)
        )

    def session(self, token):
        try:
            data = jwt.decode(
                token,
                self.state["session_secret"],
                algorithms=["HS256"],
                audience="dsh-visual-workshop",
                options={"require": ["sub", "sid", "exp", "aud"]},
            )
            actor = self.actor(data["sid"])
            if data["sub"] != self.owner_id or not self.active(actor):
                raise ValueError("inactive session")
            return actor
        except (jwt.InvalidTokenError, ValueError, KeyError, TypeError):
            raise HTTPException(401, {"code": "studio_auth_required"}) from None

    async def exchange(self, ticket):
        from fpl_visual import auth_store

        consumed = auth_store.consume(self.path.parent / "owner-auth.db", ticket)
        if consumed is None:
            raise HTTPException(
                401,
                {
                    "code": "ticket_invalid",
                    "message": "登录链接已失效，请重新打开应用。",
                },
            )
        sid, expires = consumed
        return jwt.encode(
            {
                "sub": self.owner_id,
                "sid": sid,
                "exp": expires,
                "aud": "dsh-visual-workshop",
            },
            self.state["session_secret"],
            algorithm="HS256",
        )

    async def logout(self, actor):
        from fpl_visual import auth_store

        auth_store.revoke(self.path.parent / "owner-auth.db", actor.session_id)

    def assertion(self, actor, service, method, path):
        return issue_context(
            actor,
            service=service,
            method=method,
            path=path,
            private_key=self.private_key,
            key_id="owner-v1",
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
        if not self.active(actor):
            raise HTTPException(401, {"code": "owner_session_inactive"})
        return actor


def create_ticket(root):
    from fpl_visual import auth_store

    return auth_store.ticket(root / "owner-auth.db")
