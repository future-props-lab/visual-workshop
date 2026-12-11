"""Generate the copy route from the provider, retaining other in-progress contracts."""

import json
import sys
from pathlib import Path

from fastapi import FastAPI

root = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(root / "maintenance/reference-python/python"))
from fpl_visual.workshop.transport.snapshot_http import router  # noqa: E402

app = FastAPI()
app.include_router(router)
contract = app.openapi()
route = "/v1/visual-workshop/projects/{project_id}/copies"
for path in (root / "contracts/source-openapi.json", root / "src/schemas.json"):
    document = json.loads(path.read_text())
    if path.name == "source-openapi.json":
        document["paths"][route] = contract["paths"][route]
        document["components"]["schemas"].update(contract["components"]["schemas"])
    else:
        document.update(contract["components"]["schemas"])
    path.write_text(
        json.dumps(
            document,
            ensure_ascii=False,
            indent=2 if path.name == "source-openapi.json" else None,
            separators=None if path.name == "source-openapi.json" else (",", ":"),
        )
        + "\n"
    )
path = root / "contracts/ownership.json"
document = json.loads(path.read_text())
operation = {
    "service": "visual",
    "method": "POST",
    "path": route,
    "operation_id": contract["paths"][route]["post"]["operationId"],
}
document["operations"] = [
    item for item in document["operations"] if (item["method"], item["path"]) != ("POST", route)
] + [operation]
path.write_text(json.dumps(document, ensure_ascii=False, indent=2) + "\n")
