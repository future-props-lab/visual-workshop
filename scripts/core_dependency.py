"""Select a pinned Core checkout, or an explicitly requested local development tree."""

import argparse
import fcntl
import json
import os
import re
import subprocess
import tempfile
import tomllib
from pathlib import Path


def git(directory, *args):
    return subprocess.check_output(
        ["git", "-C", str(directory), *args], text=True
    ).strip()


def validate_packages(source, lock):
    metadata = tomllib.loads((source / "python/pyproject.toml").read_text())
    if metadata["project"]["name"] != "fpl-core" or metadata["project"]["version"] != lock["python_version"]:
        raise ValueError("Core Python version differs from fpl-core.lock.json; update the pin and dependency locks together")
    for package, version in lock["packages"].items():
        metadata = json.loads((source / "packages" / package / "package.json").read_text())
        if metadata["name"] != "@fpl/" + package or metadata["version"] != version:
            raise ValueError("Core package version differs from fpl-core.lock.json: " + package)
    for name in ["web/vite.library.config.ts", "scripts/package-desktop.py"]:
        if not (source / name).is_file():
            raise ValueError("Incomplete Core source: " + name)


def validate_checkout(source, lock):
    if git(source, "rev-parse", "HEAD") != lock["revision"]:
        raise ValueError("Cached Core revision differs from fpl-core.lock.json")
    if git(source, "remote", "get-url", "origin") != lock["repository"]:
        raise ValueError("Cached Core repository differs from fpl-core.lock.json")
    if git(source, "status", "--porcelain", "--untracked-files=all"):
        raise ValueError("Cached Core source was modified; preserve it and use --core-source for local development")
    validate_packages(source, lock)


def prepare_core(root, local_source=None):
    root = Path(root).resolve()
    lock = json.loads((root / "fpl-core.lock.json").read_text())
    if lock["schema"] != 1 or not re.fullmatch(r"[0-9a-f]{40}", lock["revision"]):
        raise ValueError("Core must be pinned to a full 40-character Git commit")
    runtime = root / ".runtime"
    runtime.mkdir(parents=True, exist_ok=True)
    link = runtime / "core-source"
    # Never replace an unexpected user-owned directory.
    if link.exists() and not link.is_symlink():
        raise ValueError(".runtime/core-source must be a managed symlink; preserve the existing directory first")
    if local_source is not None:
        source = Path(local_source).expanduser().resolve()
        validate_packages(source, lock)
        mode = "local"
    else:
        cache = runtime / "core-sources"
        cache.mkdir(exist_ok=True)
        source = cache / lock["revision"]
        if not source.exists():
            # A failed/interrupted download never becomes the selected dependency.
            with tempfile.TemporaryDirectory(prefix="download-", dir=cache) as temporary:
                checkout = Path(temporary) / "checkout"
                checkout.mkdir()
                git(checkout, "init", "--quiet")
                git(checkout, "remote", "add", "origin", lock["repository"])
                git(checkout, "fetch", "--quiet", "--depth=1", "origin", lock["revision"])
                git(checkout, "checkout", "--quiet", "--detach", lock["revision"])
                validate_checkout(checkout, lock)
                checkout.rename(source)
        validate_checkout(source, lock)
        mode = "pinned"
    # Atomic selection; old caches and local trees remain intact when switching.
    with tempfile.TemporaryDirectory(prefix="select-core-", dir=runtime) as temporary:
        selected = Path(temporary) / "source"
        selected.symlink_to(os.path.relpath(source, runtime), target_is_directory=True)
        selected.replace(link)
    print(f"Core ({mode}): {source}", flush=True)
    return source


def setup_lock(root):
    """Hold through dependency installation/build so concurrent setup cannot switch Core."""
    runtime = Path(root) / ".runtime"
    runtime.mkdir(parents=True, exist_ok=True)
    stream = (runtime / "setup.lock").open("a")
    try:
        fcntl.flock(stream, fcntl.LOCK_EX | fcntl.LOCK_NB)
    except BlockingIOError:
        stream.close()
        raise RuntimeError("Another setup is running for this workshop") from None
    return stream


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--core-source", type=Path, help="Use this local Core repository instead of the pinned download")
    options = parser.parse_args()
    root = Path(__file__).resolve().parents[1]
    with setup_lock(root):
        prepare_core(root, options.core_source)
