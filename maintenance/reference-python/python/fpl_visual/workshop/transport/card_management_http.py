"""Published card-only management operations."""

from fastapi import APIRouter, Request

from fpl_visual.http_dependencies import OwnerDep, SessionDep
from fpl_visual.workshop.card_management import (
    CardArchiveIn,
    CardCleanupOut,
    CardCleanupSummary,
    CardDeletionImpact,
    CardDeletionIn,
    CardManagement,
    CardSelection,
)
from fpl_visual.workshop.schemas.creative_workflow import CardOut, Identifier
from fpl_visual.workshop.transport.project_errors import resolve

router = APIRouter(prefix="/visual-workshop/asset-cards", tags=["visual-workshop"])


@router.post("/archive", response_model=list[CardOut])
async def archive_asset_cards(session: SessionDep, owner: OwnerDep, body: CardArchiveIn):
    return await resolve(CardManagement(session, owner).archive(body))


@router.post("/deletion-impact", response_model=CardDeletionImpact)
async def preview_asset_card_deletion(
    request: Request, session: SessionDep, owner: OwnerDep, body: CardSelection
):
    return await resolve(CardManagement(session, owner, request).preview(body))


@router.post("/deletions", response_model=CardCleanupOut)
async def delete_asset_cards(
    request: Request, session: SessionDep, owner: OwnerDep, body: CardDeletionIn
):
    return await resolve(CardManagement(session, owner, request).delete(body))


@router.get("/cleanups", response_model=list[CardCleanupSummary])
async def list_asset_card_cleanups(session: SessionDep, owner: OwnerDep):
    return await resolve(CardManagement(session, owner).pending())


@router.get("/cleanups/{request_id}", response_model=CardCleanupOut)
async def get_asset_card_cleanup(session: SessionDep, owner: OwnerDep, request_id: Identifier):
    return await resolve(CardManagement(session, owner).status(request_id))


@router.post("/cleanups/{request_id}/retry", response_model=CardCleanupOut)
async def retry_asset_card_cleanup(
    request: Request, session: SessionDep, owner: OwnerDep, request_id: Identifier
):
    return await resolve(CardManagement(session, owner, request).retry(request_id))
