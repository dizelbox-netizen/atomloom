"""Strict local-only SDK wire for budgeted scored experiments."""
from __future__ import annotations

from dataclasses import dataclass
import os
import re
from typing import Literal

from . import EngineError, _SHA256, _decode_strict_json, _local_path
from ._bounded_cli import _MAX_STDERR, _NATIVE_ERRORS

_Path = str | os.PathLike[str]
_ID = re.compile(r"[A-Za-z][A-Za-z0-9_-]{0,63}")
_LIMIT = 16 << 10
_COUNTER_CAP = 1 << 40
_COUNTERS = {"native_calls", "step_budget_used", "output_byte_budget_used"}
_SCORE = {"id", "sha256", "plan_sha256", "total_score", "scored", "failed"}

@dataclass(frozen=True)
class BudgetedExperimentCandidate:
    id: str
    formula: _Path
    sha256: str

@dataclass(frozen=True)
class ExperimentCounters:
    native_calls: int
    step_budget_used: int
    output_byte_budget_used: int

@dataclass(frozen=True)
class BudgetedExperimentScore:
    id: str
    sha256: str
    plan_sha256: str
    total_score: int
    scored: int
    failed: int
    counters: ExperimentCounters | None

@dataclass(frozen=True)
class BudgetedExperimentSelection:
    status: Literal["selected", "ambiguous", "no_selection"]
    cases: int
    frontier: tuple[str, ...]
    scores: tuple[BudgetedExperimentScore, ...]
    winner: str | None
    artifact_sha256: str | None

@dataclass(frozen=True)
class BudgetedExperimentEvaluation:
    status: Literal["passed", "not_passed"]
    winner: str
    plan_sha256: str
    scorer_plan_sha256: str
    artifact_sha256: str
    holdout_sha256: str
    cases: int
    total_score: int
    scored: int
    failed: int
    counters: ExperimentCounters | None

def _pin(x):
    return type(x) is str and bool(_SHA256.fullmatch(x))

def _id(x):
    return type(x) is str and bool(_ID.fullmatch(x))

def _integer(x, low, high):
    return type(x) is int and low <= x <= high

def _paths(*paths):
    result = None
    try:
        raw = [os.fspath(p) for p in paths]
        if all(type(p) is str and p and p != "-" and not p.startswith("--") for p in raw):
            result = [_local_path(p) for p in raw]
    except (EngineError, OSError, TypeError, ValueError, RecursionError):
        pass
    if result is None:
        raise EngineError("invalid_input")
    return result

def selection_args(spec, validation, scorer, candidates, artifact):
    if type(candidates) not in (list, tuple) or not 2 <= len(candidates) <= 8:
        raise EngineError("invalid_input")
    if any(type(c) is not BudgetedExperimentCandidate or not _id(c.id) or not _pin(c.sha256) for c in candidates):
        raise EngineError("invalid_input")
    pins = {c.id: c.sha256 for c in candidates}
    if len(pins) != len(candidates):
        raise EngineError("invalid_input")
    spec, validation, scorer, artifact, *paths = _paths(spec, validation, scorer, artifact, *(c.formula for c in candidates))
    if artifact in (spec, validation, scorer, *paths):
        raise EngineError("invalid_input")
    args = ["budgeted-scored-experiment-select", spec, validation, "--scorer", scorer]
    for c, path in zip(candidates, paths):
        args.extend(("--candidate", c.id, path, c.sha256))
    return [*args, "--out", artifact], pins

def evaluation_args(artifact, holdout, expect_artifact):
    if not _pin(expect_artifact):
        raise EngineError("invalid_input")
    a, h = _paths(artifact, holdout)
    return ["budgeted-scored-experiment-verify", a, expect_artifact, h]

def _bad():
    return EngineError("invalid_engine_response")

def _decode(raw):
    if type(raw) is not bytes or len(raw) > _LIMIT:
        raise _bad()
    failed = False
    try:
        return _decode_strict_json(raw)
    except (ValueError, UnicodeError, RecursionError):
        failed = True
    if failed:
        raise _bad()

def _counters(row, cases):
    if not _integer(row["scored"], 0, cases) or not _integer(row["failed"], 0, cases) or row["scored"] + row["failed"] != cases or not _integer(row["total_score"], 0, 1_000_000 * row["scored"]):
        raise _bad()
    if row["failed"]:
        if "counters" in row:
            raise _bad()
        return None
    c = row.get("counters")
    if type(c) is not dict or c.keys() != _COUNTERS or not all(_integer(c[k], 0, _COUNTER_CAP) for k in _COUNTERS):
        raise _bad()
    return ExperimentCounters(c["native_calls"], c["step_budget_used"], c["output_byte_budget_used"])

def _dominates(a, b):
    if a.counters is None or b.counters is None:
        return False
    av = (-a.total_score, a.counters.native_calls, a.counters.step_budget_used, a.counters.output_byte_budget_used)
    bv = (-b.total_score, b.counters.native_calls, b.counters.step_budget_used, b.counters.output_byte_budget_used)
    return av != bv and all(x <= y for x, y in zip(av, bv))

def selection_report(raw, pins):
    d = _decode(raw)
    if type(d) is not dict or type(d.get("schema")) is not int or d["schema"] != 1 or type(s := d.get("selection")) is not dict:
        raise _bad()
    status = s.get("status")
    if type(status) is not str or status not in ("selected", "no_selection", "ambiguous"):
        raise _bad()
    selected = status == "selected"
    if d.keys() != ({"schema", "selection", "artifact_sha256"} if selected else {"schema", "selection"}) or s.keys() != ({"status", "cases", "frontier", "scores", "winner"} if selected else {"status", "cases", "frontier", "scores"}):
        raise _bad()
    cases = s["cases"]
    rows, frontier = s["scores"], s["frontier"]
    if not _integer(cases, 2, 64) or type(rows) is not list or len(rows) != len(pins) or type(frontier) is not list or len(frontier) > len(rows):
        raise _bad()
    if any(not _id(x) or x not in pins for x in frontier) or frontier != sorted(set(frontier)):
        raise _bad()
    scores = []
    plans = set()
    for expected, row in zip(sorted(pins), rows):
        if type(row) is not dict or row.keys() not in (_SCORE, _SCORE | {"counters"}) or row["id"] != expected or row["sha256"] != pins[expected] or not _pin(row["plan_sha256"]) or row["plan_sha256"] in plans:
            raise _bad()
        plans.add(row["plan_sha256"])
        counters = _counters(row, cases)
        scores.append(BudgetedExperimentScore(expected, pins[expected], row["plan_sha256"], row["total_score"], row["scored"], row["failed"], counters))
    by_id = {r.id: r for r in scores}
    for x in frontier:
        if by_id[x].counters is None or any(_dominates(r, by_id[x]) for r in scores):
            raise _bad()
    if selected:
        if len(frontier) != 1 or s["winner"] != frontier[0] or not _pin(d["artifact_sha256"]):
            raise _bad()
    elif (status == "ambiguous" and len(frontier) < 2) or (status == "no_selection" and frontier):
        raise _bad()
    return BudgetedExperimentSelection(status, cases, tuple(frontier), tuple(scores), s.get("winner"), d.get("artifact_sha256"))

def evaluation_report(raw, expect_artifact):
    d = _decode(raw)
    fields = {"status", "winner", "plan_sha256", "scorer_plan_sha256", "artifact_sha256", "holdout_sha256", "cases", "total_score", "scored", "failed"}
    if type(d) is not dict or d.keys() not in (fields, fields | {"counters"}) or type(d["status"]) is not str or d["status"] not in ("passed", "not_passed") or not _id(d["winner"]) or not all(_pin(d[k]) for k in ("plan_sha256", "scorer_plan_sha256", "artifact_sha256", "holdout_sha256")) or d["artifact_sha256"] != expect_artifact or not _integer(d["cases"], 2, 64):
        raise _bad()
    counters = _counters(d, d["cases"])
    if d["status"] == "passed" and counters is None:
        raise _bad()
    return BudgetedExperimentEvaluation(d["status"], d["winner"], d["plan_sha256"], d["scorer_plan_sha256"], d["artifact_sha256"], d["holdout_sha256"], d["cases"], d["total_score"], d["scored"], d["failed"], counters)

def response_bytes(code, stdout, stderr):
    # The async exchange has a broader transport cap; this profile matches
    # the stricter sync bounded collector before interpreting any stderr.
    if len(stderr) > _MAX_STDERR:
        raise EngineError("output_limit")
    if code:
        error = None
        try:
            error = _decode_strict_json(stderr)
        except (ValueError, UnicodeError, RecursionError):
            pass
        native = error.get("code") if type(error) is dict else None
        raise EngineError(native if type(native) is str and native in _NATIVE_ERRORS else "engine_failed")
    if stderr:
        raise _bad()
    return stdout
