"""Maintenance-only text canvas structural oracles; never reads business data."""
import json
from pathlib import Path
from pydantic import ValidationError
from fpl_visual.workshop.schemas.workshop import VisualCanvasDocumentPutIn

def node(identity="text-1", **changes):
    return {"id": identity, "title": "文本", "kind": "text", "position": {"x": 0, "y": 10}, **changes}

cases = [
    ("defaults", {"nodes": [node()]}),
    ("trim identifiers", {"nodes": [node(" text-1 ", title=" 文本 ")]}),
    ("strict approved", {"nodes": [node(approved=1)]}),
    ("blank title", {"nodes": [node(title="\u3000")]}),
    ("duplicate nodes", {"nodes": [node(), node()]}),
    ("unknown fields ignored", {"nodes": [node(unknown="ignored")], "unknown": True}),
    ("position limit", {"nodes": [node(position={"x": 1000001, "y": 0})]}),
    ("text bound", {"nodes": [node(text="x" * 20001)]}),
    ("text edge", {"nodes": [node("a"), node("b")], "edges": [{"id": "e", "source_node_id": "a", "target_node_id": "b"}]}),
    ("cycle", {"nodes": [node("a"), node("b")], "edges": [{"id": "ab", "source_node_id": "a", "target_node_id": "b"}, {"id": "ba", "source_node_id": "b", "target_node_id": "a"}]}),
    ("fixed binding incomplete", {"nodes": [node("a"), node("b")], "edges": [{"id": "e", "source_node_id": "a", "target_node_id": "b", "binding": "fixed"}]}),
    ("duplicate group member", {"nodes": [node("a"), node("b")], "groups": [{"id": "g", "title": "组", "node_ids": ["a", "a"]}]}),
    ("category missing", {"nodes": [node(category_id="missing")], "categories": []}),
    ("duplicate category", {"nodes": [], "categories": [{"id": "c", "name": "类"}, {"id": "c", "name": "类"}]}),
    ("duplicate card", {"nodes": [], "project_card_ids": ["c", "c"]}),
    ("negative revision", {"nodes": [], "expected_revision": -1}),
]
result=[]
for name,fields in cases:
    raw={"expected_revision": 0, **fields}
    try:
        expected=VisualCanvasDocumentPutIn.model_validate(raw).model_dump(mode="json")
        result.append({"name": name,"input":raw,"valid":True,"expected":expected})
    except ValidationError:
        result.append({"name":name,"input":raw,"valid":False})
target=Path(__file__).resolve().parents[1]/"internal/project/testdata/python-text-canvas.json"
target.write_text(json.dumps(result,ensure_ascii=False,indent=2)+"\n")
print(json.dumps({"cases":len(result)}))
