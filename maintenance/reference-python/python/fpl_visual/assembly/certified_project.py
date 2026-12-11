"""Mount an owner-side certification slice on an independent project service."""

from contextlib import asynccontextmanager

from fastapi import FastAPI, HTTPException, Request
from fastapi.exceptions import RequestValidationError
from sqlalchemy.exc import OperationalError
from starlette.exceptions import HTTPException as StarletteHTTPException

from fpl_visual.identity_clients.certification import CertificationClient
from fpl_visual.identity_clients.certification_http import router
from fpl_visual.identity_clients.certification_records import ProjectCertifications
from fpl_visual.contracts.identity.certification import MAX_BODY, PREFIX
from fpl_visual.runtime.database.migrations import check
from fpl_visual.runtime.database.sessions import Database
from fpl_visual.runtime.http.authentication import SignedIdentity
from fpl_visual.runtime.http.problem_details import (
    http_exception_handler,
    revision_conflict_handler,
    storage_operational_error_handler,
    validation_exception_handler,
)
from fpl_visual.runtime.http.request_limit import RequestLimit
from fpl_visual.runtime.lifecycle.locking import service_lock
from fpl_visual.runtime.project_errors import ProjectResourceError
from fpl_visual.runtime.revisions import RevisionConflictError


def create_certification_app(
    *,
    service,
    root,
    models,
    migrations,
    project,
    receipts,
    key,
    credential,
    catalog,
    transport,
    run_worker,
    ready_probe=None,
):
    if not isinstance(credential, str) or len(credential) < 32:
        raise ValueError("作品服务需要专属身份凭据")
    database = Database(service, root, models=models)
    client = CertificationClient(credential=credential, public_key=key, transport=transport)
    certification = ProjectCertifications(
        service=service, database=database, project=project, receipts=receipts, client=client
    )

    @asynccontextmanager
    async def lifespan(_app):
        with service_lock(database.root):
            try:
                check(database.path, service, migrations)
                if run_worker:
                    await certification.start()
                yield
            finally:
                await certification.stop()
                await client.close()
                await database.close()

    app = FastAPI(
        title="FPL " + service,
        docs_url=None,
        redoc_url=None,
        openapi_url=None,
        lifespan=lifespan,
    )
    app.state.identity_public_key = key
    app.state.project_certifications = certification
    app.state.database = database
    app.add_middleware(RequestLimit, prefix=PREFIX, maximum=MAX_BODY)
    app.add_middleware(SignedIdentity, service=service, public_key=key, catalog=catalog)
    app.add_exception_handler(StarletteHTTPException, http_exception_handler)
    app.add_exception_handler(RequestValidationError, validation_exception_handler)
    app.add_exception_handler(RevisionConflictError, revision_conflict_handler)
    app.add_exception_handler(OperationalError, storage_operational_error_handler)

    @app.exception_handler(ProjectResourceError)
    async def project_failure(request: Request, exc: ProjectResourceError):
        return await http_exception_handler(
            request, HTTPException(exc.status, {"code": exc.code, "message": str(exc)})
        )

    app.include_router(router)

    @app.get("/health")
    async def health():
        return {"status": "ok", "service": service}

    @app.get("/ready")
    async def ready():
        if ready_probe is not None:
            return await ready_probe(app)
        raise HTTPException(503, "project_application_assembly_incomplete")

    return app
