"""Compile-only, exact private Workspace artifacts."""
from __future__ import annotations

import os

from . import EngineError, _SHA256, _decode_strict_json, _local_path
from ._bounded_cli import _NATIVE_ERRORS

WORKSPACE_REPLY_LIMIT = 4 << 20


def workspace_next_args(path, result, workspace_pin, plan_pin, result_pin, output, input_port):
    for pin in (workspace_pin, plan_pin, result_pin):
        if type(pin) is not str or not _SHA256.fullmatch(pin):
            raise EngineError("invalid_input")
    for port in (output, input_port):
        if type(port) is not str or not port or port.startswith("--") or "\x00" in port:
            raise EngineError("invalid_input")
        try:
            if len(port.encode("utf-8")) > 256:
                raise EngineError("invalid_input")
        except UnicodeError:
            raise EngineError("invalid_input") from None
    if os.name != "posix":
        raise EngineError("policy_denied")
    try:
        raw_paths = (os.fspath(path), os.fspath(result))
        if any(type(name) is not str or name == "-" or name.startswith("--") for name in raw_paths):
            raise EngineError("invalid_input")
        workspace_path, result_path = map(_local_path, raw_paths)
    except (EngineError, TypeError, ValueError, OSError):
        raise EngineError("invalid_input") from None
    if any(name == "-" or name.startswith("--") for name in (workspace_path, result_path)):
        raise EngineError("invalid_input")
    return ["workspace-next", workspace_path, "--expect-workspace", workspace_pin,
            "--expect-plan", plan_pin, "--result", result_path, "--expect-result", result_pin,
            "--output", output, "--input", input_port]


def workspace_next_artifact(raw: bytes) -> bytes:
    valid = False
    try:
        if (type(raw) is bytes and len(raw) <= WORKSPACE_REPLY_LIMIT and
                raw.startswith(b"{") and raw.endswith(b"}\n") and
                b"\n" not in raw[:-1] and b"\r" not in raw):
            result = _decode_strict_json(raw[:-1])
            if (type(result) is dict and result.keys() == {"format","version","formula","inputs"}
                    and result["format"] == "atomloom.studio.workspace"
                    and type(result["version"]) is int and result["version"] == 1
                    and type(result["formula"]) is str and result["formula"].strip()
                    and len(result["formula"].encode("utf-8")) <= 256 << 10
                    and type(result["inputs"]) is str):
                payload = result["inputs"].encode("utf-8")
                valid = len(payload) <= 512 << 10 and type(_decode_strict_json(payload)) is dict
    except (ValueError, UnicodeError, RecursionError):
        pass
    if not valid:
        raise EngineError("invalid_engine_response")
    return raw


def workspace_next_response(code: int, stdout: bytes, stderr: bytes) -> bytes:
    if code:
        try:
            error = _decode_strict_json(stderr)
        except (ValueError, UnicodeError, RecursionError):
            error = None
        native = error.get("code") if type(error) is dict else None
        raise EngineError(native if type(native) is str and native in _NATIVE_ERRORS else "engine_failed")
    if stderr:
        raise EngineError("invalid_engine_response")
    return workspace_next_artifact(stdout)
