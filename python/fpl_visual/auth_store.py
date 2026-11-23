"""Transactional ticket consumption and session revocation across CLI/server processes."""

import hashlib
import secrets
import sqlite3
import time
from contextlib import contextmanager

from fpl_visual.runtime.database.migrations import Migration, apply, check

MIGRATIONS = (
    Migration(
        "owner-sessions-v1",
        """
CREATE TABLE owner_ticket (digest TEXT PRIMARY KEY, expires INTEGER NOT NULL);
CREATE TABLE owner_session (id TEXT PRIMARY KEY, expires INTEGER NOT NULL);
""",
    ),
)


def initialize(path):
    apply(path, "owner-auth", MIGRATIONS)


@contextmanager
def connection(path):
    check(path, "owner-auth", MIGRATIONS)
    with sqlite3.connect(path, timeout=5) as database:
        database.execute("PRAGMA busy_timeout=5000")
        yield database


def ticket(path):
    token = secrets.token_urlsafe(32)
    digest = hashlib.sha256(token.encode()).hexdigest()
    with connection(path) as database:
        database.execute("DELETE FROM owner_ticket WHERE expires < ?", (time.time(),))
        database.execute("INSERT INTO owner_ticket VALUES (?,?)", (digest, int(time.time()) + 60))
    return token


def consume(path, token):
    digest = hashlib.sha256(token.encode()).hexdigest()
    now = int(time.time())
    sid = secrets.token_urlsafe(32)
    expires = now + 86400
    with connection(path) as database:
        database.execute("BEGIN IMMEDIATE")
        row = database.execute(
            "DELETE FROM owner_ticket WHERE digest=? AND expires>=? RETURNING expires",
            (digest, now),
        ).fetchone()
        if row is None:
            return None
        database.execute("INSERT INTO owner_session VALUES (?,?)", (sid, expires))
    return sid, expires


def active(path, sid):
    with connection(path) as database:
        row = database.execute("SELECT expires FROM owner_session WHERE id=?", (sid,)).fetchone()
    return row is not None and row[0] > time.time()


def revoke(path, sid):
    with connection(path) as database:
        database.execute("DELETE FROM owner_session WHERE id=?", (sid,))
