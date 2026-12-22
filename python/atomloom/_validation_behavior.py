"""Closed metadata for a pinned validation-only comparison of local drafts."""
from __future__ import annotations

from collections.abc import Sequence
from dataclasses import dataclass
import os
from typing import Literal

from . import EngineError, _SHA256, _local_path
from ._formula_replay import replay_formula_error

_Path = str | os.PathLike[str]
ValidationBehaviorCandidate = tuple[_Path, str]


@dataclass(frozen=True)
class ValidationBehaviorPlan:
    plan_hash: str
    static_steps: int
    correct: int
    wrong: int
    failed: int
    class_index: int | None
    first_failed_case: int | None


@dataclass(frozen=True)
class ValidationBehaviorWitness:
    left_class: int
    right_class: int
    case_index: int


@dataclass(frozen=True)
class ValidationBehaviorReport:
    status: Literal["validation_behavior"]
    cases: int
    candidates: tuple[ValidationBehaviorPlan, ...]
    classes: tuple[tuple[int, ...], ...]
    witnesses: tuple[ValidationBehaviorWitness, ...]


def validation_behavior_args(
    contract: _Path, cases: _Path, candidates: Sequence[ValidationBehaviorCandidate], expect_cases: str,
) -> tuple[list[str], tuple[str, ...]]:
    if (type(expect_cases) is not str or not _SHA256.fullmatch(expect_cases)
            or not isinstance(candidates, (tuple, list))):
        raise EngineError("invalid_input")
    if len(candidates) > 8:
        raise EngineError("limit")
    if len(candidates) < 2:
        raise EngineError("invalid_input")
    try:
        args = ["audit-validation-behavior", _local_path(contract), _local_path(cases), "--expect-cases", expect_cases]
        pins: list[str] = []
        for entry in candidates:
            if (not isinstance(entry, (tuple, list)) or len(entry) != 2
                    or type(pin := entry[1]) is not str or not _SHA256.fullmatch(pin)):
                raise EngineError("invalid_input")
            if pin in pins:
                raise EngineError("conflict")
            args.extend(("--candidate", _local_path(entry[0]), pin))
            pins.append(pin)
        return args, tuple(pins)
    except EngineError as exc:
        safe = replay_formula_error(exc)
    raise safe


def validation_behavior_report(raw: object, pins: tuple[str, ...]) -> ValidationBehaviorReport:
    bad = EngineError("invalid_engine_response")

    def keys(row: object, expected: set[str]) -> bool:
        return type(row) is dict and len(row) == len(expected) and all(type(k) is str for k in row) and row.keys() == expected

    def integer(n: object, lo: int, hi: int) -> bool:
        return type(n) is int and lo <= n <= hi

    if (not keys(raw, {"status", "cases", "candidates", "classes", "witnesses"})
            or type(raw["status"]) is not str or raw["status"] != "validation_behavior"
            or not integer(count := raw["cases"], 1, 24)
            or type(rows := raw["candidates"]) is not list or len(rows) != len(pins)
            or type(classes := raw["classes"]) is not list or len(classes) > len(pins)
            or type(witnesses := raw["witnesses"]) is not list
            or len(witnesses) != len(classes) * (len(classes) - 1) // 2):
        raise bad
    plans = []
    expected_classes: list[list[int]] = []
    base = {"status", "plan_hash", "static_steps", "correct", "wrong", "failed"}
    for i, (row, pin) in enumerate(zip(rows, pins)):
        if (type(row) is not dict or len(row) != len(base) + 1
                or any(type(k) is not str for k in row)
                or any(k not in row for k in base)
                or type(row["plan_hash"]) is not str or row["plan_hash"] != pin
                or not integer(row["static_steps"], 0, 256)
                or not all(integer(row[k], 0, count) for k in ("correct", "wrong", "failed"))
                or row["correct"] + row["wrong"] + row["failed"] != count
                or type(row["status"]) is not str):
            raise bad
        failed = row["failed"]
        cls = first = None
        if failed:
            if (row["status"] != "incomplete" or not keys(row, base | {"first_failed_case"})
                    or not integer(first := row["first_failed_case"], 0, count-failed)):
                raise bad
        else:
            if (row["status"] != "draft" or not keys(row, base | {"class"})
                    or not integer(cls := row["class"], 0, min(len(classes)-1, len(expected_classes)))):
                raise bad
            if cls == len(expected_classes):
                expected_classes.append([])
            expected_classes[cls].append(i)
        plans.append(ValidationBehaviorPlan(pin, row["static_steps"], row["correct"], row["wrong"], failed, cls, first))
    if len(classes) != len(expected_classes):
        raise bad
    for row, members in zip(classes, expected_classes):
        if (not keys(row, {"members"}) or type(actual := row["members"]) is not list or len(actual) != len(members)
                or any(type(n) is not int for n in actual) or actual != members):
            raise bad
        if any(plans[i].correct != plans[members[0]].correct for i in members):
            raise bad
    checked = []
    at = 0
    for left in range(len(classes)):
        for right in range(left + 1, len(classes)):
            row = witnesses[at]
            at += 1
            if (not keys(row, {"left_class", "right_class", "case_index"})
                    or not integer(row["left_class"], left, left)
                    or not integer(row["right_class"], right, right)
                    or not integer(row["case_index"], 0, count-1)):
                raise bad
            checked.append(ValidationBehaviorWitness(left, right, row["case_index"]))
    return ValidationBehaviorReport("validation_behavior", count, tuple(plans),
                                    tuple(map(tuple, expected_classes)), tuple(checked))
