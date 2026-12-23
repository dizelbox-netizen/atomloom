"""Bounded JSON metadata boundary for the native committed service snapshot."""
from __future__ import annotations

from datetime import date
import os
import re
from typing import Literal, TypedDict, cast

from . import EngineError, _SHA256, _decode_strict_json, _local_path, _strict_cli_error
from ._bounded_cli import read_process

REPLY_LIMIT = 64 << 10
_CODES = frozenset(("invalid_input", "invalid_version", "policy_denied", "limit", "canceled",
                    "source_unavailable", "unknown_outcome", "temporary", "owner_required", "conflict", "failed"))
_KINDS = frozenset(("array", "bool", "int64", "money", "null", "object", "records", "string"))
_PENDING = ("queued", "running", "retrying")
_TERMINAL = ("succeeded", "rejected", "canceled")
_EPOCH = 253402300799
_INTERVAL = 30 * 86400
_DEADLINE = re.compile(r"([0-9]{4})-([0-9]{2})-([0-9]{2})T([0-9]{2}):([0-9]{2}):([0-9]{2})(?:\.[0-9]{0,8}[1-9])?Z")


class WorkerServiceResultReceipt(TypedDict):
    bytes: int
    sha256: str


class WorkerServiceJobObservation(TypedDict):
    ordinal: int
    tick: int
    slot: int
    job: str
    plan_sha256: str
    task_sha256: str
    status: Literal["queued", "running", "retrying", "succeeded", "rejected", "canceled"]
    attempt: int
    max_attempts: int
    code: str | None
    deadline_kind: Literal["none", "lease_until", "retry_due"]
    deadline: str | None
    result_receipt: WorkerServiceResultReceipt | None


class WorkerServiceSnapshot(TypedDict):
    schema: Literal[1]
    observation: Literal["committed_store_snapshot"]
    package_sha256: str
    store_revision: str
    max_slots: int
    ticks: int
    schedule_succeeded: int
    schedule_failed: int
    last_slot: int | None
    next_due: int | None
    last_schedule_error: str | None
    admitted: int
    worker_succeeded: int
    worker_rejected: int
    worker_canceled: int
    worker_pending: int
    target_settled: bool
    worker_output_ports: dict[str, str]
    jobs: list[WorkerServiceJobObservation]


def _pin(value: object) -> bool:
    return type(value) is str and _SHA256.fullmatch(value) is not None


def snapshot_args(store: str | os.PathLike[str], package: str | os.PathLike[str], pin: str) -> list[str]:
    if not _pin(pin):
        raise EngineError("invalid_input")
    try:
        return ["watch-worker-service-status", _local_path(package), "--expect-package", pin,
                "--state-dir", _local_path(store)]
    except EngineError as exc:
        raise EngineError(exc.code) from None


def _uint(value: object, upper: int) -> bool:
    return type(value) is int and 0 <= value <= upper


def _code(v: object) -> bool:
    return type(v) is str and v in _CODES


def _deadline(v: object) -> bool:
    m = _DEADLINE.fullmatch(v) if type(v) is str else None
    if not m or v == "0001-01-01T00:00:00Z":
        return False
    y, mo, d, h, mi, s = map(int, m.groups())
    try:
        date(y, mo, d)
    except ValueError:
        return False
    return h < 24 and mi < 60 and s < 60


def _valid(value: object, pin: str) -> bool:
    r = value
    if type(r) is not dict or r.keys() != WorkerServiceSnapshot.__annotations__.keys():
        return False
    rev, target = r["store_revision"], r["max_slots"]
    if (type(r["schema"]) is not int or r["schema"] != 1
            or r["observation"] != "committed_store_snapshot" or r["package_sha256"] != pin
            or type(rev) is not str or not re.fullmatch(r"[1-9][0-9]{0,19}", rev) or int(rev) >= 1 << 64
            or not _uint(target, 32) or target == 0):
        return False
    counts = ("ticks", "schedule_succeeded", "schedule_failed", "admitted",
              "worker_succeeded", "worker_rejected", "worker_canceled", "worker_pending")
    if not all(_uint(r[k], target) for k in counts):
        return False
    ticks, admitted = r["ticks"], r["admitted"]
    last, due, err = r["last_slot"], r["next_due"], r["last_schedule_error"]
    if (r["schedule_succeeded"] + r["schedule_failed"] != ticks or r["schedule_succeeded"] != admitted
            or type(r["target_settled"]) is not bool
            or r["target_settled"] != (ticks == target and r["worker_pending"] == 0)
            or type(r["jobs"]) is not list or len(r["jobs"]) != admitted):
        return False
    if not ticks:
        if (last, due, err) != (None, None, None):
            return False
        stride = 0
    else:
        if (not _uint(last, _EPOCH) or not _uint(due, _EPOCH + _INTERVAL)
                or not 1 <= due - last <= _INTERVAL or err is not None and
                (not r["schedule_failed"] or not _code(err))):
            return False
        stride = due - last
    ports = r["worker_output_ports"]
    if (type(ports) is not dict or len(ports) > 128 or
            any(not re.fullmatch(r"[A-Za-z][A-Za-z0-9_-]{0,63}", k) or
                type(v) is not str or v not in _KINDS for k,v in ports.items())):
        return False
    tick, slot, plan, attempts = 0, -1, None, None
    seen: set[str] = set()
    grouped = dict.fromkeys((*_TERMINAL, "pending"), 0)

    def aligned(old_tick: int, old_slot: int, new_tick: int, new_slot: int) -> bool:
        gap = new_slot - old_slot
        return gap >= (new_tick - old_tick) * stride and gap % stride == 0

    for ordinal, j in enumerate(r["jobs"], 1):
        if type(j) is not dict or j.keys() != WorkerServiceJobObservation.__annotations__.keys():
            return False
        new_tick, new_slot = j["tick"], j["slot"]
        job, status, attempt, max_attempts, code = (j[k] for k in ("job", "status", "attempt", "max_attempts", "code"))
        if (type(j["ordinal"]) is not int or j["ordinal"] != ordinal or
                not _uint(new_tick, ticks) or new_tick <= tick or not _uint(new_slot, last) or new_slot <= slot or
                ordinal > 1 and not aligned(tick, slot, new_tick, new_slot) or
                type(job) is not str or not re.fullmatch(r"s[0-9a-f]{63}", job) or job in seen or
                not _pin(j["plan_sha256"]) or not _pin(j["task_sha256"]) or
                type(status) is not str or status not in (*_PENDING, *_TERMINAL) or
                not _uint(max_attempts, 16) or not max_attempts or not _uint(attempt, max_attempts)):
            return False
        if ordinal == 1:
            plan, attempts = j["plan_sha256"], max_attempts
        elif j["plan_sha256"] != plan or max_attempts != attempts:
            return False
        kind = {"running": "lease_until", "retrying": "retry_due"}.get(status, "none")
        if (j["deadline_kind"] != kind or
                (j["deadline"] is not None if kind == "none" else not _deadline(j["deadline"])) or
                (status == "queued" and attempt != 0) or
                (status in ("running", "retrying", "succeeded") and not attempt) or
                (status == "retrying" and (attempt == max_attempts or code not in ("temporary", "source_unavailable"))) or
                (status == "rejected" and not _code(code)) or
                (status not in ("retrying", "rejected") and code is not None) or
                (status in _PENDING and (ordinal != admitted or new_tick != ticks))):
            return False
        receipt = j["result_receipt"]
        if status == "succeeded":
            if (type(receipt) is not dict or receipt.keys() != {"bytes", "sha256"} or
                    not _uint(receipt["bytes"], 512 << 10) or receipt["bytes"] < 2 or not _pin(receipt["sha256"])):
                return False
        elif receipt is not None:
            return False
        seen.add(job)
        grouped["pending" if status in _PENDING else status] += 1
        tick, slot = new_tick, new_slot
    if ticks:
        if err is None and (tick != ticks or slot != last):
            return False
        if err is not None and (tick == ticks or slot == last or (admitted and not aligned(tick, slot, ticks, last))):
            return False
    return all(r["worker_" + k] == n for k,n in grouped.items())


def snapshot_report(raw: bytes, pin: str) -> WorkerServiceSnapshot:
    if len(raw) > REPLY_LIMIT:
        raise EngineError("output_limit")
    try:
        result = _decode_strict_json(raw)
        if _valid(result, pin):
            return cast(WorkerServiceSnapshot, result)
    except (ValueError, UnicodeError, RecursionError):
        pass
    raise EngineError("invalid_engine_response")


def snapshot_response(code: int, stdout: bytes, stderr: bytes, pin: str) -> WorkerServiceSnapshot:
    if code:
        raise EngineError(_strict_cli_error(stderr).code)
    if stderr:
        raise EngineError("invalid_engine_response")
    return snapshot_report(stdout, pin)


def run_snapshot(binary: str, args: list[str], timeout: float, pin: str) -> WorkerServiceSnapshot:
    try:
        raw = read_process(binary, args, timeout, stdout_limit=REPLY_LIMIT)
    except EngineError as exc:
        raise EngineError(exc.code) from None
    return snapshot_report(raw, pin)
