"""Build a portable source/service archive, excluding state, credentials and local art."""

import subprocess
import tarfile
from pathlib import Path

root = Path(__file__).resolve().parents[1]
subprocess.run(["node", "scripts/build-web.mjs"], cwd=root, check=True)
out = root / ".runtime/packages"
out.mkdir(parents=True, exist_ok=True)
version = __import__("json").loads((root / "package.json").read_text())["version"]
target = out / f"dsh-visual-workshop-service-{version}.tar.gz"
with tarfile.open(target, "w:gz") as archive:
    for name in [
        "python",
        "contracts",
        "locale",
        "cordis.patch.yml",
        "scripts",
        "web",
        "src",
        "tests",
        "docs",
        "pyproject.toml",
        "uv.lock",
        "package.json",
        "pnpm-lock.yaml",
        "pnpm-workspace.yaml",
        "README.md",
        "AGENTS.md",
        ".gitignore",
    ]:
        source = root / name
        if not source.exists():
            continue
        for path in [source] if source.is_file() else source.rglob("*"):
            if not path.is_file() or any(
                p
                in {
                    "node_modules",
                    "__pycache__",
                    ".runtime",
                    ".local",
                    ".pytest_cache",
                    ".ruff_cache",
                }
                for p in path.relative_to(root).parts
            ):
                continue
            archive.add(
                path, arcname="dsh-visual-workshop/" + str(path.relative_to(root)), recursive=False
            )
    for path in (root / ".runtime/web").rglob("*"):
        if path.is_file():
            archive.add(
                path,
                arcname="dsh-visual-workshop/.runtime/web/"
                + str(path.relative_to(root / ".runtime/web")),
                recursive=False,
            )
print(target)
