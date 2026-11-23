"""Системный API: оркестратор, кэш, плагины, источники, бэкапы, аудит."""
from __future__ import annotations

import shutil
import subprocess

from fastapi import APIRouter, HTTPException

from server import (agents, audit, backup, cache, config, orchestrator, plugins,
                    resources, sources, store)

router = APIRouter(prefix="/api", tags=["system"])


@router.get("/system/status")
async def system_status() -> dict:
    from server import learning
    from server import queue_service
    return {
        "orchestrator": orchestrator.status(len(queue_service.open_tasks())),
        "cache": cache.stats(),
        "learning": learning.stats(),
        "resources": resources.active(),
        "backups": backup.list_backups()[:10],
        "audit": audit.rows(20),
    }


@router.get("/system/say-voices")
async def say_voices() -> dict:
    """Список системных голосов macOS (say -v ?) — парсинг и кэш 5 минут
    в bridge.installed_say_voices (T684). На не-macOS или при ошибке say —
    пустой список."""
    from server import bridge
    return {"voices": bridge.installed_say_voices()}


@router.get("/orchestrator/status")
async def orchestrator_status() -> dict:
    from server import queue_service
    return orchestrator.status(len(queue_service.open_tasks()))


@router.post("/orchestrator/autoscale")
async def run_autoscale() -> dict:
    return orchestrator.autoscale_tick()


@router.get("/agents")
async def list_agents() -> dict:
    """ИИ-агенты очереди с флагами вкл/выкл и живостью слотов (T365)."""
    from server import queue_service
    return orchestrator.status(len(queue_service.open_tasks()))


@router.post("/agents/{name}/enabled")
async def set_agent_enabled(name: str, payload: dict) -> dict:
    """Включить/выключить ИИ-агента очереди (T365), payload: {enabled: bool}.

    Выключенный агент не берёт НОВЫЕ задачи: next/claim отвечают 403,
    супервизор и autoscale не поднимают его циклы, а живой цикл
    agent-loop.sh сам читает state/meta/agents.json и прекращает взятие.
    Текущая задача (если агент решает её прямо сейчас) дорешается.
    """
    enabled = bool(payload.get("enabled"))
    try:
        flags = agents.set_enabled(name, enabled)
    except ValueError as e:
        raise HTTPException(400, str(e))
    store.append_log("agent-loop",
                     ("⏸" if not enabled else "▶") +
                     f" агент «{name}» {'выключен' if not enabled else 'включён'}"
                     " владельцем (T365)")
    # при включении не ждём супервизора (до 60 с) — поднимаем базовый цикл сразу
    started = False
    if enabled and not config.is_sandboxed():
        script = config.ROOT / "scripts" / "agent-loop.sh"
        if (script.exists() and shutil.which(orchestrator._agent_cli(name))
                and not orchestrator.slot_alive(name)):
            subprocess.Popen(["bash", str(script), name, "run"],
                             stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
                             start_new_session=True, cwd=str(config.ROOT))
            started = True
    return {"ok": True, "agent": name, "enabled": enabled,
            "flags": flags, "loop_started": started}


@router.get("/plugins")
async def get_plugins() -> dict:
    return {"plugins": plugins.list_plugins()}


@router.get("/plugins/{name}")
async def get_plugin(name: str) -> dict:
    data = plugins.read_plugin(name)
    if not data:
        raise HTTPException(404, "plugin not found")
    return data


@router.post("/plugins")
async def create_plugin(payload: dict) -> dict:
    name = str(payload.get("name") or "").strip()
    if not name:
        raise HTTPException(400, "name required")
    try:
        return plugins.create_plugin(name, payload)
    except ValueError as e:
        raise HTTPException(400, str(e))


@router.delete("/plugins/{name}")
async def remove_plugin(name: str) -> dict:
    if not plugins.delete_plugin(name):
        raise HTTPException(404, "plugin not found")
    return {"ok": True}


@router.get("/sources")
async def discover_sources() -> dict:
    return sources.discover()


@router.get("/cache/stats")
async def cache_stats() -> dict:
    return cache.stats()


@router.post("/cache/clear")
async def cache_clear() -> dict:
    return {"removed": cache.clear()}


@router.get("/backups")
async def list_backups() -> list[dict]:
    return backup.list_backups()


@router.post("/backups")
async def create_backup(payload: dict | None = None) -> dict:
    label = "manual"
    if payload and str(payload.get("label") or "").strip():
        label = "".join(c for c in str(payload["label"]) if c.isalnum())[:30] or "manual"
    try:
        return backup.create_backup(label)
    except OSError as e:
        raise HTTPException(500, str(e))


@router.post("/backups/restore")
async def restore_backup(payload: dict) -> dict:
    name = str(payload.get("file") or "").strip()
    try:
        return backup.restore(name, confirm=bool(payload.get("confirm")))
    except (ValueError, FileNotFoundError, OSError) as e:
        raise HTTPException(400, str(e))


@router.get("/audit")
async def audit_rows(limit: int = 200) -> list[dict]:
    return audit.rows(limit=max(1, min(limit, 1000)))


@router.post("/locks/{name}/acquire")
async def acquire_lock(name: str, payload: dict) -> dict:
    owner = str(payload.get("owner") or "").strip()
    if not owner:
        raise HTTPException(400, "owner required")
    try:
        return resources.acquire(name, owner,
                                 ttl_s=int(payload.get("ttl_s") or 600))
    except FileExistsError as e:
        raise HTTPException(409, str(e))


@router.post("/locks/{name}/heartbeat")
async def heartbeat_lock(name: str, payload: dict) -> dict:
    try:
        return resources.heartbeat(name, str(payload.get("owner") or ""),
                                   ttl_s=int(payload.get("ttl_s") or 600))
    except (FileNotFoundError, PermissionError) as e:
        raise HTTPException(409, str(e))


@router.post("/locks/{name}/release")
async def release_lock(name: str, payload: dict) -> dict:
    return {"ok": resources.release(name, str(payload.get("owner") or ""))}


@router.get("/locks")
async def active_locks() -> dict:
    return resources.active()


@router.post("/tasks/{task_id}/feedback")
async def task_feedback(task_id: str, payload: dict) -> dict:
    t = store.read_task(task_id)
    if not t:
        raise HTTPException(404, "task not found")
    try:
        score = float(payload.get("score"))
    except (TypeError, ValueError):
        raise HTTPException(400, "score must be number")
    if not -1.0 <= score <= 1.0:
        raise HTTPException(400, "score must be between -1 and 1")
    fields = {
        "feedback_score": score,
        "feedback_comment": str(payload.get("comment") or "")[:1000],
        "feedback_actor": str(payload.get("actor") or "owner"),
    }
    updated = store.update_task(task_id, **fields)
    if updated.get("skill") and score:
        try:
            from server import store as st
            st.append_experience(updated["skill"], task_id,
                                 f"обратная связь владельца: {score:+.1f}; "
                                 + fields["feedback_comment"])
        except (KeyError, OSError, ValueError):
            pass
    audit.record("task.feedback", actor=fields["feedback_actor"], resource=task_id,
                 result=str(score), comment=fields["feedback_comment"][:200])
    return updated


@router.get("/metrics/success")
async def metrics_success() -> dict:
    """Метрики успеха ассистента (11 показателей, T524): текущий расчёт
    + зафиксированный baseline + количественные цели (если baseline есть)."""
    from server import success_metrics
    current = success_metrics.compute()
    baseline_doc = success_metrics.read_baseline()
    return {
        "current": current,
        "baseline": (baseline_doc or {}).get("baseline"),
        "captured_at": (baseline_doc or {}).get("captured_at"),
        "goals": (baseline_doc or {}).get("goals") or {},
    }


@router.post("/metrics/success/baseline")
async def metrics_success_baseline(payload: dict) -> dict:
    """Зафиксировать/обновить baseline метрик успеха. payload: {replace?: bool}."""
    from server import success_metrics
    data = success_metrics.compute()
    doc = success_metrics.write_baseline(
        goals=success_metrics.goals_document(data),
        replace=bool(payload.get("replace")))
    audit.record("metrics.baseline", actor=str(payload.get("actor") or "owner"),
                 resource=str(success_metrics.baseline_path()),
                 result="captured_at=%s" % doc.get("captured_at"))
    return doc
