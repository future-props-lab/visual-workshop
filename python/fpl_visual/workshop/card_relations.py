"""Shared, identity-preserving main-card succession rules."""

from copy import deepcopy

from fpl_visual.workshop.creative_assets import model_id


def media_ids(data):
    return set(
        filter(
            None,
            [
                data.get("adopted_asset_id"),
                data.get("parent_asset_id"),
                data.get("voice_asset_id"),
                model_id(data.get("model_asset_key")),
                *data.get("candidate_asset_ids", []),
            ],
        )
    )


def reparent_cards(rows, deleting, replacements, fail, scope):
    known = {row.id: row for row in rows}
    values = {row.id: deepcopy(row.data) for row in rows if row.id not in deleting}
    media = {row.id: dict(row.media_projects) for row in rows if row.id not in deleting}
    needed = {
        identity
        for identity in deleting
        if any(data.get("parent_id") == identity for data in values.values())
    }
    if set(replacements) != needed:
        raise fail("请为仍有保留变体的主卡选择新主卡")
    for old, new in replacements.items():
        successor = values.get(new)
        if (
            not successor
            or successor.get("parent_id") != old
            or successor.get("archived")
            or not successor.get("adopted_asset_id")
            or successor["adopted_asset_id"] not in media[new]
            or successor.get("kind") != known[old].data.get("kind")
        ):
            raise fail("新主卡须为已有采用图、未归档的保留变体")
        successor["parent_id"] = successor["parent_asset_id"] = None
        for identity, data in values.items():
            if data.get("parent_id") == old:
                data["parent_id"], data["parent_asset_id"] = new, successor["adopted_asset_id"]
                media[identity][data["parent_asset_id"]] = media[new][data["parent_asset_id"]]
        for identity, data in values.items():
            if identity == new or data.get("parent_id") == new:
                media[identity] = {
                    key: scope for key, scope in media[identity].items() if key in media_ids(data)
                }
    for identity in set(values) & scope:
        seen, parent = {identity}, values[identity].get("parent_id")
        while parent:
            if parent not in values or parent in seen:
                raise fail("主卡接任后不能存在缺失父卡或循环关系")
            seen.add(parent)
            parent = values[parent].get("parent_id")
    return values, media
