"""Explicit offline migration to a new desktop-owned directory; never in-place."""

import argparse
import json
from pathlib import Path
import shutil
import sqlite3

from fpl_core.migration import export_product, verify_snapshot
from .owner_access import atomic_json
from .runtime.lifecycle.locking import service_lock
from .storage_io import copy_tree, digest


def migrate(source, core_source, target, *, port=9366):
    source, core_source, target = (Path(p).resolve() for p in (source, core_source, target))
    for original in [source, core_source]:
        if target == original or original in target.parents or target in original.parents:
            raise ValueError('桌面目标目录不能与来源目录重叠')
    if not (source / 'identity.json').is_file() or not (source / 'owner.json').is_file():
        raise ValueError('来源不是已配对 Core 的视觉工坊')
    control = target.with_name(target.name + '-migration')
    if control.is_symlink():
        raise ValueError('迁移控制目录不能是符号链接')
    for original in [source, core_source]:
        if control == original or original in control.parents or control in original.parents:
            raise ValueError('迁移控制目录不能与来源目录重叠')
    if control.exists() and any(control.iterdir()) and not (control / 'receipt.json').is_file():
        raise ValueError('迁移控制目录已非空且没有可核验回执')
    control.mkdir(parents=True, exist_ok=True, mode=0o700)
    receipt_file = control / 'receipt.json'
    binding = {'source':str(source), 'core_source':str(core_source), 'target':str(target), 'port':port}
    if receipt_file.exists():
        prior = json.loads(receipt_file.read_text())
        if prior['binding'] != binding:
            raise ValueError('迁移回执不匹配')
        if prior['status'] == 'verified' and target.is_dir() and (target / '.desktop-migration.json').is_file():
            if json.loads((target / '.desktop-migration.json').read_text()) != binding:
                raise ValueError('迁移目标标识不匹配')
            prior['status'] = 'completed'
            atomic_json(receipt_file, prior)
            return prior
        if prior['status'] == 'completed':
            if not (target / 'identity.json').is_file():
                raise ValueError('已完成迁移的目标已缺失；不会重新导入覆盖')
            return prior
    elif target.exists() and any(target.iterdir()):
        raise ValueError('桌面迁移目标必须为空目录')
    if target.exists() and not any(target.iterdir()):
        target.rmdir()
    staging = control / 'staging'
    # The unpublished staging tree is disposable. A failed transform is rebuilt;
    # a completed target is never rewritten, even after new product writes.
    with service_lock(control / 'operation'):
        if staging.exists():
            shutil.rmtree(staging)
        for receipt in [control / 'app-copy.json', control / 'embedded-core-copy.json']:
            receipt.unlink(missing_ok=True)
        atomic_json(receipt_file, {'binding':binding, 'status':'copying'})
        # Once captured, retries use the same pair of snapshots even if the user
        # resumes the original services. Never combine a new app with old Core data.
        frozen_app, frozen_core = control / 'source-app', control / 'source-core'
        snapshots = control / 'snapshots.json'
        if not snapshots.exists():
            for path in [frozen_app, frozen_core]:
                if path.exists():
                    shutil.rmtree(path)
            for path in [control / 'source-app-copy.json', control / 'source-core-copy.json']:
                path.unlink(missing_ok=True)
            with service_lock(source / 'application'):
                identity = json.loads((source / 'identity.json').read_text())
                copy_tree(source, frozen_app, control / 'source-app-copy.json')
                bridges = {}
                for descriptor in (source / 'account-core').glob('*/core.json'):
                    bridges.setdefault(descriptor.parent.name, []).append(json.loads(descriptor.read_text())['id'])
                if (source / 'core.json').is_file():
                    bridges.setdefault(identity['account_id'], []).append(json.loads((source / 'core.json').read_text())['id'])
                export_product(core_source, frozen_core, 'visual-workshop', 'dsh-visual-workshop', bridges)
            atomic_json(snapshots, {'app':json.loads((control / 'source-app-copy.json').read_text())})
        for relative, checksum in json.loads(snapshots.read_text())['app'].items():
            path = frozen_app / relative
            if path.is_symlink() or digest(path) != checksum:
                raise ValueError('应用来源快照校验失败')
        manifest = verify_snapshot(frozen_core)
        identity = json.loads((frozen_app / 'identity.json').read_text())
        copy_tree(frozen_app, staging, control / 'app-copy.json')
        copy_tree(frozen_core, staging / 'embedded-core', control / 'embedded-core-copy.json')
        primary = manifest['primary_account']
        if identity['account_id'] != primary:
            raise ValueError('来源主账号映射需要明确处理，未自动将项目转交给另一账号')
        for path in [staging / 'identity.json', staging / 'core.json', staging / 'plugin.json']:
            path.unlink(missing_ok=True)
        # Keep the product-owned key used to decrypt existing business fields.
        # Imported Core/browser sessions are removed; Core credentials are re-encrypted.
        # Drop the product's imported browser session cache.
        with sqlite3.connect(staging / 'core-identities.db') as db:
            db.execute('DELETE FROM core_session')
        for database in [staging / 'core-adapter.db', *(staging / 'accounts').glob('*/core-adapter.db')]:
            if database.is_file():
                with sqlite3.connect(database) as db:
                    db.execute("UPDATE core_task SET started=1,uncertain=1,error='迁移任务未自动执行，请核对历史回执' WHERE core_id IS NULL AND cancelled=0")
        from .embedded import prepare
        host = prepare(staging, port)
        _retain_owner(staging, identity)
        for account in manifest['authorized_accounts']:
            host.accounts.grant(account, 'dsh-visual-workshop')
        mapping = {account: account for account in manifest['accounts']}
        mapping[primary] = identity.get('legacy_owner_id') or primary
        proof = {'binding':binding, 'status':'verified', 'accounts':mapping, 'scope':manifest['scope'],
            'source_app_snapshot':json.loads((control / 'app-copy.json').read_text())}
        atomic_json(staging / '.desktop-migration.json', binding)
        atomic_json(receipt_file, proof)
        if target.exists():
            raise ValueError('发布前发现目标目录已存在，拒绝覆盖')
        staging.rename(target)
        proof['status'] = 'completed'
        atomic_json(receipt_file, proof)
        return proof



def _retain_owner(target, source_identity):
    """Keep the business identity chosen by the source, including canonical IDs."""
    path = target / 'identity.json'
    current = json.loads(path.read_text())
    if current['id'] != source_identity['id'] or current['account_id'] != source_identity['account_id']:
        raise ValueError('Source and destination account identities differ')
    expected = source_identity.get('legacy_owner_id') or source_identity['account_id']
    changed = current.get('legacy_owner_id') != expected
    if changed:
        current['legacy_owner_id'] = expected
        atomic_json(path, current)
        # Cached browser assertions must be rebuilt with the retained identity.
        with sqlite3.connect(target / 'core-identities.db') as db:
            db.execute('DELETE FROM core_session')
    return {'reconciled': True, 'changed': changed}


def reconcile_owner(source, target):
    source, target = Path(source).resolve(), Path(target).resolve()
    if not (target / '.desktop-migration.json').is_file():
        raise ValueError('A verified desktop migration is required')
    identity = json.loads((source / 'identity.json').read_text())
    with service_lock(target / 'application'):
        return _retain_owner(target, identity)

def activate(staging, target, backup):
    from fpl_core.migration import activate_product
    target, backup = Path(target), Path(backup)
    current = target if target.exists() else backup
    return activate_product(staging, target, backup, product_lock=service_lock(current / 'application'))


def main():
    import sys
    if len(sys.argv) > 1 and sys.argv[1] == 'reconcile-owner':
        parser = argparse.ArgumentParser(description='Retain the original business account identity')
        parser.add_argument('--source-state', type=Path, required=True)
        parser.add_argument('--target', type=Path, required=True)
        args = parser.parse_args(sys.argv[2:])
        print(json.dumps(reconcile_owner(args.source_state, args.target)))
        return
    if len(sys.argv) > 1 and sys.argv[1] == 'activate':
        parser = argparse.ArgumentParser(description='Activate a verified desktop snapshot')
        parser.add_argument('--staging', type=Path, required=True)
        parser.add_argument('--target', type=Path, required=True)
        parser.add_argument('--backup', type=Path, required=True)
        args = parser.parse_args(sys.argv[2:])
        print(json.dumps(activate(args.staging, args.target, args.backup)))
        return
    parser = argparse.ArgumentParser(description='视觉工坊旧状态迁入独立桌面副本')
    parser.add_argument('--source-state', type=Path, required=True)
    parser.add_argument('--source-core', type=Path, required=True)
    parser.add_argument('--target', type=Path, required=True)
    parser.add_argument('--port', type=int, default=9366)
    options = parser.parse_args()
    result = migrate(options.source_state, options.source_core, options.target, port=options.port)
    print(json.dumps({'status':result['status'], 'accounts':len(result['accounts'])},ensure_ascii=False))


if __name__ == '__main__':
    main()
