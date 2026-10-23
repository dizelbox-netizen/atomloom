from server.tools.registry import _resolve, register


@register("write_file", "Создать или перезаписать файл внутри assistant/",
          {"path": {"type": "string"},
           "content": {"type": "string"}}, ["path", "content"])
def handler(args: dict, ctx: dict):
    p = _resolve(args["path"])
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(args["content"], encoding="utf-8")
    return {"wrote": p.name}
