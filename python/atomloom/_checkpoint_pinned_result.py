"""One final result from an explicitly selected private local checkpoint."""
from __future__ import annotations

from copy import deepcopy
from dataclasses import dataclass, field
import os
from typing import Literal

from . import EngineError, _JSONValue, _SHA256, _checkpoint_numbers, _checkpoint_status_report, _local_run_args
from ._queue_pinned_result import _wire_bytes

_MAX_RESULT_BYTES = 1 << 20
MAX_CHECKPOINT_RESULT_REPLY = _MAX_RESULT_BYTES + 1024
_STATUS = ("id", "plan_sha256", "revision", "completed", "total", "done")


@dataclass(frozen=True)
class CheckpointPinnedResult:
    """Final checkpoint metadata and detached result; the result is omitted from repr."""

    id: str
    plan_sha256: str
    revision: int
    completed: int
    total: int
    done: Literal[True]
    result: dict[str, _JSONValue] = field(repr=False)


def checkpoint_pinned_result_args(
    store: str | os.PathLike[str], id: str, expect_plan: str, expect_revision: int,
) -> list[str]:
    if type(expect_plan) is not str or not _SHA256.fullmatch(expect_plan) or type(id) is not str:
        raise EngineError("invalid_input")
    revision_args = _checkpoint_numbers(("--expect-revision", expect_revision, (1 << 64) - 1))
    args = None
    try:
        args = _local_run_args("checkpoint-result-pinned", store, id)
    except EngineError:
        pass
    if args is None:
        raise EngineError("invalid_input")
    return args + ["--expect-plan", expect_plan] + revision_args


def checkpoint_pinned_result(raw: object, id: str, plan: str, revision: int) -> CheckpointPinnedResult:
    if (type(raw) is not dict or any(type(k) is not str for k in raw)
            or raw.keys() != {*_STATUS, "result"} or raw["done"] is not True
            or type(raw["id"]) is not str or type(raw["plan_sha256"]) is not str
            or type(raw["result"]) is not dict):
        raise EngineError("invalid_engine_response")
    status = _checkpoint_status_report({k: raw[k] for k in _STATUS}, id, plan, revision)
    try:
        _wire_bytes(raw["result"], 0, _MAX_RESULT_BYTES)
    except (ValueError, UnicodeError, RecursionError):
        pass
    else:
        return CheckpointPinnedResult(id, plan, revision, status["completed"], status["total"],
                                      True, deepcopy(raw["result"]))
    raise EngineError("invalid_engine_response")
