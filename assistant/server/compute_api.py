"""API compute-кластера (этап 09, T521): /api/compute/*.

Реестр инструментов, воркеры, очередь вычислительных заданий, артефакты и
вычислительная стратегия Planner'а. Логика — в server/compute.py.
"""
from __future__ import annotations

from fastapi import APIRouter, HTTPException
from fastapi.responses import FileResponse

from server import compute

router = APIRouter(prefix="/api/compute", tags=["compute"])


@router.get("/status")
async def compute_status() -> dict:
    """Сводка кластера: воркеры онлайн, очередь заданий, лимиты."""
    return compute.cluster_status()


@router.get("/tools")
async def tools() -> dict:
    """Universal Tool Registry: спецификации всех инструментов."""
    return {"tools": compute.universal_catalog()}


@router.post("/workers")
async def register(payload: dict) -> dict:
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
async def unregister(worker_id: str) -> dict:
    r = compute.drop_worker(worker_id)
    if not r.get("ok"):
        raise HTTPException(status_code=404, detail=r.get("error"))
    return r


@router.post("/workers/{worker_id}/heartbeat")
async def heartbeat(worker_id: str) -> dict:
    r = compute.worker_heartbeat(worker_id)
    if not r.get("ok"):
        raise HTTPException(status_code=404, detail=r.get("error"))
    return r


@router.post("/jobs")
async def submit(payload: dict) -> dict:
    """Поставить задание: {type, payload, priority?, timeout_s?, required_caps?}."""
    p = payload or {}
    r = compute.submit_job(
        str(p.get("type") or ""), p.get("payload") or {},
        priority=float(p.get("priority") or 0.5),
        timeout_s=int(p.get("timeout_s") or compute.JOB_TIMEOUT_S),
        max_attempts=int(p.get("max_attempts") or compute.JOB_MAX_ATTEMPTS),
        required_caps=p.get("required_caps"), submitter=str(p.get("submitter") or "api"))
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
def next_job(payload: dict) -> dict:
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
async def job_result(job_id: str, payload: dict) -> dict:
    """Отчёт воркера: {worker_id, ok, result?, error?}."""
    p = payload or {}
    r = compute.complete_job(job_id, str(p.get("worker_id") or ""),
                             ok=bool(p.get("ok")), result=p.get("result"),
                             error=p.get("error"))
    if not r.get("ok"):
        raise HTTPException(status_code=409, detail=r.get("error"))
    return r


@router.post("/jobs/{job_id}/artifacts")
async def upload_artifact(job_id: str, payload: dict) -> dict:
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
