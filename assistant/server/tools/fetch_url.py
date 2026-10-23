from server.bridge import FetchReq, _run_fetch
from server.tools.registry import register


@register("fetch_url", "Получить содержимое URL (GET) — внешняя сеть через сервер",
          {"url": {"type": "string"}}, ["url"])
def handler(args: dict, ctx: dict):
    res = _run_fetch(FetchReq(url=args["url"], method="GET"))
    if not res.get("ok"):
        raise RuntimeError(res.get("error", "fetch failed"))
    return {"status_code": res["status_code"], "body": res["body"]}
