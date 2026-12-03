from fastapi import APIRouter, HTTPException

from server import checkpoints, execution, leases, store, timeline

router = APIRouter(prefix="/api/tasks", tags=["execution"])


@router.get("/{task_id}/resume")
def resume_task(task_id: str):
    try:
        return checkpoints.resume_context(task_id)
    except KeyError:
        raise HTTPException(404, "task not found")
    except checkpoints.CheckpointConflict as error:
        raise HTTPException(409, {"code": error.code, "message": str(error)})


@router.get("/{task_id}/execution")
def execution_status(task_id: str):
    task = store.read_task(task_id)
    if not task:
        raise HTTPException(404, "task not found")
    return {"task_id": task_id, "budget": task.get("execution_budget") or {},
            "budget_scope": "engine", **execution.status(task_id)}


@router.put("/{task_id}/execution-budget")
def set_execution_budget(task_id: str, payload: dict):
    try:
        budget = execution.validate_budget(payload)
    except ValueError as error:
        raise HTTPException(400, str(error))
    with leases._LOCK:
        task = store.read_task(task_id)
        if not task:
            raise HTTPException(404, "task not found")
        if task.get("status") == "in_progress" or leases.info(task_id):
            raise HTTPException(409, "Меняйте лимиты между попытками, чтобы текущий запуск не потерял прогресс")
        store.update_task(task_id, execution_budget=budget)
    return {"task_id": task_id, "budget": budget, "budget_scope": "engine"}


@router.get("/{task_id}/timeline")
def task_timeline(task_id: str, cursor: int = 0, limit: int = timeline.DEFAULT_LIMIT,
                  kind: str = "all"):
    """Машина времени выполнения (T1498): append-only хроника по задаче.

    kind: all | errors | checkpoints | attempts. Пагинация курсором —
    длинные цепочки не отдаются целиком."""
    try:
        return timeline.timeline(task_id, cursor=cursor, limit=limit, kind=kind)
    except ValueError as error:
        raise HTTPException(400, str(error))
    except KeyError:
        raise HTTPException(404, "task not found")


@router.get("/{task_id}/attempts")
def task_attempts(task_id: str):
    """Попытки решения задачи (claim/release из истории + прогоны движка)."""
    try:
        return timeline.attempts(task_id)
    except ValueError as error:
        raise HTTPException(400, str(error))
    except KeyError:
        raise HTTPException(404, "task not found")


@router.get("/{task_id}/attempts/compare")
def task_attempts_compare(task_id: str, left: str = "", right: str = ""):
    """Сравнение двух попыток: что изменилось во входных условиях и результате."""
    try:
        return timeline.compare(task_id, left, right)
    except ValueError as error:
        raise HTTPException(400, str(error))
    except KeyError:
        raise HTTPException(404, "task not found")
