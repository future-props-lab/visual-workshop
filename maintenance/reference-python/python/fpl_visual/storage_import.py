"""Application-owned import of business and explicitly bundled media components."""

import base64
import hashlib
import json
from pathlib import Path

from cryptography.fernet import Fernet

from .owner_access import OwnerAccess
from .storage_atomic import atomic_private
from .storage_records import copy_component_files, merge_owned, plan_identifiers, read_component


def atomic_json(path, value):
    atomic_private(path, json.dumps(value, ensure_ascii=False).encode())


def import_bundle(root, bundle, owners_file, key_file, service, business, package):
    root, bundle = Path(root), Path(bundle)
    header = json.loads((bundle / "manifest.json").read_text())
    if header.get("version") != 1 or header.get("service") != service:
        raise ValueError("迁移包不属于当前应用")
    if key_file.is_symlink() or key_file.stat().st_mode & 0o077:
        raise ValueError("迁移密钥必须仅当前用户可读")
    owners = json.loads(owners_file.read_text())
    config = json.loads((root / "identity.json").read_text())
    primary = owners["primary_source"]
    owner_map = {**owners.get("model_aliases", {}), **owners["accounts"]}
    owner_map[primary] = config.get("legacy_owner_id", config["account_id"])
    receipt = root / ".imports" / (header["source_id"] + ".json")
    if receipt.parent.is_symlink():
        raise ValueError("迁移回执目录不能是符号链接")
    receipt.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
    saved = (
        json.loads(receipt.read_text())
        if receipt.exists()
        else {"version": 1, "identifiers": owner_map, "completed": False}
    )
    manifest_digest = hashlib.sha256((bundle / "manifest.json").read_bytes()).hexdigest()
    if saved.get("bundle_sha256", manifest_digest) != manifest_digest:
        raise ValueError("迁移包已变化，请使用新的迁移操作")
    saved["bundle_sha256"] = manifest_digest
    identifiers = saved["identifiers"]
    if any(identifiers.get(key) != value for key, value in owner_map.items()):
        raise ValueError("迁移账号映射与原回执不一致")
    transfer = Fernet(key_file.read_bytes())
    access = OwnerAccess(root)
    cipher = Fernet(
        base64.urlsafe_b64encode(hashlib.sha256(access.state["session_secret"].encode()).digest())
    )

    def rekey(row):
        for key, value in list(row.items()):
            if key.endswith("ciphertext") and value:
                mapping = saved.setdefault("cipher_map", {})
                if value not in mapping:
                    mapping[value] = cipher.encrypt(transfer.decrypt(value.encode())).decode()
                    atomic_json(receipt, saved)
                row[key] = mapping[value]
        return row

    parts = {}
    from .storage_models import models_for

    for name in [service, "assets", "rendering"]:
        models = models_for(name)
        allowed = {model.__tablename__ for model in models}
        manifest, records = read_component(bundle, name, allowed)
        parts[name] = (models, manifest, records)
        if not saved.get("planned", False):
            plan_identifiers(
                root / name / "service.db", models, records, identifiers, header["source_id"]
            )
    # IDs are durable before any file or database mutation; repeat uses the same aliases.
    saved["planned"] = True
    atomic_json(receipt, saved)
    prefixes = [(part[1]["source_root"], str(root / name)) for name, part in parts.items()]
    result = {}
    for name, (models, manifest, records) in parts.items():
        files = copy_component_files(bundle, name, root / name, manifest, identifiers)
        counts = merge_owned(
            root / name / "service.db", models, records, identifiers, prefixes, rekey
        )
        result[name] = {"datasets": counts, "files": files}
    saved.update(completed=True, result=result)
    atomic_json(receipt, saved)
    return {"imported": True, "source": header["source_id"], "result": result}
