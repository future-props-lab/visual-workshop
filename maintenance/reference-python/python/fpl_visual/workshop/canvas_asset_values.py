"""Extract active and saved input material IDs for Canvas retention."""

from fpl_visual.workshop.schemas.workshop import VisualCanvasNode
from fpl_visual.workshop.input_versions import reference_versions


def reference_assets(kind, draft):
    for refs in reference_versions(draft):
        for key in ("reference_asset_id", "first_frame_asset_id", "last_frame_asset_id"):
            if refs.get(key):
                yield refs[key], "image"
        for asset_id in refs.get("reference_asset_ids") or []:
            yield asset_id, "audio" if kind == "audio" else "image"
        for asset_id in refs.get("audio_asset_ids") or []:
            yield asset_id, "audio"
        for asset_id in refs.get("video_asset_ids") or []:
            yield asset_id, "video"


def expected_assets(nodes: list[VisualCanvasNode]) -> list[tuple[str, str]]:
    expected = []
    for node in nodes:
        if node.kind != "text" and node.asset_id:
            expected.append((node.asset_id, node.kind))
        if node.kind != "text" and node.generation_draft:
            expected.extend(reference_assets(node.kind, node.generation_draft.model_dump(mode="json")))
    return expected


def existing_assets(current_nodes: list[dict]) -> set[str]:
    identities = set()
    for node in current_nodes:
        if node.get("asset_id"):
            identities.add(node["asset_id"])
        identities.update(asset for asset, _ in reference_assets(node.get("kind"), node.get("generation_draft") or {}))
    return identities
