"""Exact optional two-method API artifact from the stock local authoring CLI."""
from __future__ import annotations

from dataclasses import dataclass
import os
import re

from . import EngineError, _decode_strict_json
from ._bounded_cli import _NATIVE_ERRORS
from ._workspace_app import WORKSPACE_APP_REPLY_LIMIT, _formula_shape, workspace_app_args

_NAME = re.compile(r"[a-z][a-z0-9_]{0,31}")


@dataclass(frozen=True)
class WorkspaceAppMethod:
    name: str
    workspace: str | os.PathLike[str]
    expect_workspace: str
    expect_plan: str
    output: str


def workspace_app_pair_args(name: str, first: WorkspaceAppMethod, second: WorkspaceAppMethod) -> list[str]:
    if (type(name) is not str or not _NAME.fullmatch(name)
            or any(type(method) is not WorkspaceAppMethod or type(method.name) is not str
                   or not _NAME.fullmatch(method.name) for method in (first,second))):
        raise EngineError("invalid_input")
    if first.name == second.name:
        raise EngineError("conflict")
    args = ["workspace-app-pair",name]
    for method in first, second:
        # Reuse the one-route author's checked local Workspace operand and its pin validation.
        _, path, *_ = workspace_app_args(
            method.workspace, method.expect_workspace, method.expect_plan, method.output, False,
        )
        args.extend(("--method",method.name,path,method.expect_workspace,method.expect_plan,method.output))
    return args


def workspace_app_pair_artifact(raw: bytes, name: str, first: WorkspaceAppMethod, second: WorkspaceAppMethod) -> bytes:
    data = None
    try:
        if (type(raw) is bytes and len(raw) <= WORKSPACE_APP_REPLY_LIMIT and raw.startswith(b"{")
                and raw.endswith(b"}\n") and b"\n" not in raw[:-1] and b"\r" not in raw):
            data = _decode_strict_json(raw[:-1])
    except (UnicodeError, ValueError, RecursionError):
        pass
    bad = EngineError("invalid_engine_response")
    if (type(data) is not dict or data.keys() != {"schema","name","operations","routes"}
            or type(data["schema"]) is not int or data["schema"] != 1 or data["name"] != name
            or type(data["operations"]) is not dict):
        raise bad
    methods = sorted((first,second),key=lambda method:method.name)
    keys = ["local.workspace_"+m.name+"@1.0.0" for m in methods]
    if data["operations"].keys() != set(keys) or data["routes"] != [
        {"method":"POST","path":"/api/v1/"+m.name,"use":key,"format":"json","output":m.output}
        for m,key in zip(methods,keys)
    ]:
        raise bad
    for method,key in zip(methods,keys):
        formula = data["operations"][key]
        if not _formula_shape(formula) or method.output not in formula["outputs"]:
            raise bad
    return raw


def workspace_app_pair_response(code: int, stdout: bytes, stderr: bytes, name: str,
                                first: WorkspaceAppMethod, second: WorkspaceAppMethod) -> bytes:
    if code:
        data = None
        try:
            data = _decode_strict_json(stderr)
        except (UnicodeError, ValueError, RecursionError):
            pass
        native = data.get("code") if type(data) is dict else None
        raise EngineError(native if type(native) is str and native in _NATIVE_ERRORS else "engine_failed")
    if stderr:
        raise EngineError("invalid_engine_response")
    return workspace_app_pair_artifact(stdout,name,first,second)
