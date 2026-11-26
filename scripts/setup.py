"""Install this workshop and its pinned Core; opt into a local Core with --core-source."""

import argparse
import os
import subprocess
from pathlib import Path

from core_dependency import prepare_core, setup_lock


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--core-source", type=Path, help="Local fpl-core repository (for example ../fpl-core)")
    parser.add_argument("--desktop", action="store_true", help="Also install the desktop launcher and Electron")
    options = parser.parse_args()
    root = Path(__file__).resolve().parents[1]
    env = {
        **os.environ,
        "UV_PROJECT_ENVIRONMENT": str(root / ".runtime/venv"),
        "UV_CACHE_DIR": str(root / ".runtime/uv-cache"),
    }
    with setup_lock(root):
        core = prepare_core(root, options.core_source)
        subprocess.run(["uv", "sync", "--locked", "--group", "dev", "--reinstall-package", "fpl-core"], cwd=root, env=env, check=True)
        subprocess.run(["pnpm", "install", "--frozen-lockfile"], cwd=core, check=True)
        subprocess.run(["pnpm", "--dir", "web", "exec", "vite", "build", "--config", "vite.library.config.ts"], cwd=core, check=True)
        subprocess.run(["pnpm", "install", "--frozen-lockfile"], cwd=root, check=True)
        # file: packages contain built assets. Refresh them even if their version is unchanged.
        subprocess.run(["pnpm", "install", "--frozen-lockfile", "--force"], cwd=root / "web", check=True)
        subprocess.run(["node", "scripts/build-web.mjs"], cwd=root, check=True)
        # Keep an already-installed desktop runtime in sync when switching sources.
        if options.desktop or (root / "desktop/node_modules").exists():
            subprocess.run(["pnpm", "install", "--frozen-lockfile", "--force"], cwd=root / "desktop", check=True)
            # Recent Electron releases download the executable lazily on first import.
            # Finish that step here so startup and desktop packaging work immediately.
            subprocess.run(["node", "-e", "require('node:fs').accessSync(require('electron'))"], cwd=root / "desktop", check=True)


if __name__ == "__main__":
    main()
