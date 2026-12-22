"""Immutable projection of a caller-pinned current WATCH result."""
from __future__ import annotations

from dataclasses import dataclass, field
import os
from types import MappingProxyType
from typing import Mapping, Union

from . import EngineError, _WATCH_LAST_UNIX_SECOND, _watch_args, _watch_inspect_error
from ._queue_pinned_result import _wire_bytes

_Path = str | os.PathLike[str]
WatchResultValue = Union[None, bool, int, str, tuple["WatchResultValue", ...], Mapping[str, "WatchResultValue"]]


@dataclass(frozen=True)
class WatchResult:
    """One matched current result. Objects and arrays are deeply read-only."""

    slot: int
    tick: int
    result: WatchResultValue = field(repr=False)


def watch_result_args(store: _Path, formula: _Path, every_seconds: int, expect_plan: str,
                      expect_slot: int, expect_tick: int, initial: _Path | None,
                      config: _Path | None) -> list[str]:
    if (type(expect_slot) is not int or not 0 <= expect_slot <= _WATCH_LAST_UNIX_SECOND
            or type(expect_tick) is not int or not 1 <= expect_tick < 1 << 63):
        raise EngineError("invalid_input")
    try:
        args = _watch_args("--result", store, formula, every_seconds, expect_plan, initial, config)
    except EngineError:
        pass
    else:
        return [*args, "--expect-slot", str(expect_slot), "--expect-tick", str(expect_tick)]
    raise EngineError("invalid_input")


def watch_result_error(error: EngineError) -> EngineError:
    if type(error.code) is not str:
        return EngineError("invalid_engine_response")
    return _watch_inspect_error(error)


def _freeze(value) -> WatchResultValue:
    if type(value) is dict:
        return MappingProxyType({key: _freeze(item) for key, item in value.items()})
    if type(value) is list:
        return tuple(_freeze(item) for item in value)
    return value


def watch_result_report(raw: object, slot: int, tick: int) -> WatchResult:
    if (type(raw) is not dict or raw.keys() != {"slot", "tick", "result"}
            or type(raw["slot"]) is not int or raw["slot"] != slot
            or type(raw["tick"]) is not int or raw["tick"] != tick):
        raise EngineError("invalid_engine_response")
    try:
        # Native standalone checkpoint stores the result inside a <=128 KiB
        # closed payload; its strict JSON decoder also caps nesting at 48.
        _wire_bytes(raw["result"], 1, 128 << 10)
    except (ValueError, UnicodeError, RecursionError):
        pass
    else:
        return WatchResult(slot, tick, _freeze(raw["result"]))
    raise EngineError("invalid_engine_response")
