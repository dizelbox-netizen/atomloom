from server import store
from server.tools.registry import register


@register("log", "Дописать строку-шаг в runtime-лог задачи (видно в веб-морде)",
          {"line": {"type": "string"}}, ["line"])
def handler(args: dict, ctx: dict):
    line = args["line"]
    store.append_log(ctx.get("task_id", "task"), line)
    on_line = ctx.get("on_line")
    if on_line:
        on_line(line)
    return {"logged": True}
