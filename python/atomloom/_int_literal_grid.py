"""Closed receipt for the stock two-axis pure calibration grid."""
from __future__ import annotations

from dataclasses import dataclass
from itertools import product
import os
import re
from typing import Literal

from . import EngineError, _SHA256, _decode_strict_json, _local_path
from ._bounded_cli import _NATIVE_ERRORS

GRID_REPLY_LIMIT = 8 << 10
_LABEL = re.compile(r"[A-Za-z][A-Za-z0-9_-]{0,63}", re.ASCII)


@dataclass(frozen=True, slots=True)
class IntLiteralGridAxis:
    step: str
    port: str
    values: tuple[int, ...]


@dataclass(frozen=True, slots=True)
class IntLiteralGridBudget:
    max_runs: int
    max_steps_per_run: int


@dataclass(frozen=True, slots=True)
class IntLiteralGridScore:
    correct: int
    failed: int


@dataclass(frozen=True, slots=True)
class IntLiteralGridTrial:
    values: tuple[int, int]
    plan_hash: str
    correct: int
    failed: int
    regressions: int
    improvements: int


@dataclass(frozen=True, slots=True)
class IntLiteralGridReport:
    schema: Literal[1]
    status: Literal["int_literal_grid_audit"]
    incumbent_plan: str
    axes: tuple[IntLiteralGridAxis, IntLiteralGridAxis]
    cases: int
    runs: int
    budget: IntLiteralGridBudget
    baseline: IntLiteralGridScore
    trials: tuple[IntLiteralGridTrial, ...]


def _pin(value: object) -> bool:
    return type(value) is str and _SHA256.fullmatch(value) is not None


def int_literal_grid_args(request, incumbent, request_pin, file_pin, plan_pin) -> list[str]:
    if not all(_pin(pin) for pin in (request_pin, file_pin, plan_pin)):
        raise EngineError("invalid_input")
    try:
        paths = []
        for value in (request, incumbent):
            name = os.fspath(value)
            if type(name) is not str or name == "-" or name.startswith("--"):
                raise ValueError
            path = _local_path(name)
            if len(os.fsencode(path)) > 4096:
                raise ValueError
            paths.append(path)
    except (TypeError, ValueError, OSError, EngineError):
        raise EngineError("invalid_input") from None
    return [
        "audit-int-literal-grid", *paths, "--expect-request", request_pin,
        "--expect-file", file_pin, "--expect-incumbent", plan_pin,
    ]


def _object(value: object, fields: set[str]) -> bool:
    return type(value) is dict and value.keys() == fields


def _int(value: object, minimum: int, maximum: int) -> bool:
    return type(value) is int and minimum <= value <= maximum


def _label(value: object) -> bool:
    return type(value) is str and _LABEL.fullmatch(value) is not None


def int_literal_grid_report(raw: bytes, expected_plan: str) -> IntLiteralGridReport:
    data = None
    try:
        if (type(raw) is bytes and len(raw) <= GRID_REPLY_LIMIT and raw.startswith(b"{")
                and raw.endswith(b"}\n") and b"\n" not in raw[:-1] and b"\r" not in raw):
            data = _decode_strict_json(raw[:-1])
    except (ValueError, UnicodeError, RecursionError):
        pass
    bad = EngineError("invalid_engine_response")
    fields = {"schema", "status", "incumbent_plan", "axes", "cases", "runs", "budget", "baseline", "trials"}
    if (not _object(data, fields) or not _int(data["schema"], 1, 1)
            or data["status"] != "int_literal_grid_audit"
            or not _pin(data["incumbent_plan"]) or data["incumbent_plan"] != expected_plan
            or not _int(cases := data["cases"], 1, 16)
            or not _object(budget := data["budget"], {"max_runs", "max_steps_per_run"})
            or not _int(budget["max_runs"], 1, 256)
            or not _int(budget["max_steps_per_run"], 1, 128)
            or type(axis_rows := data["axes"]) is not list or len(axis_rows) != 2):
        raise bad
    axes = []
    for row in axis_rows:
        if (not _object(row, {"step", "port", "values"}) or not _label(row["step"])
                or not _label(row["port"]) or type(values := row["values"]) is not list
                or not 2 <= len(values) <= 4
                or not all(_int(n, -(1 << 63), (1 << 63) - 1) for n in values)
                or any(a >= b for a, b in zip(values, values[1:]))):
            raise bad
        axes.append(IntLiteralGridAxis(row["step"], row["port"], tuple(values)))
    first, second = axes
    pairs = tuple(product(first.values, second.values))
    runs = (len(pairs) + 1) * cases
    if ((first.step, first.port) == (second.step, second.port)
            or not _int(data["runs"], runs, runs) or runs > budget["max_runs"]
            or type(rows := data["trials"]) is not list or len(rows) != len(pairs)
            or not _object(base := data["baseline"], {"correct", "failed"})
            or not _int(base_correct := base["correct"], 0, cases)
            or not _int(base["failed"], 0, cases - base_correct)):
        raise bad
    trials = []
    for pair, row in zip(pairs, rows):
        if (not _object(row, {"values", "plan_hash", "correct", "failed", "regressions", "improvements"})
                or type(values := row["values"]) is not list or len(values) != 2
                or not all(_int(value, expected, expected) for value, expected in zip(values, pair))
                or not _pin(row["plan_hash"]) or not _int(correct := row["correct"], 0, cases)
                or not _int(row["failed"], 0, cases - correct)
                or not _int(reg := row["regressions"], 0, base_correct)
                or not _int(imp := row["improvements"], 0, cases - base_correct)
                or correct != base_correct - reg + imp):
            raise bad
        trials.append(IntLiteralGridTrial(pair, row["plan_hash"], correct, row["failed"], reg, imp))
    return IntLiteralGridReport(
        1, "int_literal_grid_audit", expected_plan, (first, second), cases, runs,
        IntLiteralGridBudget(budget["max_runs"], budget["max_steps_per_run"]),
        IntLiteralGridScore(base_correct, base["failed"]), tuple(trials),
    )


def int_literal_grid_response(code: int, stdout: bytes, stderr: bytes, expected_plan: str) -> IntLiteralGridReport:
    if code:
        error = None
        try:
            error = _decode_strict_json(stderr)
        except (ValueError, UnicodeError, RecursionError):
            pass
        native = error.get("code") if type(error) is dict else None
        raise EngineError(native if type(native) is str and native in _NATIVE_ERRORS else "engine_failed")
    if stderr:
        raise EngineError("invalid_engine_response")
    return int_literal_grid_report(stdout, expected_plan)
