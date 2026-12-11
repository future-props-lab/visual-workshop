"""Typed live-card detachment; prose and immutable output/task history are untouched."""

from copy import deepcopy
from dataclasses import dataclass

from sqlalchemy import select

from fpl_visual.runtime.time import utc_now
from fpl_visual.workshop.creation_links.models import VisualCreationLinks
from fpl_visual.workshop.generation_records import ACTIVE_TASK_STATUSES
from fpl_visual.workshop.project_deletion_cards import card_references
from fpl_visual.workshop.storage.generation_dispatch_records import VisualGenerationDispatch
from fpl_visual.workshop.storage.models import (
    VisualCanvasDocument,
    VisualGenerationBatch,
    VisualGenerationTask,
    VisualPrevisScene,
    VisualProjectSetting,
    VisualScript,
    VisualWorkshopProject,
)
from fpl_visual.workshop.storage.service_models import (
    VisualCanvasReferenceMutation,
    VisualSegmentHandoff,
)
from fpl_visual.workshop.storyboard.models import VisualStoryboard

SINGLES = {"card_id", "design_card_id", "speaker_card_id", "scene_card_id"}
MULTIPLES = {"project_card_ids", "card_ids", "character_card_ids", "prop_card_ids"}
BINDINGS = {"character_bindings", "prop_bindings"}


def detach_live(value, deleting):
    """Only change documented reference slots, never matching IDs inside text."""
    if isinstance(value, list):
        return [detach_live(item, deleting) for item in value]
    if not isinstance(value, dict):
        return value
    result = {}
    for key, item in value.items():
        if key in SINGLES and isinstance(item, str) and item in deleting:
            result[key] = None
        elif key in MULTIPLES and isinstance(item, list):
            result[key] = [
                identity
                for identity in item
                if not isinstance(identity, str) or identity not in deleting
            ]
        elif key in BINDINGS and isinstance(item, dict):
            result[key] = {
                name: identity
                for name, identity in item.items()
                if not isinstance(identity, str) or identity not in deleting
            }
        elif key == "design_references" and isinstance(item, list):
            result[key] = [
                detach_live(ref, deleting)
                for ref in item
                if not isinstance(ref, dict) or ref.get("card_id") not in deleting
            ]
        else:
            result[key] = detach_live(item, deleting)
    if isinstance(value.get("design_card_id"), str) and value["design_card_id"] in deleting:
        result["design_card_revision"] = None
    return result


@dataclass
class UnlinkChange:
    model: type
    project_id: str
    project_title: str
    document_id: str
    kind: str
    revision: int
    before: dict
    after: dict
    count: int

    def summary(self):
        return dict(
            project_id=self.project_id,
            project_title=self.project_title,
            document_id=self.document_id,
            kind=self.kind,
            revision=self.revision + 1,
            detached_references=self.count,
        )


async def collect_unlinks(session, owner, deleting):
    projects = list(
        await session.scalars(
            select(VisualWorkshopProject).where(VisualWorkshopProject.owner_user_id == owner)
        )
    )
    titles = {row.id: row.title for row in projects}
    changes = []
    for model, fields, kind in (
        (VisualCanvasDocument, ("project_card_ids", "nodes"), "画布"),
        (VisualScript, ("episodes",), "剧本"),
        (VisualProjectSetting, ("card_id",), "项目设定"),
        (VisualStoryboard, ("shots",), "分镜"),
        (VisualCreationLinks, ("scenes", "objects"), "创作关联"),
        (VisualPrevisScene, ("document",), "场景预演"),
    ):
        for row in await session.scalars(
            select(model)
            .where(model.project_id.in_(titles))
            .order_by(model.project_id, getattr(model, "id", model.project_id))
            .execution_options(populate_existing=True)
        ):
            before = {field: deepcopy(getattr(row, field)) for field in fields}
            count = sum(identity in deleting for identity in card_references(before))
            if not count:
                continue
            after = detach_live(before, deleting)
            if model is VisualCreationLinks:
                after = {
                    field: [
                        entry for entry in before[field] if entry.get("card_id") not in deleting
                    ]
                    for field in fields
                }
            changes.append(
                UnlinkChange(
                    model,
                    row.project_id,
                    titles[row.project_id],
                    getattr(row, "id", row.project_id),
                    kind,
                    row.revision,
                    before,
                    after,
                    count,
                )
            )
    return changes


async def project_blockers(session, owner, projects, ignore_reference_ids=()):
    if not projects:
        return {}
    reasons = {}
    for model, statuses in (
        (VisualGenerationTask, ACTIVE_TASK_STATUSES),
        (VisualGenerationBatch, ("queued", "processing", "cancelling")),
    ):
        for project_id in await session.scalars(
            select(model.project_id).where(
                model.owner_user_id == owner,
                model.project_id.in_(projects),
                model.status.in_(statuses),
            )
        ):
            reasons[project_id] = "关联项目仍有运行中的生成任务，请先等待或取消任务"
    for project_id in await session.scalars(
        select(VisualGenerationTask.project_id)
        .join(VisualGenerationDispatch, VisualGenerationDispatch.task_id == VisualGenerationTask.id)
        .where(
            VisualGenerationTask.owner_user_id == owner,
            VisualGenerationTask.project_id.in_(projects),
            VisualGenerationDispatch.remote_output_sha256.is_not(None),
        )
    ):
        reasons[project_id] = "关联项目的生成结果正在结算，请稍后重试"
    for project_id in await session.scalars(
        select(VisualSegmentHandoff.project_id).where(
            VisualSegmentHandoff.owner_user_id == owner,
            VisualSegmentHandoff.project_id.in_(projects),
            VisualSegmentHandoff.state.in_(("prepared", "commit")),
        )
    ):
        reasons[project_id] = "关联画布正在接收分段，请稍后重试"
    for change in await session.scalars(
        select(VisualCanvasReferenceMutation).where(
            VisualCanvasReferenceMutation.owner_user_id == owner,
            VisualCanvasReferenceMutation.state.in_(("preparing", "prepared")),
            VisualCanvasReferenceMutation.request_id.not_in(ignore_reference_ids),
        )
    ):
        if (
            change.change.get("resource_kind") == "canvas"
            and change.change.get("resource_id") in projects
        ):
            reasons[change.change["resource_id"]] = "关联画布的引用变更尚未确认，请稍后重试"
    return reasons


async def apply_unlinks(session, changes):
    for change in changes:
        row = await session.get(change.model, change.document_id, populate_existing=True)
        for field, value in change.after.items():
            setattr(row, field, value)
        row.revision = change.revision + 1
        if hasattr(row, "updated_at"):
            row.updated_at = utc_now()
    await session.flush()


async def remove_deleted_canvas_bindings(session, owner, body):
    # Immutable history can still name its source card. Restoring it must not
    # recreate a live reference to a card that was deliberately deleted.
    from fpl_visual.workshop.storage.card_cleanup import VisualCardCleanup

    removed = {
        identity
        for ids in await session.scalars(
            select(VisualCardCleanup.deleted_card_ids).where(
                VisualCardCleanup.owner_user_id == owner
            )
        )
        for identity in ids
    }
    if not removed:
        return
    if body.project_card_ids is not None:
        body.project_card_ids = [
            identity for identity in body.project_card_ids if identity not in removed
        ]
    for node in body.nodes:
        if node.kind == "image" and node.design_card_id in removed:
            node.design_card_id = node.design_card_revision = None
        if node.kind == "text" or node.generation_draft is None:
            continue
        draft = node.generation_draft
        if hasattr(draft, "design_references"):
            draft.design_references = [
                ref for ref in draft.design_references if ref.card_id not in removed
            ]
        for version in draft.prompt_versions:
            if version.references is not None:
                version.references.design_references = [
                    ref
                    for ref in version.references.design_references
                    if ref.card_id not in removed
                ]
