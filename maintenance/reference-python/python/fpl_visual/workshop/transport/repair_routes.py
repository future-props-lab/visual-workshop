"""Apply an owned Visual repair without changing its retained asset set."""

from fastapi import APIRouter, HTTPException

from fpl_visual.workshop.acceptance.http_errors import errors
from fpl_visual.workshop.acceptance.schemas import (
    AcceptanceRepairOut,
    AcceptanceRepairWriteIn,
)
from fpl_visual.workshop.canvas_documents import VisualCanvasError
from fpl_visual.workshop.canvas_writes import PREFIX
from fpl_visual.workshop.review.repair_prompts import write_repair
from fpl_visual.http_dependencies import OwnerDep, SessionDep

router = APIRouter(prefix=PREFIX, tags=["visual-workshop"])


@router.put("/{project_id}/acceptance/repair-drafts/{draft_id}", response_model=AcceptanceRepairOut)
async def save_acceptance_repair(
    project_id: str,
    draft_id: str,
    body: AcceptanceRepairWriteIn,
    session: SessionDep,
    owner_user_id: OwnerDep,
):
    with errors():
        try:
            return await write_repair(session, owner_user_id, project_id, draft_id, body)
        except VisualCanvasError as exc:
            raise HTTPException(exc.status, {"code": exc.code, "message": str(exc)}) from None
