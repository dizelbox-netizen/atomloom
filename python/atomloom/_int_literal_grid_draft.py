"""Immutable, compile-only draft from one explicitly chosen Lab grid row."""
from __future__ import annotations

from dataclasses import dataclass
import json
import os
from typing import Literal

from . import EngineError, _decode_strict_json, _local_path
from ._bounded_cli import _NATIVE_ERRORS
from ._int_literal_grid import _int, _object, _pin

_FORMULA_LIMIT = 256 << 10
GRID_DRAFT_REPLY_LIMIT = _FORMULA_LIMIT + 1024


@dataclass(frozen=True, slots=True)
class IntLiteralGridDraft:
    schema: Literal[1]
    status: Literal["int_literal_grid_draft"]
    incumbent_plan: str
    values: tuple[int, int]
    candidate_plan: str
    formula: bytes


def grid_draft_args(request, incumbent, report, request_pin, file_pin, report_pin, plan_pin,
                    first, second) -> list[str]:
    if (not all(_pin(pin) for pin in (request_pin, file_pin, report_pin, plan_pin))
            or not all(_int(n, -(1 << 63), (1 << 63) - 1) for n in (first, second))):
        raise EngineError("invalid_input")
    paths = []
    try:
        for value in (request, incumbent, report):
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
        "draft-int-literal-grid", *paths, "--expect-request", request_pin, "--expect-file",
        file_pin, "--expect-report", report_pin, "--expect-incumbent", plan_pin,
        "--first", str(first), "--second", str(second),
    ]


def grid_draft_report(raw: bytes, expected_plan: str, pair: tuple[int, int]) -> IntLiteralGridDraft:
    data = None
    try:
        if (type(raw) is bytes and len(raw) <= GRID_DRAFT_REPLY_LIMIT and raw.startswith(b"{")
                and raw.endswith(b"}}\n") and b"\n" not in raw[:-1] and b"\r" not in raw):
            data = _decode_strict_json(raw[:-1])
    except (ValueError, UnicodeError, RecursionError):
        pass
    bad = EngineError("invalid_engine_response")
    fields = ("schema", "status", "incumbent_plan", "values", "candidate_plan", "formula")
    if (not _object(data, set(fields)) or not _int(data["schema"], 1, 1)
            or data["status"] != "int_literal_grid_draft"
            or not _pin(data["incumbent_plan"]) or data["incumbent_plan"] != expected_plan
            or not _pin(candidate := data["candidate_plan"])
            or type(values := data["values"]) is not list or len(values) != 2
            or not all(_int(n, expected, expected) for n, expected in zip(values, pair))
            or not _object(formula := data["formula"], {"schema", "name", "inputs", "steps", "outputs"})
            or not _int(formula["schema"], 1, 1) or type(formula["name"]) is not str
            or not formula["name"] or type(formula["inputs"]) is not dict
            or type(formula["outputs"]) is not dict
            or type(steps := formula["steps"]) is not list or not steps):
        raise bad
    for step in steps:
        if (not (_object(step, {"id", "use", "with"}) or _object(step, {"id", "use", "with", "depends_on"}))
                or type(step["id"]) is not str or not step["id"]
                or type(step["use"]) is not str or not step["use"]
                or type(step["with"]) is not dict
                or ("depends_on" in step and (type(step["depends_on"]) is not list
                    or not all(type(dep) is str and dep for dep in step["depends_on"])))):
            raise bad
    # Only fixed ASCII metadata is re-encoded to delimit the final object.
    # Leave the compiled formula bytes untouched (Go escaping/key order).
    metadata = {key: data[key] for key in fields[:-1]}
    prefix = json.dumps(metadata, separators=(",", ":")).encode("ascii")[:-1] + b',"formula":'
    if not raw.startswith(prefix):
        raise bad
    exact = raw[len(prefix):-2]
    if not exact.startswith(b"{") or len(exact) > _FORMULA_LIMIT:
        raise bad
    return IntLiteralGridDraft(1, "int_literal_grid_draft", expected_plan, pair, candidate, exact)


def grid_draft_response(code: int, stdout: bytes, stderr: bytes, expected_plan: str,
                        pair: tuple[int, int]) -> IntLiteralGridDraft:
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
    return grid_draft_report(stdout, expected_plan, pair)
