"""Delete project-owned folders and originals after the Visual source commits."""

import hashlib
from types import SimpleNamespace

from sqlalchemy import delete, or_, select

from fpl_visual.media.content_cleanup import copy_original
from fpl_visual.media.content_fingerprints import content_key, measure
from fpl_visual.media.deletions import RemovedAsset, schedule
from fpl_visual.media.storage.file_paths import AssetStorage
from fpl_visual.runtime.ids import new_id
from fpl_visual.runtime.tasks.blocking_io import run_blocking_io

from fpl_visual.media.scoped_project_files import remove_files
from fpl_visual.media.storage.models import VisualAsset, VisualAssetFolder
from fpl_visual.media.storage.service_models import (
    AssetReferencePin,
    AssetReferenceSet,
    PreparedAssetPin,
    ReferenceIntent,
    VisualProjectFileLink,
)
from fpl_visual.contracts.asset_library.errors import AssetError


def project_children(projection):
    return select(AssetReferenceSet.id).where(
        AssetReferenceSet.owner_user_id == projection.owner_user_id,
        AssetReferenceSet.service_id == "visual",
        AssetReferenceSet.resource_kind == "acceptance",
        or_(
            AssetReferenceSet.resource_id == projection.resource_id,
            AssetReferenceSet.scope_project_id == projection.resource_id,
        ),
        AssetReferenceSet.deleted.is_(False),
    )


async def prepare(session, projection, retained=()):
    children = project_children(projection)
    if (
        await session.scalar(
            select(ReferenceIntent.id)
            .where(
                ReferenceIntent.reference_set_id.in_(children),
                ReferenceIntent.state == "prepared",
            )
            .limit(1)
        )
        is not None
    ):
        raise AssetError("项目验收引用尚未结算", code="project_references_pending", status=409)
    originals = select(VisualAsset.id).where(
        VisualAsset.owner_user_id == projection.owner_user_id,
        VisualAsset.project_id == projection.resource_id,
        VisualAsset.id.not_in(retained),
    )
    uses = (
        select(AssetReferencePin.asset_id).where(
            AssetReferencePin.asset_id.in_(originals),
            AssetReferencePin.reference_set_id != projection.id,
            AssetReferencePin.reference_set_id.not_in(children),
        ),
        select(PreparedAssetPin.asset_id).where(PreparedAssetPin.asset_id.in_(originals)),
        select(VisualProjectFileLink.asset_id).where(
            VisualProjectFileLink.asset_id.in_(originals),
            VisualProjectFileLink.project_id != projection.resource_id,
        ),
    )
    for use in uses:
        if await session.scalar(use.limit(1)) is not None:
            raise AssetError("项目原件仍被其他业务引用", code="asset_in_use", status=409)


async def prepare_kept(session, projection, identities, settings, request_id):
    if settings is None:
        raise AssetError("原件保留服务未配置", code="retention_unavailable", status=503)
    rows = list(await session.scalars(select(VisualAsset).where(
        VisualAsset.owner_user_id == projection.owner_user_id,
        VisualAsset.project_id == projection.resource_id, VisualAsset.id.in_(identities))))
    if {row.id for row in rows} != set(identities):
        raise AssetError("部分保留原件已变化或不存在", code="retained_asset_changed", status=409)
    storage, manifest = AssetStorage(settings), []
    try:
        for row in rows:
            source = storage.path_for(row)
            root = settings.account_path(projection.owner_user_id).resolve()
            if source.is_symlink() or not source.resolve().is_relative_to(root):
                raise OSError("invalid original path")
            _, digest = await run_blocking_io(measure, source, row.byte_size)
            key = hashlib.sha256(f"retain:{projection.owner_user_id}:{request_id}:{row.id}".encode()).hexdigest()
            temporary, target = storage.prepare_write(key, visual_project_id=None,
                galgame_project_id=None, owner_user_id=projection.owner_user_id)
            if target.is_symlink() or not target.resolve().is_relative_to(root):
                raise OSError("invalid retained path")
            manifest.append({"id": row.id, "revision": row.revision, "storage_key": key,
                "byte_size": row.byte_size, "sha256": digest,
                "previous": {field: getattr(row, field) for field in RemovedAsset.__dataclass_fields__}})
            await run_blocking_io(copy_original, source, temporary, target, row.byte_size,
                content_key(row.owner_user_id, row.media_kind, row.byte_size, digest),
                row.owner_user_id, row.media_kind)
        return manifest
    except (OSError, ValueError) as exc:
        # Only our deterministic reserved copies; originals remain untouched.
        for item in manifest:
            storage.target_path(item["storage_key"], visual_project_id=None,
                galgame_project_id=None, owner_user_id=projection.owner_user_id).unlink(missing_ok=True)
        raise AssetError("原件转存未完成，请重试", code="retained_asset_copy_failed", status=503) from exc


def staged_asset(item):
    return SimpleNamespace(id=new_id(), **{**item["previous"], "project_id": None,
        "storage_version": 2, "storage_key": item["storage_key"]})


async def abort_kept(session, intent):
    schedule(session, [staged_asset(item) for item in intent.prepared_result.get("visual_retained_files", [])])


async def commit(session, projection, intent=None, settings=None):
    for item in intent.prepared_result.get("visual_retained_files", []) if intent else []:
        row = await session.get(VisualAsset, item["id"])
        if (row is None or row.owner_user_id != projection.owner_user_id
                or row.project_id != projection.resource_id or row.revision != item["revision"]):
            raise AssetError("保留原件状态不一致", code="retained_asset_changed", status=409)
        try:
            _, digest = await run_blocking_io(measure, AssetStorage(settings).path_for(staged_asset(item)), item["byte_size"])
            if digest != item["sha256"]:
                raise OSError("retained original changed")
        except (OSError, ValueError) as exc:
            raise AssetError("保留原件尚未确认", code="retained_asset_copy_failed", status=503) from exc
        schedule(session, [SimpleNamespace(id=new_id(), **item["previous"])])
        row.project_id, row.folder_id = None, None
        row.storage_key, row.storage_version = item["storage_key"], 2
        row.revision += 1
    await session.flush()
    for child in await session.scalars(
        select(AssetReferenceSet).where(AssetReferenceSet.id.in_(project_children(projection)))
    ):
        await session.execute(
            delete(AssetReferencePin).where(AssetReferencePin.reference_set_id == child.id)
        )
        child.deleted = True
        child.revision += 1
        child.resource_revision += 1
    await session.execute(
        delete(VisualProjectFileLink).where(
            VisualProjectFileLink.owner_user_id == projection.owner_user_id,
            VisualProjectFileLink.project_id == projection.resource_id,
        )
    )
    await remove_files(session, "visual", projection.resource_id)
    await session.execute(
        delete(VisualAssetFolder).where(
            VisualAssetFolder.owner_user_id == projection.owner_user_id,
            VisualAssetFolder.project_id == projection.resource_id,
        )
    )
