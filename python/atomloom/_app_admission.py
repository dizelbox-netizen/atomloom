"""Strict, bounded metadata for comparing admission on two locked routes."""
from collections import Counter
from dataclasses import dataclass
import os
import re

from . import EngineError, _SHA256, _decode_strict_json, _local_path
from ._bounded_cli import _NATIVE_ERRORS

REPLY_LIMIT = 4096
_PIN_KEYS = ("baseline_lock_sha256", "candidate_lock_sha256", "baseline_plan_sha256",
             "candidate_plan_sha256", "suite_sha256")
_STATUSES = ("both_admitted", "baseline_only", "candidate_only", "neither_admitted")
_ROUTE = re.compile(r"/(?:[A-Za-z0-9_-]+(?:/[A-Za-z0-9_-]+)*)?")


@dataclass(frozen=True, slots=True)
class AppAdmissionOutcome:
    index: int
    status: str


@dataclass(frozen=True, slots=True)
class AppAdmissionReport:
    path: str
    baseline_lock_sha256: str
    candidate_lock_sha256: str
    baseline_plan_sha256: str
    candidate_plan_sha256: str
    suite_sha256: str
    cases: int
    both_admitted: int
    baseline_only: int
    candidate_only: int
    neither_admitted: int
    outcomes: tuple[AppAdmissionOutcome, ...]


def admission_args(paths, route, pins):
    if (type(route) is not str or len(route) > 200 or not _ROUTE.fullmatch(route)
            or any(type(pin) is not str or not _SHA256.fullmatch(pin) for pin in pins)):
        raise EngineError("invalid_input")
    local = None
    try:
        raw = [os.fspath(path) for path in paths]
        if all(type(path) is str and path and path != "-" and not path.startswith("--") for path in raw):
            local = [_local_path(path) for path in raw]
    except (TypeError, ValueError, OSError, EngineError):
        pass
    if local is None:
        raise EngineError("invalid_input")
    suite, manifest_a, lock_a, manifest_b, lock_b = local
    lock_pin_a, lock_pin_b, plan_a, plan_b, suite_pin = pins
    return ["compare-app-request-admission", suite, suite_pin, "POST", route, plan_a, plan_b,
            "--baseline", manifest_a, lock_a, lock_pin_a,
            "--candidate", manifest_b, lock_b, lock_pin_b]


def admission_report(raw, route, pins):
    row = None
    try:
        if (type(raw) is bytes and len(raw) <= REPLY_LIMIT and raw.startswith(b"{")
                and raw.endswith(b"}\n") and b"\n" not in raw[:-1] and b"\r" not in raw):
            row = _decode_strict_json(raw[:-1])
    except (ValueError, UnicodeError, RecursionError):
        pass
    if (type(row) is not dict
            or row.keys() != {"schema", "status", "method", "path", "cases", "outcomes", *_PIN_KEYS, *_STATUSES}
            or type(row["schema"]) is not int or row["schema"] != 1
            or row["status"] != "compared_admission" or row["method"] != "POST" or row["path"] != route
            or any(row[key] != pin for key, pin in zip(_PIN_KEYS, pins, strict=True))
            or type(n := row["cases"]) is not int or not 1 <= n <= 32
            or type(row["outcomes"]) is not list or len(row["outcomes"]) != n):
        raise EngineError("invalid_engine_response")
    outcomes = []
    for ordinal, item in enumerate(row["outcomes"], 1):
        if (type(item) is not dict or item.keys() != {"index", "status"}
                or type(item["index"]) is not int or item["index"] != ordinal
                or type(item["status"]) is not str or item["status"] not in _STATUSES):
            raise EngineError("invalid_engine_response")
        outcomes.append(AppAdmissionOutcome(ordinal, item["status"]))
    counts = Counter(item.status for item in outcomes)
    if any(type(row[key]) is not int or row[key] != counts[key] for key in _STATUSES):
        raise EngineError("invalid_engine_response")
    return AppAdmissionReport(route, *pins, n, *(counts[key] for key in _STATUSES), tuple(outcomes))


def admission_response(code, stdout, stderr, route, pins):
    if code:
        row = None
        try:
            row = _decode_strict_json(stderr)
        except (ValueError, UnicodeError, RecursionError):
            pass
        native = row.get("code") if type(row) is dict else None
        raise EngineError(native if type(native) is str and native in _NATIVE_ERRORS else "engine_failed")
    if stderr:
        raise EngineError("invalid_engine_response")
    return admission_report(stdout, route, pins)
