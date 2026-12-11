"""Project designs carry inputs, never the source project's result history."""

from fpl_visual.workshop.creative_assets import scene_model_assets
from fpl_visual.workshop.input_versions import reference_versions
from fpl_visual.workshop.snapshot_values import canvas_asset_ids

DESIGN_SCOPE = "design-v1"


def design_snapshot(payload, generated_assets=()):
    """Transform the export's private snapshot before resolving or reading files."""
    canvas = payload["canvas"]
    generated_nodes = {
        row["node_id"]
        for row in payload["outputs"]
        if row["source"] in {"generated", "composition"}
    }
    changed_bindings = False

    def follow_node(edge):
        nonlocal changed_bindings
        if edge.get("binding") == "fixed":
            edge.update(binding="final", output_id=None)
            changed_bindings = True

    for node in canvas["nodes"]:
        is_generator = (
            node.get("generation_draft") is not None
            or node["id"] in generated_nodes
            or node.get("generation_task_id")
            or node.get("generation_batch_id")
            or node.get("asset_id") in generated_assets
        )
        if is_generator and node["kind"] != "text":
            node["asset_id"] = None
        node.update(approved=False, final_output_id=None, final_version=None, output_sequence=0)
        for field in ("generation_task_id", "generation_batch_id"):
            if field in node:
                node[field] = None
        for refs in reference_versions(node.get("generation_draft") or {}):
            for edge in refs.get("incoming_edges", []):
                follow_node(edge)
    for edge in canvas["edges"]:
        follow_node(edge)

    payload.update(copy_scope=DESIGN_SCOPE, outputs=[])
    payload["project"]["status"] = "draft"
    acceptance = payload.get("acceptance")
    if acceptance:
        acceptance.update(runs=[], repairs=[])
    used = canvas_asset_ids(canvas["nodes"])
    used.update(
        key
        for scene in payload.get("previs_scenes", [])
        for key in scene_model_assets(scene["document"])
    )
    if acceptance:
        for document in [acceptance["draft"], *(row["document"] for row in acceptance["versions"])]:
            used.update(
                key
                for criterion in document["criteria"]
                for key in criterion["reference_asset_ids"]
            )
    if changed_bindings:
        payload["copy_warnings"] = [
            {
                "code": "design_bindings_follow_nodes",
                "field": "canvas.edges",
                "message": "固定版本引用已改为跟随节点；生成节点需要重新生成。",
            }
        ]
    return used
