from server import config
from server.bridge import ExecReq, _run_exec
from server.tools.registry import register


@register("bash", "Выполнить shell-команду (есть сеть машины, вне песочницы)",
          {"cmd": {"type": "string"},
           "cwd": {"type": "string", "default": ""},
           "timeout_s": {"type": "integer", "default": 60}},
          ["cmd"])
def handler(args: dict, ctx: dict):
    res = _run_exec(ExecReq(cmd=args["cmd"],
                            cwd=args.get("cwd") or str(config.ROOT),
                            timeout_s=int(args.get("timeout_s", 60))))
    if res.get("error") == "exec disabled":
        raise RuntimeError("exec disabled: BRIDGE_EXEC_ENABLED=false")
    return res
