"""Build a portable source/service archive, excluding state, credentials and local art."""

import subprocess
import tarfile
import io
import json
import tomllib
from pathlib import Path

root = Path(__file__).resolve().parents[1]
subprocess.run(["node", "scripts/build-web.mjs"], cwd=root, check=True)
out = root / ".runtime/packages"
out.mkdir(parents=True, exist_ok=True)
version = __import__("json").loads((root / "package.json").read_text())["version"]
target = out / f"dsh-visual-workshop-service-{version}.tar.gz"
metadata = tomllib.loads((root / "pyproject.toml").read_text())
core_source = metadata["tool"]["uv"]["sources"]["fpl-core"]["path"]
provider = (root / core_source).resolve()
ui_source = json.loads((root / "web/package.json").read_text())["dependencies"]["@fpl/core-ui"]
ui = (root / "web" / ui_source.removeprefix("file:")).resolve()
errors_source = json.loads((root / "web/package.json").read_text())["dependencies"]["@fpl/http-errors"]
errors = (root / "web" / errors_source.removeprefix("file:")).resolve()
overrides = {name: (root / name).read_bytes().replace(core_source.encode(), b"vendor/fpl-core")
             for name in ["pyproject.toml", "uv.lock"]}
for name in ["web/package.json", "web/pnpm-lock.yaml"]:
    overrides[name] = (root / name).read_bytes().replace(ui_source.encode(), b"file:../vendor/core-ui").replace(errors_source.encode(), b"file:../vendor/http-errors")

def add_bytes(archive, name, data):
    info = tarfile.TarInfo("visual-workshop/" + name)
    info.size = len(data)
    info.mode = 0o644
    archive.addfile(info, io.BytesIO(data))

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
            relative = str(path.relative_to(root))
            if relative in overrides:
                add_bytes(archive, relative, overrides[relative])
            else:
                archive.add(path, arcname="visual-workshop/" + relative, recursive=False)
    for directory, prefix, names in [
        (errors, "vendor/http-errors", ["package.json", "index.js", "index.d.ts"]),
        (provider, "vendor/fpl-core", ["pyproject.toml", "dsh_core_worker", "fpl_core"]),
        (ui, "vendor/core-ui", ["package.json", "model-input.ts", "index.d.ts", "files.d.ts", "shell.d.ts", "shell.css", "assistant-ui.d.ts", "styles", "types", "dist"]),
    ]:
        for name in names:
            item = directory / name
            for path in [item] if item.is_file() else item.rglob("*"):
                if path.is_file() and "__pycache__" not in path.parts and not path.name.endswith(".pyc"):
                    relative = str(path.relative_to(directory))
                    if prefix == "vendor/core-ui" and relative == "package.json":
                        add_bytes(archive, prefix + "/" + relative, path.read_bytes().replace(b"file:../js/sdk/http-errors", b"file:../http-errors"))
                    else:
                        archive.add(path, arcname="visual-workshop/" + prefix + "/" + relative, recursive=False)
    for path in (root / ".runtime/web").rglob("*"):
        if path.is_file():
            archive.add(
                path,
                arcname="visual-workshop/.runtime/web/"
                + str(path.relative_to(root / ".runtime/web")),
                recursive=False,
            )
print(target)
