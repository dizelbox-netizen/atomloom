"""Closed detached reply for the offline leave-one-family-out review."""
from __future__ import annotations

import os
from dataclasses import dataclass
from collections.abc import Sequence
from typing import Literal

from . import EngineError, _SHA256, _local_path

_LOCAL = str | os.PathLike[str]
_MAX_CANDIDATES = 4
_MAX_CASES = 32
_MAX_FAMILIES = 8
_MAX_EVALUATIONS = 512
_BASE = {"family_index", "calibration_cases", "held_cases", "status",
         "calibration_correct", "held_correct", "held_wrong", "held_failed"}
_CODES = frozenset(("invalid_input", "invalid_version", "policy_denied", "limit",
                    "conflict", "source_unavailable", "engine_failed", "failed", "temporary",
                    "invalid_engine_response", "engine_unavailable", "deadline", "queue_deadline",
                    "output_limit", "transport_failed", "canceled"))


@dataclass(frozen=True)
class FamilyReviewCandidate:
    formula: _LOCAL
    plan_sha256: str


@dataclass(frozen=True)
class FamilyReviewFold:
    family_index: int
    calibration_cases: int
    held_cases: int
    status: Literal["evaluated", "ambiguous", "no_selection"]
    selected_plan: str | None
    calibration_correct: int
    held_correct: int
    held_wrong: int
    held_failed: int


@dataclass(frozen=True)
class FamilyReviewReport:
    status: Literal["review_only"]
    candidates: int
    cases: int
    evaluations: int
    folds: tuple[FamilyReviewFold, ...]


def family_review_args(contract: _LOCAL, cases: _LOCAL,
                       candidates: Sequence[FamilyReviewCandidate]) -> tuple[list[str], tuple[str, ...]]:
    if (not isinstance(candidates, Sequence) or isinstance(candidates, (str, bytes))
            or not 2 <= len(candidates) <= _MAX_CANDIDATES):
        raise EngineError("invalid_input")
    def path(local: _LOCAL) -> str:
        try:
            return _local_path(local)
        except EngineError:
            raise EngineError("invalid_input") from None

    args = ["review-draft-families", path(contract), path(cases)]
    pins: list[str] = []
    for candidate in candidates:
        if (type(candidate) is not FamilyReviewCandidate or type(candidate.plan_sha256) is not str
                or not _SHA256.fullmatch(candidate.plan_sha256) or candidate.plan_sha256 in pins):
            raise EngineError("invalid_input")
        pin = candidate.plan_sha256
        args.extend(("--candidate", path(candidate.formula), pin))
        pins.append(pin)
    return args, tuple(pins)


def family_review_error(exc: EngineError) -> EngineError:
    code = exc.code
    return EngineError(code if isinstance(code, str) and code in _CODES else "engine_failed")


def family_review_report(raw: object, pins: tuple[str, ...]) -> FamilyReviewReport:
    bad = EngineError("invalid_engine_response")
    if (type(raw) is not dict or raw.keys() != {"status", "candidates", "cases", "evaluations", "folds"}
            or raw["status"] != "review_only"
            or any(type(raw[k]) is not int for k in ("candidates", "cases", "evaluations"))
            or raw["candidates"] != len(pins) or not 3 <= raw["cases"] <= _MAX_CASES
            or not 1 <= raw["evaluations"] <= _MAX_EVALUATIONS or type(raw["folds"]) is not list):
        raise bad
    cases, folds = raw["cases"], raw["folds"]
    if not 3 <= len(folds) <= min(cases, _MAX_FAMILIES):
        raise bad
    maximum = cases * (len(pins) * (len(folds) - 1) + 1)
    if maximum > _MAX_EVALUATIONS:
        raise bad
    result: list[FamilyReviewFold] = []
    held_sum = evaluations = 0
    for index, row in enumerate(folds):
        if type(row) is not dict or row.get("status") not in ("evaluated", "ambiguous", "no_selection"):
            raise bad
        status = row["status"]
        evaluated = status == "evaluated"
        if (row.keys() != (_BASE | {"selected_plan"} if evaluated else _BASE)
                or any(type(row[k]) is not int or row[k] < 0 for k in _BASE - {"status"})):
            raise bad
        held, calibration = row["held_cases"], row["calibration_cases"]
        correct = row["calibration_correct"]
        pin = row.get("selected_plan")
        held_scores = row["held_correct"] + row["held_wrong"] + row["held_failed"]
        if (row["family_index"] != index or not 1 <= held <= cases - (len(folds) - 1)
                or calibration != cases - held or correct > calibration
                or (evaluated and (type(pin) is not str or pin not in pins or held_scores != held))
                or (not evaluated and held_scores != 0) or (status == "no_selection" and correct != 0)):
            raise bad
        result.append(FamilyReviewFold(index, calibration, held, status, pin, correct,
                                       row["held_correct"], row["held_wrong"], row["held_failed"]))
        held_sum += held
        evaluations += len(pins) * calibration + (held if evaluated else 0)
    if held_sum != cases or evaluations != raw["evaluations"]:
        raise bad
    return FamilyReviewReport("review_only", len(pins), cases, evaluations, tuple(result))
