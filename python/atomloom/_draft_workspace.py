"""Compile-only Studio Workspace from independently pinned local files."""
from __future__ import annotations

from hashlib import sha256
import os

from . import EngineError, _SHA256, _decode_strict_json, _local_path
from ._bounded_cli import _NATIVE_ERRORS

# Native limits the escaped Preview body to 1MiB. The Workspace uses the
# same escaped strings plus fixed framing (<256 additional bytes).
DRAFT_WORKSPACE_LIMIT = (1 << 20) + 256


def draft_workspace_args(formula, inputs, file_pin, plan_pin, inputs_pin) -> list[str]:
    if any(type(pin) is not str or not _SHA256.fullmatch(pin) for pin in (file_pin, plan_pin, inputs_pin)):
        raise EngineError("invalid_input")
    paths = []
    try:
        for value in (formula, inputs):
            name = os.fspath(value)
            if type(name) is not str or name == "-" or name.startswith("--"):
                raise ValueError
            path = _local_path(name)
            if len(os.fsencode(path)) > 4096:
                raise ValueError
            paths.append(path)
    except (TypeError, ValueError, OSError, EngineError):
        raise EngineError("invalid_input") from None
    return [
        "draft-workspace", *paths, "--expect-file", file_pin, "--expect-plan", plan_pin,
        "--expect-inputs", inputs_pin,
    ]


def draft_workspace_artifact(raw: bytes, file_pin: str, inputs_pin: str) -> bytes:
    # Ordinary draft-workspace always verifies both file pins.
    if type(file_pin) is not str or _SHA256.fullmatch(file_pin) is None:
        raise EngineError("invalid_engine_response")
    return _workspace_artifact(raw, inputs_pin, file_pin=file_pin)


def _workspace_artifact(raw: bytes, inputs_pin: str, *, file_pin: str | None,
                        formula_limit: int = 256 << 10) -> bytes:
    """Decode exact standalone Workspace transport; source pin when present."""
    try:
        if (type(raw) is bytes and len(raw) <= DRAFT_WORKSPACE_LIMIT and raw.startswith(b"{")
                and raw.endswith(b"}\n") and b"\n" not in raw[:-1] and b"\r" not in raw):
            workspace = _decode_strict_json(raw[:-1])
            if (type(workspace) is dict and workspace.keys() == {"format", "version", "formula", "inputs"}
                    and workspace["format"] == "atomloom.studio.workspace"
                    and type(workspace["version"]) is int and workspace["version"] == 1
                    and type(workspace["formula"]) is str and type(workspace["inputs"]) is str):
                formula = workspace["formula"].encode("utf-8")
                inputs = workspace["inputs"].encode("utf-8")
                if (0 < len(formula) <= formula_limit and 0 < len(inputs) <= 512 << 10
                        and (file_pin is None or sha256(formula).hexdigest() == file_pin)
                        and sha256(inputs).hexdigest() == inputs_pin):
                    doc = _decode_strict_json(formula)
                    if (type(doc) is dict and doc.keys() == {"schema", "name", "inputs", "steps", "outputs"}
                            and type(doc["schema"]) is int and doc["schema"] == 1
                            and type(doc["name"]) is str and bool(doc["name"])
                            and type(doc["inputs"]) is dict and type(doc["steps"]) is list
                            and type(doc["outputs"]) is dict and type(_decode_strict_json(inputs)) is dict):
                        # Preserve original transport, including the Go escaping
                        # and terminal LF; inner JSON was inspected, not rebuilt.
                        return raw
    except (ValueError, UnicodeError, RecursionError):
        pass
    raise EngineError("invalid_engine_response")


def draft_workspace_response(code: int, stdout: bytes, stderr: bytes,
                             file_pin: str, inputs_pin: str) -> bytes:
    if code:
        error = None
        try:
            error = _decode_strict_json(stderr)
        except (ValueError, UnicodeError, RecursionError):
            pass
        native = error.get("code") if type(error) is dict else None
        raise EngineError(native if type(native) is str and native in _NATIVE_ERRORS else "engine_failed")
    if stderr:
        raise EngineError("invalid_engine_response")
    return draft_workspace_artifact(stdout, file_pin, inputs_pin)
