"""Account card management with CAS, reference previews and resumable file cleanup."""

import hashlib
import json
from typing import Annotated, Literal
from uuid import uuid4

import httpx
from pydantic import Field, model_validator
from sqlalchemy import select, text

from fpl_visual.card_cleanup_protocol import PREFIX, CleanupAsset, CleanupAssetQuery, CleanupAssets
from fpl_visual.contracts.asset_library.references import PrepareReferenceChange
from fpl_visual.contracts.identity.claims import HEADER
from fpl_visual.contracts.identity.delegation import RequestGrant
from fpl_visual.runtime.http.capability_client import CapabilityDenied, CapabilityUnavailable
from fpl_visual.runtime.project_errors import ProjectResourceError
from fpl_visual.workshop.card_relations import media_ids, reparent_cards
from fpl_visual.workshop.card_unlink import apply_unlinks, collect_unlinks, project_blockers
from fpl_visual.workshop.creation_links.models import VisualCreationLinks
from fpl_visual.workshop.generation_records import ACTIVE_TASK_STATUSES
from fpl_visual.workshop.schemas.creative_workflow import CardOut, Identifier, WorkflowModel
from fpl_visual.workshop.storage.card_cleanup import VisualCardCleanup, VisualCardCleanupFile
from fpl_visual.workshop.storage.creative_records import card_out
from fpl_visual.workshop.storage.material_usage import material_usage, strings
from fpl_visual.workshop.storage.models import (
    VisualAssetCard,
    VisualCanvasDocument,
    VisualGenerationTask,
    VisualPrevisScene,
    VisualProjectSetting,
    VisualScript,
    VisualWorkshopProject,
)
from fpl_visual.workshop.storage.service_models import VisualCanvasReferenceMutation
from fpl_visual.workshop.storyboard.models import VisualStoryboard


def fail(message="卡片或引用已变化，请重新核对清理选择"):
    return ProjectResourceError(message, "visual_card_cleanup_changed", 409)


def digest(value):
    return hashlib.sha256(
        json.dumps(value, sort_keys=True, ensure_ascii=False).encode()
    ).hexdigest()


class CardSelection(WorkflowModel):
    card_ids: list[Identifier] = Field(min_length=1, max_length=500)
    force_unlink: bool = False

    @model_validator(mode="after")
    def unique(self):
        if len(set(self.card_ids)) != len(self.card_ids):
            raise ValueError("卡片不能重复")
        return self


class CardArchiveIn(WorkflowModel):
    expected_revisions: dict[Identifier, int] = Field(min_length=1, max_length=500)
    archived: bool

    @model_validator(mode="after")
    def revisions(self):
        if any(value < 0 for value in self.expected_revisions.values()):
            raise ValueError("版本号必须非负")
        return self


class CardUse(WorkflowModel):
    project_id: str
    project_title: str
    location: str


class ManagedCard(WorkflowModel):
    card: CardOut
    in_scope: bool
    uses: list[CardUse]
    blocked_reason: str = ""
    can_force_unlink: bool = False


class DetachedDocument(WorkflowModel):
    project_id: str
    project_title: str
    document_id: str
    kind: str
    revision: int
    detached_references: int


class CardDeletionImpact(WorkflowModel):
    confirmation: str
    cards: list[ManagedCard]
    files: list[CleanupAsset]
    files_error: str = ""
    detached_documents: list[DetachedDocument] = Field(default_factory=list)


class CardDeletionIn(CardSelection):
    request_id: Identifier
    preview_card_ids: list[Identifier] = Field(min_length=1, max_length=500)
    confirmation: str = Field(pattern=r"^[a-f0-9]{64}$")
    main_card_replacements: dict[Identifier, Identifier] = Field(
        default_factory=dict, max_length=500
    )
    delete_files: bool = False
    file_revisions: dict[Identifier, Annotated[int, Field(ge=0, strict=True)]] = Field(
        default_factory=dict, max_length=100000
    )


class CleanupFileOut(CleanupAsset):
    status: Literal["pending", "deleted", "skipped"]


class CardCleanupOut(WorkflowModel):
    request_id: str
    deleted_card_ids: list[str]
    changed_cards: list[CardOut]
    files: list[CleanupFileOut]
    detached_documents: list[DetachedDocument] = Field(default_factory=list)
    pending_reference_updates: int = 0


class CardCleanupSummary(WorkflowModel):
    request_id: str
    deleted_count: int
    pending_files: int
    pending_reference_updates: int = 0


class CardManagement:
    def __init__(self, session, owner, request=None):
        self.session, self.owner, self.request = session, owner, request

    async def rows(self):
        return list(
            await self.session.scalars(
                select(VisualAssetCard)
                .where(VisualAssetCard.owner_user_id == self.owner)
                .order_by(VisualAssetCard.id)
                .execution_options(populate_existing=True)
            )
        )

    async def archive(self, body):
        await self.session.rollback()
        await self.session.execute(text("BEGIN IMMEDIATE"))
        try:
            known = {row.id: row for row in await self.rows()}
            for identity, revision in body.expected_revisions.items():
                if identity not in known:
                    raise ProjectResourceError("设定卡不存在")
                if known[identity].revision != revision:
                    raise fail("设定卡已在其他窗口更新，请重新读取后操作")
            result = []
            for identity in body.expected_revisions:
                row = known[identity]
                if bool(row.data.get("archived")) != body.archived:
                    row.data = {**row.data, "archived": body.archived}
                    row.revision += 1
                result.append(card_out(row))
            await self.session.commit()
            return result
        except BaseException:
            await self.session.rollback()
            raise

    async def snapshot(self, ids, force_unlink=False, ignore_reference_ids=()):
        rows = await self.rows()
        known = {row.id: row for row in rows}
        if any(identity not in known for identity in ids):
            raise ProjectResourceError("设定卡不存在")
        projects = list(
            await self.session.scalars(
                select(VisualWorkshopProject).where(
                    VisualWorkshopProject.owner_user_id == self.owner
                )
            )
        )
        titles = {row.id: row.title for row in projects}
        uses = {identity: [] for identity in known}
        # Complete families are context, but selection is always explicit.
        for model, fields, name in (
            (VisualCanvasDocument, ("project_card_ids", "nodes"), "项目工作台／画布"),
            (VisualScript, ("episodes",), "剧本"),
            (VisualProjectSetting, ("card_id",), "项目设定"),
            (VisualStoryboard, ("shots",), "分镜"),
            (VisualCreationLinks, ("scenes", "objects"), "创作关联"),
            (VisualPrevisScene, ("document",), "场景预演"),
        ):
            for row in await self.session.scalars(
                select(model)
                .where(model.project_id.in_(titles))
                .execution_options(populate_existing=True)
            ):
                for field in fields:
                    value = {field: getattr(row, field)}
                    for identity, location in reference_locations(value):
                        if identity in uses:
                            uses[identity].append(
                                CardUse(
                                    project_id=row.project_id,
                                    project_title=titles[row.project_id],
                                    location=f"{name}{' · ' + row.title if getattr(row, 'title', None) else ''} · {location}",
                                )
                            )
        tasks = list(
            await self.session.scalars(
                select(VisualGenerationTask)
                .where(VisualGenerationTask.owner_user_id == self.owner)
                .execution_options(populate_existing=True)
            )
        )
        task_map = {row.id: row for row in tasks}
        blockers = await project_blockers(
            self.session,
            self.owner,
            {use.project_id for entries in uses.values() for use in entries},
            ignore_reference_ids,
        )
        unlink_changes = (
            await collect_unlinks(self.session, self.owner, set(ids)) if force_unlink else []
        )
        selected = set(ids)
        related = set(selected)
        while True:
            expanded = (
                related
                | {
                    row.data.get("parent_id")
                    for row in rows
                    if row.id in related and row.data.get("parent_id") in known
                }
                | {row.id for row in rows if row.data.get("parent_id") in related}
            )
            if expanded == related:
                break
            related = expanded
        items = []
        assets = set()
        for row in rows:
            if row.id not in related:
                continue
            card = card_out(row)
            running = any(
                identity in task_map and task_map[identity].status in ACTIVE_TASK_STATUSES
                for identity in card.candidate_task_ids
            )
            project_reason = next(
                (blockers[use.project_id] for use in uses[row.id] if use.project_id in blockers), ""
            )
            can_force = bool(card.archived and uses[row.id] and not running and not project_reason)
            reason = (
                "请先归档卡片"
                if not card.archived
                else "候选图任务尚未结束，请先等待或取消任务"
                if running
                else project_reason
                if project_reason and uses[row.id]
                else "仍被项目使用，请先解除引用"
                if uses[row.id] and not force_unlink
                else ""
            )
            items.append(
                ManagedCard(
                    card=card,
                    in_scope=row.id in selected,
                    uses=uses[row.id],
                    blocked_reason=reason,
                    can_force_unlink=can_force,
                )
            )
            if row.id in selected:
                assets |= media_ids(row.data) | set(row.media_projects)
                assets |= {
                    task_map[key].result_asset_id
                    for key in card.candidate_task_ids
                    if key in task_map and task_map[key].result_asset_id
                }
        facts = [[row.id, row.revision, row.data, row.media_projects] for row in rows]
        token = digest(
            [
                sorted(ids),
                facts,
                [item.model_dump(mode="json") for item in items],
                [[row.id, row.status, row.result_asset_id] for row in tasks],
                force_unlink,
                [[change.summary(), change.before] for change in unlink_changes],
            ]
        )
        return token, items, rows, assets

    async def asset_action(self, action, files):
        if not files:
            return []
        request = self.request
        peer = request.app.state.capabilities
        result = []
        entries = list(sorted(files.items()))
        for offset in range(0, len(entries), 500):
            body = CleanupAssetQuery(action=action, files=dict(entries[offset : offset + 500]))
            path = f"{PREFIX}/{body.digest}"
            grant = RequestGrant(
                "visual",
                "visual.card-cleanup",
                request.method,
                request.url.path,
                "assets",
                "POST",
                path,
            )
            try:
                token = await peer.authorize_request(request.state.service_assertion, grant)
                response = await peer.client.post(
                    "http://assets:8080" + path, headers={HEADER: token}, json=body.model_dump()
                )
                response.raise_for_status()
                result.extend(CleanupAssets.model_validate(response.json()).items)
            except (CapabilityDenied, CapabilityUnavailable, httpx.HTTPError, ValueError) as exc:
                raise ProjectResourceError(
                    "文件清理服务暂不可用，可保留原请求重试", "visual_card_cleanup_unavailable", 503
                ) from exc
        return result

    async def frozen_media(self):
        # Audit all persisted Visual inputs, including legacy documents that may
        # predate Assets pins. This uses the same columns protected by the fences.
        frozen = set((await material_usage(self.session, self.owner)).frozen_asset_ids)
        projects = select(VisualWorkshopProject.id).where(
            VisualWorkshopProject.owner_user_id == self.owner
        )
        from fpl_visual.workshop.outputs.models import VisualNodeOutput
        from fpl_visual.workshop.storage.models import VisualGenerationBatch

        for model, fields in (
            (VisualCanvasDocument, ("nodes",)),
            (VisualScript, ("episodes",)),
            (VisualPrevisScene, ("document",)),
            (VisualStoryboard, ("shots",)),
            (VisualCreationLinks, ("scenes", "objects")),
            (VisualGenerationTask, ("request_payload", "input_revision", "result_asset_id")),
            (VisualGenerationBatch, ("source_items", "result_asset_id")),
            (
                VisualNodeOutput,
                ("asset_id", "inspection_asset_id", "input_snapshot", "input_revision"),
            ),
        ):
            for row in await self.session.scalars(
                select(model)
                .where(model.project_id.in_(projects))
                .execution_options(populate_existing=True)
            ):
                for field in fields:
                    frozen |= strings(getattr(row, field))
        return frozen

    async def preview(self, body):
        token, items, rows, assets = await self.snapshot(body.card_ids, body.force_unlink)
        # End the read transaction before inspecting another service.
        remaining = (
            set().union(
                *(
                    media_ids(row.data) | set(row.media_projects)
                    for row in rows
                    if row.id not in body.card_ids
                )
            )
            if rows
            else set()
        )
        changes = (
            await collect_unlinks(self.session, self.owner, set(body.card_ids))
            if body.force_unlink
            else []
        )
        frozen = await self.frozen_media()
        await self.session.rollback()
        error = ""
        try:
            files = await self.asset_action("inspect", {identity: -1 for identity in assets})
        except ProjectResourceError as exc:
            files, error = [], str(exc)
        for item in files:
            if item.id in remaining:
                item.status, item.reason = "skipped", "其他卡片仍在使用（含父卡参考图）"
            elif item.id in frozen:
                item.status, item.reason = "skipped", "项目、任务或历史记录仍在使用"
        return CardDeletionImpact(
            confirmation=token,
            cards=items,
            files=files,
            files_error=error,
            detached_documents=[change.summary() for change in changes],
        )

    async def delete(self, body):
        payload = body.model_dump(mode="json")
        if not body.force_unlink:
            payload.pop("force_unlink")  # Preserve receipts created before this option existed.
        fingerprint = digest(payload)
        existing = await self.session.get(
            VisualCardCleanup, (self.owner, body.request_id), populate_existing=True
        )
        if existing:
            if existing.fingerprint != fingerprint:
                raise fail("同一请求标识不能用于不同删除操作")
            return await self.status(body.request_id)
        await self.session.rollback()
        metadata = {}
        if body.delete_files:
            # Labels are read from Assets, never supplied by the browser. A failed
            # inspection still permits deleting cards with a durable pending job.
            try:
                metadata = {
                    item.id: item
                    for item in await self.asset_action("inspect", body.file_revisions)
                }
            except ProjectResourceError:
                pass
        prepared = []
        if body.force_unlink:
            token, items, _, _ = await self.snapshot(body.preview_card_ids, True)
            if token != body.confirmation or not set(body.card_ids) <= set(body.preview_card_ids):
                raise fail()
            for item in items:
                if item.card.id in body.card_ids and item.blocked_reason:
                    raise fail(f"{item.card.title}：{item.blocked_reason}")
            changes = await collect_unlinks(self.session, self.owner, set(body.card_ids))
            await self.session.rollback()
            prepared = await self.prepare_unlinks(changes)
        try:
            await self.session.execute(text("BEGIN IMMEDIATE"))
            previous = await self.session.get(VisualCardCleanup, (self.owner, body.request_id))
            if previous:
                if previous.fingerprint != fingerprint:
                    raise fail("同一请求标识不能用于不同删除操作")
                await self.session.rollback()
                await self.abort_unlinks(prepared)
                return await self.status(body.request_id)
            token, items, rows, preview_assets = await self.snapshot(
                body.preview_card_ids,
                body.force_unlink,
                [entry[0].request_id for entry in prepared],
            )
            if not set(body.card_ids) <= set(body.preview_card_ids):
                raise fail("只能删除本次预览中的卡片")
            if token != body.confirmation:
                raise fail()
            selected = set(body.card_ids)
            for item in items:
                if item.card.id in selected and item.blocked_reason:
                    raise fail(f"{item.card.title}：{item.blocked_reason}")
            values, media = reparent_cards(
                rows, selected, body.main_card_replacements, fail, {item.card.id for item in items}
            )
            _, _, _, assets = await self.snapshot(body.card_ids)
            if set(body.file_revisions) - preview_assets:
                raise fail("文件不属于本次删除的卡片")
            detached = []
            if body.force_unlink:
                changes = await collect_unlinks(self.session, self.owner, selected)
                await apply_unlinks(self.session, changes)
                detached = [change.summary() for change in changes]
                for entry, _project, revision in prepared:
                    await self.request.app.state.reference_mutations.record(
                        self.session, entry, resource_revision=revision
                    )
            frozen = await self.frozen_media()
            remaining = {identity for scopes in media.values() for identity in scopes}
            for value in values.values():
                remaining |= media_ids(value)
            changed = []
            for row in rows:
                if row.id in selected:
                    await self.session.delete(row)
                elif row.data != values[row.id] or row.media_projects != media[row.id]:
                    row.data, row.media_projects = values[row.id], media[row.id]
                    row.revision += 1
                    changed.append(card_out(row).model_dump(mode="json"))
            await self.session.flush()
            self.session.add(
                VisualCardCleanup(
                    owner_user_id=self.owner,
                    request_id=body.request_id,
                    fingerprint=fingerprint,
                    deleted_card_ids=body.card_ids,
                    changed_cards=changed,
                    detached_documents=detached,
                    reference_request_ids=[entry[0].request_id for entry in prepared],
                )
            )
            if body.delete_files:
                for identity in sorted(assets):
                    reason = (
                        "其他卡片仍在使用"
                        if identity in remaining
                        else "项目、任务或历史记录仍在使用"
                        if identity in frozen
                        else "文件未完成预览，请在素材库中核对"
                        if identity not in body.file_revisions
                        else ""
                    )
                    self.session.add(
                        VisualCardCleanupFile(
                            owner_user_id=self.owner,
                            request_id=body.request_id,
                            asset_id=identity,
                            revision=body.file_revisions.get(identity, -1),
                            status="skipped" if reason else "pending",
                            data={
                                **(
                                    metadata[identity].model_dump(
                                        exclude={"id", "revision", "status", "reason"}
                                    )
                                    if identity in metadata
                                    else {}
                                ),
                                "reason": reason,
                            },
                        )
                    )
            await self.session.commit()
        except BaseException:
            await self.session.rollback()
            await self.abort_unlinks(prepared)
            raise
        # The durable reservation is committed before any file request is sent.
        # No network call holds a Visual write transaction.
        if body.delete_files or prepared:
            await self.retry(body.request_id)
        return await self.status(body.request_id)

    async def abort_unlinks(self, prepared):
        await self.session.rollback()
        for entry, _project, _revision in prepared:
            await self.request.app.state.reference_mutations.abort_after_rollback(
                self.session, entry
            )

    async def prepare_unlinks(self, changes):
        from fpl_visual.workshop.canvas_asset_values import existing_assets
        from fpl_visual.workshop.canvas_writes import CanvasWrites
        from fpl_visual.workshop.reference_backlog import pending_outcomes

        state = self.request.app.state
        prepared = []
        try:
            for change in changes:
                if change.model is not VisualCanvasDocument:
                    continue
                for identity in await pending_outcomes(self.session, change.project_id):
                    await state.reference_delivery.deliver(self.owner, identity)
                nodes = change.after["nodes"] or []
                writes = CanvasWrites(
                    self.session,
                    self.owner,
                    state.reference_mutations,
                    self.request.state.service_assertion,
                )
                assets = existing_assets(nodes) | await writes.history_assets(
                    change.project_id, [node["id"] for node in nodes]
                )
                # The shared Canvas helper excludes card-derived images. Keep
                # every surviving design reference, including inactive versions.
                from fpl_visual.workshop.input_versions import reference_versions

                assets |= {
                    ref["asset_id"]
                    for node in nodes
                    for refs in reference_versions(node.get("generation_draft") or {})
                    for ref in refs.get("design_references", [])
                    if ref.get("asset_id")
                }
                await self.session.rollback()
                if len(assets) > 10000:
                    raise ProjectResourceError(
                        "项目引用素材超过清理容量，请先分批整理", "visual_card_unlink_limit", 422
                    )
                request = PrepareReferenceChange(
                    request_id=uuid4().hex,
                    resource_kind="canvas",
                    resource_id=change.project_id,
                    expected_resource_revision=change.revision,
                    asset_ids=sorted(assets),
                    metadata_asset_ids=[],
                    carried_asset_ids=sorted(assets),
                )
                try:
                    entry = await state.reference_mutations.prepare(
                        owner=self.owner,
                        assertion=self.request.state.service_assertion,
                        source_method="POST",
                        source_path=self.request.url.path,
                        change=request,
                    )
                except (CapabilityDenied, CapabilityUnavailable):
                    await state.reference_mutations.abandon_preparation(
                        self.session, self.owner, request
                    )
                    raise
                prepared.append((entry, change.project_id, change.revision + 1))
        except BaseException as exc:
            await self.abort_unlinks(prepared)
            if isinstance(exc, (CapabilityDenied, CapabilityUnavailable)):
                raise ProjectResourceError(
                    "项目引用同步暂不可用，请保留选择后重试", "visual_card_unlink_unavailable", 503
                ) from exc
            raise
        return prepared

    async def status(self, request_id):
        operation = await self.session.get(
            VisualCardCleanup, (self.owner, request_id), populate_existing=True
        )
        if not operation:
            raise ProjectResourceError("清理记录不存在")
        files = list(
            await self.session.scalars(
                select(VisualCardCleanupFile)
                .where(
                    VisualCardCleanupFile.owner_user_id == self.owner,
                    VisualCardCleanupFile.request_id == request_id,
                )
                .order_by(VisualCardCleanupFile.asset_id)
                .execution_options(populate_existing=True)
            )
        )
        return CardCleanupOut(
            request_id=request_id,
            deleted_card_ids=operation.deleted_card_ids,
            changed_cards=operation.changed_cards,
            detached_documents=operation.detached_documents,
            pending_reference_updates=await self.pending_references(
                operation.reference_request_ids
            ),
            files=[
                CleanupFileOut(
                    id=row.asset_id, revision=row.revision, **row.data, status=row.status
                )
                for row in files
            ],
        )

    async def pending_references(self, ids):
        if not ids:
            return 0
        delivered = set(
            await self.session.scalars(
                select(VisualCanvasReferenceMutation.request_id).where(
                    VisualCanvasReferenceMutation.owner_user_id == self.owner,
                    VisualCanvasReferenceMutation.request_id.in_(ids),
                    VisualCanvasReferenceMutation.state == "delivered",
                )
            )
        )
        return len(set(ids) - delivered)

    async def pending(self):
        operations = list(
            await self.session.scalars(
                select(VisualCardCleanup).where(VisualCardCleanup.owner_user_id == self.owner)
            )
        )
        result = []
        for operation in operations:
            status = await self.status(operation.request_id)
            pending = sum(item.status == "pending" for item in status.files)
            if pending or status.pending_reference_updates:
                result.append(
                    CardCleanupSummary(
                        request_id=operation.request_id,
                        deleted_count=len(operation.deleted_card_ids),
                        pending_files=pending,
                        pending_reference_updates=status.pending_reference_updates,
                    )
                )
        return result

    async def retry(self, request_id):
        # Each Visual database is owned by one process (service_lock). Serialize
        # retries through the outcome commit: a skipped result must never release
        # a fence while another tab is still deleting that file.
        async with self.request.app.state.card_cleanup_lock:
            return await self._retry(request_id)

    async def _retry(self, request_id):
        operation = await self.session.get(VisualCardCleanup, (self.owner, request_id))
        if operation is None:
            raise ProjectResourceError("清理记录不存在")
        identities = list(operation.reference_request_ids)
        await self.session.rollback()
        for identity in identities:
            try:
                await self.request.app.state.reference_delivery.deliver(self.owner, identity)
            except (CapabilityDenied, CapabilityUnavailable):
                return await self.status(request_id)
        status = await self.status(request_id)
        if status.pending_reference_updates:
            return status
        pending = {item.id: item.revision for item in status.files if item.status == "pending"}
        await self.session.rollback()
        try:
            results = await self.asset_action("delete", pending)
        except ProjectResourceError:
            # The card deletion already committed. Report pending, never mask it
            # with an apparent failed delete or invent an acknowledgement.
            return await self.status(request_id)
        await self.session.execute(text("BEGIN IMMEDIATE"))
        try:
            for item in results:
                row = await self.session.get(
                    VisualCardCleanupFile, (self.owner, request_id, item.id), populate_existing=True
                )
                if row and row.status == "pending" and item.status in {"deleted", "skipped"}:
                    row.status = item.status
                    row.data = item.model_dump(exclude={"id", "revision", "status"})
            await self.session.commit()
        except BaseException:
            await self.session.rollback()
            raise
        return await self.status(request_id)


def reference_locations(value, path=""):
    """Recognise reference fields, including legacy name→card maps, not prose UUIDs."""
    single = {"card_id", "design_card_id", "speaker_card_id", "scene_card_id"}
    multiple = {"project_card_ids", "card_ids", "character_card_ids", "prop_card_ids"}
    if isinstance(value, dict):
        for key, item in value.items():
            label = {
                "project_card_ids": "选用卡片",
                "nodes": "画布节点",
                "episodes": "集",
                "scenes": "场景",
                "shots": "镜头",
                "blocks": "段落",
                "card_id": "设定卡",
                "design_card_id": "设定卡",
                "speaker_card_id": "说话角色",
                "scene_card_id": "场景卡",
                "character_card_ids": "角色卡",
                "prop_card_ids": "道具卡",
                "character_bindings": "角色绑定",
                "prop_bindings": "道具绑定",
                "objects": "对象",
                "document": "场景内容",
                "card_ids": "关联卡片",
            }.get(key, "关联内容")
            location = f"{path} / {label}".strip(" /")
            if key in single and isinstance(item, str):
                yield item, location
            elif key in multiple and isinstance(item, list):
                for index, identity in enumerate(item):
                    if isinstance(identity, str):
                        yield identity, f"{location}/{index + 1}"
            elif key in {"character_bindings", "prop_bindings"} and isinstance(item, dict):
                for name, identity in item.items():
                    if isinstance(identity, str):
                        yield identity, f"{location}/{name}"
            else:
                yield from reference_locations(item, location)
    elif isinstance(value, list):
        for index, item in enumerate(value):
            yield from reference_locations(item, f"{path}/{index + 1}")
