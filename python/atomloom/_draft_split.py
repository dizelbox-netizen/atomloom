"""Bounded metadata from the stock CLI's fully pinned Lab split comparison."""
from __future__ import annotations

from dataclasses import dataclass, field
from hashlib import sha256
import json
import os

from . import EngineError, _SHA256, _decode_strict_json, _local_path
from ._bounded_cli import _NATIVE_ERRORS

SPLIT_REPLY_LIMIT = 4096


@dataclass(frozen=True)
class DraftSplitSide:
    plan_hash: str
    static_steps: int
    correct: int
    wrong: int
    failed: int


@dataclass(frozen=True)
class DraftSplitSuite:
    cases: int
    incumbent: DraftSplitSide
    candidate: DraftSplitSide
    output_disagreements: int
    execution_disagreements: int
    regressions: int
    improvements: int


@dataclass(frozen=True)
class DraftSplitReport:
    regression: DraftSplitSuite
    fresh: DraftSplitSuite
    # Retain native bytes without changing legacy construction/equality or repr.
    receipt: bytes | None = field(default=None, repr=False, compare=False, kw_only=True)


def draft_split_args(paths, pins) -> list[str]:
    if any(type(pin) is not str or not _SHA256.fullmatch(pin) for pin in pins):
        raise EngineError("invalid_input")
    local = None
    try:
        originals = [os.fspath(path) for path in paths]
        if all(type(path) is str and path != "-" and not path.startswith("--") for path in originals):
            local = [_local_path(path) for path in originals]
    except (TypeError, ValueError, OSError, EngineError):
        pass
    if local is None:
        raise EngineError("invalid_input")
    return [
        "compare-drafts-split", *local,
        "--expect-incumbent", pins[0], "--expect-candidate", pins[1],
        "--expect-contract", pins[2], "--expect-regression", pins[3], "--expect-fresh", pins[4],
    ]


def _count(value, limit: int) -> bool:
    return type(value) is int and 0 <= value <= limit


def _side(raw, pin: str, cases: int) -> DraftSplitSide:
    counts = ("correct", "wrong", "failed")
    if (type(raw) is not dict or raw.keys() != {*counts, "status", "plan_hash", "static_steps"}
            or raw["status"] != "draft" or raw["plan_hash"] != pin
            or not _count(raw["static_steps"], 256)
            or any(not _count(raw[key], cases) for key in counts)
            or sum(raw[key] for key in counts) != cases):
        raise EngineError("invalid_engine_response")
    return DraftSplitSide(pin, raw["static_steps"], *(raw[key] for key in counts))


def _suite(raw, incumbent: str, candidate: str) -> DraftSplitSuite:
    metrics = ("output_disagreements", "execution_disagreements", "regressions", "improvements")
    bad = EngineError("invalid_engine_response")
    if (type(raw) is not dict or raw.keys() != {*metrics, "status", "cases", "incumbent", "candidate"}
            or raw["status"] != "draft_comparison"
            or not _count(n := raw["cases"], 64) or not n
            or any(not _count(raw[key], n) for key in metrics)):
        raise bad
    old, new = _side(raw["incumbent"], incumbent, n), _side(raw["candidate"], candidate, n)
    outputs, execution, regressions, improvements = (raw[key] for key in metrics)
    if (outputs + execution > n
            or outputs > n - max(old.failed, new.failed)
            or not abs(old.failed - new.failed) <= execution <= old.failed + new.failed
            or regressions > min(old.correct, n - new.correct)
            or improvements > min(new.correct, n - old.correct)
            or new.correct - old.correct != improvements - regressions
            or regressions + improvements > outputs + execution):
        raise bad
    return DraftSplitSuite(n, old, new, outputs, execution, regressions, improvements)


def draft_split_report(raw: bytes, incumbent: str, candidate: str) -> DraftSplitReport:
    value = None
    try:
        if (type(raw) is bytes and len(raw) <= SPLIT_REPLY_LIMIT and raw.startswith(b"{")
                and raw.endswith(b"}\n") and b"\n" not in raw[:-1] and b"\r" not in raw):
            value = _decode_strict_json(raw[:-1])
    except (ValueError, UnicodeError, RecursionError):
        pass
    if (type(value) is not dict or value.keys() != {"status", "regression", "fresh"}
            or value["status"] != "draft_split_comparison"):
        raise EngineError("invalid_engine_response")
    known = _suite(value["regression"], incumbent, candidate)
    fresh = _suite(value["fresh"], incumbent, candidate)
    if (known.cases + fresh.cases > 64 or known.incumbent.static_steps != fresh.incumbent.static_steps
            or known.candidate.static_steps != fresh.candidate.static_steps):
        raise EngineError("invalid_engine_response")
    return DraftSplitReport(known, fresh, receipt=raw)


def _studio_split_bytes(report: DraftSplitReport) -> bytes:
    def side(value: DraftSplitSide) -> dict:
        return {
            "status": "draft", "plan_hash": value.plan_hash, "static_steps": value.static_steps,
            "correct": value.correct, "wrong": value.wrong, "failed": value.failed,
        }

    def suite(value: DraftSplitSuite) -> dict:
        return {
            "status": "draft_comparison", "cases": value.cases, "incumbent": side(value.incumbent),
            "candidate": side(value.candidate), "output_disagreements": value.output_disagreements,
            "execution_disagreements": value.execution_disagreements, "regressions": value.regressions,
            "improvements": value.improvements,
        }

    data = {"status": "draft_split_comparison", "regression": suite(report.regression), "fresh": suite(report.fresh)}
    return json.dumps(data, separators=(",", ":")).encode("ascii") + b"\n"


def verify_draft_split_receipt(
    receipt: bytes, *, expect_receipt: str, expect_incumbent: str, expect_candidate: str,
) -> DraftSplitReport:
    """Open exact Studio-compatible split bytes without reading files or running plans.

    The digest checks byte identity only. The receipt has plan identities and
    scores, not source, suite hashes, or evidence of provenance.
    """
    if (type(receipt) is not bytes
            or any(type(pin) is not str or not _SHA256.fullmatch(pin)
                   for pin in (expect_receipt, expect_incumbent, expect_candidate))):
        raise EngineError("invalid_input")
    if len(receipt) > SPLIT_REPLY_LIMIT:
        raise EngineError("limit")
    if sha256(receipt).hexdigest() != expect_receipt:
        raise EngineError("conflict")
    # Existing typed validation refuses forged shapes, counts and plan IDs.
    try:
        report = draft_split_report(receipt, expect_incumbent, expect_candidate)
    except EngineError:
        raise EngineError("invalid_input") from None
    if _studio_split_bytes(report) != receipt:
        raise EngineError("invalid_input")
    return report


def draft_split_response(code: int, stdout: bytes, stderr: bytes, incumbent: str, candidate: str) -> DraftSplitReport:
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
    return draft_split_report(stdout, incumbent, candidate)
