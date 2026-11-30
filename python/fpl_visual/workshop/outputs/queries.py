"""Read Visual-owned node output history after verifying the project and node."""

from sqlalchemy import exists, func, literal, or_, select
from sqlalchemy.ext.asyncio import AsyncSession

from fpl_visual.workshop.outputs.models import VisualNodeOutput
from fpl_visual.workshop.outputs.input_revision import hydrate_output_inputs
from fpl_visual.workshop.outputs.input_revision import legacy_input
from fpl_visual.workshop.outputs.schemas import VisualNodeOutputListOut, VisualNodeOutputOut
from fpl_visual.workshop.storage.models import VisualCanvasDocument, VisualWorkshopProject
from fpl_visual.workshop.storage.models import VisualGenerationTask
from fpl_visual.workshop.outputs.schemas import VisualOutputInputCandidatesOut, VisualOutputInputCandidate
from fpl_visual.runtime.time import iso_utc


class OutputError(Exception):
    def __init__(self, message: str, *, code: str = "invalid_output", status: int = 422):
        super().__init__(message)
        self.code, self.status = code, status


def output_out(row: VisualNodeOutput, input_revision=None) -> VisualNodeOutputOut:
    return VisualNodeOutputOut(
        id=row.id,
        node_id=row.node_id,
        version=row.version,
        kind=row.kind,
        asset_id=row.asset_id,
        inspection_asset_id=row.inspection_asset_id,
        text=row.text,
        source=row.source,
        generation_task_id=row.generation_task_id,
        input_snapshot=row.input_snapshot or [],
        input_revision=input_revision or row.input_revision,
        is_final=row.is_final,
        created_at=iso_utc(row.created_at),
    )


class OutputQueries:
    def __init__(self, session: AsyncSession, owner_user_id: str):
        self.session, self.owner_user_id = session, owner_user_id

    async def document(self, project_id: str, node_id: str):
        project = await self.session.scalar(
            select(VisualWorkshopProject).where(
                VisualWorkshopProject.id == project_id,
                VisualWorkshopProject.owner_user_id == self.owner_user_id,
            )
        )
        canvas = await self.session.get(VisualCanvasDocument, project_id) if project else None
        node = next((n for n in canvas.nodes if n["id"] == node_id), None) if canvas else None
        if node is None:
            raise OutputError("节点不存在", code="not_found", status=404)
        return canvas, node

    async def list(self, project_id: str, node_id: str, page: int, page_size: int):
        await self.document(project_id, node_id)
        scope = (VisualNodeOutput.project_id == project_id, VisualNodeOutput.node_id == node_id)
        total = await self.session.scalar(
            select(func.count()).select_from(VisualNodeOutput).where(*scope)
        )
        rows = await self.session.scalars(
            select(VisualNodeOutput)
            .where(*scope)
            .order_by(VisualNodeOutput.version.desc())
            .offset((page - 1) * page_size)
            .limit(page_size)
        )
        rows = list(rows)
        inputs = await hydrate_output_inputs(self.session, rows)
        return VisualNodeOutputListOut(items=[output_out(row, inputs[row.id]) for row in rows], total=total or 0)

    async def get(self, project_id: str, node_id: str, output_id: str):
        await self.document(project_id, node_id)
        row = await self.session.scalar(
            select(VisualNodeOutput).where(
                VisualNodeOutput.project_id == project_id,
                VisualNodeOutput.node_id == node_id,
                VisualNodeOutput.id == output_id,
            )
        )
        if not row:
            raise OutputError("输出版本不存在", code="not_found", status=404)
        inputs = await hydrate_output_inputs(self.session, [row])
        return output_out(row, inputs[row.id])

    async def input_candidates(self, project_id, node_id, output_id):
        canvas, node = await self.document(project_id, node_id)
        output = await self.get(project_id, node_id, output_id)
        tasks = await self.session.scalars(self.input_tasks(project_id, node, output.asset_id).order_by(
            VisualGenerationTask.created_at.desc()).limit(100))
        nodes = {item["id"]: item for item in canvas.nodes}
        items = []
        for task in tasks:
            revision = legacy_input(task, nodes.get(task.canvas_node_id))
            if revision and revision["status"] in {"complete", "recovered"}:
                items.append(VisualOutputInputCandidate(generation_task_id=task.id,
                    created_at=iso_utc(task.created_at), input_revision=revision))
        return VisualOutputInputCandidatesOut(items=items)

    def input_tasks(self, project_id, node, asset_id):
        # Imported copies can recover the original task only when its generated
        # output proves that the exact same asset was reused within this project.
        copied_result = exists().where(
            VisualNodeOutput.project_id == project_id,
            VisualNodeOutput.node_id == VisualGenerationTask.canvas_node_id,
            VisualNodeOutput.generation_task_id == VisualGenerationTask.id,
            VisualNodeOutput.kind == node["kind"],
            VisualNodeOutput.source == "generated",
            VisualNodeOutput.asset_id == asset_id,
        ) if asset_id else literal(False)
        return select(VisualGenerationTask).where(
            VisualGenerationTask.project_id == project_id,
            VisualGenerationTask.owner_user_id == self.owner_user_id,
            or_(VisualGenerationTask.canvas_node_id == node["id"], copied_result),
            VisualGenerationTask.generation_kind == node["kind"],
        )
