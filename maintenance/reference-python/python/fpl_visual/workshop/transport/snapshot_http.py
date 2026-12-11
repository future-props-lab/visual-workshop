"""The published Visual portable snapshot export."""

from typing import Annotated

from fastapi import APIRouter, File, HTTPException, Request, UploadFile
from fastapi.responses import FileResponse
from starlette.background import BackgroundTask

from fpl_visual.contracts.visual_workshop.visual_paths import SOURCE
from fpl_visual.http_dependencies import OwnerDep, SessionDep
from fpl_visual.runtime.files.project_archives import ProjectSnapshotError
from fpl_visual.runtime.http.capability_client import CapabilityDenied, CapabilityUnavailable
from fpl_visual.workshop.project_copies import copy_project
from fpl_visual.workshop.schemas.workshop import (
    VisualProjectCopyIn,
    VisualProjectCopyOut,
    VisualProjectSnapshotImportOut,
)
from fpl_visual.workshop.snapshots.snapshot_exports import SnapshotExports

router = APIRouter(prefix=SOURCE, tags=["visual-workshop"])


@router.post("/{project_id}/copies", response_model=VisualProjectCopyOut)
async def duplicate_project(
    request: Request, session: SessionDep, owner_user_id: OwnerDep,
    project_id: str, body: VisualProjectCopyIn,
) -> VisualProjectCopyOut:
    try:
        return await copy_project(request, session, owner_user_id, project_id, str(body.request_id))
    except ProjectSnapshotError as exc:
        raise HTTPException(exc.status, {"code": exc.code, "message": str(exc)}) from None
    except (CapabilityDenied, CapabilityUnavailable):
        raise HTTPException(503, {"code": "copy_pending", "message": "项目复制正在恢复，请重试。"}) from None
    except OSError as exc:
        import errno
        if exc.errno == errno.ENOSPC:
            raise HTTPException(507, {"code": "copy_disk_full", "message": "磁盘空间不足，无法复制项目。"}) from None
        raise HTTPException(503, {"code": "copy_storage_unavailable", "message": "项目复制存储暂不可用，请重试。"}) from None


@router.get(
    "/{project_id}/snapshot",
    response_class=FileResponse,
    responses={200: {"content": {"application/zip": {}}}},
)
async def export_project_snapshot(
    request: Request, session: SessionDep, owner_user_id: OwnerDep, project_id: str
) -> FileResponse:
    try:
        result = await SnapshotExports(request, session, owner_user_id).export(project_id)
    except ProjectSnapshotError as exc:
        raise HTTPException(exc.status, {"code": exc.code, "message": str(exc)}) from None
    return FileResponse(
        result.path,
        media_type="application/zip",
        filename=result.filename,
        headers={"Cache-Control": "private, no-store"},
        background=BackgroundTask(result.path.unlink, missing_ok=True),
    )


@router.post("/snapshot-imports", response_model=VisualProjectSnapshotImportOut)
async def import_project_snapshot(
    session: SessionDep,
    owner_user_id: OwnerDep,
    file: Annotated[UploadFile, File()],
    request: Request,
) -> VisualProjectSnapshotImportOut:
    imports = request.app.state.snapshot_imports
    if imports is None:
        await file.close()
        raise HTTPException(503, "visual_archive_authorization_unavailable")
    try:
        return await imports.run(session, owner_user_id, file, request.state.service_assertion)
    except ProjectSnapshotError as exc:
        raise HTTPException(exc.status, {"code": exc.code, "message": str(exc)}) from None
