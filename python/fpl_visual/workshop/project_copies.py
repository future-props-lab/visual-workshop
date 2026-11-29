"""Same-owner copies reuse portable file delivery without detaching account cards."""

import asyncio
import hashlib
from uuid import uuid4

from fastapi import UploadFile

from fpl_visual.runtime.files.project_archives import ProjectSnapshotError
from fpl_visual.workshop.design_copies import DESIGN_SCOPE
from fpl_visual.workshop.projects import Projects
from fpl_visual.workshop.schemas.workshop import VisualProjectCopyOut
from fpl_visual.workshop.snapshots.snapshot_exports import SnapshotExports
from fpl_visual.workshop.snapshots.snapshot_imports import SnapshotImports
from fpl_visual.workshop.storage.service_models import VisualProjectCopy, VisualSnapshotImportBatch


async def copy_project(request, session, owner, project_id, request_id):
    state = request.app.state
    imports = state.snapshot_imports
    if imports is None:
        raise ProjectSnapshotError("项目复制暂不可用", status=503)
    # The service lifespan holds the process lock; serialize copy preparation and
    # keep request receipts durable across cancellation, reconnect and restart.
    if not hasattr(state, "project_copy_lock"):
        state.project_copy_lock = asyncio.Lock()
    async with state.project_copy_lock:
        receipt = await session.get(VisualProjectCopy, (owner, request_id))
        if receipt is not None and receipt.source_project_id != project_id:
            raise ProjectSnapshotError(
                "复制请求已用于其他项目", code="copy_request_conflict", status=409
            )
        if receipt is None:
            await Projects(session, owner).row(project_id)
            receipt = VisualProjectCopy(
                owner_user_id=owner,
                request_id=request_id,
                source_project_id=project_id,
                batch_id=uuid4().hex,
            )
            session.add(receipt)
            await session.commit()
        batch_id = receipt.batch_id
        copy_scope = receipt.copy_scope
        batch = await session.get(VisualSnapshotImportBatch, (owner, batch_id))
        if batch is not None and batch.state in {"commit", "published"}:
            await session.rollback()
            result = (await imports.delivery.deliver(owner, batch_id)).public
            copy_path(state, owner, request_id).unlink(missing_ok=True)
            return VisualProjectCopyOut(**result.model_dump(), copy_scope=copy_scope)
        if copy_scope != DESIGN_SCOPE:
            # Discard only an uncommitted old snapshot. Published decisions above
            # are immutable; a failed full-copy request must not import its old ZIP.
            copy_path(state, owner, request_id).unlink(missing_ok=True)
            receipt.copy_scope = DESIGN_SCOPE
            await session.commit()
        if batch is not None:
            # An aborted preparation cannot publish. Retry its frozen bytes in a
            # fresh batch; a committed decision is always recovered above.
            receipt.batch_id = batch_id = uuid4().hex
            await session.commit()
        await session.rollback()
        path = copy_path(state, owner, request_id)
        path.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
        if not path.exists():
            exported = await SnapshotExports(request, session, owner, copying=True).export(
                project_id
            )
            try:
                exported.path.replace(path)
            finally:
                exported.path.unlink(missing_ok=True)
        copier = SnapshotImports(
            state,
            imports.archive,
            imports.delivery,
            source_path=request.url.path,
            preserve_bindings=True,
        )
        result = await copier.run(
            session,
            owner,
            UploadFile(path.open("rb"), filename="copy.zip"),
            request.state.service_assertion,
            batch_id=batch_id,
        )
        path.unlink(missing_ok=True)
        return VisualProjectCopyOut(**result.model_dump(), copy_scope=DESIGN_SCOPE)


def copy_path(state, owner, request_id):
    identity = hashlib.sha256(f"{owner}:{request_id}".encode()).hexdigest()
    return state.database.root / "project-copies" / f"{identity}.zip"
