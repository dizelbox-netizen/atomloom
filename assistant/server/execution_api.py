from fastapi import APIRouter, HTTPException

from server import checkpoints, execution, leases, store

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
