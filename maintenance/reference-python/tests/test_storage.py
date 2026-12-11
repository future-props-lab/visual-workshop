import json
import sqlite3
from types import SimpleNamespace
from uuid import uuid4

import pytest
from fpl_visual.storage_location import root_for
from fpl_visual.storage_records import merge_owned, plan_identifiers
from sqlalchemy import Column, MetaData, String, Table


def test_import_plans_conflicts_preserves_authored_text_and_repeats(tmp_path):
    old, other, owner, new_owner, source = [str(uuid4()) for _ in range(5)]
    database = tmp_path / "service.db"
    with sqlite3.connect(database) as db:
        db.execute("CREATE TABLE example(id TEXT PRIMARY KEY,owner_user_id TEXT,content TEXT)")
        db.execute("INSERT INTO example VALUES(?,?,?)", (old, owner, "keep existing"))
    model = SimpleNamespace(
        __tablename__="example",
        __table__=Table(
            "example",
            MetaData(),
            Column("id", String, primary_key=True),
            Column("owner_user_id", String),
            Column("content", String),
        ),
    )
    rows = {
        "example": [
            {"id": old, "owner_user_id": owner, "content": old},
            {"id": other, "owner_user_id": owner, "content": "new"},
        ]
    }
    aliases = {owner: new_owner}
    plan_identifiers(database, [model], rows, aliases, source)
    assert aliases[old] != old
    merge_owned(database, [model], rows, aliases)
    merge_owned(database, [model], rows, aliases)
    with sqlite3.connect(database) as db:
        assert db.execute("SELECT COUNT(*) FROM example").fetchone()[0] == 3
        assert (
            db.execute("SELECT content FROM example WHERE id=?", (old,)).fetchone()[0]
            == "keep existing"
        )
        assert db.execute(
            "SELECT owner_user_id,content FROM example WHERE id=?", (aliases[old],)
        ).fetchone() == (new_owner, old)


def test_explicit_test_roots_ignore_machine_storage(tmp_path, monkeypatch):
    monkeypatch.setenv("DSH_FPL_STORAGE_CONFIG", str(tmp_path / "invalid.json"))
    (tmp_path / "invalid.json").write_text("invalid")
    explicit = tmp_path / "隔离 应用"
    assert root_for("dsh-visual-workshop", tmp_path / "legacy", explicit) == explicit


@pytest.mark.asyncio
async def test_migration_gate_blocks_business_writes(paired_application):
    app, clients, root, authority = paired_application
    (root / ".storage-paused").write_text("maintenance")
    response = await clients[0].post("/v1/app/core-reconcile/isolated")
    assert response.status_code == 503
    assert response.json()["code"] == "storage_migrating"
    assert (await clients[0].get("/health")).status_code == 200


def test_public_import_initializes_receipts_and_is_idempotent(tmp_path):
    from cryptography.fernet import Fernet
    from fpl_visual.owner_access import atomic_json
    from fpl_visual.service import initialize
    from fpl_visual.storage_import import import_bundle

    root, bundle = tmp_path / "application", tmp_path / "bundle"
    initialize(root)
    owner, source, source_id = [str(uuid4()) for _ in range(3)]
    atomic_json(root / "identity.json", {"account_id": owner})
    owners = tmp_path / "owners.json"
    owners.write_text(json.dumps({"primary_source": source, "accounts": {source: owner}}))
    key = tmp_path / "key"
    key.write_bytes(Fernet.generate_key())
    key.chmod(0o600)
    for name in ["visual", "assets", "rendering"]:
        directory = bundle / name
        directory.mkdir(parents=True)
        (directory / "manifest.json").write_text(
            json.dumps({"source_root": "/old/" + name, "datasets": {}, "files": {}})
        )
    (bundle / "manifest.json").write_text(
        json.dumps({"version": 1, "service": "visual", "source_id": source_id})
    )
    first = import_bundle(root, bundle, owners, key, "visual", "business", "fpl_visual")
    assert first == import_bundle(root, bundle, owners, key, "visual", "business", "fpl_visual")
    receipt = root / ".imports" / (source_id + ".json")
    assert json.loads(receipt.read_text())["completed"]
    assert receipt.stat().st_mode & 0o077 == 0
