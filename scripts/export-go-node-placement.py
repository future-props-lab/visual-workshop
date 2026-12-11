"""Freeze the actual Source obstacle search without reimplementing its rule."""

import hashlib
import json
import platform
import runpy
import sys
from pathlib import Path

if platform.python_version() != "3.13.15":
    raise SystemExit("Use pinned Source Python 3.13.15")
root = Path(__file__).resolve().parents[1]
source = root / "maintenance/reference-python/python/fpl_visual/workshop/node_placement.py"
place = runpy.run_path(str(source))["automatic_node_position"]
cases = []
for kind in ("text", "image", "video", "audio"):
    for index, anchor in enumerate(
        ({"x": 80, "y": 80}, {"x": -999999, "y": -1000000},
         {"x": 1000000, "y": 1000000}, {"x": -352, "y": -246})
    ):
        for count in (0, 1, 4, 15):
            nodes = [
                {"kind": ("image", "text", "audio", "video")[i % 4],
                 "position": {"x": (i % 4) * 352 + anchor["x"],
                              "y": (i // 4) * 246 + anchor["y"]}}
                for i in range(count)
            ]
            case = {"kind": kind, "anchor": anchor, "nodes": nodes,
                    "name": f"{kind}-{index}-{count}"}
            try:
                case["result"] = place(nodes, kind, anchor)
            except ValueError:
                case["error"] = True
            cases.append(case)
value = {"python": platform.python_version(),
         "source_sha256": hashlib.sha256(source.read_bytes()).hexdigest(),
         "cases": cases}
data = json.dumps(value, ensure_ascii=False, indent=2).encode() + b"\n"
target = root / "internal/project/source-node-placement.json"
if "--check" in sys.argv:
    if target.read_bytes() != data:
        raise SystemExit("Source placement vectors drifted")
else:
    target.write_bytes(data)
print(json.dumps({"actual_source_placement_vectors": len(cases), "model_calls": 0}))
