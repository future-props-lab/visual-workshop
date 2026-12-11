"""Refresh creative HTTP contracts from the provider's actual router and models."""
import json
import runpy
import sys
from pathlib import Path
from fastapi import FastAPI
root = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(root / 'maintenance/reference-python/python'))
from fpl_visual.workshop.transport.creative_workflow_http import router
app = FastAPI()
app.include_router(router, prefix='/v1')
contract = app.openapi()
# Refresh the stable script aliases used by existing clients as well as FastAPI's
# separate input/output schemas (computed shot text creates both).
runpy.run_path(str(root / 'scripts/generate-script-contract.py'))
for path in (root / 'contracts/source-openapi.json', root / 'src/schemas.json'):
    document = json.loads(path.read_text())
    if path.name == 'source-openapi.json':
        document['paths'].update(contract['paths'])
        document['components']['schemas'].update(contract['components']['schemas'])
    else:
        document.update(contract['components']['schemas'])
    path.write_text(json.dumps(document, ensure_ascii=False, indent=2 if path.name == 'source-openapi.json' else None,
                               separators=None if path.name == 'source-openapi.json' else (',', ':')) + '\n')

path = root / 'contracts/ownership.json'
document = json.loads(path.read_text())
operations = document['operations']
known = {(item['method'], item['path']) for item in operations}
for route, methods in contract['paths'].items():
    for method, operation in methods.items():
        if (method.upper(), route) not in known:
            operations.append({'service': 'visual', 'method': method.upper(), 'path': route,
                               'operation_id': operation['operationId']})
path.write_text(json.dumps(document, ensure_ascii=False, indent=2) + '\n')
