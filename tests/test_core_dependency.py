"""Exercise real Git fetches, immutable pins and reversible local-source selection."""

import importlib.util
import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).resolve().parents[1] / "scripts/core_dependency.py"
spec = importlib.util.spec_from_file_location("core_dependency", SCRIPT)
dependency = importlib.util.module_from_spec(spec)
spec.loader.exec_module(dependency)


class CoreDependencyTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.base = Path(self.temporary.name).resolve()
        self.remote = self.base / "remote"
        self.remote.mkdir()
        self.product = self.base / "product"
        self.product.mkdir()
        self.write(".gitignore", "node_modules/\ndist/\n.runtime/\n")
        for package,path in {"core-ui":"packages/js/core-ui","desktop-runtime":"packages/js/runtime/desktop"}.items():
            self.write(path+"/package.json",json.dumps({"name":"@fpl/"+package,"version":"0.1.0"}))
        for path in ["web/vite.library.config.ts","packages/go/embedded/provider.go","packages/go/apphost/service.go","packages/go/toolkit/go.mod"]:self.write(path,"// fixture")
        self.write("packages/js/runtime/workshop-build/build-web.mjs", "// fixture")
        self.write("packages/js/runtime/workshop-build/install.py", "# fixture")
        self.run_git("init", "--quiet")
        self.run_git("add", ".")
        self.commit()
        self.pin = self.run_git("rev-parse", "HEAD")
        self.lock = {"schema": 1, "repository": str(self.remote), "revision": self.pin,
                     "package_paths":{"core-ui":"packages/js/core-ui","desktop-runtime":"packages/js/runtime/desktop"},"architecture":"embedded-go", "packages": {"core-ui": "0.1.0", "desktop-runtime": "0.1.0"}}
        self.lockfile = self.product / "fpl-core.lock.json"
        self.lockfile.write_text(json.dumps(self.lock))

    def write(self, name, text):
        path = self.remote / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text)

    def run_git(self, *args):
        return dependency.git(self.remote, *args)

    def commit(self):
        self.run_git("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--quiet", "-m", "fixture")

    def test_fetch_exact_commit_not_latest_and_reuse_without_network(self):
        self.write("newer.txt", "not in pinned version")
        self.run_git("add", ".")
        self.commit()
        source = dependency.prepare_core(self.product)
        self.assertEqual(dependency.git(source, "rev-parse", "HEAD"), self.pin)
        self.assertFalse((source / "newer.txt").exists())
        self.assertEqual((self.product / ".runtime/core-source").resolve(), source)
        self.remote.rename(self.base / "remote-offline")
        self.assertEqual(dependency.prepare_core(self.product), source)

    def test_explicit_local_source_and_switch_back_leave_locks_unchanged(self):
        pinned = dependency.prepare_core(self.product)
        before = self.lockfile.read_bytes()
        self.write("uncommitted.txt", "developer work")
        source = dependency.prepare_core(self.product, self.remote)
        self.assertEqual(source, self.remote)
        self.assertEqual((self.product / ".runtime/core-source").resolve(), self.remote)
        self.assertTrue((source / "uncommitted.txt").exists())
        self.assertEqual(dependency.prepare_core(self.product), pinned)
        self.assertTrue((self.remote / "uncommitted.txt").exists())
        self.assertEqual(self.lockfile.read_bytes(), before)

    def test_incomplete_build_source_preserves_selection(self):
        pinned = dependency.prepare_core(self.product)
        for name in ("build-web.mjs", "install.py"):
            path = self.remote / "packages/js/runtime/workshop-build" / name
            path.unlink()
            with self.assertRaisesRegex(ValueError, "Incomplete Core source"):
                dependency.prepare_core(self.product, self.remote)
            self.assertEqual((self.product / ".runtime/core-source").resolve(), pinned)
            path.write_text("")

    def test_setup_runs_selected_installer_under_lock(self):
        scripts = self.product / "scripts"
        scripts.mkdir()
        for name in ("setup.py", "core_dependency.py"):
            (scripts / name).write_bytes(SCRIPT.with_name(name).read_bytes())
        self.write("packages/js/runtime/workshop-build/install.py", """
from core_dependency import setup_lock
def install_workshop(root, *, desktop):
    assert desktop
    try:
        with setup_lock(root):
            raise AssertionError("setup did not hold its lock")
    except RuntimeError as error:
        assert "Another setup" in str(error)
    (root / "installed").write_text("selected")
""")
        subprocess.run(
            [sys.executable, "-B", str(scripts / "setup.py"),
             "--core-source", str(self.remote), "--desktop"], cwd=self.base, check=True,
        )
        self.assertEqual((self.product / "installed").read_text(), "selected")
        with dependency.setup_lock(self.product):
            pass

    def test_modified_cached_source_is_rejected(self):
        source = dependency.prepare_core(self.product)
        (source / "web/vite.library.config.ts").write_text("modified")
        with self.assertRaisesRegex(ValueError, "modified"):
            dependency.prepare_core(self.product)

    def test_failed_download_preserves_selected_local_source(self):
        dependency.prepare_core(self.product, self.remote)
        self.lock["repository"] = str(self.base / "missing")
        self.lockfile.write_text(json.dumps(self.lock))
        with self.assertRaises(subprocess.CalledProcessError):
            dependency.prepare_core(self.product)
        self.assertEqual((self.product / ".runtime/core-source").resolve(), self.remote)
        self.assertEqual(list((self.product / ".runtime/core-sources").iterdir()), [])

    def test_wrong_local_version_preserves_selected_pin(self):
        pinned = dependency.prepare_core(self.product)
        self.write("packages/js/core-ui/package.json",json.dumps({"name":"@fpl/core-ui","version":"9.0.0"}))
        with self.assertRaisesRegex(ValueError, "version"):
            dependency.prepare_core(self.product, self.remote)
        self.assertEqual((self.product / ".runtime/core-source").resolve(), pinned)

    def test_refuses_moving_branch_pin_and_concurrent_setup(self):
        self.lock["revision"] = "main"
        self.lockfile.write_text(json.dumps(self.lock))
        with self.assertRaisesRegex(ValueError, "40-character"):
            dependency.prepare_core(self.product)
        with dependency.setup_lock(self.product):
            with self.assertRaisesRegex(RuntimeError, "Another setup"):
                dependency.setup_lock(self.product)
        with dependency.setup_lock(self.product):
            pass


if __name__ == "__main__":
    unittest.main()
