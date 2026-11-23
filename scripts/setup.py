"""Prepare only this application's explicitly owned runtime and web workspace."""

import os
import subprocess
from pathlib import Path

root = Path(__file__).resolve().parents[1]
env = {
    **os.environ,
    "UV_PROJECT_ENVIRONMENT": str(root / ".runtime/venv"),
    "UV_CACHE_DIR": str(root / ".runtime/uv-cache"),
}
subprocess.run(["uv", "sync", "--locked", "--group", "dev"], cwd=root, env=env, check=True)
subprocess.run(["pnpm", "install", "--frozen-lockfile"], cwd=root, check=True)
subprocess.run(["pnpm", "install", "--frozen-lockfile"], cwd=root / "web", check=True)
subprocess.run(["node", "scripts/build-web.mjs"], cwd=root, check=True)
