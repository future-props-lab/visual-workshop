"""Explicit pairing receipts and scoped peer credentials, owned by this application."""

import hashlib
import json
import secrets
import sqlite3
import time
from contextlib import contextmanager

from fpl_visual.runtime.database.migrations import Migration, check

MIGRATIONS = (
    Migration(
        "workshop-peer-v1",
        """
CREATE TABLE invitation(digest TEXT PRIMARY KEY, expires INTEGER NOT NULL);
CREATE TABLE peer(application TEXT PRIMARY KEY, endpoint TEXT NOT NULL, remote_owner TEXT NOT NULL,
 inbound_token TEXT NOT NULL, outbound_token TEXT NOT NULL);
CREATE TABLE pairing_receipt(id TEXT PRIMARY KEY, invitation_digest TEXT NOT NULL,
 request_digest TEXT NOT NULL, response TEXT NOT NULL);
""",
    ),
)


class PeerStore:
    def __init__(self, path):
        self.path = path
        check(path, "workshop-peer", MIGRATIONS)

    @contextmanager
    def db(self):
        with sqlite3.connect(self.path, timeout=5) as db:
            db.row_factory = sqlite3.Row
            yield db

    def invitation(self):
        token = secrets.token_urlsafe(40)
        with self.db() as db:
            db.execute("DELETE FROM invitation WHERE expires<?", (time.time(),))
            db.execute(
                "INSERT INTO invitation VALUES (?,?)",
                (hashlib.sha256(token.encode()).hexdigest(), int(time.time()) + 120),
            )
        return token

    def get(self, application):
        with self.db() as db:
            row = db.execute("SELECT * FROM peer WHERE application=?", (application,)).fetchone()
        return dict(row) if row else None

    def all(self):
        with self.db() as db:
            return [dict(r) for r in db.execute("SELECT * FROM peer")]

    @staticmethod
    def save(db, peer):
        db.execute(
            "INSERT INTO peer VALUES (?,?,?,?,?) ON CONFLICT(application) DO UPDATE SET endpoint=excluded.endpoint,remote_owner=excluded.remote_owner,inbound_token=excluded.inbound_token,outbound_token=excluded.outbound_token",
            tuple(
                peer[k]
                for k in (
                    "application",
                    "endpoint",
                    "remote_owner",
                    "inbound_token",
                    "outbound_token",
                )
            ),
        )

    def remember(self, peer):
        with self.db() as db:
            self.save(db, peer)

    def accept(self, body, own_application, own_owner):
        invitation_digest = hashlib.sha256(body["invitation"].encode()).hexdigest()
        request_digest = hashlib.sha256(
            json.dumps(body, sort_keys=True, separators=(",", ":")).encode()
        ).hexdigest()
        with self.db() as db:
            db.execute("BEGIN IMMEDIATE")
            prior = db.execute("SELECT * FROM pairing_receipt WHERE id=?", (body["id"],)).fetchone()
            if prior:
                if (
                    prior["invitation_digest"] != invitation_digest
                    or prior["request_digest"] != request_digest
                ):
                    raise ValueError("pairing_receipt_conflict")
                return json.loads(prior["response"])
            ticket = db.execute(
                "DELETE FROM invitation WHERE digest=? AND expires>=? RETURNING digest",
                (invitation_digest, time.time()),
            ).fetchone()
            if ticket is None:
                raise ValueError("pairing_invitation_expired")
            token = secrets.token_urlsafe(48)
            self.save(
                db,
                {
                    "application": body["application"],
                    "endpoint": body["endpoint"],
                    "remote_owner": body["owner"],
                    "inbound_token": token,
                    "outbound_token": body["token"],
                },
            )
            response = {
                "application": own_application,
                "owner": own_owner,
                "token": token,
            }
            db.execute(
                "INSERT INTO pairing_receipt VALUES (?,?,?,?)",
                (body["id"], invitation_digest, request_digest, json.dumps(response)),
            )
            return response
