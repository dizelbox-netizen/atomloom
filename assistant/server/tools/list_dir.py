from server.tools.registry import _resolve, register


@register("list_dir", "Список файлов и каталогов внутри assistant/ (путь от корня)",
          {"path": {"type": "string", "default": "."}}, ["path"])
def handler(args: dict, ctx: dict):
    p = _resolve(args.get("path") or ".")
    if not p.is_dir():
        raise NotADirectoryError(str(p))
    entries = []
    for child in sorted(p.iterdir()):
        entries.append({"name": child.name, "dir": child.is_dir(),
                        "size": child.stat().st_size if child.is_file() else None})
    return {"entries": entries}
