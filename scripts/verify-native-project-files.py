"""Committed Core + Visual browser proof; synthetic production user, zero models."""

import hashlib
import http.client
import json
import os
import secrets
import socket
import subprocess
import sys
import time
from http.cookies import SimpleCookie
from pathlib import Path
from urllib.parse import parse_qs, urlsplit

REPO = Path(__file__).resolve().parents[1]
WORKSPACE = REPO.parents[1]
sys.path.insert(0, str(WORKSPACE / "scripts"))
from go_page_fixture import Fixture  # noqa: E402


def request(origin, cookies, method, path, data=None, status=200):
    headers = {
        "Origin": origin,
        "Content-Type": "application/json",
        "Cookie": "; ".join(f"{k}={v}" for k, v in cookies.items()),
        "X-Core-CSRF": cookies.get("core_csrf", ""),
        "X-CSRF-Token": next((v for k, v in cookies.items() if k.endswith("_csrf")), ""),
    }
    conn = http.client.HTTPConnection("127.0.0.1", urlsplit(origin).port, timeout=30)
    try:
        conn.request(method, path, None if data is None else json.dumps(data), headers)
        r = conn.getresponse()
        raw = r.read()
        response_headers = dict(r.getheaders())
        for k, v in r.getheaders():
            if k.lower() == "set-cookie":
                c = SimpleCookie(v)
                for name, item in c.items():
                    if item.value:
                        cookies[name] = item.value
                    else:
                        cookies.pop(name, None)
        body = (
            json.loads(raw)
            if raw and r.getheader("Content-Type", "").startswith("application/json")
            else raw.decode()
        )
        if r.status != status:
            raise RuntimeError(f"{method} {path}: expected {status}, got {r.status}: {body}")
        return body, response_headers
    finally:
        conn.close()


def cli(f, binary, action, root, *args):
    p = subprocess.run(
        [str(binary), action, "--data-root", str(root), *map(str, args)],
        env=f.env,
        capture_output=True,
        text=True,
        timeout=60,
        check=True,
    )
    return json.loads(p.stdout) if p.stdout.strip().startswith("{") else None


def main():
    state = WORKSPACE / ".local/visual-project-files-native"
    parent = WORKSPACE / ".runtime/visual-project-files-native"
    parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    f = Fixture(["visual-workshop"], runtime_parent=parent)
    f.development_local = False
    report = {
        "directory": str(f.directory),
        "modelsCalled": 0,
        "mocked": False,
        "humanReview": "pending",
        "cleanup": [],
    }
    controls = []
    try:
        build = json.loads((state / "frontend-build.json").read_text())
        webs = Path(build["sources"])
        versions = Path(build["versions"])
        (f.directory / "web-versions.json").write_bytes(versions.read_bytes())
        inputs = json.loads(versions.read_text())["visual-workshop"]
        subprocess.run(
            [
                "git",
                "diff",
                "--exit-code",
                inputs["source"],
                "HEAD",
                "--",
                "web",
                "package.json",
                "fpl-core.lock.json",
                "scripts/build-web.mjs",
            ],
            cwd=REPO,
            check=True,
            capture_output=True,
        )
        f.snapshot_sources()
        report["versions"] = json.loads((f.directory / "go-versions.json").read_text())
        f.env.update(
            {
                "FPL_MEDIA_ENGINE_PYTHON": os.environ["FPL_TEST_MEDIA_ENGINE_PYTHON"],
                "FPL_MEDIA_ENGINE_SCRIPT": str(f.source / "fpl-core/engines/media/engine.py"),
                "FPL_MEDIA_ENGINE_TOOL_DIRECTORY": os.environ["FPL_TEST_MEDIA_TOOL_DIRECTORY"],
                "NODE_PATH": str(REPO / "web/node_modules"),
            }
        )
        corebin = f.build("fpl-core", "fpl-core")
        visualbin = f.build("visual-workshop", "fpl-visual")
        report["binarySHA256"] = {
            p.name: hashlib.sha256(p.read_bytes()).hexdigest() for p in (corebin, visualbin)
        }
        coredata = f.directory / "core"
        appdata = f.directory / "visual"
        cli(f, corebin, "init", coredata)
        controls.append((corebin, coredata))
        core = f.start(corebin, coredata, 0)
        admin = {}
        request(core, admin, "POST", "/v1/session/local", {}, 403)
        link = cli(f, corebin, "bootstrap-link", coredata)
        proof = parse_qs(urlsplit(link["url"]).fragment)["bootstrap_token"][0]
        password = "Native-proof-" + secrets.token_hex(12)
        request(
            core,
            admin,
            "POST",
            "/v1/auth/bootstrap",
            {
                "token": proof,
                "username": "native-admin",
                "display_name": "Synthetic administrator",
                "password": password,
            },
        )
        request(
            core,
            admin,
            "POST",
            "/v1/identity/accounts",
            {
                "username": "native-user",
                "display_name": "Synthetic ordinary user",
                "password": password,
                "role": "user",
            },
        )
        user = {}
        request(
            core,
            user,
            "POST",
            "/v1/identity/login",
            {"username": "native-user", "password": password},
        )
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        origin = f"http://127.0.0.1:{port}"
        registration, _ = request(
            core,
            admin,
            "POST",
            "/v1/identity/applications",
            {"id": "dsh-visual-workshop", "origin": origin, "callback": "/apps/auth/callback"},
        )
        identity = f.directory / "private-identity.json"
        identity.write_text(
            json.dumps({"origin": core, "id": registration["id"], "token": registration["token"]})
        )
        identity.chmod(0o600)
        cli(f, visualbin, "init", appdata, "--identity-file", identity)
        controls.append((visualbin, appdata))
        web = webs / "visual-workshop/.runtime/web"
        f.start(visualbin, appdata, port, web)
        cookies = {}
        login, _ = request(origin, cookies, "POST", "/v1/app/login", {})
        url = urlsplit(login["url"])
        _, h = request(core, user, "GET", url.path + "?" + url.query, status=303)
        ticket = parse_qs(urlsplit(h["Location"]).fragment)
        request(
            origin,
            cookies,
            "POST",
            "/v1/app/session",
            {"ticket": ticket["code"][0], "state": ticket["state"][0]},
        )
        me, _ = request(origin, cookies, "GET", "/v1/auth/me")
        assert me["user"]["platform_role"] == "user"
        source = f.directory / "合成源视频.mp4"
        subprocess.run(
            [
                str(Path(f.env["FPL_MEDIA_ENGINE_TOOL_DIRECTORY"]) / "ffmpeg"),
                "-nostdin",
                "-v",
                "error",
                "-f",
                "lavfi",
                "-i",
                "testsrc2=size=640x480:rate=30",
                "-t",
                "4",
                "-c:v",
                "libx264",
                "-crf",
                "8",
                "-pix_fmt",
                "yuv420p",
                "-y",
                str(source),
            ],
            check=True,
            capture_output=True,
        )
        assert source.stat().st_size > 1 << 20
        report["sample"] = {
            "filename": source.name,
            "byte_size": source.stat().st_size,
            "sha256": hashlib.sha256(source.read_bytes()).hexdigest(),
            "mime_type": "video/mp4",
            "width": 640,
            "height": 480,
            "duration_seconds": 4,
            "generator": "local ffmpeg testsrc2/H264, synthetic only",
        }
        manifest = f.directory / "private-manifest.json"
        manifest.write_text(
            json.dumps(
                {
                    "origin": origin,
                    "cookies": cookies,
                    "source": str(source),
                    "sha256": hashlib.sha256(source.read_bytes()).hexdigest(),
                }
            )
        )
        manifest.chmod(0o600)
        for phase in ("initial", "restart"):
            output = f.directory / (phase + "-browser")
            args = [
                "node",
                str(REPO / "scripts/visual-project-files-browser.mjs"),
                str(manifest),
                str(output),
                phase,
            ]
            if phase == "restart":
                args.append(str(f.directory / "initial-browser/browser.json"))
            result = subprocess.run(
                args, cwd=WORKSPACE, env=f.env, text=True, capture_output=True, timeout=180
            )
            if not (output / "browser.json").is_file():
                raise RuntimeError("Browser evidence missing: " + result.stderr[-4000:])
            report[phase] = json.loads((output / "browser.json").read_text())
            assert result.returncode == 0, report[phase].get("failure", result.stderr[-4000:])
            if phase == "initial":
                stopped = cli(f, visualbin, "stop", appdata)
                assert not stopped["running"] and stopped["pid"] == 0
                f.start(visualbin, appdata, port, web)
    except Exception as e:
        report["error"] = str(e)
    finally:
        for binary, data in reversed(controls):
            try:
                stop = None
                for attempt in range(3):
                    try:
                        stop = cli(f, binary, "stop", data)
                        break
                    except subprocess.CalledProcessError as e:
                        report.setdefault("cleanupAttempts", []).append(
                            {
                                "service": binary.name,
                                "attempt": attempt + 1,
                                "error": e.stderr[-2000:],
                            }
                        )
                        time.sleep(0.3)
                assert stop is not None and stop["running"] is False and stop["pid"] == 0
                report["cleanup"].append(stop)
            except Exception as e:
                report["cleanup"].append({"error": str(e)})
        for process in f.processes:
            try:
                process.wait(timeout=10)
            except subprocess.TimeoutExpired:
                report["cleanupError"] = "Public CLI did not confirm owned process exit"
        path = f.directory / "report.json"
        path.write_text(json.dumps(report, ensure_ascii=False, indent=2))
        print(json.dumps({"report": str(path)}))
    return (
        1
        if report.get("error")
        or report.get("cleanupError")
        or any(r.get("error") for r in report["cleanup"])
        else 0
    )


if __name__ == "__main__":
    sys.exit(main())
