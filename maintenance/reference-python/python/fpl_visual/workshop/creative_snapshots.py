"""Freeze and remap the project script and design library in portable snapshots."""

from sqlalchemy import select
from fpl_visual.workshop.schemas.project_settings import ProjectSettingOut
from fpl_visual.workshop.project_settings import out as setting_out
from fpl_visual.workshop.creation_links.models import VisualCreationLinks
from fpl_visual.workshop.creative_assets import model_id, model_path
from fpl_visual.workshop.previs_scenes import scene_rows
from fpl_visual.workshop.schemas.creative_workflow import (
    CardOut,
    ScriptOut,
    current_card_data,
)
from fpl_visual.workshop.storage.models import (
    VisualAssetCard,
    VisualProjectSetting,
    VisualScript,
)
from fpl_visual.workshop.storyboard.snapshots import export_storyboard
from fpl_visual.runtime.files.project_archives import ProjectSnapshotError
from fpl_visual.runtime.ids import new_id
from fpl_visual.workshop.script_blocks import stored_episodes


async def export_creative_workflow(session, project_id):
    script = await session.get(VisualScript, project_id)
    links = await session.get(VisualCreationLinks, project_id)
    return {
        "project_settings": [setting_out(row).model_dump() for row in await session.scalars(
            select(VisualProjectSetting).where(VisualProjectSetting.project_id == project_id))],
        "previs_scene_ids": [row.id for row in await scene_rows(session, project_id)],
        "creation_links": {
            "scenes": links.scenes,
            "objects": links.objects,
            "revision": links.revision,
        }
        if links
        else None,
        "script": {"episodes": script.episodes, "revision": script.revision} if script else None,
        "storyboard": await export_storyboard(session, project_id),
    }


def card_image_ids(card):
    return set(
        filter(None, [card.adopted_asset_id, card.parent_asset_id, *card.candidate_asset_ids])
    )


def import_creative_workflow(payload, owner, project_id, asset_ids, *, preserve_bindings=False):
    try:
        raw = payload.get("asset_cards", [])
        if not isinstance(raw, list) or len(raw) > 500:
            raise ValueError("设定卡数量无效")
        cards = [CardOut.model_validate(current_card_data(item)) for item in raw]
        identities = {card.id: new_id() for card in cards}
        by_id = {card.id: card for card in cards}
        if len(identities) != len(cards):
            raise ValueError("设定卡标识重复")
        script = (
            ScriptOut.model_validate(payload["script"])
            if payload.get("script") is not None
            else None
        )
        definitions = [ProjectSettingOut.model_validate(item) for item in payload.get('project_settings', [])]
        if len(definitions) > 500 or len({item.id for item in definitions}) != len(definitions):
            raise ValueError('项目设定数量或标识无效')
        setting_ids = {item.id: new_id() for item in definitions}
        # Account library identities do not travel as authorized project bindings.
        if script:
            for episode in script.episodes:
                for scene in episode.scenes:
                    if not preserve_bindings:
                        scene.scene_card_id = None
                        scene.character_card_ids = []
                        scene.prop_card_ids = []
                        scene.character_bindings = {}
                        scene.prop_bindings = {}
                    for shot in scene.shots:
                        shot.setting_ids = [setting_ids[identity] for identity in shot.setting_ids]
                        for block in shot.blocks:
                            if not preserve_bindings:
                                block.speaker_card_id = None
                            if block.speaker_setting_id:
                                block.speaker_setting_id = setting_ids[block.speaker_setting_id]
                            for mention in block.mentions:
                                mention.setting_id = setting_ids[mention.setting_id]
        rows = [VisualScript(project_id=project_id, episodes=stored_episodes(script.episodes),
                             revision=script.revision)] if script else []
        rows.extend(VisualProjectSetting(id=setting_ids[item.id], project_id=project_id,
                    kind=item.kind, title=item.title, design=item.design,
                    card_id=item.card_id if preserve_bindings else None, revision=0)
                    for item in definitions)
        for card in cards:
            parent = by_id.get(card.parent_id)
            if card.parent_id and (
                not parent or parent.kind != card.kind or not card.parent_asset_id
            ):
                raise ValueError("设定卡缺少有效父卡")
            visited = {card.id}
            while parent:
                if parent.id in visited:
                    raise ValueError("设定卡父级循环")
                visited.add(parent.id)
                parent = by_id.get(parent.parent_id)
            data = card.model_dump(
                exclude={"id", "revision", "source_project_id", "media_projects"}
            )
            data["parent_id"] = identities.get(card.parent_id)
            data["candidate_task_ids"] = []
            data["candidate_asset_ids"] = [asset_ids[key] for key in card.candidate_asset_ids]
            for name in ("adopted_asset_id", "parent_asset_id", "voice_asset_id"):
                if data[name]:
                    data[name] = asset_ids[data[name]]
            if card.model_asset_key:
                model = model_id(card.model_asset_key)
                if not model:
                    raise ValueError("设定卡的模型引用无效")
                data["model_asset_key"] = model_path(asset_ids[model])
            rows.append(
                VisualAssetCard(
                    id=identities[card.id],
                    owner_user_id=owner,
                    project_id=project_id if card.source else None,
                    revision=0,
                    data=data,
                    media_projects={
                        **{asset_ids[key]: project_id for key in card_image_ids(card)},
                        **(
                            {asset_ids[card.voice_asset_id]: project_id}
                            if card.voice_asset_id
                            else {}
                        ),
                        **({asset_ids[model]: project_id} if card.model_asset_key else {}),
                    },
                )
            )
        return (
            rows,
            {
                **{asset_ids[key]: "image" for card in cards for key in card_image_ids(card)},
                **{
                    asset_ids[card.voice_asset_id]: "audio" for card in cards if card.voice_asset_id
                },
            },
            {asset_ids[key] for card in cards if (key := model_id(card.model_asset_key))},
        )
    except (KeyError, TypeError, ValueError) as exc:
        raise ProjectSnapshotError("剧本或设定卡快照结构无效") from exc
