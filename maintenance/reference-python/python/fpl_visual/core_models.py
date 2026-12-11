"""Preserved Visual generation protocol backed by the public Core task/resource API."""

import asyncio
import base64
import hashlib
import json
import tempfile
from contextlib import asynccontextmanager

import httpx
from fastapi import FastAPI, HTTPException, Request
from fastapi.responses import FileResponse, JSONResponse

from fpl_visual.contracts.visual_workshop.visual_catalog import GENERATION_TARGET
from fpl_visual.contracts.visual_workshop.visual_generation import (
    MODEL,
    ORIGINALS_HEADER,
    PEER_DOMAIN,
    PLANS,
    ModelSelection,
)
from fpl_visual.contracts.visual_workshop.visual_generation_plan import GenerationPlan
from fpl_visual.core_port import CoreUnavailable
from fpl_visual.model_ledger import ModelLedger
from fpl_visual.runtime.http.framed_media import SIZE, FramedInputs
from fpl_visual.runtime.messaging.timed_peer import TimedPeer

CAPABILITIES = {
    "image": "image_generation",
    "video": "video_generation",
    "audio": "audio_generation",
}


def model_id(connection, model):
    return hashlib.sha256((connection + "\0" + model).encode()).hexdigest()[:36]


def create_models(root, access, core, transport, *, run_worker=True):
    from fpl_visual.runtime.tasks.polling import PollingTaskRunner

    class CoreDispatch(PollingTaskRunner):
        runner_name = "core-model-dispatch"
        poll_interval_seconds = 1

        async def recover(self):
            ledger.recover_unconfirmed()

        async def process_once(self):
            if not core.connected.is_set():
                return
            for identity, execution in ledger.pending():
                async with task_locks.setdefault(identity, asyncio.Lock()):
                    local = ledger.local_task(identity)
                    if local["started"] or local["cancelled"]:
                        continue
                    # Persist intent before sending; an uncertain reply is never auto-resubmitted.
                    ledger.dispatch(identity)
                    try:
                        value = await core.call("task.submit", execution, timeout=320)
                    except CoreUnavailable as exc:
                        known = hasattr(exc, "code")
                        ledger.failure(
                            identity,
                            str(exc)
                            if known
                            else "Core 提交结果待核对，请使用原请求 ID 核对 Core 任务记录。",
                            uncertain=not known,
                        )
                    else:
                        ledger.bind_task(identity, value["id"])

    dispatcher = CoreDispatch()

    @asynccontextmanager
    async def lifespan(app):
        if run_worker:
            await dispatcher.start()
        try:
            yield
        finally:
            await dispatcher.stop()

    app = FastAPI(docs_url=None, redoc_url=None, openapi_url=None, lifespan=lifespan)
    app.state.dispatcher = dispatcher
    app.state.core = core
    ledger = ModelLedger(root / "core-adapter.db")
    app.state.ledger = ledger
    peer = TimedPeer(access.state["peers"]["generation"], domain=PEER_DOMAIN)
    prepare_lock = asyncio.Lock()
    task_locks = {}

    async def catalog():
        capabilities = await core.call("capabilities", {})
        options = capabilities.get("generation_options")
        if not isinstance(options, dict) or not isinstance(options.get("models"), list):
            raise CoreUnavailable("请将 Core 更新到 0.3.1，以提供工坊所需的完整模型参数目录。")
        rows = {}
        for row in options["models"]:
            if row.get("kind") not in CAPABILITIES:
                continue
            rows[row["id"]] = row
        app.state.temporary_upload_configured = (
            capabilities.get("temporary_upload_configured") is True
        )
        return rows

    def actor(request):
        return access.verify(
            request.headers.get("x-fpl-context", ""),
            "models",
            request.method,
            request.url.path,
        )

    @app.get(GENERATION_TARGET)
    async def generation_options(request: Request):
        actor(request)
        return {
            "models": [
                {k: v for k, v in row.items() if k != "provider_kind"}
                for row in (await catalog()).values()
            ]
        }

    from fpl_visual.contracts.visual_workshop.visual_snapshot import (
        MODEL_RESOLVE,
        MODELS,
        SnapshotModelResolution,
        SnapshotModels,
    )

    @app.post(MODELS + "/{digest}")
    async def snapshot_models(request: Request, digest: str, body: SnapshotModels):
        actor(request)
        if body.digest != digest:
            raise HTTPException(403, "snapshot_model_query_changed")
        rows = await catalog()
        return {
            identity: {
                "provider_kind": rows[identity]["provider_kind"],
                "model_slug": rows[identity]["slug"],
            }
            for identity in body.model_ids
            if identity in rows
        }

    @app.post(MODEL_RESOLVE + "/{digest}")
    async def resolve_snapshot_models(request: Request, digest: str, body: SnapshotModelResolution):
        actor(request)
        if body.digest != digest:
            raise HTTPException(403, "snapshot_model_query_changed")
        rows = await catalog()
        result = {}
        for identity, reference in body.references.items():
            matches = [
                key
                for key, row in rows.items()
                if (row["provider_kind"], row["slug"])
                == (reference.provider_kind, reference.model_slug)
            ]
            if len(matches) == 1:
                result[identity] = matches[0]
        return result

    @app.post(MODEL + "/{digest}")
    async def selection(request: Request, digest: str, body: ModelSelection):
        actor(request)
        if digest != body.digest:
            raise HTTPException(403, "model_query_changed")
        row = (await catalog()).get(body.model_id)
        if not row or row["kind"] != body.kind:
            raise HTTPException(404, {"code": "model_unavailable"})
        return {
            "model_id": row["id"],
            "provider_id": row["provider_id"],
            "provider_kind": row["provider_kind"],
            "provider_name": row["provider_name"],
            "model_slug": row["slug"],
            "temporary_upload_configured": getattr(app.state, "temporary_upload_configured", False),
            "reference_rules": {
                "frame_constraints": row["provider_kind"] != "zealman_video",
                "supports_subject": row["provider_kind"] == "autodl_video"
                and row["slug"] == "minimax_h3_zm_titim",
                "frame_reference_slots": row["provider_kind"] == "autodl_video"
                and row["slug"] == "minimax_h3_lightx2v",
            },
        }

    async def originals(plan, token):
        if plan.scope is None:
            return {}
        path = plan.scope.path(plan.project_id, str(plan.plan_id))
        access.verify(token, "assets", "POST", path)
        result = {}
        async with httpx.AsyncClient(transport=transport, trust_env=False) as client:
            async with client.stream(
                "POST",
                "http://assets:8080" + path,
                headers={"x-fpl-context": token},
                json=plan.scope.model_dump(mode="json"),
            ) as response:
                if response.status_code != 200:
                    raise HTTPException(503, "generation_originals_unavailable")
                framed = FramedInputs(response.aiter_bytes(1024 * 1024))
                total = 0
                for asset in plan.assets.items:
                    size = SIZE.unpack(await framed.read(SIZE.size))[0]
                    total += SIZE.size + size
                    if size != asset.byte_size or size > 256 * 1024**2:
                        raise HTTPException(409, "generation_original_changed")
                    key = hashlib.sha256(
                        f"{access.owner_id}:{asset.id}:{asset.revision}".encode()
                    ).hexdigest()
                    saved = ledger.input(key)
                    with tempfile.TemporaryFile() as file:
                        await framed.transfer(file, size)
                        file.seek(0)
                        if saved and saved["resource"]:
                            result[asset.id] = json.loads(saved["resource"])["id"]
                            continue
                        upload = saved["upload"] if saved else None
                        if upload is None:
                            receipt = await core.call(
                                "resource.upload.begin",
                                {
                                    "name": asset.original_filename,
                                    "mime_type": asset.mime_type,
                                    "byte_size": size,
                                    "application_id": core.application_id,
                                },
                            )
                            upload = receipt["id"]
                            ledger.input_receipt(key, upload=upload)
                        status = await core.call("resource.upload.status", {"id": upload})
                        if status.get("completed"):
                            resource = await core.call("resource.upload.finish", {"id": upload})
                        else:
                            offset = status["offset"]
                            file.seek(offset)
                            while data := file.read(1024 * 1024):
                                receipt = await core.call(
                                    "resource.upload.append",
                                    {
                                        "id": upload,
                                        "offset": offset,
                                        "data_base64": base64.b64encode(data).decode(),
                                    },
                                )
                                offset = receipt["offset"]
                            resource = await core.call("resource.upload.finish", {"id": upload})
                        ledger.input_receipt(key, resource=resource)
                        result[asset.id] = resource["id"]
                await framed.require_end(total)
        return result

    @app.post(PLANS + "/{project_id}/{plan_id}/{digest}")
    async def prepare(
        request: Request,
        project_id: str,
        plan_id: str,
        digest: str,
        body: GenerationPlan,
    ):
        current = actor(request)
        if request.url.path != body.path:
            raise HTTPException(403, "generation_plan_changed")
        async with prepare_lock:
            previous = ledger.plan(plan_id)
            if previous:
                if previous["owner"] != current.user_id or previous["digest"] != digest:
                    raise HTTPException(409, "generation_plan_conflict")
                return prepared(body)
            row = (await catalog()).get(body.model.model_id)
            if row is None or (
                row["provider_id"],
                row["slug"],
                row["provider_kind"],
            ) != (
                body.model.provider_id,
                body.model.model_slug,
                body.model.provider_kind,
            ):
                raise HTTPException(409, "model_selection_changed")
            references = await originals(body, request.headers.get(ORIGINALS_HEADER, ""))
            executions = {}
            for task in body.tasks:
                arguments = task.arguments.model_dump(mode="json", exclude_none=True)
                parameters = {
                    k: v
                    for k, v in arguments.items()
                    if k in task.explicit_fields
                    and k
                    not in {
                        "kind",
                        "model_id",
                        "prompt",
                        "canvas_node_id",
                        "expected_canvas_revision",
                    }
                }
                for key, value in list(parameters.items()):
                    if key.endswith("_asset_ids"):
                        parameters[key] = [references[v] for v in value]
                    elif key.endswith("_asset_id") and value:
                        parameters[key] = references[value]
                executions[str(task.task_id)] = {
                    "request_id": str(task.task_id),
                    "application_id": core.application_id,
                    "session_id": body.project_id,
                    "kind": "model",
                    "capability": CAPABILITIES[arguments["kind"]],
                    "connection_id": body.model.provider_id,
                    "model": body.model.model_slug,
                    "prompt": arguments.get("prompt", ""),
                    "parameters": parameters,
                    "resource_ids": sorted(set(references.values())),
                }
            ledger.prepare(body, current.user_id, executions)
            return prepared(body)

    def prepared(body):
        return {
            "plan_id": str(body.plan_id),
            "state": "prepared",
            "payloads": {
                str(task.task_id): {
                    **task.arguments.model_dump(mode="json"),
                    "input_snapshot": task.input_snapshot,
                }
                for task in body.tasks
            },
        }

    def owned(request, project_id, plan_id, digest):
        owner = peer.owner(request.method, request.url.path, request.headers)
        plan = ledger.plan(plan_id)
        if not plan or (plan["owner"], plan["project"], plan["digest"]) != (
            owner,
            project_id,
            digest,
        ):
            raise HTTPException(404, "generation_plan_not_found")
        return plan

    @app.post(PLANS + "/{project_id}/{plan_id}/{digest}/{decision}")
    async def settle(request: Request, project_id: str, plan_id: str, digest: str, decision: str):
        owned(request, project_id, plan_id, digest)
        if decision not in {"activate", "abort"}:
            raise HTTPException(404)
        return {"state": ledger.settle(plan_id, decision)}

    async def task(plan, task_id):
        execution = json.loads(plan["executions"]).get(task_id)
        if execution is None:
            raise HTTPException(404, "generation_task_not_found")
        if plan["state"] != "active":
            raise HTTPException(409, "generation_plan_inactive")
        local = ledger.local_task(task_id)
        if local["core_id"] is not None:
            return await core.call("task.get", {"id": local["core_id"]})
        state = (
            "cancelled" if local["cancelled"] else ("processing" if local["started"] else "queued")
        )
        if local["error"] and not local["uncertain"]:
            state = "failed"
        return {
            "id": task_id,
            "status": state,
            "progress": 0,
            "provider_task_id": None,
            "result": None,
            "error": {"message": local["error"]} if local["error"] else None,
            "updated_at": 0,
        }

    def status(task_id, value):
        state = {
            "running": "processing",
            "recoverable": "processing",
            "interrupted": "failed",
        }.get(value["status"], value["status"])
        resources = (value.get("result") or {}).get("resources", [])
        result = resources[0] if resources else None
        if state == "completed" and result is None:
            state = "failed"
        error = value.get("error") or {}
        return {
            "task_id": task_id,
            "status": state,
            "provider_task_id": value.get("provider_task_id") or None,
            "progress": int(value.get("progress", 0)),
            "execution_info": None,
            "error_message": error.get("message")
            or ("Core 未返回生成原件。" if state == "failed" else None),
            "revision": ledger.projected_revision(task_id, value),
            "can_retry_materialization": False,
            "result": {
                "filename": result["name"],
                "mime_type": result["mime_type"],
                "byte_size": result["byte_size"],
                "sha256": result["sha256"],
            }
            if result
            else None,
        }

    TASK = PLANS + "/{project_id}/{plan_id}/{digest}/tasks/{task_id}"

    @app.get(TASK)
    async def read_task(request: Request, project_id: str, plan_id: str, digest: str, task_id: str):
        return status(task_id, await task(owned(request, project_id, plan_id, digest), task_id))

    @app.post(TASK + "/{action}/{expected}")
    async def change(
        request: Request,
        project_id: str,
        plan_id: str,
        digest: str,
        task_id: str,
        action: str,
        expected: int,
    ):
        plan = owned(request, project_id, plan_id, digest)
        if action != "cancel":
            raise HTTPException(
                409,
                {
                    "code": "automatic_retry_forbidden",
                    "message": "请核对原 Core 任务，不会自动重提付费请求。",
                },
            )
        async with task_locks.setdefault(task_id, asyncio.Lock()):
            value = await task(plan, task_id)
            if status(task_id, value)["revision"] != expected:
                raise HTTPException(409, "generation_revision_conflict")
            if ledger.cancel_local(task_id):
                return status(task_id, await task(plan, task_id))
            core_id = ledger.core_task(task_id)
            if core_id is None:
                raise HTTPException(
                    409,
                    {
                        "code": "core_outcome_unconfirmed",
                        "message": "Core 提交结果待核对，暂不能确认取消。",
                    },
                )
            return status(task_id, await core.call("task.cancel", {"id": core_id}))

    @app.get(TASK + "/result/{sha256}")
    async def download(
        request: Request,
        project_id: str,
        plan_id: str,
        digest: str,
        task_id: str,
        sha256: str,
    ):
        value = await task(owned(request, project_id, plan_id, digest), task_id)
        resources = (value.get("result") or {}).get("resources", [])
        info = next((r for r in resources if r["sha256"] == sha256), None)
        if info is None:
            raise HTTPException(404, "generation_result_not_found")
        directory = root / "core-results"
        directory.mkdir(exist_ok=True, mode=0o700)
        target = directory / sha256
        if not target.exists():
            import os
            import secrets

            temporary = directory / ("." + secrets.token_hex(16))
            offset = 0
            hasher = hashlib.sha256()
            try:
                with temporary.open("xb") as file:
                    temporary.chmod(0o600)
                    while True:
                        chunk = await core.call(
                            "resource.chunk", {"id": info["id"], "offset": offset}
                        )
                        data = base64.b64decode(chunk["data_base64"], validate=True)
                        if (
                            chunk["offset"] != offset
                            or chunk["next_offset"] != offset + len(data)
                            or chunk["sha256"] != sha256
                        ):
                            raise ValueError("Core result changed")
                        offset += len(data)
                        if offset > info["byte_size"] or (not data and not chunk["eof"]):
                            raise ValueError("Core result size changed")
                        hasher.update(data)
                        file.write(data)
                        if chunk["eof"]:
                            break
                if offset != info["byte_size"] or hasher.hexdigest() != sha256:
                    raise ValueError("Core result checksum changed")
                os.replace(temporary, target)
            finally:
                temporary.unlink(missing_ok=True)
        return FileResponse(
            target,
            media_type=info["mime_type"],
            filename=info["name"],
            headers={"X-Fpl-Content-Sha256": sha256, "Cache-Control": "no-store"},
        )

    @app.post(TASK + "/result/{sha256}/acknowledge")
    async def acknowledge(
        request: Request,
        project_id: str,
        plan_id: str,
        digest: str,
        task_id: str,
        sha256: str,
    ):
        plan = owned(request, project_id, plan_id, digest)
        if task_id not in json.loads(plan["executions"]):
            raise HTTPException(404)
        # Core owns the durable resource; acknowledgement does not delete the user's output.
        return {"state": "acknowledged"}

    @app.exception_handler(CoreUnavailable)
    async def unavailable(request, exc):
        return JSONResponse(
            {"code": getattr(exc, "code", "core_unavailable"), "message": str(exc)},
            status_code=503,
        )

    return app
