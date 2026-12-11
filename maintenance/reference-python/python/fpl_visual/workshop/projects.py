"""Visual's own project and canvas rows, separate from file-library storage."""

from fpl_visual.workshop.canvas_values import canvas_out
from fpl_visual.workshop.project_previews import project_previews
from fpl_visual.workshop.project_values import project_out
from fpl_visual.workshop.schemas.workshop import VisualWorkshopProjectListOut
from fpl_visual.workshop.storage.models import VisualCanvasDocument, VisualWorkshopProject
from fpl_visual.runtime.database.project_records import (
    list_owned_projects,
    load_owned_project,
    patch_revisioned_project,
)
from fpl_visual.runtime.project_errors import ProjectResourceError
from fpl_visual.runtime.time import utc_now


class Projects:
    def __init__(self, session, owner):
        self.session, self.owner = session, owner

    async def list(self):
        rows = await list_owned_projects(self.session, VisualWorkshopProject, self.owner)
        previews = await project_previews(self.session, self.owner, [row.id for row in rows])
        return VisualWorkshopProjectListOut(
            items=[
                project_out(row).model_copy(update={"preview": previews.get(row.id)})
                for row in rows
            ]
        )

    async def row(self, project_id):
        return await load_owned_project(
            self.session,
            VisualWorkshopProject,
            project_id,
            self.owner,
            not_found=lambda: ProjectResourceError("项目不存在"),
        )

    async def get(self, project_id):
        return project_out(await self.row(project_id))

    async def create(self, body, *, project_id):
        row = VisualWorkshopProject(
            id=project_id, owner_user_id=self.owner, title=body.title, kind=body.kind
        )
        self.session.add(row)
        await self.session.flush()
        self.session.add(VisualCanvasDocument(project_id=row.id))
        return project_out(row)

    async def patch(self, project_id, body):
        await self.row(project_id)
        await patch_revisioned_project(
            self.session,
            VisualWorkshopProject,
            project_id,
            self.owner,
            expected_revision=body.expected_revision,
            values={
                **body.model_dump(exclude={"expected_revision"}, exclude_none=True),
                "revision": body.expected_revision + 1,
                "updated_at": utc_now(),
            },
            load_current=lambda: self.get(project_id),
        )
        result = await self.get(project_id)
        await self.session.commit()
        return result

    async def canvas_row(self, project_id):
        await self.row(project_id)
        canvas = await self.session.get(VisualCanvasDocument, project_id)
        if canvas is None:
            raise ProjectResourceError("项目画布不存在", "canvas_not_found")
        return canvas

    async def canvas(self, project_id):
        return canvas_out(await self.canvas_row(project_id))
