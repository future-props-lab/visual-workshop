"""Generate deletion operations from the provider without replacing other drafts."""

import json
import sys
from pathlib import Path

from fastapi import FastAPI

root = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(root / "maintenance/reference-python/python"))
from fpl_visual.workshop.transport.card_management_http import router  # noqa: E402

app = FastAPI()
app.include_router(router, prefix="/v1")
contract = app.openapi()
routes = {
    (path, method)
    for path, operations in contract["paths"].items()
    for method in operations
    if method in {"get", "post"}
}
for path in (root / "contracts/source-openapi.json", root / "src/schemas.json"):
    document = json.loads(path.read_text())
    if path.name == "source-openapi.json":
        for route, method in routes:
            document["paths"].setdefault(route, {})[method] = contract["paths"][route][method]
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
for route, method in sorted(routes):
    document["operations"] = [
        item
        for item in document["operations"]
        if (item["method"], item["path"]) != (method.upper(), route)
    ] + [
        {
            "service": "visual",
            "method": method.upper(),
            "path": route,
            "operation_id": contract["paths"][route][method]["operationId"],
        }
    ]
path.write_text(json.dumps(document, ensure_ascii=False, indent=2) + "\n")
