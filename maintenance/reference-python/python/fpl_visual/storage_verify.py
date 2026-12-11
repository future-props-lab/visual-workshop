"""Owner-side read-only migration proof, using only explicitly declared tables."""

import json
import sqlite3
from contextlib import closing
from pathlib import Path

from .storage_models import models_for


def verify(root, original, application, service):
    root, original = Path(root), Path(original)
    for candidate in [root, original]:
        if json.loads((candidate / "identity.json").read_text())["id"] != application:
            raise ValueError("只能核验本应用自己的存储目录")
    result = {}
    for component in [service, "assets", "rendering"]:
        current = root / component / "service.db"
        before = original / component / "service.db"
        with (
            closing(sqlite3.connect(current.resolve().as_uri() + "?mode=ro", uri=True)) as db,
            closing(sqlite3.connect(before.resolve().as_uri() + "?mode=ro", uri=True)) as old,
        ):
            if db.execute("PRAGMA integrity_check").fetchone()[0] != "ok":
                raise ValueError("目标数据库完整性检查失败")
            if db.execute("PRAGMA foreign_key_check").fetchone() is not None:
                raise ValueError("目标引用检查失败")
            tables = {}
            for model in models_for(component):
                table = model.__table__
                primary = [column.name for column in table.primary_key]
                sql = (
                    "SELECT "
                    + ",".join('"' + key + '"' for key in primary)
                    + ' FROM "'
                    + table.name
                    + '"'
                )
                present = {tuple(row) for row in db.execute(sql)}
                previous = {tuple(row) for row in old.execute(sql)}
                missing = len(previous - present)
                if missing:
                    raise ValueError("原有记录缺失：" + table.name)
                tables[table.name] = {
                    "before": len(previous),
                    "after": len(present),
                    "missing_original": missing,
                }
            result[component] = tables
    return {"verified": True, "components": result}
