"""Export the gateway-owned additive preview contract from its real route declaration."""
import json
import sys
from pathlib import Path
from fastapi import FastAPI
root = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(root / "maintenance/reference-python/python"))
from fpl_visual.agent_preview import install_agent_preview
app = FastAPI()
install_agent_preview(app, None, None, None)
(root / "contracts/agent-preview-openapi.json").write_text(json.dumps(app.openapi(), indent=2) + "\n")
