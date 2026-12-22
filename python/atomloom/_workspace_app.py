"""Exact one-method local API artifact produced by the stock workspace exporter."""
from __future__ import annotations

import os

from . import EngineError, _PORT_NAME, _SHA256, _decode_strict_json, _local_path, _operation_key
from ._bounded_cli import _NATIVE_ERRORS

WORKSPACE_APP_REPLY_LIMIT = (1 << 20) + 1
_OPERATION = "local.workspace_entry@1.0.0"


def workspace_app_args(path, workspace_pin, plan_pin, output, bundle) -> list[str]:
    if (any(type(pin) is not str or not _SHA256.fullmatch(pin) for pin in (workspace_pin,plan_pin))
            or type(output) is not str or not _PORT_NAME.fullmatch(output) or type(bundle) is not bool):
        raise EngineError("invalid_input")
    try:
        unqualified = os.fspath(path)
        if type(unqualified) is not str or unqualified == "-" or unqualified.startswith("--"):
            raise ValueError
        source = _local_path(unqualified)
        if len(os.fsencode(source)) > 4096:
            raise ValueError
    except (EngineError, OSError, TypeError, ValueError):
        raise EngineError("invalid_input") from None
    args = ["workspace-app", source, "--expect-workspace", workspace_pin,
            "--expect-plan", plan_pin, "--output", output]
    if bundle:
        args.append("--bundle")
    return args


def _formula_shape(value) -> bool:
    return (type(value) is dict and value.keys() == {"schema", "name", "inputs", "steps", "outputs"}
            and type(value["schema"]) is int and value["schema"] == 1
            and type(value["name"]) is str and bool(value["name"])
            and type(value["inputs"]) is dict and type(value["outputs"]) is dict and type(value["steps"]) is list)


def workspace_app_artifact(raw: bytes, output: str, bundle: bool) -> bytes:
    data = None
    try:
        if (type(raw) is bytes and len(raw) <= WORKSPACE_APP_REPLY_LIMIT and raw.startswith(b"{")
                and raw.endswith(b"}\n") and b"\n" not in raw[:-1] and b"\r" not in raw):
            data = _decode_strict_json(raw)
    except (UnicodeError, ValueError, RecursionError):
        pass
    bad = EngineError("invalid_engine_response")
    if (type(data) is not dict or data.keys() != {"schema", "name", "operations", "routes"}
            or type(data["schema"]) is not int or data["schema"] != 1 or data["name"] != "workspace-app"
            or type(data["operations"]) is not dict or data["operations"].keys() != {_OPERATION}
            or data["routes"] != [{"method":"POST","path":"/api/run","use":_OPERATION,"format":"json","output":output}]):
        raise bad
    doc = data["operations"][_OPERATION]
    if bundle:
        if (type(doc) is not dict or doc.keys() != {"schema", "entry", "definitions"}
                or type(doc["schema"]) is not int or doc["schema"] != 1
                or not _formula_shape(doc["entry"]) or type(doc["definitions"]) is not dict
                or not 1 <= len(doc["definitions"]) <= 24 or _OPERATION in doc["definitions"]
                or any(not _operation_key(key) or not _formula_shape(item)
                       for key,item in doc["definitions"].items())):
            raise bad
        entry = doc["entry"]
    else:
        if not _formula_shape(doc):
            raise bad
        entry = doc
    if output not in entry["outputs"]:
        raise bad
    return raw


def workspace_app_response(code: int, stdout: bytes, stderr: bytes, output: str, bundle: bool) -> bytes:
    if code:
        obj = None
        try:
            obj = _decode_strict_json(stderr)
        except (UnicodeError, ValueError, RecursionError):
            pass
        native = obj.get("code") if type(obj) is dict else None
        raise EngineError(native if type(native) is str and native in _NATIVE_ERRORS else "engine_failed")
    if stderr:
        raise EngineError("invalid_engine_response")
    return workspace_app_artifact(stdout, output, bundle)
