"""Strict owner-side boundary for one explicitly pinned committed result."""
from __future__ import annotations

from dataclasses import dataclass
import json
import os
from typing import Literal

from . import EngineError, _JSONValue
from ._queue_control import queue_match_job_args

_MAX_OUTPUT = 512 << 10


@dataclass(frozen=True)
class QueuePinnedResult:
    job: str
    status: Literal["succeeded"]
    attempt: int
    result: dict[str, _JSONValue]


def queue_pinned_result_args(directory: str | os.PathLike[str], job: str, plan: str, task: str) -> list[str]:
    args = queue_match_job_args(directory, job, plan, task)
    args[0] = "queue-result-pinned"
    return args


def _wire_bytes(value: object, depth: int, room: int) -> int:
    """Count Go's canonical JSON bytes and reject out-of-profile values."""
    if room < 1 or depth > 48:
        raise ValueError("outside result limits")
    if type(value) is str:
        if len(value)+2 > room:
            raise ValueError("outside result limits")
        escaped = json.dumps(value, ensure_ascii=False)
        count = len(escaped.encode("utf-8"))
        # Go encoding/json additionally escapes HTML metacharacters and
        # the two JavaScript separators, including in map keys.
        count += sum(5*value.count(c) for c in "<>&")
        count += 3*(value.count("\u2028")+value.count("\u2029"))
    elif value is None:
        count = 4
    elif type(value) is bool:
        count = 4 if value else 5
    elif type(value) is int and -(1 << 63) <= value < (1 << 63):
        count = len(str(value))
    elif type(value) is list:
        count = 2 + max(len(value)-1, 0)
        for item in value:
            count += _wire_bytes(item, depth+1, room-count)
    elif type(value) is dict:
        count = 2 + len(value) + max(len(value)-1, 0)
        for key, item in value.items():
            if type(key) is not str:
                raise ValueError("invalid result key")
            count += _wire_bytes(key, depth, room-count)
            count += _wire_bytes(item, depth+1, room-count)
    else:
        raise ValueError("invalid result kind")
    if count > room:
        raise ValueError("outside result limits")
    return count


def queue_pinned_result(raw: object, job: str) -> QueuePinnedResult:
    if (type(raw) is not dict or len(raw) != 4 or any(type(k) is not str for k in raw)
            or raw.keys() != {"job", "status", "attempt", "result"}
            or type(raw["job"]) is not str or raw["job"] != job
            or type(raw["status"]) is not str or raw["status"] != "succeeded"
            or type(raw["attempt"]) is not int or not 1 <= raw["attempt"] <= 16
            or type(raw["result"]) is not dict):
        raise EngineError("invalid_engine_response")
    try:
        _wire_bytes(raw["result"], 0, _MAX_OUTPUT)
    except (ValueError, UnicodeError, RecursionError):
        pass
    else:
        return QueuePinnedResult(job, "succeeded", raw["attempt"], raw["result"])
    raise EngineError("invalid_engine_response")
