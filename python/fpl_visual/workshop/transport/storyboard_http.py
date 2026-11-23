"""Shared authenticated transport for project storyboard documents."""

from fastapi import APIRouter

from fpl_visual.workshop.storyboard.records import SqlStoryboardRecords
from fpl_visual.workshop.storyboard.schemas import StoryboardOut, StoryboardUpdate
from fpl_visual.workshop.storyboard.workflow import Storyboards
from fpl_visual.workshop.transport.project_errors import resolve
from fpl_visual.http_dependencies import OwnerDep, SessionDep

router = APIRouter(prefix="/visual-workshop", tags=["visual-workshop"])


@router.get("/projects/{project_id}/storyboard", response_model=StoryboardOut)
async def get_visual_storyboard(session: SessionDep, owner: OwnerDep, project_id: str):
    return await resolve(Storyboards(SqlStoryboardRecords(session, owner)).get(project_id))


@router.put("/projects/{project_id}/storyboard", response_model=StoryboardOut)
async def put_visual_storyboard(
    session: SessionDep, owner: OwnerDep, project_id: str, body: StoryboardUpdate
):
    return await resolve(Storyboards(SqlStoryboardRecords(session, owner)).save(project_id, body))
