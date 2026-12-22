"""Bounded metadata returned by replay of one local, reviewed formula and suite."""
from __future__ import annotations

from dataclasses import dataclass
import json
import os
import re
from typing import Literal

from . import EngineError, _SHA256, _local_path

_Path = str | os.PathLike[str]
_Outcome = Literal["correct", "wrong", "rejected"]
_CaseCode = Literal["invalid_input", "conflict"]
_PORT = re.compile(r"[A-Za-z][A-Za-z0-9_-]{0,63}")
_ERROR_CODES = frozenset({
    "invalid_input", "invalid_version", "source_unavailable", "limit", "conflict",
    "policy_denied", "canceled", "failed", "temporary", "deadline", "queue_deadline",
    "engine_unavailable", "engine_failed", "output_limit", "transport_failed",
    "invalid_engine_response",
})


@dataclass(frozen=True)
class FormulaReplayCase:
    case_index: int
    outcome: _Outcome
    error_code: _CaseCode | None = None
    wrong_outputs: tuple[str, ...] = ()


@dataclass(frozen=True)
class FormulaReplayReport:
    schema: Literal[1]
    plan_hash: str
    cases_sha256: str
    correct: int
    wrong: int
    rejected: int
    cases: tuple[FormulaReplayCase, ...]


def replay_formula_args(contract: _Path, formula: _Path, cases: _Path,
                        expect_plan: str, expect_cases: str) -> list[str]:
    if any(type(pin) is not str or not _SHA256.fullmatch(pin)
           for pin in (expect_plan, expect_cases)):
        raise EngineError("invalid_input")
    paths = None
    try:
        paths = [_local_path(p) for p in (contract, formula, cases)]
    except EngineError:
        pass
    if paths is None:
        raise EngineError("invalid_input")
    return ["replay-formula", *paths, "--expect-plan", expect_plan, "--expect-cases", expect_cases]


def replay_formula_error(error: EngineError) -> EngineError:
    code = error.code
    return EngineError(code if type(code) is str and code in _ERROR_CODES else "invalid_engine_response")


def replay_formula_report(raw: object, expect_plan: str, expect_cases: str) -> FormulaReplayReport:
    bad = EngineError("invalid_engine_response")
    if (type(raw) is not dict or raw.keys() != {
            "schema", "plan_hash", "cases_sha256", "correct", "wrong", "rejected", "cases",
    } or type(raw["schema"]) is not int or raw["schema"] != 1
            or type(raw["plan_hash"]) is not str or raw["plan_hash"] != expect_plan
            or type(raw["cases_sha256"]) is not str or raw["cases_sha256"] != expect_cases
            or type(rows := raw["cases"]) is not list or not 1 <= len(rows) <= 64):
        raise bad
    observed = {"correct": 0, "wrong": 0, "rejected": 0}
    cases: list[FormulaReplayCase] = []
    details_bytes = 2
    for i, row in enumerate(rows):
        if (type(row) is not dict or type(row.get("case_index")) is not int
                or row["case_index"] != i or type(outcome := row.get("outcome")) is not str
                or outcome not in observed):
            raise bad
        base = {"case_index", "outcome"}
        if outcome == "correct":
            if row.keys() != base:
                raise bad
            item = FormulaReplayCase(i, "correct")
        elif outcome == "wrong":
            if (row.keys() != base | {"wrong_outputs"}
                    or type(names := row["wrong_outputs"]) is not list or not 1 <= len(names) <= 128
                    or any(type(name) is not str or not _PORT.fullmatch(name) for name in names)
                    or names != sorted(set(names))):
                raise bad
            item = FormulaReplayCase(i, "wrong", wrong_outputs=tuple(names))
        else:
            if (row.keys() != base | {"error_code"} or type(code := row["error_code"]) is not str
                    or code not in ("invalid_input", "conflict")):
                raise bad
            item = FormulaReplayCase(i, "rejected", error_code=code)
        # Wire fields and accepted diagnostics are all ASCII. This matches
        # the CLI's conservative +1 per row budget for its case array.
        details_bytes += len(json.dumps(row, separators=(",", ":"))) + 1
        if details_bytes > 64 << 10:
            raise bad
        observed[outcome] += 1
        cases.append(item)
    if any(type(raw[key]) is not int or raw[key] != count for key, count in observed.items()):
        raise bad
    return FormulaReplayReport(
        1, expect_plan, expect_cases, observed["correct"], observed["wrong"], observed["rejected"], tuple(cases),
    )
