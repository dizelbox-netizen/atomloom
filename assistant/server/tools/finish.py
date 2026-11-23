from server import checkpoints, leases, queue_service, store
from server.tools.registry import register


# Схема отражает реальный контракт: большие модели шлют ok:true|false,
# малые (qwen3 и т.п.) — status: done|blocked; result обязателен всегда
# (схема проверяется в dispatch, assistant-007/T742).
@register("finish", "Завершить решение: ok=true|false (или status=done|blocked) и краткий result",
          {"ok": {"type": "boolean"},
           "status": {"type": "string"},
           "result": {"type": "string"}}, ["result"])
def handler(args: dict, ctx: dict):
    task_id = ctx.get("task_id")
    # большие модели шлют ok: true|false, малые (qwen3 и т.п.) — status: done|blocked
    ok = bool(args.get("ok"))
    status = args.get("status") if args.get("status") in ("done", "blocked") \
        else ("done" if ok else "blocked")
    with leases._LOCK:
        owner = leases.info(task_id)
        if owner:
            leases.heartbeat(task_id, ctx.get("agent") or owner.get("agent") or "engine",
                             run_id=ctx.get("run_id"))
        elif (store.read_task(task_id) or {}).get("run_id"):
            raise leases.LeaseHeld("Аренда попытки утрачена; завершение без актуального claim запрещено")
        if status == "done":
            checkpoints.assert_complete(task_id)
        old = store.read_task(task_id) or {}
        store.update_task(task_id, status=status, result=str(args.get("result") or ""))
        if old.get("status") != status:
            queue_service.append_history(task_id, from_status=old.get("status"), to_status=status,
                actor=ctx.get("agent") or "engine", reason="finish", run_id=ctx.get("run_id") or "")
    return {"status": status}
