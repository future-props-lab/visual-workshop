"""Owned immutable Core execution plans and resource upload receipts."""

import json
import sqlite3
from contextlib import contextmanager

from fpl_visual.runtime.database.migrations import Migration, check

MIGRATIONS = (
    Migration(
        "core-execution-v1",
        """
CREATE TABLE core_plan(id TEXT PRIMARY KEY, owner TEXT NOT NULL, project TEXT NOT NULL,
  digest TEXT NOT NULL, state TEXT NOT NULL, plan TEXT NOT NULL, executions TEXT NOT NULL);
CREATE TABLE core_task(id TEXT PRIMARY KEY, plan TEXT NOT NULL, core_id TEXT);
CREATE TABLE core_input(key TEXT PRIMARY KEY, upload TEXT, resource TEXT);
""",
    ),
)

MIGRATIONS += (
    Migration(
        "core-dispatch-v2",
        """
ALTER TABLE core_task ADD COLUMN started INTEGER NOT NULL DEFAULT 0;
ALTER TABLE core_task ADD COLUMN error TEXT;
ALTER TABLE core_task ADD COLUMN uncertain INTEGER NOT NULL DEFAULT 0;
ALTER TABLE core_task ADD COLUMN cancelled INTEGER NOT NULL DEFAULT 0;
ALTER TABLE core_task ADD COLUMN revision INTEGER NOT NULL DEFAULT 0;
ALTER TABLE core_task ADD COLUMN snapshot TEXT;
""",
    ),
)


class ModelLedger:
    def __init__(self, path):
        self.path = path
        check(path, "core-adapter", MIGRATIONS)

    @contextmanager
    def db(self):
        with sqlite3.connect(self.path, timeout=5) as db:
            db.row_factory = sqlite3.Row
            yield db

    def plan(self, identity):
        with self.db() as db:
            row = db.execute("SELECT * FROM core_plan WHERE id=?", (identity,)).fetchone()
        return dict(row) if row else None

    def prepare(self, plan, owner, executions):
        identity = str(plan.plan_id)
        with self.db() as db:
            db.execute("BEGIN IMMEDIATE")
            row = db.execute("SELECT * FROM core_plan WHERE id=?", (identity,)).fetchone()
            if row is not None:
                if row["owner"] != owner or row["digest"] != plan.digest:
                    raise ValueError("generation plan conflict")
                return
            db.execute(
                "INSERT INTO core_plan VALUES (?,?,?,?,?,?,?)",
                (
                    identity,
                    owner,
                    plan.project_id,
                    plan.digest,
                    "prepared",
                    plan.model_dump_json(),
                    json.dumps(executions, sort_keys=True),
                ),
            )
            for task in plan.tasks:
                db.execute(
                    "INSERT INTO core_task(id,plan,core_id) VALUES (?,?,NULL)",
                    (str(task.task_id), identity),
                )

    def settle(self, identity, decision):
        with self.db() as db:
            db.execute("BEGIN IMMEDIATE")
            row = db.execute("SELECT state FROM core_plan WHERE id=?", (identity,)).fetchone()
            if not row:
                return None
            state = "active" if decision == "activate" else "aborted"
            if row["state"] not in {"prepared", state}:
                raise ValueError("generation decision conflict")
            db.execute("UPDATE core_plan SET state=? WHERE id=?", (state, identity))
            return state

    def core_task(self, identity):
        with self.db() as db:
            row = db.execute("SELECT core_id FROM core_task WHERE id=?", (identity,)).fetchone()
        return row["core_id"] if row else None

    def bind_task(self, identity, core_id):
        with self.db() as db:
            row = db.execute("SELECT core_id FROM core_task WHERE id=?", (identity,)).fetchone()
            if row is None or row["core_id"] not in {None, core_id}:
                raise ValueError("Core task identity changed")
            db.execute(
                "UPDATE core_task SET core_id=?,error=NULL,uncertain=0 WHERE id=?",
                (core_id, identity),
            )

    def input(self, key):
        with self.db() as db:
            row = db.execute("SELECT * FROM core_input WHERE key=?", (key,)).fetchone()
        return dict(row) if row else None

    def input_receipt(self, key, *, upload=None, resource=None):
        with self.db() as db:
            db.execute(
                "INSERT INTO core_input VALUES (?,?,?) ON CONFLICT(key) DO UPDATE SET upload=COALESCE(excluded.upload,upload),resource=COALESCE(excluded.resource,resource)",
                (key, upload, json.dumps(resource) if resource else None),
            )

    def pending(self):
        with self.db() as db:
            rows = db.execute(
                "SELECT core_task.id, core_plan.executions FROM core_task JOIN core_plan ON core_task.plan=core_plan.id WHERE core_plan.state='active' AND core_task.started=0 AND core_task.cancelled=0 AND core_task.core_id IS NULL"
            ).fetchall()
        return [(row["id"], json.loads(row["executions"])[row["id"]]) for row in rows]

    def dispatch(self, identity):
        with self.db() as db:
            db.execute("UPDATE core_task SET started=1 WHERE id=?", (identity,))

    def failure(self, identity, message, *, uncertain):
        with self.db() as db:
            db.execute(
                "UPDATE core_task SET error=?,uncertain=? WHERE id=?",
                (message, int(uncertain), identity),
            )

    def local_task(self, identity):
        with self.db() as db:
            row = db.execute("SELECT * FROM core_task WHERE id=?", (identity,)).fetchone()
        if row is None:
            raise ValueError("task_not_found")
        return dict(row)

    def cancel_local(self, identity):
        with self.db() as db:
            db.execute("BEGIN IMMEDIATE")
            row = db.execute("SELECT started FROM core_task WHERE id=?", (identity,)).fetchone()
            if row is None or row["started"]:
                return False
            db.execute("UPDATE core_task SET cancelled=1 WHERE id=?", (identity,))
            return True

    def projected_revision(self, identity, value):
        snapshot = json.dumps(value, sort_keys=True, separators=(",", ":"))
        with self.db() as db:
            db.execute("BEGIN IMMEDIATE")
            row = db.execute(
                "SELECT revision,snapshot FROM core_task WHERE id=?", (identity,)
            ).fetchone()
            if row["snapshot"] == snapshot:
                return row["revision"]
            revision = row["revision"] + 1
            db.execute(
                "UPDATE core_task SET revision=?,snapshot=? WHERE id=?",
                (revision, snapshot, identity),
            )
            return revision

    def recover_unconfirmed(self):
        with self.db() as db:
            db.execute(
                "UPDATE core_task SET uncertain=1,error='Core 提交结果待核对，请使用原请求 ID 核对 Core 任务记录。' WHERE started=1 AND core_id IS NULL AND error IS NULL"
            )
