import hashlib
import time
from uuid import uuid4

from fastapi import HTTPException


class Authority:
    """A protocol-only Core authority stub; workspace tests use the real Core service."""

    def __init__(self):
        self.profiles = [
            dict(
                id=str(uuid4()),
                username=name,
                display_name=name,
                role=role,
                active=True,
                revision=0,
                legacy=False,
            )
            for name, role in [("alpha", "admin"), ("beta", "user")]
        ]
        self.tokens = {
            name: profile for name, profile in zip(("alpha-token", "beta-token"), self.profiles)
        }
        self.codes = {name + "-code": token for name, token in zip(("alpha", "beta"), self.tokens)}

    async def call(self, path, body):
        if path == "exchange":
            token = self.codes.pop(body.get("code"), None)
            if not token:
                raise HTTPException(401, "code_expired")
            return {"token": token, "account": self.tokens[token]}
        if path == "introspect":
            token = body.get("session")
            profile = self.tokens.get(token)
            if not profile:
                raise HTTPException(401, "revoked")
            return {
                "account": profile,
                "session_id": hashlib.sha256(token.encode()).hexdigest(),
                "expires": int(time.time()) + 300,
            }
        if path == "revoke":
            self.tokens.pop(body.get("session"), None)
            return {"revoked": True}
        if path == "task-account":
            profile = next((p for p in self.profiles if p["id"] == body["owner_user_id"]), None)
            if not profile:
                raise HTTPException(403, "unknown account")
            return {"account": profile, "allowed": bool(profile["active"])}
        if path == "directory":
            profile = self.tokens[body["session"]]

            def public(p):
                return {k: p[k] for k in ("id", "username", "display_name", "active")}

            return {
                "caller": {
                    **public(profile),
                    "platform_role": profile["role"],
                    "revision": profile["revision"],
                },
                "profiles": [
                    public(p)
                    for p in self.profiles
                    if p["id"] in body.get("ids", []) or p["username"] in body.get("usernames", [])
                ],
            }
        raise AssertionError("Unexpected Core authority operation: " + path)
