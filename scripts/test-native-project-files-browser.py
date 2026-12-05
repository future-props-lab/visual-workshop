"""Actual native Visual project file page with evidence pending human review."""

import json
import os
import subprocess
from pathlib import Path

import pytest

REPO = Path(__file__).resolve().parents[1]


@pytest.mark.twp("native-project-files.video")
def test_native_project_video_page(twp_evidence):
    twp_evidence.step(
        "Use committed Visual and exact shared UI pin with a production Core ordinary-user SSO",
        "Fresh synthetic private roots; zero models; no route mocks or SQL project/asset seeding.",
    )
    run = subprocess.run(
        [
            str(REPO / ".runtime/venv/bin/python"),
            str(REPO / "scripts/verify-native-project-files.py"),
        ],
        cwd=REPO,
        env=os.environ.copy(),
        text=True,
        capture_output=True,
        timeout=600,
    )
    records = []
    for line in run.stdout.splitlines():
        try:
            item = json.loads(line)
            if "report" in item:
                records.append(item)
        except ValueError:
            pass
    assert records, run.stderr[-6000:]
    path = Path(records[-1]["report"])
    report = json.loads(path.read_text())
    directory = path.parent
    twp_evidence.attach(path, mime="application/json")
    sample = directory / report.get("sample", {}).get("filename", "missing-synthetic-sample")
    if sample.is_file():
        twp_evidence.attach(sample, mime="video/mp4")
    for name in ("go-versions.json", "web-versions.json"):
        if (directory / name).exists():
            twp_evidence.attach(directory / name, mime="application/json")
    for output in directory.glob("*-browser"):
        for evidence in output.iterdir():
            if evidence.suffix in (".png", ".zip", ".json", ".txt"):
                twp_evidence.attach(
                    evidence,
                    mime={
                        ".png": "image/png",
                        ".zip": "application/zip",
                        ".json": "application/json",
                        ".txt": "text/plain",
                    }[evidence.suffix],
                )
    twp_evidence.step(
        "Upload a real >1MiB MP4, preview a UI video node, reload and restart the same native root",
        json.dumps(
            {
                "initial": report.get("initial", {}).get("checks"),
                "restart": report.get("restart", {}).get("checks"),
                "error": report.get("error"),
            },
            ensure_ascii=False,
        ),
    )
    assert run.returncode == 0, report.get("error", run.stderr[-6000:])
    assert len(report["cleanup"]) == 2 and all(
        r.get("running") is False and r.get("pid") == 0 for r in report["cleanup"]
    )
