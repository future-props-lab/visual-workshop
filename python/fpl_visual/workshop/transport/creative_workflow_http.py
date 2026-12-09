"""Shared Visual script and design-card transport."""

from functools import partial

from fastapi import APIRouter, HTTPException, Request

from fpl_visual.workshop.card_regroup import CardRegroupIn, regroup_cards
from fpl_visual.workshop.creative_workflow import CreativeWorkflow
from fpl_visual.workshop.reference_images import ReferenceImages
from fpl_visual.workshop.schemas.creative_workflow import (
    CardData,
    CardOut,
    CardUpdate,
    ReferenceImageRegistered,
    ReferenceImageRegistration,
    ScriptOut,
    ScriptUpdate,
)
from fpl_visual.workshop.storage.creative_records import SqlCreativeRecords
from fpl_visual.workshop.storage.reference_images import SqlReferenceImages
from fpl_visual.workshop.transport.creative_asset_scope import creative_asset_inspection
from fpl_visual.workshop.transport.project_errors import resolve
from fpl_visual.http_dependencies import OwnerDep, SessionDep
from fpl_visual.runtime.revisions import RevisionConflictError

router = APIRouter(prefix="/visual-workshop", tags=["visual-workshop"])


@router.post("/projects/{project_id}/reference-images", response_model=ReferenceImageRegistered)
async def register_project_reference_image(
    request: Request,
    session: SessionDep,
    owner: OwnerDep,
    project_id: str,
    body: ReferenceImageRegistration,
):
    try:
        return await resolve(
            ReferenceImages(
                SqlReferenceImages(session, owner, request.app.state.reference_image_guard),
                creative_asset_inspection(request, session, owner),
                partial(request.app.state.reference_image_identity, request, session, owner),
            ).register(project_id, body)
        )
    except RevisionConflictError as exc:
        raise HTTPException(
            409,
            {
                "code": "canvas_revision_conflict",
                "message": "项目已更新，请保留草稿并重新读取",
                "current": exc.snapshot,
            },
        ) from None


@router.get("/projects/{project_id}/script", response_model=ScriptOut)
async def get_visual_script(session: SessionDep, owner: OwnerDep, project_id: str):
    return await resolve(CreativeWorkflow(SqlCreativeRecords(session, owner)).script(project_id))


@router.put("/projects/{project_id}/script", response_model=ScriptOut)
async def put_visual_script(
    session: SessionDep, owner: OwnerDep, project_id: str, body: ScriptUpdate
):
    return await resolve(
        CreativeWorkflow(SqlCreativeRecords(session, owner)).update_script(project_id, body)
    )


@router.get("/projects/{project_id}/asset-cards", response_model=list[CardOut])
async def list_visual_asset_cards(session: SessionDep, owner: OwnerDep, project_id: str):
    return await resolve(CreativeWorkflow(SqlCreativeRecords(session, owner)).cards(project_id))


@router.post("/projects/{project_id}/asset-cards", response_model=CardOut, status_code=201)
async def create_visual_asset_card(
    request: Request, session: SessionDep, owner: OwnerDep, project_id: str, body: CardData
):
    return await resolve(
        CreativeWorkflow(
            SqlCreativeRecords(session, owner), creative_asset_inspection(request, session, owner)
        ).save_card(project_id, body)
    )


@router.get("/projects/{project_id}/asset-cards/{card_id}", response_model=CardOut)
async def get_visual_asset_card(
    session: SessionDep, owner: OwnerDep, project_id: str, card_id: str
):
    return await resolve(
        CreativeWorkflow(SqlCreativeRecords(session, owner)).card(project_id, card_id)
    )


@router.put("/projects/{project_id}/asset-cards/{card_id}", response_model=CardOut)
async def put_visual_asset_card(
    request: Request,
    session: SessionDep,
    owner: OwnerDep,
    project_id: str,
    card_id: str,
    body: CardUpdate,
):
    return await resolve(
        CreativeWorkflow(
            SqlCreativeRecords(session, owner), creative_asset_inspection(request, session, owner)
        ).save_card(project_id, body, card_id)
    )


@router.get("/asset-cards", response_model=list[CardOut])
async def list_account_asset_cards(session: SessionDep, owner: OwnerDep):
    return await resolve(CreativeWorkflow(SqlCreativeRecords(session, owner)).cards())


@router.post("/asset-cards", response_model=CardOut, status_code=201)
async def create_account_asset_card(
    request: Request, session: SessionDep, owner: OwnerDep, body: CardData
):
    return await resolve(
        CreativeWorkflow(
            SqlCreativeRecords(session, owner), creative_asset_inspection(request, session, owner)
        ).save_card(None, body)
    )


@router.post("/asset-cards/regroup", response_model=list[CardOut])
async def regroup_account_asset_cards(session: SessionDep, owner: OwnerDep, body: CardRegroupIn):
    return await resolve(regroup_cards(session, owner, body))


@router.get("/asset-cards/{card_id}", response_model=CardOut)
async def get_account_asset_card(session: SessionDep, owner: OwnerDep, card_id: str):
    return await resolve(CreativeWorkflow(SqlCreativeRecords(session, owner)).card(None, card_id))


@router.put("/asset-cards/{card_id}", response_model=CardOut)
async def put_account_asset_card(
    request: Request, session: SessionDep, owner: OwnerDep, card_id: str, body: CardUpdate
):
    return await resolve(
        CreativeWorkflow(
            SqlCreativeRecords(session, owner), creative_asset_inspection(request, session, owner)
        ).save_card(None, body, card_id)
    )


# Project story definitions are text-only. Card media remains owned by the library.
from fpl_visual.workshop.project_settings import ProjectSettings
from fpl_visual.workshop.schemas.project_settings import (
    ProjectSettingCreate, ProjectSettingUpdate, ProjectSettingOut,
    SettingAssociation, SettingAssociationResult, SettingImpact,
)


@router.get("/projects/{project_id}/settings", response_model=list[ProjectSettingOut])
async def list_project_settings(session: SessionDep, owner: OwnerDep, project_id: str):
    return await resolve(ProjectSettings(session, owner).list(project_id))


@router.post("/projects/{project_id}/settings", response_model=ProjectSettingOut, status_code=201)
async def create_project_setting(session: SessionDep, owner: OwnerDep, project_id: str, body: ProjectSettingCreate):
    return await resolve(ProjectSettings(session, owner).create(project_id, body))


@router.put("/projects/{project_id}/settings/{setting_id}", response_model=ProjectSettingOut)
async def update_project_setting(session: SessionDep, owner: OwnerDep, project_id: str,
                                 setting_id: str, body: ProjectSettingUpdate):
    return await resolve(ProjectSettings(session, owner).update(project_id, setting_id, body))


@router.get("/projects/{project_id}/settings/{setting_id}/impact", response_model=SettingImpact)
async def project_setting_impact(session: SessionDep, owner: OwnerDep, project_id: str,
                                setting_id: str, card_id: str | None = None):
    return await resolve(ProjectSettings(session, owner).impact(project_id, setting_id, card_id))


@router.post("/projects/{project_id}/settings/{setting_id}/association", response_model=SettingAssociationResult)
async def associate_project_setting(session: SessionDep, owner: OwnerDep, project_id: str,
                                    setting_id: str, body: SettingAssociation):
    return await resolve(ProjectSettings(session, owner).associate(project_id, setting_id, body))


@router.get("/asset-cards/{card_id}/settings/impact", response_model=SettingImpact)
async def card_setting_impact(session: SessionDep, owner: OwnerDep, card_id: str):
    return await resolve(ProjectSettings(session, owner).impact(card_id=card_id))
