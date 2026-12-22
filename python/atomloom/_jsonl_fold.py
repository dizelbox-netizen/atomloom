"""Bounded POSIX transport for a final-only native JSONL reducer."""
from __future__ import annotations

from dataclasses import dataclass, field
import json
import os
import stat
from typing import BinaryIO

from ._bounded_cli import read_process
from . import EngineError, _JSONValue, _SHA256, _decode_strict_json, _local_path

_MAX_RECORDS = 100_000
_MAX_INPUT = 64 << 20
_MAX_STATE = 64 << 10
_MAX_STATE_DEPTH = 48
_MAX_STDOUT = _MAX_STATE + 64


@dataclass(frozen=True)
class JSONLFoldResult:
    """Only the terminal count and state from one successful local fold."""

    records: int
    state: dict[str, _JSONValue] = field(repr=False)


def _open_input(path: str) -> BinaryIO:
    try:
        fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    except OSError:
        raise EngineError("invalid_input") from None
    try:
        info = os.fstat(fd)
        if not stat.S_ISREG(info.st_mode):
            raise EngineError("invalid_input")
        if info.st_size > _MAX_INPUT:
            raise EngineError("limit")
        return os.fdopen(fd, "rb")
    except OSError:
        os.close(fd)
        raise EngineError("transport_failed") from None
    except BaseException:
        os.close(fd)
        raise


def _receipt(raw: bytes, max_records: int) -> JSONLFoldResult:
    reject = EngineError("invalid_engine_response")
    if not raw.endswith(b"\n") or raw.count(b"\n") != 1 or b"\r" in raw:
        raise reject
    try:
        data = _decode_strict_json(raw)
        if (type(data) is not dict or data.keys() != {"records", "state"}
                or type(data["records"]) is not int or not 0 <= data["records"] <= max_records
                or type(data["state"]) is not dict):
            raise reject
        # Native Decode starts at depth zero for a standalone state (the
        # SDK receipt envelope is not part of that depth). Even a scalar
        # or empty child at depth 49 is outside the format.
        pending = [(data["state"], 0)]
        while pending:
            value, depth = pending.pop()
            if depth > _MAX_STATE_DEPTH:
                raise reject
            if type(value) is dict:
                pending.extend((child, depth + 1) for child in value.values())
            elif type(value) is list:
                pending.extend((child, depth + 1) for child in value)
        # Match Go's compact UTF-8 encoding cap, including HTML and separator escapes.
        state = json.dumps(data["state"], ensure_ascii=False, separators=(",", ":"), allow_nan=False)
        size = len(state.encode("utf-8"))
        size += sum(state.count(char) * (6 - len(char.encode("utf-8")))
                    for char in ("&", "<", ">", "\u2028", "\u2029"))
        if size > _MAX_STATE:
            raise reject
    except (TypeError, ValueError, UnicodeError, RecursionError):
        raise reject from None
    return JSONLFoldResult(data["records"], data["state"])


def fold_jsonl_file(binary: str, timeout: float, formula: str | os.PathLike[str],
                    initial: str | os.PathLike[str], records_file: str | os.PathLike[str],
                    expect_plan: str, max_records: int) -> JSONLFoldResult:
    if os.name != "posix" or not hasattr(os, "O_NOFOLLOW"):
        raise EngineError("engine_unavailable")
    if (type(expect_plan) is not str or not _SHA256.fullmatch(expect_plan)
            or type(max_records) is not int or not 1 <= max_records <= _MAX_RECORDS):
        raise EngineError("invalid_input")
    args = ["fold-jsonl", _local_path(formula), "--expect-plan", expect_plan,
            "--initial", _local_path(initial), "--max-records", str(max_records)]
    with _open_input(_local_path(records_file)) as source:
        raw = read_process(binary, args, timeout, stdout_limit=_MAX_STDOUT, source=source)
    return _receipt(raw, max_records)
