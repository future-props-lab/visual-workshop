"""Compare the actual Source Core adapter execution loop, without service IO."""
import ast
import hashlib
import json
import platform
import re
import sys
from pathlib import Path
from types import SimpleNamespace

import pydantic
import pydantic_core

ROOT=Path(__file__).resolve().parents[1]
if (platform.python_version(),pydantic.__version__,pydantic_core.__version__) != ("3.13.15","2.14.4","2.50.5"):
    raise SystemExit("Use pinned Source Python/Pydantic")
sys.path.insert(0,str(ROOT/"python"))
from fpl_visual.contracts.model_service.generation_tasks import ImageGenerationTaskCreateIn, VideoGenerationTaskCreateIn, AudioGenerationTaskCreateIn
source_path=ROOT/"maintenance/reference-python/python/fpl_visual/core_models.py"
module=ast.parse(source_path.read_text())
loops=[n for n in ast.walk(module) if isinstance(n,ast.For) and isinstance(n.target,ast.Name) and n.target.id=="task" and ast.unparse(n.iter)=="body.tasks"]
if len(loops)!=1: raise ValueError("Source execution loop changed")
capabilities=next(n for n in module.body if isinstance(n,ast.Assign) and any(isinstance(t,ast.Name) and t.id=="CAPABILITIES" for t in n.targets))
program=compile(ast.fix_missing_locations(ast.Module(body=[capabilities,loops[0]],type_ignores=[])),"actual Source prepare execution loop","exec")
fixture=json.loads((ROOT/"internal/generationinput/testdata/python-generation-inputs.json").read_text())
models={"image":ImageGenerationTaskCreateIn,"video":VideoGenerationTaskCreateIn,"audio":AudioGenerationTaskCreateIn}
cases=[]
for row in fixture["normalization"]:
    if not row["valid"]: continue
    expected=row["expected"];kind=expected["kind"]
    args=models[kind].model_validate(expected).model_copy(update={"canvas_node_id":None,"expected_canvas_revision":None})
    values=args.model_dump(mode="json");ids=set()
    for field in ["reference_asset_id","first_frame_asset_id","last_frame_asset_id"]:
        if values.get(field): ids.add(values[field])
    for field in ["reference_asset_ids","audio_asset_ids","video_asset_ids"]: ids.update(values.get(field) or [])
    if len(ids)>64 or any(re.fullmatch(r"[A-Za-z0-9_-]{1,128}",v) is None for v in ids): continue
    references={v:"resource-"+hashlib.sha256(v.encode()).hexdigest()[:16] for v in sorted(ids)}
    task=SimpleNamespace(arguments=args,explicit_fields=row["fields"],task_id="00112233-4455-4677-8899-aabbccddeeff")
    body=SimpleNamespace(tasks=[task],project_id="project-fixture",model=SimpleNamespace(provider_id="provider-fixture",model_slug="slug-fixture"))
    ns={"body":body,"references":references,"executions":{},"core":SimpleNamespace(application_id="dsh-visual-workshop")}
    exec(program,ns)
    cases.append({"name":row["name"],"arguments":values,"fields":row["fields"],"workflow_fields":row["workflow_fields"],"references":references,"expected":ns["executions"][task.task_id]})
value={"python":platform.python_version(),"pydantic":pydantic.__version__,"source_sha256":hashlib.sha256(source_path.read_bytes()).hexdigest(),"cases":cases}
data=json.dumps(value,ensure_ascii=False,indent=2)+"\n";target=ROOT/"internal/coregeneration/source-executions.json"
if "--check" in sys.argv:
    if target.read_text()!=data:raise SystemExit("Source adapter execution changed")
else:target.write_text(data)
print(json.dumps({"cases":len(cases)}))
