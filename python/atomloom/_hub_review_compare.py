"""Typed metadata from comparing two exact local Hub pack review receipts."""
from __future__ import annotations

from dataclasses import dataclass
import os
import re
from typing import Literal

from . import EngineError, _SHA256, _local_path

_Path = str | os.PathLike[str]
_FLAGS = ("target_id_changed", "target_manifest_changed", "target_requires_changed")
_FIELDS = {"schema", "baseline_sha256", "candidate_sha256", *_FLAGS, "operations", "dependencies"}
_OPERATION_REASONS = ("inputs_changed", "outputs_changed", "plan_changed")
_DEPENDENCY_REASONS = ("manifest_changed", "requires_changed")
_PART = r"[A-Za-z][A-Za-z0-9_-]{0,63}"
_VERSION = r"(?:0|[1-9][0-9]{0,8})"
_KEY = re.compile(rf"({_PART}(?:\.{_PART})*)@{_VERSION}\.{_VERSION}\.{_VERSION}")


@dataclass(frozen=True)
class HubPackReviewDelta:
    key: str
    reasons: tuple[str, ...]


@dataclass(frozen=True)
class HubPackReviewComparison:
    schema: Literal[1]
    baseline_sha256: str
    candidate_sha256: str
    target_id_changed: bool
    target_manifest_changed: bool
    target_requires_changed: bool
    operations: tuple[HubPackReviewDelta, ...]
    dependencies: tuple[HubPackReviewDelta, ...]


def hub_review_compare_args(baseline_path: _Path, candidate_path: _Path,
                            expect_baseline: str, expect_candidate: str) -> list[str]:
    if any(type(pin) is not str or not _SHA256.fullmatch(pin)
           for pin in (expect_baseline, expect_candidate)):
        raise EngineError("invalid_input")
    paths = None
    try:
        paths = (_local_path(baseline_path), _local_path(candidate_path))
    except EngineError:
        pass
    if paths is None:
        raise EngineError("invalid_input")
    return ["compare-hub-pack-reviews", "--profile", "v1", "--baseline", paths[0],
            expect_baseline, "--candidate", paths[1], expect_candidate]


def _deltas(rows: object, cap: int, ordered_reasons: tuple[str, ...]) -> tuple[HubPackReviewDelta, ...]:
    if type(rows) is not list or len(rows) > cap:
        raise EngineError("invalid_engine_response")
    out = []
    prior = ""
    for row in rows:
        if (type(row) is not dict or row.keys() != {"key", "reasons"}
                or type(key := row["key"]) is not str or not prior < key or len(key) > 158
                or not (match := _KEY.fullmatch(key)) or len(match.group(1)) > 128
                or type(reasons := row["reasons"]) is not list
                or not 1 <= len(reasons) <= len(ordered_reasons)
                or any(type(reason) is not str for reason in reasons)
                or (reasons not in (["added"], ["removed"])
                    and reasons != [reason for reason in ordered_reasons if reason in reasons])):
            raise EngineError("invalid_engine_response")
        out.append(HubPackReviewDelta(key, tuple(reasons)))
        prior = key
    return tuple(out)


def hub_review_comparison(raw: object, expect_baseline: str, expect_candidate: str) -> HubPackReviewComparison:
    if (type(raw) is not dict or raw.keys() != _FIELDS
            or type(raw["schema"]) is not int or raw["schema"] != 1
            or type(raw["baseline_sha256"]) is not str or raw["baseline_sha256"] != expect_baseline
            or type(raw["candidate_sha256"]) is not str or raw["candidate_sha256"] != expect_candidate
            or any(type(raw[field]) is not bool for field in _FLAGS)):
        raise EngineError("invalid_engine_response")
    # Diff cardinality is at most the union of the two native receipt rosters.
    operations = _deltas(raw["operations"], 2 * 256, _OPERATION_REASONS)
    dependencies = _deltas(raw["dependencies"], 2 * 31, _DEPENDENCY_REASONS)
    flags = tuple(raw[field] for field in _FLAGS)
    if expect_baseline == expect_candidate and (any(flags) or operations or dependencies):
        raise EngineError("invalid_engine_response")
    return HubPackReviewComparison(1, expect_baseline, expect_candidate, *flags, operations, dependencies)
