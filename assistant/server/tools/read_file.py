from server import config
from server.tools.registry import _resolve, register


@register("read_file", "Прочитать файл внутри assistant/ (путь относительно корня)",
          {"path": {"type": "string"}}, ["path"])
def handler(args: dict, ctx: dict):
    p = _resolve(args["path"])
    if not p.is_file():
        raise FileNotFoundError(str(p))
    content = p.read_text(encoding="utf-8")
    if len(content) > config.TOOL_READ_MAX_BYTES:
        content = content[:config.TOOL_READ_MAX_BYTES] + "\n…(обрезано)"
    return {"content": content}
