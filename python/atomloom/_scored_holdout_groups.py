"""Aggregate-only receipt for the native frozen scored holdout group gate."""
from __future__ import annotations

from dataclasses import dataclass
import os
from typing import Literal, cast

from . import EngineError, _SHA256, _local_path

_Path = str | os.PathLike[str]
_Status = Literal["passed", "not_passed"]
_PINS = ("plan_sha256", "scorer_plan_sha256", "artifact_sha256", "holdout_sha256")
_FIELDS = {"schema", "status", *_PINS, "cases", "groups", "failing_groups", "pooled_passed"}


@dataclass(frozen=True)
class ScoredHoldoutGroupsReport:
    schema: Literal[1]
    status: _Status
    plan_sha256: str
    scorer_plan_sha256: str
    artifact_sha256: str
    holdout_sha256: str
    cases: int
    groups: int
    failing_groups: int
    pooled_passed: bool


def scored_holdout_groups_args(artifact: _Path, holdout: _Path, expect_artifact: str) -> list[str]:
    if type(expect_artifact) is not str or not _SHA256.fullmatch(expect_artifact):
        raise EngineError("invalid_input")
    paths = None
    try:
        paths = (_local_path(artifact), _local_path(holdout))
    except (EngineError, RecursionError):
        pass
    if paths is None:
        raise EngineError("invalid_input")
    return ["scored-experiment-verify-groups", paths[0], expect_artifact, paths[1]]


def scored_holdout_groups_report(raw: object, expect_artifact: str) -> ScoredHoldoutGroupsReport:
    if (type(raw) is not dict or raw.keys() != _FIELDS
            or type(raw["schema"]) is not int or raw["schema"] != 1
            or type(status := raw["status"]) is not str or status not in ("passed", "not_passed")
            or any(type(raw[key]) is not str or not _SHA256.fullmatch(raw[key]) for key in _PINS)
            or raw["artifact_sha256"] != expect_artifact
            or type(cases := raw["cases"]) is not int or not 4 <= cases <= 64
            or type(groups := raw["groups"]) is not int or not 2 <= groups <= cases // 2
            or type(failures := raw["failing_groups"]) is not int or not 0 <= failures <= groups
            or type(pooled := raw["pooled_passed"]) is not bool
            or (status == "passed") != (pooled and failures == 0)
            or (not pooled and failures == 0) or (pooled and failures == groups)):
        raise EngineError("invalid_engine_response")
    return ScoredHoldoutGroupsReport(1, cast(_Status, status), *(raw[k] for k in _PINS),
                                    cases, groups, failures, pooled)
