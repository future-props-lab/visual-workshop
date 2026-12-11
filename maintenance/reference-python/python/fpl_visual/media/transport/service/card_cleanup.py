"""Assets owns file revision checks, shared-reference protection and byte cleanup."""

import jwt
from fastapi import APIRouter, HTTPException, Request
from sqlalchemy import select, text

from fpl_visual.card_cleanup_protocol import PREFIX, CleanupAsset, CleanupAssetQuery, CleanupAssets
from fpl_visual.contracts.asset_library.errors import AssetError
from fpl_visual.contracts.identity.claims import HEADER, verify_context
from fpl_visual.contracts.identity.permissions import effective_permissions
from fpl_visual.media.deletions import schedule
from fpl_visual.media.references.references import protect_references
from fpl_visual.media.storage.models import VisualAsset

router = APIRouter(include_in_schema=False)


@router.post(PREFIX + "/{digest}", response_model=CleanupAssets)
async def cleanup_assets(request: Request, digest: str, body: CleanupAssetQuery):
    if digest != body.digest or "cookie" in request.headers or "origin" in request.headers:
        raise HTTPException(403, "card_cleanup_grant_required")
    state = request.app.state
    token = request.headers.get(HEADER, "")
    try:
        actor = verify_context(
            token,
            service="assets",
            method="POST",
            path=request.url.path,
            public_key=state.identity_public_key,
        )
    except (jwt.InvalidTokenError, ValueError, TypeError):
        raise HTTPException(401, "card_cleanup_grant_required") from None
    if actor.purpose != "studio" or "content.write" not in effective_permissions(
        actor.platform_role, frozenset(actor.scopes)
    ):
        raise HTTPException(403, "card_cleanup_forbidden")
    if (
        await state.identity.status(assertion=token, method="POST", path=request.url.path)
        is not True
    ):
        raise HTTPException(503, "card_cleanup_authority_unavailable")
    result = []
    async with state.database.sessions(info={"owner_user_id": actor.user_id}) as session:
        await session.execute(text("BEGIN IMMEDIATE"))
        for identity, expected in sorted(body.files.items()):
            row = await session.scalar(
                select(VisualAsset).where(
                    VisualAsset.id == identity, VisualAsset.owner_user_id == actor.user_id
                )
            )
            if row is None:
                result.append(CleanupAsset(id=identity, status="deleted", reason="文件已不存在"))
                continue
            item = CleanupAsset(
                id=identity,
                title=row.display_name,
                revision=row.revision,
                byte_size=row.byte_size,
                media_kind=row.media_kind,
                status="ready",
            )
            if (
                row.galgame_project_id
                or row.video_editor_project_id
                or row.motion_compositor_project_id
            ):
                item.status, item.reason = "skipped", "文件归其他工坊管理"
            elif expected >= 0 and row.revision != expected:
                item.status, item.reason = "skipped", "文件版本已变化"
            else:
                try:
                    await protect_references(session, [identity])
                except AssetError as exc:
                    if exc.code != "asset_in_use":
                        raise
                    item.status, item.reason = "skipped", str(exc)
            if body.action == "delete" and item.status == "ready":
                schedule(session, [row])
                await session.delete(row)
                item.status = "deleted"
            result.append(item)
        await session.commit()
    return CleanupAssets(items=result)
