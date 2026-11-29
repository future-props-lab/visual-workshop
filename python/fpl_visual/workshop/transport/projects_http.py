"""Published project and initial canvas operations for the Visual owner."""

from fastapi import APIRouter, HTTPException, Query, Request
from pydantic import ValidationError

from fpl_visual.media.clients.project_reveal_http import (
    open_verified_project_folder,
    require_local_project_request,
)
from fpl_visual.workshop.canvas_documents import VisualCanvasError
from fpl_visual.workshop.canvas_writes import PREFIX, CanvasWrites
from fpl_visual.workshop.project_deletion import ProjectDeletion
from fpl_visual.workshop.project_deletion_cards import ProjectDeletionCards, ProjectDeletionImpact, ProjectDeletionIn
from fpl_visual.workshop.transport.creative_asset_scope import creative_asset_inspection
from fpl_visual.workshop.projects import Projects
from fpl_visual.workshop.schemas.operations import VisualOperationsIn
from fpl_visual.workshop.schemas.workshop import (
    VisualCanvasDocumentOut,
    VisualCanvasDocumentPutIn,
    VisualWorkshopProjectCreateIn,
    VisualWorkshopProjectListOut,
    VisualWorkshopProjectOut,
    VisualWorkshopProjectPatchIn,
)
from fpl_visual.assembly.asset_references import reference_lifespan
from fpl_visual.contracts.asset_library.project_snapshots import ProjectFolderOpenOut
from fpl_visual.runtime.database.operation_receipts import OperationError
from fpl_visual.http_dependencies import OwnerDep, SessionDep, StudioAuth

router = APIRouter(prefix=PREFIX, tags=["visual-workshop"], lifespan=reference_lifespan)


def canvas_writes(request, session, owner):
    return CanvasWrites(
        session, owner, request.app.state.reference_mutations, request.state.service_assertion
    )


@router.get("", response_model=VisualWorkshopProjectListOut)
async def list_projects(session: SessionDep, owner_user_id: OwnerDep):
    return await Projects(session, owner_user_id).list()


@router.post("", response_model=VisualWorkshopProjectOut)
async def create_project(
    request: Request,
    session: SessionDep,
    owner_user_id: OwnerDep,
    body: VisualWorkshopProjectCreateIn,
):
    return await canvas_writes(request, session, owner_user_id).create_project(body)


@router.get("/{project_id}", response_model=VisualWorkshopProjectOut)
async def get_project(session: SessionDep, owner_user_id: OwnerDep, project_id: str):
    return await Projects(session, owner_user_id).get(project_id)


@router.patch("/{project_id}", response_model=VisualWorkshopProjectOut)
async def patch_project(
    session: SessionDep,
    owner_user_id: OwnerDep,
    project_id: str,
    body: VisualWorkshopProjectPatchIn,
):
    return await Projects(session, owner_user_id).patch(project_id, body)


@router.delete("/{project_id}")
async def delete_project(
    request: Request,
    session: SessionDep,
    owner_user_id: OwnerDep,
    project_id: str,
    expected_revision: int = Query(ge=0),
    body: ProjectDeletionIn | None = None,
) -> dict[str, bool]:
    await ProjectDeletion(request, session, owner_user_id).delete(project_id, expected_revision, body)
    return {"deleted": True}


@router.get("/{project_id}/deletion-impact", response_model=ProjectDeletionImpact)
async def project_deletion_impact(
    request: Request, session: SessionDep, owner_user_id: OwnerDep, project_id: str,
):
    return await ProjectDeletionCards(session, owner_user_id).preview(
        project_id, creative_asset_inspection(request, session, owner_user_id)
    )


@router.get("/{project_id}/canvas", response_model=VisualCanvasDocumentOut)
async def get_canvas(session: SessionDep, owner_user_id: OwnerDep, project_id: str):
    return await Projects(session, owner_user_id).canvas(project_id)


@router.put("/{project_id}/canvas", response_model=VisualCanvasDocumentOut)
async def put_canvas(
    request: Request,
    session: SessionDep,
    owner_user_id: OwnerDep,
    project_id: str,
    body: VisualCanvasDocumentPutIn,
):
    try:
        return await canvas_writes(request, session, owner_user_id).put(project_id, body)
    except VisualCanvasError as exc:
        raise HTTPException(exc.status, {"code": exc.code, "message": str(exc)}) from None


@router.post("/{project_id}/canvas/operations", response_model=VisualCanvasDocumentOut)
async def apply_canvas_operations(
    request: Request,
    project_id: str,
    body: VisualOperationsIn,
    session: SessionDep,
    owner_user_id: OwnerDep,
):
    try:
        return await canvas_writes(request, session, owner_user_id).apply_operations(
            project_id, body
        )
    except (OperationError, VisualCanvasError) as exc:
        raise HTTPException(exc.status, {"code": exc.code, "message": str(exc)}) from None
    except ValidationError as exc:
        raise HTTPException(
            422, {"code": "invalid_operation_result", "errors": exc.errors(include_context=False)}
        ) from None


@router.post("/{project_id}/open-folder", response_model=ProjectFolderOpenOut)
async def reveal_project_folder(
    request: Request, principal: StudioAuth, session: SessionDep, project_id: str
) -> ProjectFolderOpenOut:
    require_local_project_request(request, principal)
    await Projects(session, principal.user_id).row(project_id)
    return await open_verified_project_folder(request, session, "visual-workshop", project_id)
