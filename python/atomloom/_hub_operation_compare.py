"""Bounded reviewed Hub operation comparison over the strict native CLI."""
from __future__ import annotations

from dataclasses import dataclass
import os
from typing import Literal, cast

from . import EngineError, _SHA256, _local_path
from ._hub_review_compare import _KEY

_Path = str | os.PathLike[str]
_Outcome = Literal["correct", "wrong", "rejected"]
_OUTCOMES = ("correct", "wrong", "rejected")
_BINDINGS = ("operation", "baseline_plan_sha256", "candidate_plan_sha256", "cases_sha256")
_FIELDS = {"schema", *_BINDINGS, "regressions", "improvements", "cases"}


@dataclass(frozen=True)
class HubPackDependency:
    path: _Path
    manifest_sha256: str


@dataclass(frozen=True)
class HubPackRevision:
    target: _Path
    manifest_sha256: str
    plan_sha256: str
    dependencies: tuple[HubPackDependency, ...] = ()


@dataclass(frozen=True)
class HubPackOperationCase:
    case_index: int
    baseline: _Outcome
    candidate: _Outcome


@dataclass(frozen=True)
class HubPackOperationComparison:
    schema: Literal[1]
    operation: str
    baseline_plan_sha256: str
    candidate_plan_sha256: str
    cases_sha256: str
    regressions: int
    improvements: int
    cases: tuple[HubPackOperationCase, ...]


def _pin(pin: str) -> str:
    if type(pin) is not str or not _SHA256.fullmatch(pin):
        raise EngineError("invalid_input")
    return pin


def _path(path: _Path) -> str:
    local = None
    try:
        local = _local_path(path)
    except (EngineError, RecursionError):
        pass
    if local is None:
        raise EngineError("invalid_input")
    return local


def _revision(flag: str, revision: HubPackRevision) -> tuple[list[str], str]:
    if type(revision) is not HubPackRevision or type(revision.dependencies) is not tuple:
        raise EngineError("invalid_input")
    dependencies = revision.dependencies
    if len(dependencies) > 31:
        raise EngineError("limit")
    target, target_pin, plan_pin = _path(revision.target), _pin(revision.manifest_sha256), _pin(revision.plan_sha256)
    args = [flag, target, target_pin, plan_pin]
    paths, pins = {target}, {target_pin}
    for dep in dependencies:
        if type(dep) is not HubPackDependency:
            raise EngineError("invalid_input")
        path, pin = _path(dep.path), _pin(dep.manifest_sha256)
        if path in paths or pin in pins:
            raise EngineError("invalid_input")
        paths.add(path)
        pins.add(pin)
        args.extend((flag + "-pack", path, pin))
    return args, plan_pin


def hub_operation_compare_args(operation: str, cases: _Path, expect_cases: str,
                               baseline: HubPackRevision, candidate: HubPackRevision,
                               ) -> tuple[list[str], tuple[str, str, str, str]]:
    if (type(operation) is not str or len(operation) > 158
            or not (match := _KEY.fullmatch(operation)) or len(match.group(1)) > 128):
        raise EngineError("invalid_input")
    cases_pin = _pin(expect_cases)
    case_path = _path(cases)
    before, before_pin = _revision("--baseline", baseline)
    after, after_pin = _revision("--candidate", candidate)
    return (["compare-hub-pack-operation", "--profile", "v1", "--operation", operation,
             "--cases", case_path, cases_pin, *before, *after], (operation, before_pin, after_pin, cases_pin))


def hub_operation_comparison(raw: object, bindings: tuple[str, str, str, str]) -> HubPackOperationComparison:
    if (type(raw) is not dict or raw.keys() != _FIELDS
            or type(raw["schema"]) is not int or raw["schema"] != 1
            or any(type(raw[key]) is not str or raw[key] != value for key, value in zip(_BINDINGS, bindings))
            or type(rows := raw["cases"]) is not list or not 1 <= len(rows) <= 64
            or type(raw["regressions"]) is not int or type(raw["improvements"]) is not int):
        raise EngineError("invalid_engine_response")
    cases = []
    regressions = improvements = 0
    for i, row in enumerate(rows):
        if (type(row) is not dict or row.keys() != {"case_index", "baseline", "candidate"}
                or type(row["case_index"]) is not int or row["case_index"] != i
                or type(before := row["baseline"]) is not str or before not in _OUTCOMES
                or type(after := row["candidate"]) is not str or after not in _OUTCOMES):
            raise EngineError("invalid_engine_response")
        regressions += before == "correct" and after != "correct"
        improvements += before != "correct" and after == "correct"
        cases.append(HubPackOperationCase(i, cast(_Outcome, before), cast(_Outcome, after)))
    if raw["regressions"] != regressions or raw["improvements"] != improvements:
        raise EngineError("invalid_engine_response")
    return HubPackOperationComparison(1, *bindings, regressions, improvements, tuple(cases))
