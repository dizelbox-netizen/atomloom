"""API compute-кластера (этап 09, T521): /api/compute/*.

Реестр инструментов, воркеры, очередь вычислительных заданий, артефакты и
вычислительная стратегия Planner'а. Логика — в server/compute.py.
"""
from __future__ import annotations

from fastapi import APIRouter, Depends, Header, HTTPException, Request
from fastapi.responses import FileResponse

from server import compute, security

router = APIRouter(prefix="/api/compute", tags=["compute"])


def require_worker_token(x_worker_token: str | None = Header(default=None)) -> None:
    """Фича 24 (T1521): если задан общий секрет воркеров
    (ASSISTANT_COMPUTE_WORKER_TOKEN), worker-ручки требуют заголовок
    X-Worker-Token; без секрета в конфиге доступ не ограничивается."""
    if compute.WORKER_TOKEN and x_worker_token != compute.WORKER_TOKEN:
        raise HTTPException(status_code=403, detail="worker_token_required")


def require_submit_token(x_submit_token: str | None = Header(default=None)) -> None:
    """Аутентификация отправителей заданий (S2, аудит T2212): если задан
    общий секрет ASSISTANT_COMPUTE_SUBMIT_TOKEN, постановка заданий требует
    заголовок X-Submit-Token. Исполнители (воркеры) используют отдельный
    X-Worker-Token — права отправителя и исполнителя разграничены."""
    if compute.SUBMIT_TOKEN and x_submit_token != compute.SUBMIT_TOKEN:
        raise HTTPException(status_code=401, detail="submit_token_required")


def require_owner_decision(request: Request, what: str) -> None:
    """Серверная проверка полномочий владельца (S2/S5): агенту (заголовок
    X-Assistant-Agent) решение запрещено, не-loopback — только с owner-токеном;
    loopback не-агент = владелец (ADR-0002)."""
    security.require_owner_decision(request, what)


@router.get("/status")
async def compute_status() -> dict:
    """Сводка кластера: воркеры онлайн, очередь заданий, лимиты."""
    return compute.cluster_status()


@router.get("/tools")
async def tools() -> dict:
    """Universal Tool Registry: спецификации всех инструментов."""
    return {"tools": compute.universal_catalog()}


@router.post("/workers")
async def register(payload: dict,
                       _auth: None = Depends(require_worker_token)) -> dict:
    """Регистрация воркера: {worker_id, host, os, work_types, caps, max_jobs}."""
    wid = (payload or {}).get("worker_id")
    if not wid:
        raise HTTPException(status_code=400, detail="worker_id required")
    p = payload
    return compute.register_worker(
        str(wid), host=str(p.get("host") or ""), os_name=str(p.get("os") or ""),
        work_types=p.get("work_types"), caps=p.get("caps"),
        max_jobs=int(p.get("max_jobs") or 1))


@router.delete("/workers/{worker_id}")
async def unregister(worker_id: str,
                       _auth: None = Depends(require_worker_token)) -> dict:
    r = compute.drop_worker(worker_id)
    if not r.get("ok"):
        raise HTTPException(status_code=404, detail=r.get("error"))
    return r


@router.post("/workers/{worker_id}/heartbeat")
async def heartbeat(worker_id: str,
                       _auth: None = Depends(require_worker_token)) -> dict:
    r = compute.worker_heartbeat(worker_id)
    if not r.get("ok"):
        raise HTTPException(status_code=404, detail=r.get("error"))
    return r


@router.post("/jobs")
async def submit(payload: dict,
                 _auth: None = Depends(require_submit_token)) -> dict:
    """Поставить задание: {type, payload, priority?, timeout_s?, required_caps?}.

    Сырой payload.code в calc/data-заданиях отклоняется (S2): публичный
    submit — только whitelisted-операции; произвольный код — POST /jobs/code
    (решение владельца)"""
    p = payload or {}
    r = compute.submit_job(
        str(p.get("type") or ""), p.get("payload") or {},
        priority=float(p.get("priority") or 0.5),
        timeout_s=int(p.get("timeout_s") or compute.JOB_TIMEOUT_S),
        max_attempts=int(p.get("max_attempts") or compute.JOB_MAX_ATTEMPTS),
        required_caps=p.get("required_caps"), submitter=str(p.get("submitter") or "api"),
        operation=p.get("operation"), op_version=p.get("op_version"),
        idempotency_key=p.get("idempotency_key"),
        workflow_ref=p.get("workflow_ref"), policy=p.get("policy"))
    if not r.get("ok"):
        raise HTTPException(status_code=400, detail=r.get("error"))
    return r


@router.post("/jobs/code")
async def submit_code(request: Request, payload: dict,
                      _auth: None = Depends(require_submit_token)) -> dict:
    """Произвольный код на воркере — отдельная явно разрешённая процедура (S2).

    Публичный POST /jobs сырой код отклоняет. Здесь полномочия проверяются
    серверно (require_owner_decision: агентам запрещено, не-loopback — только
    с owner-токеном), задание требует воркер с cap "code" (--allow-code) и
    помечается policy.raw_code. Изоляция исполнения — на воркере: отдельный
    процесс, python -I, минимальное окружение, workdir с автоочисткой."""
    require_owner_decision(request, "compute.code_job")
    p = payload or {}
    r = compute.submit_code_job(
        str(p.get("type") or "calc"), p.get("payload") or {},
        timeout_s=int(p.get("timeout_s") or compute.JOB_TIMEOUT_S),
        max_attempts=int(p.get("max_attempts") or compute.JOB_MAX_ATTEMPTS),
        submitter=str(p.get("submitter") or "owner"),
        idempotency_key=p.get("idempotency_key"))
    if not r.get("ok"):
        raise HTTPException(status_code=400, detail=r.get("error"))
    return r


@router.get("/jobs")
async def jobs(status: str | None = None, limit: int = 50) -> dict:
    return {"jobs": compute.list_jobs(status, limit)}


@router.get("/jobs/{job_id}")
async def job(job_id: str) -> dict:
    j = compute.job_status(job_id)
    if j is None:
        raise HTTPException(status_code=404, detail="unknown_job")
    return j


@router.post("/jobs/next")
def next_job(payload: dict,
                       _auth: None = Depends(require_worker_token)) -> dict:
    """Long-poll воркера: {worker_id, work_types?, wait_s?}.

    Синхронный def (не async): compute.next_job блокирует (long-poll с
    time.sleep) — FastAPI исполняет его в threadpool, не замораживая
    event loop сервера (иначе все остальные запросы ждут до wait_s секунд).
    """
    p = payload or {}
    wid = p.get("worker_id")
    if not wid:
        raise HTTPException(status_code=400, detail="worker_id required")
    r = compute.next_job(str(wid), p.get("work_types"),
                         wait_s=float(p.get("wait_s") or 0))
    if not r.get("ok") and r.get("error") == "unknown_worker":
        raise HTTPException(status_code=404, detail="unknown_worker")
    return r


@router.post("/jobs/{job_id}/result")
async def job_result(job_id: str, payload: dict,
                       _auth: None = Depends(require_worker_token)) -> dict:
    """Отчёт воркера: {worker_id, ok, result?, error?}."""
    p = payload or {}
    r = compute.complete_job(job_id, str(p.get("worker_id") or ""),
                             ok=bool(p.get("ok")), result=p.get("result"),
                             error=p.get("error"),
                             attempt_token=p.get("attempt_token"))
    if not r.get("ok"):
        raise HTTPException(status_code=409, detail=r.get("error"))
    return r


@router.post("/jobs/{job_id}/artifacts")
async def upload_artifact(job_id: str, payload: dict,
                       _auth: None = Depends(require_worker_token)) -> dict:
    """Артефакт от воркера: {worker_id, name, data_b64}."""
    import base64
    p = payload or {}
    try:
        data = base64.b64decode(p.get("data_b64") or "")
    except Exception:
        raise HTTPException(status_code=400, detail="bad base64")
    r = compute.put_artifact(job_id, str(p.get("name") or ""), data)
    if not r.get("ok"):
        raise HTTPException(status_code=400, detail=r.get("error"))
    return r


@router.get("/jobs/{job_id}/artifacts/{name}")
async def download_artifact(job_id: str, name: str):
    p = compute.artifact_path(job_id, name)
    if p is None:
        raise HTTPException(status_code=404, detail="unknown_artifact")
    return FileResponse(p, filename=name)


@router.post("/jobs/{job_id}/progress")
async def job_progress(job_id: str, payload: dict,
                       _auth: None = Depends(require_worker_token)) -> dict:
    """Прогресс воркера: {worker_id, attempt_token, progress?, message?}."""
    p = payload or {}
    r = compute.progress_job(job_id, str(p.get("worker_id") or ""),
                             attempt_token=p.get("attempt_token"),
                             progress=p.get("progress"),
                             message=p.get("message"))
    if not r.get("ok"):
        raise HTTPException(status_code=409, detail=r.get("error"))
    return r


@router.post("/jobs/{job_id}/cancel")
async def job_cancel(job_id: str, payload: dict | None = None) -> dict:
    """Отмена задания владельцем/агентом."""
    p = payload or {}
    r = compute.cancel_job(job_id, actor=str(p.get("actor") or "owner"))
    if not r.get("ok"):
        raise HTTPException(status_code=409, detail=r.get("error"))
    return r


@router.get("/operations")
async def operations() -> dict:
    """Whitelisted-операции с версиями и схемами параметров (фича 24)."""
    return {"operations": compute.OPERATIONS}


@router.post("/sweep")
async def sweep() -> dict:
    """Протухшие running-задания — retry/fail (вызывается maintenance_tick)."""
    return {"ok": True, "moved": compute.sweep_jobs()}


@router.post("/strategy")
async def strategy(payload: dict | None = None) -> dict:
    """Вычислительная стратегия Planner'а: {task_text?, mode?, payload_bytes?}."""
    p = payload or {}
    return compute.strategy(str(p.get("task_text") or ""),
                            features=p.get("features"),
                            mode=str(p.get("mode") or ""),
                            payload_bytes=int(p.get("payload_bytes") or 0),
                            simple_tool=bool(p.get("simple_tool")))
