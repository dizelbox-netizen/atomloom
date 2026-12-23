"""Explicit owner-local one-slot WATCH and same-store Worker admission."""
from __future__ import annotations

import hashlib
import json
import os
from typing import TypedDict, cast

from . import EngineError, WatchRecord, _SHA256, _WATCH_LAST_UNIX_SECOND, _local_path, _watch_args, _watch_record
from ._queue_pinned_result import _wire_bytes

_Path = str | os.PathLike[str]
WATCH_QUEUED_REPLY_LIMIT = (128 << 10) + (4 << 10)
_NATIVE_CODES = frozenset({
    "invalid_input", "invalid_version", "policy_denied", "limit", "canceled",
    "source_unavailable", "unknown_outcome", "temporary", "owner_required", "conflict", "failed",
})
_ERROR_CODES = _NATIVE_CODES | {
    "engine_failed", "engine_unavailable", "deadline", "queue_deadline", "output_limit",
    "transport_failed", "invalid_engine_response",
}


class WatchWorkerReceipt(TypedDict):
    """An admission identity, not a claim, live status or completed result."""
    job: str
    plan_sha256: str
    task_sha256: str


class WatchQueuedRecord(WatchRecord, total=False):
    worker: WatchWorkerReceipt


class WatchQueuedTick(TypedDict):
    ran: bool
    record: WatchQueuedRecord


def watch_queued_args(
    store: _Path, formula: _Path, every_seconds: int, expect_plan: str,
    worker_document: _Path, expect_worker_plan: str, worker_attempts: int,
    initial: _Path | None, config: _Path | None,
) -> list[str]:
    if (type(expect_worker_plan) is not str or _SHA256.fullmatch(expect_worker_plan) is None
            or type(worker_attempts) is not int or not 1 <= worker_attempts <= 16):
        raise EngineError("invalid_input")
    args = _watch_args("--once", store, formula, every_seconds, expect_plan, initial, config)
    return [*args, "--enqueue-worker", _local_path(worker_document),
            "--expect-worker-plan", expect_worker_plan, "--worker-attempts", str(worker_attempts)]


def watch_queued_error(error: EngineError) -> EngineError:
    code = error.code
    return EngineError(code if type(code) is str and code in _ERROR_CODES else "engine_failed")


def _admission_job(record: WatchRecord) -> str:
    # These fields were validated before calling; the domain and inputs are
    # identical to jobs.workerID's canonical JSON array of ASCII/integers.
    key = json.dumps(
        ["atomloom/scheduled-queue/job/v1", record["binding"], record["last_slot"], record["ticks"]],
        separators=(",", ":"),
    ).encode("ascii")
    return "s" + hashlib.sha256(key).hexdigest()[:63]


def watch_queued_report(raw: object, period: int, expect_worker_plan: str) -> WatchQueuedTick:
    if type(raw) is not dict or raw.keys() != {"ran", "record"} or type(raw["ran"]) is not bool:
        raise EngineError("invalid_engine_response")
    record = raw["record"]
    if type(record) is not dict:
        raise EngineError("invalid_engine_response")
    # Keep the ordinary watch parser strict: it should never silently accept
    # a routed response. Only this explicit method may admit the worker field.
    common = _watch_record({k: v for k, v in record.items() if k != "worker"}, period)
    if not 0 <= common["last_slot"] <= _WATCH_LAST_UNIX_SECOND:
        raise EngineError("invalid_engine_response")
    if "error" in common:
        # A failed schedule slot preserves earlier state/result, but must NOT
        # claim a new Worker admission, regardless of the "ran" flag.
        if ("worker" in record or common["error"] not in _NATIVE_CODES
                or common["succeeded"] == 0 and common["last_result"] is not None
                or common["succeeded"] > 0 and type(common["last_result"]) is not dict):
            raise EngineError("invalid_engine_response")
    else:
        worker = record.get("worker")
        if (common["succeeded"] < 1 or type(common["last_result"]) is not dict
                or type(worker) is not dict
                or worker.keys() != {"job", "plan_sha256", "task_sha256"}
                or type(worker["job"]) is not str or worker["job"] != _admission_job(common)
                or type(worker["plan_sha256"]) is not str or worker["plan_sha256"] != expect_worker_plan
                or _SHA256.fullmatch(worker["plan_sha256"]) is None
                or type(worker["task_sha256"]) is not str or _SHA256.fullmatch(worker["task_sha256"]) is None):
            raise EngineError("invalid_engine_response")
    try:
        # A failed first (or still never-successful) slot preserves the
        # independently bounded original state and a null result. Go only
        # checks the compound payload budget on a successful slot.
        if "error" in common and common["succeeded"] == 0:
            _wire_bytes(common["state"], 1, 128 << 10)
        else:
            # The result pair after any success uses one combined budget,
            # including when preserved by a later failed slot. Root depth
            # 0 matches the native Record: each payload starts at depth 1.
            _wire_bytes([common["state"], common["last_result"]], 0, 128 << 10)
    except (ValueError, UnicodeError, RecursionError):
        raise EngineError("invalid_engine_response") from None
    return {"ran": raw["ran"], "record": cast(WatchQueuedRecord, record)}
