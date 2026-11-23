"""Delete project-owned folders and originals after the Visual source commits."""

from sqlalchemy import delete, or_, select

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


async def prepare(session, projection):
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


async def commit(session, projection):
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
