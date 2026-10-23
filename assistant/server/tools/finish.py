from server import store
from server.tools.registry import register


@register("finish", "Завершить решение: status=done|blocked и краткий result",
          {"ok": {"type": "boolean"},
           "result": {"type": "string"}}, ["ok", "result"])
def handler(args: dict, ctx: dict):
    task_id = ctx.get("task_id")
    # большие модели шлют ok: true|false, малые (qwen3 и т.п.) — status: done|blocked
    ok = bool(args.get("ok"))
    status = args.get("status") if args.get("status") in ("done", "blocked") \
        else ("done" if ok else "blocked")
    store.update_task(task_id, status=status, result=str(args.get("result") or ""))
    return {"status": status}
