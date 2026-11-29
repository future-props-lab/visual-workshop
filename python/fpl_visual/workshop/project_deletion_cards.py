"""Revision-checked card decisions made as part of an owned project deletion."""

import hashlib
import json
from copy import deepcopy

from pydantic import Field, model_validator
from sqlalchemy import select

from fpl_visual.runtime.project_errors import ProjectResourceError
from fpl_visual.workshop.creative_assets import model_id
from fpl_visual.workshop.creation_links.models import VisualCreationLinks
from fpl_visual.workshop.projects import Projects
from fpl_visual.workshop.schemas.creative_workflow import CardOut, Identifier, WorkflowModel
from fpl_visual.workshop.storage.creative_records import card_out
from fpl_visual.workshop.storage.models import (
    VisualAssetCard, VisualCanvasDocument, VisualGenerationTask, VisualProjectSetting,
    VisualScript, VisualWorkshopProject,
)
from fpl_visual.workshop.storyboard.models import VisualStoryboard


class DeletionProjectUse(WorkflowModel):
    id: str
    title: str


class DeletionOriginal(WorkflowModel):
    id: str
    media_kind: str
    mime_type: str
    available: bool
    content_url: str


class DeletionCard(WorkflowModel):
    card: CardOut
    in_scope: bool
    used_by: list[DeletionProjectUse]
    originals: list[DeletionOriginal] = Field(default_factory=list)


class ProjectDeletionImpact(WorkflowModel):
    project_revision: int
    confirmation: str
    cards: list[DeletionCard]


class ProjectDeletionIn(WorkflowModel):
    confirmation: str = Field(pattern=r"^[a-f0-9]{64}$")
    delete_card_ids: list[Identifier] = Field(default_factory=list, max_length=500)
    main_card_replacements: dict[Identifier, Identifier] = Field(default_factory=dict, max_length=500)

    @model_validator(mode="after")
    def unique_cards(self):
        if len(self.delete_card_ids) != len(set(self.delete_card_ids)):
            raise ValueError("删除卡片不能重复")
        return self


def card_references(value):
    """Only live card-reference fields, never arbitrary UUIDs in text or history."""
    single = {"card_id", "design_card_id", "speaker_card_id", "scene_card_id"}
    multiple = {"project_card_ids", "card_ids", "character_card_ids", "prop_card_ids"}
    if isinstance(value, dict):
        for key, item in value.items():
            if key in single and isinstance(item, str):
                yield item
            elif key in multiple and isinstance(item, list):
                yield from (identity for identity in item if isinstance(identity, str))
            else:
                yield from card_references(item)
    elif isinstance(value, list):
        for item in value:
            yield from card_references(item)


def media_ids(data):
    return set(filter(None, [data.get("adopted_asset_id"), data.get("parent_asset_id"),
        data.get("voice_asset_id"), model_id(data.get("model_asset_key")),
        *data.get("candidate_asset_ids", [])]))


def changed(message="关联卡片或引用范围已变化，请重新核对删除选择"):
    return ProjectResourceError(message, "project_deletion_changed", 409)


class ProjectDeletionCards:
    def __init__(self, session, owner):
        self.session, self.owner = session, owner

    async def snapshot(self, project_id):
        project = await Projects(self.session, self.owner).get(project_id)
        canvas = await Projects(self.session, self.owner).canvas_row(project_id)
        rows = list(await self.session.scalars(select(VisualAssetCard)
            .where(VisualAssetCard.owner_user_id == self.owner).order_by(VisualAssetCard.id)
            .execution_options(populate_existing=True)))
        known = {row.id: card_out(row) for row in rows}
        scoped = {card.id for card in known.values() if project_id in card.media_projects.values()}
        related = set(scoped)
        # Complete families are context for choosing a successor; they are not
        # additional deletion candidates when their media belongs elsewhere.
        while True:
            expanded = related | {card.parent_id for card in known.values()
                if card.id in related and card.parent_id in known} | {
                card.id for card in known.values() if card.parent_id in related}
            if expanded == related:
                break
            related = expanded
        projects = list(await self.session.scalars(select(VisualWorkshopProject)
            .where(VisualWorkshopProject.owner_user_id == self.owner)
            .order_by(VisualWorkshopProject.id)))
        titles = {item.id: item.title for item in projects}
        uses = {identity: set() for identity in related}
        for model, fields in ((VisualCanvasDocument, ("project_card_ids", "nodes")),
                (VisualScript, ("episodes",)), (VisualStoryboard, ("shots",)),
                (VisualProjectSetting, ("card_id",)), (VisualCreationLinks, ("scenes", "objects"))):
            for document in await self.session.scalars(select(model)
                    .where(model.project_id.in_(titles)).execution_options(populate_existing=True)):
                if document.project_id == project_id:
                    continue
                for identity in card_references({field: getattr(document, field) for field in fields}):
                    if identity in uses:
                        uses[identity].add(document.project_id)
        ordered, seen = [], set()
        def visit(identity):
            if identity in seen:
                return
            seen.add(identity)
            ordered.append(identity)
            for child in sorted(related, key=lambda key: (known[key].title, key)):
                if known[child].parent_id == identity:
                    visit(child)
        for identity in sorted(related, key=lambda key: (known[key].title, key)):
            if known[identity].parent_id not in related:
                visit(identity)
        for identity in sorted(related):
            visit(identity)
        items = [DeletionCard(card=known[identity], in_scope=identity in scoped,
            used_by=[DeletionProjectUse(id=other, title=titles[other])
                for other in sorted(uses[identity])]) for identity in ordered]
        # Also bind provenance-only cards which will lose their source pointer.
        provenance = [[card.id, card.revision] for card in known.values()
            if card.source_project_id == project_id and card.id not in related]
        facts = [self.owner, project_id, project.revision, canvas.revision,
                 [item.model_dump() for item in items], provenance]
        token = hashlib.sha256(json.dumps(facts, sort_keys=True).encode()).hexdigest()
        return ProjectDeletionImpact(project_revision=project.revision, confirmation=token,
            cards=items), rows

    async def preview(self, project_id, inspect):
        impact, _rows = await self.snapshot(project_id)
        identities = sorted({identity for item in impact.cards if item.in_scope
            for identity, scope in item.card.media_projects.items() if scope == project_id})
        found = {}
        for start in range(0, len(identities), 500):
            found.update(await inspect(None, set(identities[start:start + 500])))
        for item in impact.cards:
            item.originals = [DeletionOriginal(id=identity,
                media_kind=found[identity].media_kind if identity in found else "unknown",
                mime_type=found[identity].mime_type if identity in found else "",
                available=identity in found, content_url=f"/v1/files/{identity}/content")
                for identity, scope in sorted(item.card.media_projects.items()) if scope == project_id]
        return impact

    async def decision(self, project_id, body):
        impact, rows = await self.snapshot(project_id)
        if impact.confirmation != body.confirmation:
            raise changed()
        deleting = set(body.delete_card_ids)
        scoped = {item.card.id for item in impact.cards if item.in_scope}
        if not deleting <= scoped:
            raise changed("只能删除本次预览中引用项目原件的卡片")
        if any(item.card.id in deleting and item.used_by for item in impact.cards):
            raise changed("被其他项目使用的设定卡必须保留")
        known = {row.id: row for row in rows}
        values = {row.id: deepcopy(row.data) for row in rows if row.id not in deleting}
        media = {row.id: dict(row.media_projects) for row in rows if row.id not in deleting}
        needed = {identity for identity in deleting if any(
            data.get("parent_id") == identity for data in values.values())}
        if set(body.main_card_replacements) != needed:
            raise changed("请为仍有保留变体的主卡选择新主卡")
        for old, new in body.main_card_replacements.items():
            successor = values.get(new)
            if (not successor or successor.get("parent_id") != old
                    or successor.get("archived") or not successor.get("adopted_asset_id")
                    or successor.get("adopted_asset_id") not in media[new]
                    or successor.get("kind") != known[old].data.get("kind")):
                raise changed("新主卡须为已有采用图、未归档的保留变体")
            successor["parent_id"] = successor["parent_asset_id"] = None
            for identity, data in values.items():
                if data.get("parent_id") == old:
                    data["parent_id"], data["parent_asset_id"] = new, successor["adopted_asset_id"]
                    media[identity][data["parent_asset_id"]] = media[new][data["parent_asset_id"]]
            for identity, data in values.items():
                if identity == new or data.get("parent_id") == new:
                    media[identity] = {key: scope for key, scope in media[identity].items()
                        if key in media_ids(data)}
        # No dangling parent, including legacy nested families.
        for identity in {item.card.id for item in impact.cards} - deleting:
            seen, parent = {identity}, values[identity].get("parent_id")
            while parent:
                if parent not in values or parent in seen:
                    raise changed("主卡接任后不能存在缺失父卡或循环关系")
                seen.add(parent)
                parent = values[parent].get("parent_id")
        retained = sorted({asset for scopes in media.values()
            for asset, scope in scopes.items() if scope == project_id})
        if len(retained) > 10000:
            raise ProjectResourceError("需保留的原件超过 10000 份，请先整理设定卡", "project_deletion_limit", 422)
        return rows, values, media, retained

    async def apply(self, project_id, body):
        rows, values, media, retained = await self.decision(project_id, body)
        tasks = set(await self.session.scalars(select(VisualGenerationTask.id)
            .where(VisualGenerationTask.project_id == project_id,
                   VisualGenerationTask.owner_user_id == self.owner)))
        for row in rows:
            if row.id not in values:
                await self.session.delete(row)
                continue
            data, scopes = values[row.id], media[row.id]
            scopes = {identity: None if scope == project_id else scope
                for identity, scope in scopes.items()}
            source = row.project_id
            if source == project_id:
                source, data["source"] = None, None
            data["candidate_task_ids"] = [identity for identity in data.get("candidate_task_ids", [])
                if identity not in tasks]
            if data != row.data or scopes != row.media_projects or source != row.project_id:
                row.data, row.media_projects, row.project_id = data, scopes, source
                row.revision += 1
        await self.session.flush()
        return retained
