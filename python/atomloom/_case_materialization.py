"""Closed receipt for a pure, pinned local case materializer."""
from __future__ import annotations

from dataclasses import dataclass
import os
from typing import Literal

from . import EngineError, _SHA256, _local_path

_Path = str | os.PathLike[str]


@dataclass(frozen=True)
class CaseMaterializationReceipt:
    schema: Literal[1]
    status: Literal["reproduced"]
    case_count: int


def materialization_args(materializer: _Path, inputs: _Path, cases: _Path,
                         expect_plan: str, expect_inputs: str, expect_cases: str) -> list[str]:
    pins = (expect_plan, expect_inputs, expect_cases)
    if any(type(p) is not str or not _SHA256.fullmatch(p) for p in pins):
        raise EngineError("invalid_input")
    paths = None
    try:
        paths = [_local_path(p) for p in (materializer, inputs, cases)]
    except EngineError:
        pass
    if paths is None:
        raise EngineError("invalid_input")
    argv = ["verify-case-materialization", "--profile", "v1"]
    for flag, path, pin in zip(("--materializer", "--inputs", "--cases"), paths, pins):
        argv.extend((flag, path, pin))
    return argv


def materialization_receipt(raw: object) -> CaseMaterializationReceipt:
    if (type(raw) is not dict or raw.keys() != {"schema", "status", "case_count"}
            or type(raw["schema"]) is not int or raw["schema"] != 1
            or type(raw["status"]) is not str or raw["status"] != "reproduced"
            or type(raw["case_count"]) is not int or not 1 <= raw["case_count"] <= 64):
        raise EngineError("invalid_engine_response")
    return CaseMaterializationReceipt(1, "reproduced", raw["case_count"])
