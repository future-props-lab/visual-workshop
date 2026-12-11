"""The application's public, local-only storage maintenance entrypoint."""

import argparse
import json
import sys
from pathlib import Path

from .storage_io import copy_tree, inventory
from .storage_location import new_application_root, root_for


def main(repository, application, module, port):
    parser = argparse.ArgumentParser(description="应用存储维护")
    parser.add_argument(
        "command",
        choices=[
            "storage-location",
            "storage-info",
            "storage-export",
            "storage-import",
            "storage-check",
            "storage-verify",
        ],
    )
    parser.add_argument("--state-root", type=Path)
    parser.add_argument("--storage-original-root", type=Path)
    parser.add_argument("--storage-output", type=Path)
    parser.add_argument("--storage-receipt", type=Path)
    parser.add_argument("--storage-bundle", type=Path)
    parser.add_argument("--storage-owners", type=Path)
    parser.add_argument("--transfer-key-file", type=Path)
    options = parser.parse_args()
    candidate = (
        new_application_root(application)
        if options.command == "storage-location" and options.state_root is None
        else None
    )
    root = candidate or root_for(
        application, repository / ".runtime/application", options.state_root
    )
    if options.command == "storage-location":
        result = {"root": str(root)}
    elif options.command == "storage-info":
        result = {
            "version": 1,
            "id": application,
            "module": module,
            "port": port,
            "root": str(root),
            "repository": str(repository),
            "python": sys.executable,
            **inventory(root),
        }
    elif options.command == "storage-verify":
        if options.storage_original_root is None:
            parser.error("需要明确指定原有本应用目录")
        from .storage_verify import verify

        result = verify(root, options.storage_original_root, application, "visual")
    elif options.command == "storage-check":
        from .storage_models import models_for
        from .storage_records import active_jobs

        result = {
            "active": sum(
                active_jobs(root / name / "service.db", models_for(name))
                for name in ["visual", "assets", "rendering"]
            )
        }
    elif options.command == "storage-import":
        if (
            not options.storage_bundle
            or not options.storage_owners
            or not options.transfer_key_file
        ):
            parser.error("需要明确的迁移包、账号映射和传输密钥")
        from .runtime.lifecycle.locking import service_lock
        from .storage_import import import_bundle

        with service_lock(root / "application"):
            result = import_bundle(
                root,
                options.storage_bundle,
                options.storage_owners,
                options.transfer_key_file,
                "visual",
                "workshop",
                "fpl_visual",
            )
    else:
        if options.storage_output is None or options.storage_receipt is None:
            parser.error("需要明确指定目标和回执文件")
        # The application owns every component under this root. Caller must first
        # stop its writer through its normal lifecycle entrypoint.
        from .runtime.lifecycle.locking import service_lock

        with service_lock(root / "application"):
            result = copy_tree(root, options.storage_output, options.storage_receipt)
    print(json.dumps(result, ensure_ascii=False))
