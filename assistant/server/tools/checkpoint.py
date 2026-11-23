from server import checkpoints
from server.tools.registry import register


@register("checkpoint", "Сохранить до/после действия; проверить исход перед повтором",
          {"action": {"type": "string"}, "phase": {"type": "string"},
           "idempotency_key": {"type": "string"}, "intention": {}, "response": {},
           "postcondition": {"type": "string"}, "verified": {"type": "boolean"},
           "outcome": {"type": "string"}}, ["action", "phase", "idempotency_key"])
def handler(args: dict, ctx: dict):
    return checkpoints.record(
        ctx.get("task_id"), ctx.get("run_id"), args["action"], phase=args["phase"],
        idempotency_key=args["idempotency_key"], intention=args.get("intention"),
        response=args.get("response"), postcondition=args.get("postcondition"),
        verified=args.get("verified"), outcome=args.get("outcome") or "")


@register("resume", "Получить подтверждённые действия, несверенные исходы и оставшийся план", {}, [])
def resume(args: dict, ctx: dict):
    return checkpoints.resume_context(ctx.get("task_id"))
