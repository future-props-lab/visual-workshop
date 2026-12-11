"""Apply the current public provider kind to the Go read projection and DSH schemas."""
import json
from pathlib import Path

root = Path(__file__).resolve().parents[1]
spec = json.loads((root / "contracts/source-openapi.json").read_text())
field = spec["components"]["schemas"]["GenerationTaskOut"]["properties"]["provider_kind"]
for name in ("internal/contracts/reads-schema.json", "src/schemas.json"):
    path = root / name
    document = json.loads(path.read_text())
    definitions = document.get("$defs", document)
    definitions["GenerationTaskOut"]["properties"]["provider_kind"] = field
    formatting = {"indent": 2} if "$defs" in document else {"separators": (",", ":")}
    path.write_text(json.dumps(document, ensure_ascii=False, **formatting) + "\n")
