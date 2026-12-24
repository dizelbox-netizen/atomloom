"""Small, dependency-free client for a trusted local AtomLoom binary."""

from __future__ import annotations

from dataclasses import dataclass
from datetime import datetime, timezone
import hashlib
import json
import os
import re
import subprocess
import tempfile
import uuid
from pathlib import Path
from typing import Any, Literal, Mapping, Sequence, TypedDict, Union, cast

__all__ = [
    "OutputDraft",
    "CachePairDraftReport",
    "AppGuardedObjectField", "AppGuardedObjectOutput", "app_guarded_object_output",
    "AppContractComparison", "AppContractRouteChange", "LockedAppRevision",
    "AppContract", "AppRouteContract", "AppGuardedRecordPort", "AppGuardedRecordOutput", "app_guarded_record_ports", "app_guarded_record_output", "AppLockVerification", "AppReplayReport", "AtomSearchPage", "CheckpointStatus", "CompiledTextFormula", "Engine", "EngineError", "EventStatus", "EventGateProjection", "EventSignalStatus",
    "ExpressionDraftReport", "ExpressionVerification", "FanoutDraftReport", "FanoutReceiptReport",
    "FanoutVerification", "LocalHandoffReport", "LocalFeatures", "HubFormulaMatch", "HubFormulaPage",
    "PinnedWorkerJobReceipt", "QueueCounts", "QueueStatus", "QueueLeaseOverview", "TimedQueueStatus", "QueueJobStatus", "QueueResult", "RenderedTextFormula", "RunStats", "WatchRecord", "WatchScheduleProjection", "WatchTick",
]

_PinnedPacks = Sequence[tuple[Union[str, os.PathLike[str]], str]]
_SHA256 = re.compile(r"[0-9a-f]{64}")
_MAX_PINNED_PACKS = 32
_MAX_APP_REPLAY_CASES = 32
_MAX_LOCAL_HANDOFF_CASES = 64
_MAX_FANOUT_CANDIDATES = 128
_MAX_FANOUT_CASES = 24
_MAX_EXPRESSION_CASES = 24
_EXPRESSION_SEARCH_CAPS = {"calls": 4, "candidates": 128, "search_states": 4096}
_APP_LOCK_CATEGORIES = ("manifest", "packs", "operations", "routes")
_CHECKPOINT_ID = re.compile(r"[A-Za-z0-9_.-]{1,128}")
_MAX_PINNED_WORKER_JOB_BYTES = (512 << 10) + 4096
_QUEUE_JOB_ID = re.compile(r"[A-Za-z][A-Za-z0-9_-]{0,63}")
_JSONValue = Union[str, int, bool, None, list["_JSONValue"], dict[str, "_JSONValue"]]


class AtomSearchPage(TypedDict):
    atoms: list[dict[str, Any]]
    total: int
    next: str | None


class RunStats(TypedDict):
    step_budget_used: int
    native_calls: int
    cache_hits: int
    output_byte_budget_used: int


def _measurement_report(response: Any) -> RunStats:
    stats = response.get("stats") if isinstance(response, dict) else None
    if (not isinstance(stats, dict)
            or set(response) != {"protocol", "request_id", "state", "stats"}
            or set(stats) != {"step_budget_used", "native_calls", "cache_hits", "output_byte_budget_used"}
            or any(type(value) is not int or not 0 <= value <= 2**63 - 1 for value in stats.values())):
        raise EngineError("invalid_engine_response")
    return cast(RunStats, stats)


_PORT_NAME = re.compile(r"[A-Za-z][A-Za-z0-9_-]{0,63}")
_ATOM_VERSION = re.compile(r"(?:0|[1-9][0-9]{0,8})(?:\.(?:0|[1-9][0-9]{0,8})){2}")
_KINDS = frozenset({"bool", "string", "int64", "object", "array", "records", "money", "null"})


def _operation_key(value: Any) -> bool:
    if not isinstance(value, str):
        return False
    name, sep, version = value.partition("@")
    return bool(sep and len(name) <= 128 and all(_PORT_NAME.fullmatch(part) for part in name.split("."))
                and _ATOM_VERSION.fullmatch(version))


def _atom_search_query(text: str, inputs: Mapping[str, str] | None, output: str | None,
                       after: str | None, limit: int) -> dict[str, Any]:
    try:
        if not isinstance(text, str) or len(text.encode("utf-8")) > 128:
            raise ValueError
        if type(limit) is not int or not 1 <= limit <= 128:
            raise ValueError
        payload: dict[str, Any] = {"text": text, "limit": limit}
        if inputs is not None:
            if not isinstance(inputs, Mapping) or len(inputs) > 16 or any(
                not isinstance(key, str) or not _PORT_NAME.fullmatch(key)
                or not isinstance(kind, str) or kind not in _KINDS for key, kind in inputs.items()
            ):
                raise ValueError
            payload["inputs"] = dict(inputs)
        if output is not None:
            if not isinstance(output, str) or output not in _KINDS:
                raise ValueError
            payload["output"] = output
        if after is not None:
            if not _operation_key(after):
                raise ValueError
            payload["after"] = after
    except (TypeError, ValueError, UnicodeError) as exc:
        raise EngineError("invalid_input") from exc
    return payload


def _atom_search_report(response: Any, payload: Mapping[str, Any]) -> AtomSearchPage:
    def invalid() -> EngineError:
        return EngineError("invalid_engine_response")
    if not isinstance(response, dict) or set(response) != {"protocol","request_id","state","page"}:
        raise invalid()
    page = response["page"]
    if not isinstance(page, dict) or page.keys() not in ({"atoms", "total"}, {"atoms", "total", "next"}):
        raise invalid()
    atoms, total, cursor = page["atoms"], page["total"], page.get("next")
    if not isinstance(atoms, list) or type(total) is not int or total < len(atoms) or len(atoms) > payload["limit"]:
        raise invalid()
    previous = payload.get("after", "")
    for atom in atoms:
        if not isinstance(atom, dict) or atom.keys() != {"name","version","inputs","output","effect"}:
            raise invalid()
        if not isinstance(atom["name"], str) or not isinstance(atom["version"], str):
            raise invalid()
        key = atom["name"] + "@" + atom["version"]
        if (not _operation_key(key) or key <= previous or atom["effect"] != "pure"
            or not isinstance(atom["output"], str) or atom["output"] not in _KINDS
            or not isinstance(atom["inputs"], dict) or any(
                not _PORT_NAME.fullmatch(name) or not isinstance(kind, str) or kind not in _KINDS
                for name, kind in atom["inputs"].items())
            or payload.get("output", atom["output"]) != atom["output"]
            or not all(atom["inputs"].get(name) == kind for name, kind in payload.get("inputs", {}).items())
            or payload.get("text", "").strip().lower() not in key.lower()):
            raise invalid()
        previous = key
    if "next" in page and (not atoms or len(atoms) != payload["limit"] or cursor != previous or total <= len(atoms)):
        raise invalid()
    return {"atoms": atoms, "total": total, "next": cursor}


class HubFormulaMatch(TypedDict):
    key: str
    pack: str
    hash: str
    manifest_sha256: str
    inputs: dict[str, str]
    outputs: dict[str, str]


class HubFormulaPage(TypedDict):
    operations: list[HubFormulaMatch]
    total: int
    next: str | None


def _hub_formula_request(pinned_packs: _PinnedPacks, text: str, inputs: Mapping[str, str] | None,
                         outputs: Mapping[str, str] | None, after: str | None, limit: int) -> tuple[list[str], dict[str, Any]]:
    args = Engine._pack_args(pinned_packs)
    if not args:
        raise EngineError("invalid_input")
    query = _atom_search_query(text, inputs, None, after, limit)
    _atom_search_query("", outputs, None, None, limit)
    query["outputs"] = dict(outputs or {})
    query["pins"] = set(args[2::3])
    command = ["hub-search-typed", *args, "--limit", str(limit)]
    if text:
        command.extend(["--query", text])
    if after is not None:
        command.extend(["--after", after])
    for key, flag in (("inputs", "--input-port"), ("outputs", "--output-port")):
        for name, kind in sorted(query.get(key, {}).items()):
            command.extend([flag, f"{name}:{kind}"])
    return command, query


def _hub_formula_report(value: Any, query: Mapping[str, Any]) -> HubFormulaPage:
    def fail() -> EngineError:
        return EngineError("invalid_engine_response")

    def ports(v: Any) -> bool:
        return isinstance(v, dict) and len(v) <= 128 and all(
            isinstance(k, str) and _PORT_NAME.fullmatch(k) and isinstance(kind, str) and kind in _KINDS
            for k, kind in v.items()
        )

    if not isinstance(value, dict) or value.keys() not in ({"operations", "total"}, {"operations", "total", "next"}):
        raise fail()
    ops, total = value["operations"], value["total"]
    if not isinstance(ops, list) or type(total) is not int or not len(ops) <= total <= 20000 or len(ops) > query["limit"]:
        raise fail()
    previous = query.get("after", "")
    for op in ops:
        if (not isinstance(op, dict) or op.keys() != {"key", "pack", "hash", "manifest_sha256", "inputs", "outputs"}
                or not _operation_key(op["key"]) or not _operation_key(op["pack"])
                or op["key"] <= previous or query["text"].lower() not in op["key"].lower()
                or not isinstance(op["hash"], str) or not _SHA256.fullmatch(op["hash"])
                or not isinstance(op["manifest_sha256"], str) or op["manifest_sha256"] not in query["pins"]
                or not all(ports(op[k]) and all(op[k].get(n) == v for n, v in query.get(k, {}).items())
                           for k in ("inputs", "outputs"))):
            raise fail()
        previous = op["key"]
    cursor = value.get("next")
    if "next" in value and (len(ops) != query["limit"] or cursor != previous or total <= len(ops)):
        raise fail()
    return {"operations": ops, "total": total, "next": cursor}


def _hub_export_args(operation: str, pinned_packs: _PinnedPacks, expect_plan: str) -> list[str]:
    args = Engine._pack_args(pinned_packs)
    if not args or not _operation_key(operation) or not isinstance(expect_plan, str) or not _SHA256.fullmatch(expect_plan):
        raise EngineError("invalid_input")
    return ["hub-export", operation, *args]


def _hub_export_document(doc: Any) -> dict[str, Any]:
    if (not isinstance(doc, dict) or type(doc.get("schema")) is not int or doc["schema"] != 1
            or doc.keys() not in ({"schema", "entry", "definitions"}, {"schema", "name", "inputs", "steps", "outputs"})):
        raise EngineError("invalid_engine_response")
    return doc


class EventGateProjection(TypedDict):
    as_of: str
    not_before: str
    deadline: str
    accepted: bool
    phase: Literal["not_open", "waiting", "expired", "matched"]


class _EventStatusRequired(TypedDict):
    id: str
    status: str
    revision: int
    plan_sha256: str


class EventStatus(_EventStatusRequired, total=False):
    error: str
    event_gate: EventGateProjection


class EventSignalStatus(EventStatus):
    accepted: bool


_EVENT_TIME = re.compile(
    r"([0-9]{4}-[0-9]{2}-[0-9]{2}T(?:[01][0-9]|2[0-3]):[0-5][0-9]:[0-5][0-9])"
    r"(?:\.([0-9]{1,9}))?(Z|[+-](?:[01][0-9]|2[0-3]):[0-5][0-9])"
)
_EVENT_CODE = re.compile(r"[a-z][a-z0-9_]{0,63}")


def _event_time_ns(value: Any) -> int:
    if not isinstance(value, str) or len(value) > 35:
        raise ValueError
    match = _EVENT_TIME.fullmatch(value)
    if not match:
        raise ValueError
    whole, fraction, offset = match.groups()
    utc = datetime.fromisoformat(whole + ("+00:00" if offset == "Z" else offset)).astimezone(timezone.utc)
    delta = utc - datetime(1970, 1, 1, tzinfo=timezone.utc)
    return (delta.days * 86400 + delta.seconds) * 1_000_000_000 + int((fraction or "").ljust(9, "0"))


def _local_run_args(command: str, store: str | os.PathLike[str], run_id: str, at: str | None = None) -> list[str]:
    if not isinstance(run_id, str) or not _CHECKPOINT_ID.fullmatch(run_id) or run_id.startswith("--"):
        raise EngineError("invalid_input")
    args = [command, "--store", _local_path(store), "--id", run_id]
    if at is not None:
        try:
            _event_time_ns(at)
        except (ValueError, OverflowError) as exc:
            raise EngineError("invalid_input") from exc
        args += ["--at", at]
    return args


def _event_read_report(data: Any, run_id: str, at: str | None) -> EventStatus:
    def invalid() -> EngineError:
        return EngineError("invalid_engine_response")

    allowed = {"id", "status", "revision", "plan_sha256"}
    if at is not None:
        allowed.add("event_gate")
    if (not isinstance(data, dict) or data.keys() not in (allowed, allowed | {"error"})
            or data["id"] != run_id or type(data["revision"]) is not int or not 1 <= data["revision"] <= 2**63-1
            or data["status"] not in ("waiting", "queued", "running", "succeeded", "rejected", "canceled")
            or not isinstance(data["plan_sha256"], str) or not _SHA256.fullmatch(data["plan_sha256"])
            or ("error" in data and (not isinstance(data["error"], str) or not _EVENT_CODE.fullmatch(data["error"])))):
        raise invalid()
    if at is not None:
        gate = data["event_gate"]
        if not isinstance(gate, dict) or gate.keys() != {"as_of","not_before","deadline","accepted","phase"} or type(gate["accepted"]) is not bool:
            raise invalid()
        try:
            seen, start, end = map(_event_time_ns, (gate["as_of"], gate["not_before"], gate["deadline"]))
            if seen != _event_time_ns(at) or end <= start:
                raise ValueError
        except (ValueError, OverflowError):
            raise invalid() from None
        phase = "matched" if gate["accepted"] else "not_open" if seen < start else "expired" if seen >= end else "waiting"
        if gate["phase"] != phase:
            raise invalid()
    return cast(EventStatus, data)


def _local_run_plan_args(
    command: str, store: str | os.PathLike[str], run_id: str, formula: str | os.PathLike[str], expect_plan: str,
) -> list[str]:
    if not isinstance(expect_plan, str) or not _SHA256.fullmatch(expect_plan):
        raise EngineError("invalid_input")
    args = _local_run_args(command, store, run_id)
    return [args[0], _local_path(formula), *args[1:], "--expect-plan", expect_plan]


def _event_arm_options(source: str, kind: str, not_before: str, deadline: str) -> list[str]:
    try:
        for v, maximum in ((source, 256), (kind, 128)):
            if (not isinstance(v, str) or not v or len(v.encode("utf-8")) > maximum or v.startswith("--")
                    or any(ord(c) < 32 or ord(c) == 127 for c in v)):
                raise ValueError
        if _event_time_ns(deadline) <= _event_time_ns(not_before):
            raise ValueError
    except (ValueError, OverflowError, UnicodeError) as exc:
        raise EngineError("invalid_input") from exc
    return ["--source", source, "--type", kind, "--not-before", not_before, "--deadline", deadline]


def _event_revision(revision: int) -> list[str]:
    if type(revision) is not int or not 1 <= revision <= 2**63-1:
        raise EngineError("invalid_input")
    return ["--revision", str(revision)]


def _event_step_report(data: Any, run_id: str, expect_plan: str, *, signal: bool = False) -> EventStatus:
    if not isinstance(data, dict):
        raise EngineError("invalid_engine_response")
    accepted = data.get("accepted")
    if signal and type(accepted) is not bool:
        raise EngineError("invalid_engine_response")
    inspect = dict(data)
    if signal:
        del inspect["accepted"]
    result = _event_read_report(inspect, run_id, None)
    if result["plan_sha256"] != expect_plan:
        raise EngineError("invalid_engine_response")
    return cast(EventStatus, data)

# Native sdk.go Code values and the local transport's fixed failure codes.
# Event cancellation alone uses this closed diagnostic surface.
_EVENT_CANCEL_NATIVE_CODES = frozenset({
    "invalid_input", "invalid_version", "policy_denied", "limit", "canceled",
    "source_unavailable", "unknown_outcome", "temporary", "owner_required", "conflict", "failed",
})
_EVENT_CANCEL_ERROR_CODES = _EVENT_CANCEL_NATIVE_CODES | {
    "engine_failed", "engine_unavailable", "deadline", "queue_deadline", "output_limit",
    "transport_failed", "invalid_engine_response",
}


def _event_cancel_args(
    store: str | os.PathLike[str], run_id: str, formula: str | os.PathLike[str], revision: int, expect_plan: str,
) -> list[str]:
    flags = _event_revision(revision)
    if revision == (1 << 63) - 1:
        raise EngineError("invalid_input")
    return _local_run_plan_args("event-cancel", store, run_id, formula, expect_plan) + flags


def _event_cancel_report(data: Any, run_id: str, expect_plan: str, revision: int) -> EventStatus:
    report = _event_step_report(data, run_id, expect_plan)
    if (report["status"] != "canceled" or report["revision"] != revision + 1
            or "error" in report and report["error"] not in _EVENT_CANCEL_NATIVE_CODES):
        raise EngineError("invalid_engine_response")
    return report


def _event_cancel_error(error: EngineError) -> EngineError:
    code = error.code
    return EngineError(code if isinstance(code, str) and code in _EVENT_CANCEL_ERROR_CODES else "engine_failed")


def _event_result_report(data: Any) -> dict[str, Any]:
    if not isinstance(data, dict):
        raise EngineError("invalid_engine_response")
    return data


class _WatchRecordRequired(TypedDict):
    job: str
    binding: str
    next_due: int
    last_slot: int
    ticks: int
    succeeded: int
    failed: int
    state: dict[str, Any]
    last_result: Any


class WatchRecord(_WatchRecordRequired, total=False):
    error: str


class WatchTick(TypedDict):
    ran: bool
    record: WatchRecord


def _workspace_pin_args(expect_workspace: str | None) -> list[str]:
    if expect_workspace is None:
        return []
    if not isinstance(expect_workspace, str) or not _SHA256.fullmatch(expect_workspace):
        raise EngineError("invalid_input")
    return ["--expect-workspace", expect_workspace]


def _workspace_run_args(
    workspace: str | os.PathLike[str], expect_plan: str, expect_workspace: str | None = None,
) -> list[str]:
    if not isinstance(expect_plan, str) or not _SHA256.fullmatch(expect_plan):
        raise EngineError("invalid_input")
    return ["run-workspace", _local_path(workspace), "--expect-plan", expect_plan,
            *_workspace_pin_args(expect_workspace)]


def _workspace_outputs(reply: Any) -> dict[str, Any]:
    if (not isinstance(reply, dict) or not 1 <= len(reply) <= 128
            or any(not isinstance(k, str) or not _QUEUE_JOB_ID.fullmatch(k) for k in reply)):
        raise EngineError("invalid_engine_response")
    return reply


def _watch_args(mode: str, store: str | os.PathLike[str], formula: str | os.PathLike[str],
                every_seconds: int, expect_plan: str, initial: str | os.PathLike[str] | None,
                config: str | os.PathLike[str] | None) -> list[str]:
    if (type(every_seconds) is not int or not 1 <= every_seconds <= 30 * 86400
            or not isinstance(expect_plan, str) or not _SHA256.fullmatch(expect_plan)):
        raise EngineError("invalid_input")
    arguments = ["watch", _local_path(formula), mode, "--state-dir", _local_path(store),
                 "--every", f"{every_seconds}s", "--expect-plan", expect_plan]
    if initial is not None:
        arguments += ["--initial", _local_path(initial)]
    if config is not None:
        arguments += ["--config", _local_path(config)]
    return arguments


_WATCH_LAST_UNIX_SECOND = 253402300799


@dataclass(frozen=True)
class WatchScheduleProjection:
    """Current committed schedule projected at a supplied Unix second."""

    ticks: int
    succeeded: int
    failed: int
    last_slot: int
    next_due: int
    eligible_slot: int | None
    coalesced: int


def _watch_inspect_args(store: str | os.PathLike[str], formula: str | os.PathLike[str],
                        every_seconds: int, expect_plan: str, as_of_unix: int,
                        initial: str | os.PathLike[str] | None,
                        config: str | os.PathLike[str] | None) -> list[str]:
    if type(as_of_unix) is not int or not 0 <= as_of_unix <= _WATCH_LAST_UNIX_SECOND:
        raise EngineError("invalid_input")
    try:
        args = _watch_args("--inspect", store, formula, every_seconds, expect_plan, initial, config)
    except EngineError:
        raise EngineError("invalid_input") from None
    return [*args, "--as-of", str(as_of_unix)]


def _watch_inspect_error(error: EngineError) -> EngineError:
    codes = ("invalid_input", "invalid_version", "source_unavailable", "conflict", "canceled",
             "limit", "policy_denied", "temporary", "failed", "deadline", "queue_deadline",
             "engine_unavailable", "engine_failed", "output_limit", "transport_failed",
             "invalid_engine_response")
    return EngineError(error.code if error.code in codes else "invalid_engine_response")


def _watch_inspect_report(raw: Any, period: int, as_of: int) -> WatchScheduleProjection:
    keys = {"ticks", "succeeded", "failed", "last_slot", "next_due", "eligible_slot", "coalesced"}
    if type(raw) is not dict or raw.keys() != keys:
        raise EngineError("invalid_engine_response")
    if any(type(raw[k]) is not int or not 0 <= raw[k] < (1 << 63)
           for k in keys - {"eligible_slot"}):
        raise EngineError("invalid_engine_response")
    ticks, good, failed = raw["ticks"], raw["succeeded"], raw["failed"]
    last, next_due = raw["last_slot"], raw["next_due"]
    eligible, coalesced = raw["eligible_slot"], raw["coalesced"]
    if (ticks < 1 or good + failed != ticks or last > _WATCH_LAST_UNIX_SECOND
            or next_due != last + period):
        raise EngineError("invalid_engine_response")
    if next_due > as_of:
        if eligible is not None or coalesced != 0:
            raise EngineError("invalid_engine_response")
    else:
        missed = (as_of - next_due) // period
        if type(eligible) is not int or eligible != next_due + missed * period or coalesced != missed:
            raise EngineError("invalid_engine_response")
    return WatchScheduleProjection(ticks, good, failed, last, next_due, eligible, coalesced)


def _watch_record(value: Any, period: int) -> WatchRecord:
    invalid = EngineError("invalid_engine_response")
    required = {"job","binding","next_due","last_slot","ticks","succeeded","failed","state","last_result"}
    if not isinstance(value, dict) or value.keys() not in (required, required | {"error"}):
        raise invalid
    if (not isinstance(value["job"], str) or not _QUEUE_JOB_ID.fullmatch(value["job"])
            or not isinstance(value["binding"], str) or not _SHA256.fullmatch(value["binding"])
            or not isinstance(value["state"], dict)):
        raise invalid
    for name in ("next_due", "last_slot", "ticks", "succeeded", "failed"):
        n = value[name]
        if type(n) is not int or not -(1 << 63) <= n < (1 << 63):
            raise invalid
    if (value["next_due"] - value["last_slot"] != period or value["ticks"] < 1
            or min(value["succeeded"], value["failed"]) < 0
            or value["succeeded"] + value["failed"] != value["ticks"]):
        raise invalid
    if "error" in value and (value["failed"] == 0 or not isinstance(value["error"], str)
                             or not _EVENT_CODE.fullmatch(value["error"])):
        raise invalid
    return cast(WatchRecord, value)


def _watch_tick_report(value: Any, period: int) -> WatchTick:
    if not isinstance(value, dict) or value.keys() != {"ran", "record"} or type(value["ran"]) is not bool:
        raise EngineError("invalid_engine_response")
    return {"ran": value["ran"], "record": _watch_record(value["record"], period)}


class LocalFeatures(TypedDict):
    schema: Literal[1]
    os: str
    arch: str
    compiled: dict[str, bool]


def _local_features_report(data: Any) -> LocalFeatures:
    platform_name = re.compile(r"[a-z0-9_]{1,32}")
    known = {"pure_protocol", "local_hub", "local_watch", "local_checkpoint", "local_event", "local_queue", "worker_tls_loopback"}
    if (not isinstance(data, dict) or data.keys() != {"schema", "os", "arch", "compiled"}
            or type(data["schema"]) is not int or data["schema"] != 1
            or not all(isinstance(data[k], str) and platform_name.fullmatch(data[k]) for k in ("os", "arch"))
            or not isinstance(data["compiled"], dict) or not known <= data["compiled"].keys()
            or len(data["compiled"]) > 64 or not all(isinstance(k, str) and platform_name.fullmatch(k) and type(v) is bool
                                                    for k, v in data["compiled"].items())):
        raise EngineError("invalid_engine_response")
    return cast(LocalFeatures, data)


class AppLockVerification(TypedDict):
    status: Literal["unchanged", "changed"]
    changed: list[Literal["manifest", "packs", "operations", "routes"]]


@dataclass(frozen=True)
class LockedAppRevision:
    manifest: str | os.PathLike[str]
    lock: str | os.PathLike[str]
    lock_sha256: str
    pinned_packs: _PinnedPacks = ()


_AppContractChangeReason = Literal[
    "added", "removed", "request_encoding_changed", "request_schema_changed",
    "response_media_changed", "response_schema_changed", "plan_changed",
]
_APP_CONTRACT_CHANGE_REASONS = (
    "added", "removed", "request_encoding_changed", "request_schema_changed",
    "response_media_changed", "response_schema_changed", "plan_changed",
)


class AppContractRouteChange(TypedDict):
    method: Literal["GET", "POST"]
    path: str
    reasons: list[_AppContractChangeReason]


class AppContractComparison(TypedDict):
    schema: Literal[1]
    status: Literal["unchanged", "changed"]
    baseline_lock_sha256: str
    candidate_lock_sha256: str
    structural_changed: bool
    shared_route_plan_changed: bool
    routes: list[AppContractRouteChange]


class AppReplayReport(TypedDict):
    passed: bool
    cases: int
    mismatches: list[int]


class CheckpointStatus(TypedDict):
    id: str
    plan_sha256: str
    revision: int
    completed: int
    total: int
    done: bool


def _checkpoint_numbers(*values: tuple[str, int, int]) -> list[str]:
    args = []
    for flag, value, limit in values:
        if type(value) is not int or value < 1:
            raise EngineError("invalid_input")
        if value > limit:
            raise EngineError("limit")
        args.extend([flag, str(value)])
    return args


def _checkpoint_start_args(
    store: str | os.PathLike[str], id: str, formula: str | os.PathLike[str], input_path: str | os.PathLike[str],
    expect_plan: str, steps: int, bytes: int, retries: int, timeout_ms: int, workers: int | None,
) -> list[str]:
    args = _local_run_plan_args("checkpoint-start", store, id, formula, expect_plan)
    args.extend(["--input", _local_path(input_path)])
    args.extend(_checkpoint_numbers(
        ("--steps", steps, 100_000), ("--bytes", bytes, 1 << 20),
        ("--retries", retries, 32), ("--timeout-ms", timeout_ms, 30_000),
    ))
    if workers is not None:
        args.extend(_checkpoint_numbers(("--workers", workers, 128)))
    return args


def _checkpoint_advance_args(
    store: str | os.PathLike[str], id: str, formula: str | os.PathLike[str], expect_plan: str, revision: int,
) -> list[str]:
    args = _local_run_plan_args("checkpoint-advance", store, id, formula, expect_plan)
    return args + _checkpoint_numbers(("--revision", revision, (1 << 64) - 1))


def _checkpoint_status_report(
    data: Any, id: str, plan: str | None = None, revision: int | None = None,
) -> CheckpointStatus:
    if (
        not isinstance(data, dict)
        or data.keys() != {"id", "plan_sha256", "revision", "completed", "total", "done"}
        or data["id"] != id
        or not isinstance(data["plan_sha256"], str)
        or not _SHA256.fullmatch(data["plan_sha256"])
        or (plan is not None and plan != data["plan_sha256"])
        or any(type(data[key]) is not int for key in ("revision", "completed", "total"))
        or not 0 <= data["completed"] <= data["total"] <= 128
        or type(data["done"]) is not bool
        or (data["done"] and data["completed"] != data["total"])
        or (not data["done"] and data["total"] > 0 and data["completed"] == data["total"])
        or data["revision"] != (max(data["total"], 1) + 1 if data["done"] else data["completed"] + 1)
        or (revision is not None and data["revision"] != revision)
    ):
        raise EngineError("invalid_engine_response")
    return cast(CheckpointStatus, data)


def _checkpoint_result_report(result: Any) -> dict[str, _JSONValue]:
    if not isinstance(result, dict):
        raise EngineError("invalid_engine_response")
    return cast(dict[str, _JSONValue], result)


class RenderedTextFormula(TypedDict):
    plan_hash: str
    source: str


class CompiledTextFormula(TypedDict):
    plan_hash: str
    formula: dict[str, Any]
    contract: dict[str, Any]


class ExpressionDraftReport(TypedDict):
    artifact_sha256: str
    plan_sha256: str
    calls: int
    candidates: int
    search_states: int


class ExpressionVerification(TypedDict):
    artifact_sha256: str
    plan_sha256: str
    passed: bool
    cases: int
    correct: int
    wrong: int
    missing: int
    violations: int


class FanoutDraftReport(TypedDict):
    artifact_sha256: str
    plan_sha256: str
    candidates: int


class FanoutVerification(TypedDict):
    artifact_sha256: str
    plan_sha256: str
    passed: bool
    cases: int
    correct: int
    wrong: int
    missing: int
    violations: int


class FanoutReceiptReport(TypedDict):
    schema: Literal[1]
    artifact_sha256: str
    receipt_sha256: str
    plan_sha256: str
    holdout_sha256: str
    cases: int
    correct: int


class LocalHandoffReport(TypedDict):
    status: Literal["review_checked"]
    plan_sha256: str
    review_sha256: str
    case_count: int


class PinnedWorkerJobReceipt(TypedDict):
    job: str
    sha256: str
    plan_sha256: str
    outputs: dict[str, _JSONValue]


class QueueCounts(TypedDict):
    queued: int
    running: int
    retrying: int
    succeeded: int
    rejected: int
    canceled: int


class QueueStatus(TypedDict):
    status: Literal["ok"]
    counts: QueueCounts
    retained: int
    retired: int
    retained_limit: int
    retired_limit: int


class QueueLeaseOverview(TypedDict):
    at: str
    running_active: int
    running_expired: int
    retry_due: int
    retry_waiting: int


class TimedQueueStatus(QueueStatus):
    leases: QueueLeaseOverview


class _QueueJobRequired(TypedDict):
    status: Literal["queued", "running", "retrying", "succeeded", "rejected", "canceled"]
    attempt: int
    max_attempts: int


class QueueJobStatus(_QueueJobRequired, total=False):
    code: str
    deadline: str
    timing: Literal["lease_active", "lease_expired", "retry_waiting", "retry_due"]


def _queue_job_status_args(directory: str | os.PathLike[str], job: str, as_of: str | None) -> list[str]:
    if not isinstance(job, str) or not _QUEUE_JOB_ID.fullmatch(job):
        raise EngineError("invalid_input")
    args = ["queue-job-status", "--dir", _local_path(directory), "--job", job]
    if as_of is not None:
        try:
            if _event_time_ns(as_of) == _event_time_ns("0001-01-01T00:00:00Z"):
                raise ValueError
        except (ValueError, OverflowError) as exc:
            raise EngineError("invalid_input") from exc
        args.extend(("--at", as_of))
    return args


def _queue_job_status_error(exc: EngineError) -> EngineError:
    # Only fixed public status/transport codes may cross this metadata boundary.
    known = ("invalid_input", "source_unavailable", "conflict", "canceled",
             "deadline", "engine_unavailable", "output_limit", "invalid_engine_response")
    return EngineError(exc.code if exc.code in known else "invalid_engine_response")


def _queue_job_status_report(report: Any, as_of: str | None) -> QueueJobStatus:
    bad = EngineError("invalid_engine_response")
    if not isinstance(report, dict):
        raise bad
    status = report.get("status")
    if status not in ("queued", "running", "retrying", "succeeded", "rejected", "canceled"):
        raise bad
    keys = {"status", "attempt", "max_attempts"}
    timed = status in ("running", "retrying")
    if timed:
        keys.add("deadline")
    if timed and as_of is not None:
        keys.add("timing")
    if status in ("retrying", "rejected"):
        keys.add("code")
    if report.keys() != keys:
        raise bad
    attempt, maximum = report["attempt"], report["max_attempts"]
    if (type(attempt) is not int or type(maximum) is not int or not 0 <= attempt <= maximum <= 16
            or maximum < 1 or status == "queued" and attempt != 0
            or status in ("running", "retrying", "succeeded") and attempt == 0
            or status == "retrying" and attempt == maximum):
        raise bad
    if status == "retrying" and report["code"] not in ("temporary", "source_unavailable"):
        raise bad
    if status == "rejected" and report["code"] not in (
        "invalid_input", "invalid_version", "policy_denied", "limit", "canceled", "source_unavailable",
        "unknown_outcome", "temporary", "owner_required", "conflict", "failed",
    ):
        raise bad
    if timed:
        try:
            deadline = report["deadline"]
            ns = _event_time_ns(deadline)
            if not deadline.endswith("Z") or ns == _event_time_ns("0001-01-01T00:00:00Z"):
                raise ValueError
            if as_of is not None:
                passed = _event_time_ns(as_of) >= ns
                expected = (("lease_expired" if passed else "lease_active") if status == "running"
                            else ("retry_due" if passed else "retry_waiting"))
                if report["timing"] != expected:
                    raise ValueError
        except (ValueError, OverflowError) as exc:
            raise bad from exc
    return cast(QueueJobStatus, report)


def _queue_status_report(report: Any) -> QueueStatus:
    totals = ("retained", "retired", "retained_limit", "retired_limit")
    if (
        not isinstance(report, dict)
        or report.keys() != {"status", "counts", *totals}
        or report["status"] != "ok"
        or any(type(report[k]) is not int or report[k] < 0 for k in totals)
    ):
        raise EngineError("invalid_engine_response")
    counts = report["counts"]
    if (
        not isinstance(counts, dict)
        or counts.keys() != {"queued", "running", "retrying", "succeeded", "rejected", "canceled"}
        or any(type(n) is not int or n < 0 for n in counts.values())
        or sum(counts.values()) != report["retained"]
        or not 0 <= report["retained"] <= report["retained_limit"]
        or not 0 <= report["retired"] <= report["retired_limit"]
        or min(report["retained_limit"], report["retired_limit"]) == 0
    ):
        raise EngineError("invalid_engine_response")
    return cast(QueueStatus, report)


def _queue_status_at_args(directory: str | os.PathLike[str], at: str) -> list[str]:
    try:
        if _event_time_ns(at) == _event_time_ns("0001-01-01T00:00:00Z"):
            raise ValueError
    except (ValueError, OverflowError) as exc:
        raise EngineError("invalid_input") from exc
    return ["queue-status", "--dir", _local_path(directory), "--at", at]


def _timed_queue_status_report(report: Any, at: str) -> TimedQueueStatus:
    if not isinstance(report, dict) or "leases" not in report:
        raise EngineError("invalid_engine_response")
    common = _queue_status_report({key: val for key, val in report.items() if key != "leases"})
    timing = report["leases"]
    counts = ("running_active", "running_expired", "retry_due", "retry_waiting")
    if (not isinstance(timing, dict) or timing.keys() != {"at", *counts}
            or any(type(timing[key]) is not int or timing[key] < 0 for key in counts)
            or timing["running_active"] + timing["running_expired"] != common["counts"]["running"]
            or timing["retry_due"] + timing["retry_waiting"] != common["counts"]["retrying"]):
        raise EngineError("invalid_engine_response")
    try:
        if (_event_time_ns(timing["at"]) != _event_time_ns(at) or not timing["at"].endswith("Z")):
            raise ValueError
    except (ValueError, OverflowError) as exc:
        raise EngineError("invalid_engine_response") from exc
    return cast(TimedQueueStatus, report)


class QueueResult(TypedDict):
    job: str
    status: Literal["succeeded"]
    result: dict[str, _JSONValue]


def _exact_json_int(value: str) -> int:
    number = int(value)
    if not -(1 << 63) <= number < (1 << 63):
        raise ValueError("number outside int64")
    return number


def _reject_json_number(_: str) -> None:
    raise ValueError("non-integer JSON number")


def _local_path(path: str | os.PathLike[str]) -> str:
    try:
        local = os.fspath(path)
        if not isinstance(local, str) or not local or "\x00" in local:
            raise ValueError("invalid path")
        absolute = str(Path(local).absolute())
        os.fsencode(absolute)
        return absolute
    except (TypeError, ValueError, OSError) as exc:
        raise EngineError("invalid_input") from exc


def _unique_json_object(pairs: list[tuple[str, Any]]) -> dict[str, Any]:
    result: dict[str, Any] = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate JSON field")
        result[key] = value
    return result


def _decode_strict_json(raw: bytes) -> Any:
    return json.loads(
        raw.decode("utf-8"), object_pairs_hook=_unique_json_object,
        parse_int=_exact_json_int, parse_float=_reject_json_number,
        parse_constant=_reject_json_number,
    )


def _strict_cli_error(stderr: bytes) -> EngineError:
    """Classify a strict transport error without exposing malformed payloads."""
    try:
        error = _decode_strict_json(stderr)
    except RecursionError:
        error = None
    except (ValueError, UnicodeError):
        # A failed process may write ordinary text or nothing.
        error = {}
    if not isinstance(error, dict):
        return EngineError("invalid_engine_response")
    code = error.get("code")
    if type(code) is not str or code not in _LOCAL_CLI_ERROR_CODES:
        return EngineError("engine_failed")
    # Keep only fixed public stage names, including the legacy queue "read"
    # stage. Diagnostic nodes and arbitrary stage text are never forwarded.
    stage = error.get("stage")
    public_stages = ("atom", "compile", "inputs", "parse", "read", "register", "run")
    return EngineError(code, stage=stage if type(stage) is str and stage in public_stages else "")


class EngineError(RuntimeError):
    """Stable engine error code, without dumping subprocess or input data."""

    def __init__(self, code: str, *, stage: str = "", node: str = "") -> None:
        super().__init__(f"AtomLoom: {code}")
        self.code = code
        self.stage = stage
        self.node = node


_CONTRACT_META = "https://json-schema.org/draft/2020-12/schema"
_CONTRACT_INT = {"type": "integer", "minimum": -(1 << 63), "maximum": (1 << 63) - 1}
_CONTRACT_KINDS = (
    *({"type": kind} for kind in ("boolean", "string", "null", "array", "object")),
    _CONTRACT_INT,
    {"type": "array", "items": {"type": "object"}},
    {"type": "object", "required": ["currency", "minor"], "additionalProperties": False,
     "properties": {"minor": _CONTRACT_INT,
                    "currency": {"type": "string", "minLength": 3, "maxLength": 3, "pattern": "^[A-Z]{3}$"}}},
)


class AppRouteContract(TypedDict):
    method: Literal["GET", "POST"]
    path: str
    request_encoding: Literal["query", "json_body"]
    response_media_type: Literal["application/json", "text/plain", "text/html"]
    plan_hash: str
    input_schema: dict[str, Any]
    output_schema: dict[str, Any]


class AppContract(TypedDict):
    contract_version: int
    name: str
    routes: list[AppRouteContract]


def _contract_exact(value: Any, expected: Any) -> bool:
    if type(value) is not type(expected):
        return False
    if isinstance(expected, dict):
        return value.keys() == expected.keys() and all(_contract_exact(value[key], val) for key, val in expected.items())
    if isinstance(expected, list):
        return len(value) == len(expected) and all(_contract_exact(a, b) for a, b in zip(value, expected))
    return value == expected


def _contract_kind_schema(value: Any) -> bool:
    return any(_contract_exact(value, shape) for shape in _CONTRACT_KINDS)


def _contract_report(data: Any) -> dict[str, Any]:
    if (
        not isinstance(data, dict)
        or data.keys() != {"contract_version", "formula", "plan_hash", "input_schema", "output_schema"}
        or type(data["contract_version"]) is not int or data["contract_version"] != 1
        or not isinstance(data["formula"], str) or not 1 <= len(data["formula"]) <= 128
        or not isinstance(data["plan_hash"], str) or not _SHA256.fullmatch(data["plan_hash"])
    ):
        raise EngineError("invalid_engine_response")
    # Walk only the bounded expected structure and keep bool and int distinct.
    for key in ("input_schema", "output_schema"):
        schema = data[key]
        if (
            not isinstance(schema, dict)
            or schema.keys() != {"$schema", "type", "required", "additionalProperties", "properties"}
            or schema["$schema"] != _CONTRACT_META or schema["type"] != "object"
            or schema["additionalProperties"] is not False
            or not isinstance(schema["properties"], dict)
            or schema["required"] != sorted(schema["properties"])
            or (key == "output_schema" and not schema["properties"])
            or len(schema["properties"]) > 128
            or any(not re.fullmatch(r"[A-Za-z][A-Za-z0-9_-]{0,63}", port)
                   or not _contract_kind_schema(value)
                   for port, value in schema["properties"].items())
        ):
            raise EngineError("invalid_engine_response")
    return data


def _app_contract_args(manifest: str | os.PathLike[str], lock: str | os.PathLike[str] | None,
                       pinned_packs: _PinnedPacks) -> list[str]:
    args = ["app-contract", _local_path(manifest)]
    if lock is not None:
        args.extend(["--lock", _local_path(lock)])
    return args + Engine._pack_args(pinned_packs, flag="--pinned-pack")


def _app_contract_compare_args(baseline: LockedAppRevision, candidate: LockedAppRevision) -> list[str]:
    args = ["compare-app-contracts"]
    packs: list[str] = []
    for label, side in (("baseline", baseline), ("candidate", candidate)):
        if (not isinstance(side, LockedAppRevision) or not isinstance(side.lock_sha256, str)
                or not _SHA256.fullmatch(side.lock_sha256)):
            raise EngineError("invalid_input")
        args.extend((f"--{label}", _local_path(side.manifest), _local_path(side.lock), side.lock_sha256))
        packs.extend(Engine._pack_args(side.pinned_packs, flag=f"--{label}-pack"))
    return args + packs


def _app_contract_compare_report(data: Any, baseline_pin: str, candidate_pin: str) -> AppContractComparison:
    def invalid() -> EngineError:
        return EngineError("invalid_engine_response")

    if (not isinstance(data, dict) or data.keys() != {
            "schema", "status", "baseline_lock_sha256", "candidate_lock_sha256",
            "structural_changed", "shared_route_plan_changed", "routes",
        } or type(data["schema"]) is not int or data["schema"] != 1
            or data["baseline_lock_sha256"] != baseline_pin or data["candidate_lock_sha256"] != candidate_pin
            or type(data["structural_changed"]) is not bool or type(data["shared_route_plan_changed"]) is not bool
            or type(data["routes"]) is not list or len(data["routes"]) > 128
            or data["status"] != ("changed" if data["routes"] else "unchanged")):
        raise invalid()
    previous = ("", "")
    structure, plans = False, False
    old_count, new_count = 0, 0
    for row in data["routes"]:
        if not isinstance(row, dict) or row.keys() != {"method", "path", "reasons"}:
            raise invalid()
        method, path, reasons = row["method"], row["path"], row["reasons"]
        if (method not in ("GET", "POST") or not isinstance(path, str) or len(path) > 200
                or not re.fullmatch(r"/(?:[A-Za-z0-9_-]+(?:/[A-Za-z0-9_-]+)*)?", path)
                or (method, path) <= previous or type(reasons) is not list or not reasons
                or len(reasons) > len(_APP_CONTRACT_CHANGE_REASONS)
                or reasons != [r for r in _APP_CONTRACT_CHANGE_REASONS if r in reasons]
                or (("added" in reasons or "removed" in reasons) and len(reasons) != 1)):
            raise invalid()
        previous = (method, path)
        structure |= any(r != "plan_changed" for r in reasons)
        plans |= "plan_changed" in reasons
        old_count += "added" not in reasons
        new_count += "removed" not in reasons
    if (old_count > 64 or new_count > 64 or data["structural_changed"] is not structure
            or data["shared_route_plan_changed"] is not plans):
        raise invalid()
    return cast(AppContractComparison, data)


_APP_CONTRACT_COMPARE_ERRORS = frozenset({
    "canceled", "conflict", "invalid_input", "invalid_version", "limit", "policy_denied",
    "source_unavailable", "temporary", "failed", "engine_failed", "engine_unavailable",
    "deadline", "queue_deadline", "output_limit", "transport_failed", "invalid_engine_response",
})


def _app_contract_compare_error(error: EngineError) -> EngineError:
    code = error.code
    return EngineError(code if isinstance(code, str) and code in _APP_CONTRACT_COMPARE_ERRORS else "engine_failed")


def _app_invoke_request(
    manifest: str | os.PathLike[str], method: str, target: str, inputs: Mapping[str, _JSONValue],
    lock: str | os.PathLike[str], lock_sha256: str, expect_plan: str, pinned_packs: _PinnedPacks,
) -> tuple[list[str], bytes]:
    if (
        method not in ("GET", "POST")
        or not isinstance(target, str)
        or len(target) > 200
        or not re.fullmatch(r"/(?:[A-Za-z0-9_-]+(?:/[A-Za-z0-9_-]+)*)?", target)
        or any(not isinstance(pin, str) or not _SHA256.fullmatch(pin)
               for pin in (lock_sha256, expect_plan))
        or not isinstance(inputs, Mapping)
        or any(not isinstance(key, str) for key in inputs)
    ):
        raise EngineError("invalid_input")
    args = ["app-invoke", _local_path(manifest), method, target, "--lock", _local_path(lock),
            "--lock-sha256", lock_sha256, "--expect-plan", expect_plan]
    args.extend(Engine._pack_args(pinned_packs, flag="--pinned-pack"))
    try:
        body = json.dumps(dict(inputs), ensure_ascii=False, allow_nan=False, separators=(",", ":")).encode("utf-8")
        if len(body) > (256 << 10):
            raise EngineError("limit")
        _decode_strict_json(body)
    except (TypeError, ValueError, UnicodeError, RecursionError):
        raise EngineError("invalid_input") from None
    return args, body


def _app_invoke_outputs(
    result: Any, object_guard: AppGuardedObjectOutput | None = None,
) -> dict[str, _JSONValue]:
    if not isinstance(result, dict) or len(result) != 1:
        raise EngineError("invalid_engine_response")
    outputs = cast(dict[str, _JSONValue], _workspace_outputs(result))
    if object_guard is not None:
        _check_app_object_body(next(iter(outputs.values())), object_guard)
    return outputs


@dataclass(frozen=True)
class AppGuardedRecordPort:
    """The stock app's enforced record-row shape, not a caller-side validator."""

    name: str
    max_items: int
    fields: tuple[tuple[str, Literal["string", "int64", "bool"]], ...]


@dataclass(frozen=True)
class AppGuardedRecordOutput:
    """The selected route's enforced row shape; the wire does not name its port."""

    max_items: int
    fields: tuple[tuple[str, Literal["string", "int64", "bool"]], ...]


@dataclass(frozen=True)
class AppGuardedObjectField:
    """One required object field, a scalar or a bounded closed row list."""

    name: str
    kind: Literal["string", "int64", "bool", "records"]
    nullable: bool
    records: AppGuardedRecordOutput | None = None


@dataclass(frozen=True)
class AppGuardedObjectOutput:
    """The selected route's enforced object shape; it does not name the output port."""

    fields: tuple[AppGuardedObjectField, ...]


def _app_record_fields(shape: dict[str, Any]) -> tuple[tuple[str, Literal["string", "int64", "bool"]], ...]:
    item = shape["items"]
    if (type(item) is not dict
            or any(type(key) is not str for key in item)
            or item.keys() != {"type", "required", "additionalProperties", "properties"}
            or type(item["type"]) is not str or item["type"] != "object" or item["additionalProperties"] is not False
            or type(item["required"]) is not list or type(item["properties"]) is not dict
            or not 1 <= len(item["properties"]) <= 16
            or len(item["required"]) != len(item["properties"])
            or any(type(k) is not str for k in item["required"])
            or any(type(k) is not str or not re.fullmatch(r"[A-Za-z_][A-Za-z0-9_]{0,63}", k)
                   for k in item["properties"])
            or item["required"] != sorted(item["properties"])):
        raise EngineError("invalid_engine_response")
    fields: list[tuple[str, Literal["string", "int64", "bool"]]] = []
    for key in item["required"]:
        field = item["properties"][key]
        if type(field) is not dict or any(type(k) is not str for k in field):
            raise EngineError("invalid_engine_response")
        if _contract_exact(field, _CONTRACT_INT):
            fields.append((key, "int64"))
        elif _contract_exact(field, {"type": "string"}):
            fields.append((key, "string"))
        elif _contract_exact(field, {"type": "boolean"}):
            fields.append((key, "bool"))
        else:
            raise EngineError("invalid_engine_response")
    return tuple(fields)


def _app_guarded_output(route: AppRouteContract) -> AppGuardedRecordOutput | None:
    shape = route["output_schema"]
    if type(shape) is not dict or any(type(key) is not str for key in shape):
        raise EngineError("invalid_engine_response")
    if "maxItems" not in shape:
        return None
    if (shape.keys() != {"type", "items", "maxItems"}
            or type(shape["type"]) is not str or shape["type"] != "array"
            or route["method"] != "POST" or route["response_media_type"] != "application/json"
            or type(shape["maxItems"]) is not int or not 1 <= shape["maxItems"] <= 1024):
        raise EngineError("invalid_engine_response")
    return AppGuardedRecordOutput(shape["maxItems"], _app_record_fields(shape))


def _app_guarded_ports(route: AppRouteContract) -> tuple[AppGuardedRecordPort, ...]:
    schema = route["input_schema"]
    if (type(schema) is not dict or type(props := schema.get("properties")) is not dict
            or len(props) > 128 or type(required := schema.get("required")) is not list
            or len(required) > 128 or any(type(name) is not str for name in required)
            or any(type(name) is not str or not re.fullmatch(r"[A-Za-z][A-Za-z0-9_-]{0,63}", name)
                   for name in props)):
        raise EngineError("invalid_engine_response")
    ports: list[AppGuardedRecordPort] = []
    for name, shape in props.items():
        if type(shape) is not dict or "maxItems" not in shape:
            continue
        if (not re.fullmatch(r"[A-Za-z][A-Za-z0-9_]{0,63}", name)
                or route["method"] != "POST" or route["response_media_type"] != "application/json"
                or len(ports) >= 8
                or shape.keys() != {"type", "items", "maxItems"} or shape["type"] != "array"
                or type(shape["maxItems"]) is not int or not 1 <= shape["maxItems"] <= 1024):
            raise EngineError("invalid_engine_response")
        fields = _app_record_fields(shape)
        ports.append(AppGuardedRecordPort(name, shape["maxItems"], fields))
    return tuple(sorted(ports, key=lambda entry: entry.name))


def _app_guarded_object_shape(
    route: AppRouteContract, shape: Any,
) -> AppGuardedObjectOutput | None:
    if type(shape) is not dict or any(type(key) is not str for key in shape):
        raise EngineError("invalid_engine_response")
    kind = shape.get("type")
    # The existing generic object and Money are legacy outputs, not this guard.
    if type(kind) is not str or kind != "object" or _contract_kind_schema(shape):
        return None
    props, required = shape.get("properties"), shape.get("required")
    if (
        route["method"] != "POST" or route["response_media_type"] != "application/json"
        or shape.keys() != {"type", "properties", "required", "additionalProperties"}
        or shape["additionalProperties"] is not False
        or type(props) is not dict or not 1 <= len(props) <= 16
        or any(type(name) is not str or not re.fullmatch(r"[A-Za-z_][A-Za-z0-9_]{0,63}", name)
               for name in props)
        or type(required) is not list or len(required) != len(props)
        or any(type(name) is not str for name in required)
        or required != sorted(props)
    ):
        raise EngineError("invalid_engine_response")
    fields: list[AppGuardedObjectField] = []
    arrays = 0
    for name in required:
        child = props[name]
        if type(child) is not dict or any(type(key) is not str for key in child):
            raise EngineError("invalid_engine_response")
        typ = child.get("type")
        if type(typ) is str and typ == "array":
            arrays += 1
            if (
                arrays > 4 or child.keys() != {"type", "items", "maxItems"}
                or type(child["maxItems"]) is not int or not 1 <= child["maxItems"] <= 256
            ):
                raise EngineError("invalid_engine_response")
            rows = AppGuardedRecordOutput(child["maxItems"], _app_record_fields(child))
            fields.append(AppGuardedObjectField(name, "records", False, rows))
            continue
        nullable = type(typ) is list
        if nullable:
            if len(typ) != 2 or any(type(label) is not str for label in typ) or typ[1] != "null":
                raise EngineError("invalid_engine_response")
            scalar = typ[0]
        elif type(typ) is str:
            scalar = typ
        else:
            raise EngineError("invalid_engine_response")
        kinds: dict[str, Literal["string", "int64", "bool"]] = {
            "string": "string", "integer": "int64", "boolean": "bool",
        }
        if scalar not in kinds:
            raise EngineError("invalid_engine_response")
        base = dict(_CONTRACT_INT) if scalar == "integer" else {"type": scalar}
        if nullable:
            base["type"] = [scalar, "null"]
        if not _contract_exact(child, base):
            raise EngineError("invalid_engine_response")
        fields.append(AppGuardedObjectField(name, kinds[scalar], nullable))
    return AppGuardedObjectOutput(tuple(fields))


def _app_guarded_object_output(route: AppRouteContract) -> AppGuardedObjectOutput | None:
    return _app_guarded_object_shape(route, route["output_schema"])


def _app_guarded_object_input(route: AppRouteContract) -> str | None:
    # The existing guarded-record check has validated the root properties map.
    guarded: str | None = None
    for name, shape in route["input_schema"]["properties"].items():
        if type(shape) is not dict or shape.get("type") != "object":
            continue
        if _app_guarded_object_shape(route, shape) is None:
            continue
        if guarded is not None or not re.fullmatch(r"[A-Za-z][A-Za-z0-9_]{0,63}", name):
            raise EngineError("invalid_engine_response")
        guarded = name
    return guarded


def _checked_app_reviewed_route(
    route: AppRouteContract | None, method: str, path: str, plan: str,
) -> AppGuardedObjectOutput | None:
    if route is None:
        return None
    try:
        guard = app_guarded_object_output(route)
    except EngineError:
        raise EngineError("invalid_input") from None
    if guard is None:
        raise EngineError("invalid_input")
    if (route["method"], route["path"], route["plan_hash"]) != (method, path, plan):
        raise EngineError("conflict")
    return guard


def _check_app_object_body(value: Any, guard: AppGuardedObjectOutput) -> None:
    def scalar_matches(raw: Any, kind: str) -> bool:
        if kind == "int64":
            return type(raw) is int and -(1 << 63) <= raw < (1 << 63)
        if kind == "string":
            return type(raw) is str
        return kind == "bool" and type(raw) is bool

    if type(value) is not dict or len(value) != len(guard.fields):
        raise EngineError("invalid_engine_response")
    for field in guard.fields:
        if field.name not in value:
            raise EngineError("invalid_engine_response")
        raw = value[field.name]
        if field.records is not None:
            rows = field.records
            if type(raw) is not list or len(raw) > rows.max_items:
                raise EngineError("invalid_engine_response")
            for row in raw:
                if (type(row) is not dict or len(row) != len(rows.fields)
                        or any(name not in row or not scalar_matches(row[name], kind)
                               for name, kind in rows.fields)):
                    raise EngineError("invalid_engine_response")
        elif not (raw is None and field.nullable) and not scalar_matches(raw, field.kind):
            raise EngineError("invalid_engine_response")

    # Mirror the native 1 MiB selected-body cap (not the CLI envelope).
    # Go's JSON encoder escapes HTML special characters and two line separators.
    try:
        encoded = json.dumps(value, ensure_ascii=False, separators=(",", ":"), allow_nan=False)
        size = len(encoded.encode("utf-8"))
        size += sum(encoded.count(ch) * (6 - len(ch.encode("utf-8")))
                    for ch in ("&", "<", ">", "\u2028", "\u2029"))
    except (TypeError, ValueError, RecursionError):
        raise EngineError("invalid_engine_response") from None
    if size > (1 << 20):
        raise EngineError("invalid_engine_response")


def app_guarded_record_ports(route: AppRouteContract) -> tuple[AppGuardedRecordPort, ...]:
    """Project a compiled app contract route; this does not read, run, or verify a lock."""
    _app_contract_report({"contract_version": 1, "name": "projection", "routes": [route]})
    return _app_guarded_ports(route)


def app_guarded_record_output(route: AppRouteContract) -> AppGuardedRecordOutput | None:
    """Project a compiled route's selected response guard without reading or running it."""
    _app_contract_report({"contract_version": 1, "name": "projection", "routes": [route]})
    return _app_guarded_output(route)


def app_guarded_object_output(route: AppRouteContract) -> AppGuardedObjectOutput | None:
    """Project the native closed-object response shape; no lock check or dispatch."""
    _app_contract_report({"contract_version": 1, "name": "projection", "routes": [route]})
    return _app_guarded_object_output(route)


def _app_contract_report(data: Any) -> AppContract:
    if (not isinstance(data, dict) or data.keys() != {"contract_version", "name", "routes"}
            or type(data["contract_version"]) is not int or data["contract_version"] != 1
            or not isinstance(data["name"], str) or not 1 <= len(data["name"]) <= 128
            or not isinstance(data["routes"], list) or not 1 <= len(data["routes"]) <= 64):
        raise EngineError("invalid_engine_response")
    seen: set[tuple[str, str]] = set()
    for route in data["routes"]:
        if not isinstance(route, dict) or route.keys() != {
            "method", "path", "request_encoding", "response_media_type", "plan_hash", "input_schema", "output_schema",
        }:
            raise EngineError("invalid_engine_response")
        method, path, media = route["method"], route["path"], route["response_media_type"]
        if (not isinstance(method, str) or method not in ("GET", "POST")
                or not isinstance(path, str) or len(path) > 200 or not re.fullmatch(r"/(?:[A-Za-z0-9_-]+(?:/[A-Za-z0-9_-]+)*)?", path)
                or (method, path) in seen
                or route["request_encoding"] != ("query" if method == "GET" else "json_body")
                or media not in ("application/json", "text/plain", "text/html")
                or (media != "application/json" and not _contract_exact(route["output_schema"], {"type": "string"}))):
            raise EngineError("invalid_engine_response")
        seen.add((method, path))
        # Only AppHost contracts permit guarded rows. Validate all
        # legacy port/schema properties against the unchanged formula profile
        # using a detached validation view, not the dictionary returned.
        input_schema = route["input_schema"]
        output_schema = route["output_schema"]
        if _app_guarded_output(route) is not None:
            output_schema = {"type": "array", "items": {"type": "object"}}
        elif _app_guarded_object_output(route) is not None:
            output_schema = {"type": "object"}
        guarded = _app_guarded_ports(route)
        guarded_object = _app_guarded_object_input(route)
        if guarded or guarded_object is not None:
            input_schema = dict(input_schema, properties=dict(input_schema["properties"]))
            for rule in guarded:
                input_schema["properties"][rule.name] = {"type": "array", "items": {"type": "object"}}
            if guarded_object is not None:
                input_schema["properties"][guarded_object] = {"type": "object"}
        _contract_report({
            "contract_version": 1, "formula": data["name"], "plan_hash": route["plan_hash"],
            "input_schema": input_schema, "output_schema": {
                "$schema": _CONTRACT_META, "type": "object", "required": ["body"],
                "additionalProperties": False, "properties": {"body": output_schema},
            },
        })
        if method == "GET" and any(p["type"] not in ("integer", "boolean", "string")
                                   for p in route["input_schema"]["properties"].values()):
            raise EngineError("invalid_engine_response")
    return cast(AppContract, data)


def _text_source(source: str) -> str:
    try:
        if not isinstance(source, str) or not source.strip():
            raise ValueError("missing source")
        if len(source.encode("utf-8")) > 1 << 20:
            raise EngineError("limit")
    except (ValueError, UnicodeError) as exc:
        raise EngineError("invalid_input") from exc
    return source


def _text_run_inputs(inputs: Mapping[str, Any], expect_plan: str | None) -> dict[str, Any]:
    if not isinstance(inputs, Mapping) or (expect_plan is not None and
            (not isinstance(expect_plan, str) or not _SHA256.fullmatch(expect_plan))):
        raise EngineError("invalid_input")
    try:
        values = dict(inputs)
        raw = json.dumps(values, ensure_ascii=False, allow_nan=False, separators=(",", ":")).encode("utf-8")
    except (TypeError, ValueError, UnicodeError, RecursionError):
        values = None
    if values is None:
        raise EngineError("invalid_input")
    if len(raw) > 4 << 20:
        raise EngineError("limit")
    return values


def _compiled_text_report(response: Any) -> CompiledTextFormula:
    if (
        not isinstance(response, dict)
        or response.keys() != {"protocol", "request_id", "state", "plan_hash", "formula", "contract"}
        or not isinstance(response["plan_hash"], str)
        or not _SHA256.fullmatch(response["plan_hash"])
    ):
        raise EngineError("invalid_engine_response")
    formula = response["formula"]
    contract = _contract_report(response["contract"])
    def checked_formula(value: Any) -> bool:
        return (
            isinstance(value, dict)
            and value.keys() == {"schema", "name", "inputs", "steps", "outputs"}
            and type(value["schema"]) is int
            and value["schema"] == 1
            and isinstance(value["name"], str)
            and isinstance(value["inputs"], dict)
            and isinstance(value["steps"], list)
            and isinstance(value["outputs"], dict)
        )

    entry = formula
    if isinstance(formula, dict) and formula.keys() == {"schema", "entry", "definitions"}:
        definitions = formula["definitions"]
        if (
            type(formula["schema"]) is not int
            or formula["schema"] != 1
            or not isinstance(definitions, dict)
            or len(definitions) > 24
            or not all(isinstance(key, str) and checked_formula(value) for key, value in definitions.items())
        ):
            raise EngineError("invalid_engine_response")
        entry = formula["entry"]
    if (
        not checked_formula(entry)
        or entry["name"] != contract["formula"]
        or contract["plan_hash"] != response["plan_hash"]
        or sorted(entry["inputs"]) != contract["input_schema"]["required"]
        or sorted(entry["outputs"]) != contract["output_schema"]["required"]
    ):
        raise EngineError("invalid_engine_response")
    return {"plan_hash": response["plan_hash"], "formula": formula, "contract": contract}


def _rendered_text_report(response: Any) -> RenderedTextFormula:
    if (
        not isinstance(response, dict)
        or response.keys() != {"protocol", "request_id", "state", "plan_hash", "source"}
        or not isinstance(response["plan_hash"], str)
        or not _SHA256.fullmatch(response["plan_hash"])
        or not isinstance(response["source"], str)
        or not response["source"].startswith(("loom 1;\n", "loom bundle 1;\n"))
    ):
        raise EngineError("invalid_engine_response")
    try:
        _text_source(response["source"])
    except EngineError as exc:
        raise EngineError("invalid_engine_response") from exc
    return {"plan_hash": response["plan_hash"], "source": response["source"]}



# Native sdk.go Code values plus the sync/async local transport codes.
_LOCAL_CLI_ERROR_CODES = frozenset({
    "invalid_input", "invalid_version", "policy_denied", "limit", "canceled",
    "source_unavailable", "unknown_outcome", "temporary", "owner_required", "conflict", "failed",
    "engine_failed", "engine_unavailable", "deadline", "queue_deadline", "output_limit",
    "transport_failed", "invalid_engine_response",
})


def _pinned_worker_job_error(error: EngineError) -> EngineError:
    code = error.code
    return EngineError(code if isinstance(code, str) and code in _LOCAL_CLI_ERROR_CODES else "engine_failed")


def _pinned_worker_job_args(job: bytes, expected_job: str, expected_sha256: str, expect_plan: str) -> list[str]:
    if (
        type(job) is not bytes
        or not isinstance(expected_job, str)
        or not _QUEUE_JOB_ID.fullmatch(expected_job)
        or any(not isinstance(pin, str) or not _SHA256.fullmatch(pin)
               for pin in (expected_sha256, expect_plan))
    ):
        raise EngineError("invalid_input")
    if len(job) > _MAX_PINNED_WORKER_JOB_BYTES:
        raise EngineError("limit")
    # Compare with the supplied independent pin; never treat a hash of
    # the caller file as authority or substitute one in the native call.
    if hashlib.sha256(job).hexdigest() != expected_sha256:
        raise EngineError("conflict")
    try:
        envelope = _decode_strict_json(job)
    except (ValueError, UnicodeError, RecursionError):
        raise EngineError("invalid_input") from None
    if not isinstance(envelope, dict):
        raise EngineError("invalid_input")
    if envelope.get("id") != expected_job:
        raise EngineError("conflict")
    return ["worker-run-job", "--sha256", expected_sha256, "--expect-plan", expect_plan]


def _pinned_worker_job_receipt(report: Any, expected_job: str, expected_sha256: str, expect_plan: str) -> PinnedWorkerJobReceipt:
    if (
        not isinstance(report, dict)
        or report.keys() != {"job", "sha256", "plan_sha256", "outputs"}
        or report["job"] != expected_job
        or report["sha256"] != expected_sha256
        or report["plan_sha256"] != expect_plan
        or not isinstance(report["outputs"], dict)
    ):
        raise EngineError("invalid_engine_response")
    return cast(PinnedWorkerJobReceipt, report)

class Engine:
    """Run a complete formula in one local Go process (no daemon or cloud API)."""

    def __init__(self, binary: str | os.PathLike[str] = "atomloom", *, timeout: float = 15) -> None:
        if not 0 < timeout <= 300:
            raise ValueError("timeout must be between 0 and 300 seconds")
        local = os.fspath(binary)
        self.binary = os.path.abspath(local) if os.sep in local else local
        self.timeout = timeout

    def _call(
        self, args: Sequence[str], *, strict_json: bool = False, stdin_bytes: bytes | None = None,
        stdout_limit: int | None = None,
    ) -> Any:
        source = {"stdin": subprocess.DEVNULL} if stdin_bytes is None else {"input": stdin_bytes}
        try:
            p = subprocess.run(
                [self.binary, *args],
                capture_output=True,
                timeout=self.timeout,
                check=False,
                **source,
            )
        except subprocess.TimeoutExpired as exc:
            raise EngineError("deadline") from exc
        except OSError as exc:
            raise EngineError("engine_unavailable") from exc
        if p.returncode:
            if strict_json:
                raise _strict_cli_error(p.stderr)
            try:
                error = json.loads(p.stderr)
            except (ValueError, UnicodeError):
                error = {}
            if not isinstance(error, dict) or not isinstance(error.get("code"), str):
                error = {"code": "engine_failed"}
            raise EngineError(
                error["code"], stage=error.get("stage", ""), node=error.get("node", "")
            )
        if stdout_limit is not None and len(p.stdout) > stdout_limit:
            raise EngineError("output_limit")
        try:
            if strict_json:
                return _decode_strict_json(p.stdout)
            return json.loads(p.stdout)
        except (ValueError, UnicodeError, RecursionError) as exc:
            raise EngineError("invalid_engine_response") from exc

    def fold_jsonl(
        self, formula: str | os.PathLike[str], initial: str | os.PathLike[str],
        records_file: str | os.PathLike[str], *, expect_plan: str, max_records: int,
    ) -> JSONLFoldResult:
        """Fold a POSIX local regular JSONL file; return only the final receipt."""
        from ._jsonl_fold import fold_jsonl_file

        return fold_jsonl_file(self.binary, self.timeout, formula, initial, records_file, expect_plan, max_records)

    def compile_text(self, source: str) -> CompiledTextFormula:
        """Compile in-memory .loom source, without executing or accessing data."""
        return _compiled_text_report(self._pure_protocol("compile_text", {"source": _text_source(source)}))

    def contract_text(self, source: str) -> dict[str, Any]:
        """Inspect authored Loom text without running it or opening a path."""
        return (self.compile_text(source))["contract"]

    def run_text(
        self, source: str, inputs: Mapping[str, Any], *, expect_plan: str | None = None,
    ) -> dict[str, Any]:
        """Run authored Loom text as a pure plan, pinning the native compilation."""
        data = _text_run_inputs(inputs, expect_plan)
        compiled = self.compile_text(source)
        pin = compiled["plan_hash"]
        if expect_plan is not None and expect_plan != pin:
            raise EngineError("invalid_version")
        reply = self._pure_protocol("run", {"formula": compiled["formula"], "inputs": data, "expect_plan": pin})
        if (reply.keys() != {"protocol", "request_id", "state", "plan_hash", "outputs"} or
                reply["plan_hash"] != pin or not isinstance(reply["outputs"], dict)):
            raise EngineError("invalid_engine_response")
        return reply["outputs"]

    def render_text(self, formula: Mapping[str, Any]) -> RenderedTextFormula:
        """Restore editable .loom from JSON without evaluating the formula."""
        if not isinstance(formula, Mapping):
            raise EngineError("invalid_input")
        return _rendered_text_report(self._pure_protocol("render_text", {"formula": dict(formula)}))

    def measure(self, formula: Mapping[str, Any], inputs: Mapping[str, Any]) -> RunStats:
        """Run a pure local formula and return counters without result values."""
        if not isinstance(formula, Mapping) or not isinstance(inputs, Mapping):
            raise EngineError("invalid_input")
        return _measurement_report(self._pure_protocol("measure", {"formula": dict(formula), "inputs": dict(inputs)}))

    def search_formulas(self, pinned_packs: _PinnedPacks, *, text: str = "",
                        inputs: Mapping[str, str] | None = None, outputs: Mapping[str, str] | None = None,
                        after: str | None = None, limit: int = 32) -> HubFormulaPage:
        """Inspect typed formula interfaces in explicitly pinned local packs."""
        args, query = _hub_formula_request(pinned_packs, text, inputs, outputs, after, limit)
        return _hub_formula_report(self._call(args, strict_json=True), query)

    def export_formula(self, operation: str, pinned_packs: _PinnedPacks, *, expect_plan: str) -> dict[str, Any]:
        """Export and verify a previously inspected pure Hub operation without running it."""
        args = _hub_export_args(operation, pinned_packs, expect_plan)
        doc = _hub_export_document(self._call(args, strict_json=True))
        if self.contract(doc)["plan_hash"] != expect_plan:
            raise EngineError("conflict")
        return doc

    def inspect_formula(
        self, formula: Mapping[str, Any], inputs: Mapping[str, Any] | None = None,
    ) -> FormulaInspection:
        """Compile and report the entry graph, checking optional inputs without execution."""
        payload = inspection_payload(formula, inputs)
        return inspection_report(payload, self._pure_protocol("explain", payload))

    def inspect_text(
        self, source: str, inputs: Mapping[str, Any] | None = None, *, expect_plan: str | None = None,
    ) -> FormulaInspection:
        """Compile Loom source and report its entry wiring; optionally validate inputs without a run."""
        frozen = text_inspection_inputs(inputs, expect_plan)
        compiled = self.compile_text(source)
        pin = compiled["plan_hash"]
        if expect_plan is not None and expect_plan != pin:
            raise EngineError("invalid_version")
        report = self.inspect_formula(compiled["formula"], frozen)
        return text_inspection_report(report, pin)

    def run_traced(
        self, formula: Mapping[str, Any], inputs: Mapping[str, Any], *, expect_plan: str | None = None,
    ) -> TracedRunReport:
        """Run once with a completion trace and an optional native pre-dispatch plan check."""
        request_id, response = self._invoke_protocol("run", _trace_payload(formula, inputs, expect_plan))
        return _trace_report(request_id, response, expect_plan)

    def _invoke_protocol(self, op: str, payload: Mapping[str, Any]) -> tuple[str, Any]:
        request_id = uuid.uuid4().hex
        try:
            body = json.dumps({"protocol": 1, "request_id": request_id, "op": op, "payload": dict(payload)},
                              ensure_ascii=False, allow_nan=False, separators=(",", ":")).encode("utf-8")
        except (TypeError, ValueError, UnicodeError, RecursionError) as exc:
            raise EngineError("invalid_input") from exc
        if len(body) > 4 << 20:
            raise EngineError("limit")
        return request_id, self._call(["invoke"], strict_json=True, stdin_bytes=body)

    def _pure_protocol(self, op: str, payload: Mapping[str, Any]) -> Any:
        request_id, response = self._invoke_protocol(op, payload)
        if not isinstance(response, dict) or type(response.get("protocol")) is not int or response.get("protocol") != 1:
            raise EngineError("invalid_protocol")
        if response.get("request_id") != request_id:
            raise EngineError("request_mismatch")
        if response.get("state") == "failed":
            error = response.get("error")
            if not isinstance(error, dict) or not isinstance(error.get("code"), str):
                raise EngineError("invalid_engine_response")
            raise EngineError(error["code"],stage=error.get("stage", ""),node=error.get("node", ""))
        if response.get("state") != "completed":
            raise EngineError("invalid_engine_response")
        return response

    def search_atoms(self, *, text: str = "", inputs: Mapping[str, str] | None = None,
                     output: str | None = None, after: str | None = None, limit: int = 32) -> AtomSearchPage:
        """List pure versioned atom contracts without running an atom."""
        query = _atom_search_query(text, inputs, output, after, limit)
        return _atom_search_report(self._pure_protocol("atom_search", query), query)

    def catalog(self) -> dict[str, Any]:
        return self._call(["catalog"])

    def run_pinned_worker_job(
        self,
        job: bytes,
        *,
        expected_job: str,
        expected_sha256: str,
        expect_plan: str,
    ) -> PinnedWorkerJobReceipt:
        """Run one owner-pinned pure job in a local transient worker, without retry."""
        args = _pinned_worker_job_args(job, expected_job, expected_sha256, expect_plan)
        try:
            report = self._call(args, strict_json=True, stdin_bytes=job)
        except EngineError as exc:
            raise _pinned_worker_job_error(exc) from None
        return _pinned_worker_job_receipt(report, expected_job, expected_sha256, expect_plan)

    def queue_status(self, directory: str | os.PathLike[str]) -> QueueStatus:
        """Read aggregate counts from an explicitly selected existing private queue."""
        report = self._call(["queue-status", "--dir", _local_path(directory)], strict_json=True)
        return _queue_status_report(report)

    def queue_status_at(self, directory: str | os.PathLike[str], *, at: str) -> TimedQueueStatus:
        """Classify current leases at an explicit RFC3339 instant without mutating the queue."""
        args = _queue_status_at_args(directory, at)
        return _timed_queue_status_report(self._call(args, strict_json=True), at)

    def queue_check_job(self, job_file: str | os.PathLike[str]) -> QueueCheckedJobIdentity:
        """Check one local worker job and return only its two exact identities; do not submit."""
        from ._queue_control import queue_check_job_args, queue_checked_job_identity, queue_control_error

        args = queue_check_job_args(job_file)
        try:
            reply = self._call(args, strict_json=True)
        except EngineError as exc:
            raise queue_control_error(exc) from None
        return queue_checked_job_identity(reply)

    def queue_match_job(
        self, directory: str | os.PathLike[str], job: str, *, expect_plan: str, expect_task: str,
    ) -> QueueJobIdentityMatch:
        """Read status and attempt only if the existing job matches both supplied pins."""
        from ._queue_control import queue_control_error, queue_job_identity_match, queue_match_job_args

        args = queue_match_job_args(directory, job, expect_plan, expect_task)
        try:
            reply = self._call(args, strict_json=True)
        except EngineError as exc:
            raise queue_control_error(exc) from None
        return queue_job_identity_match(reply)

    def queue_submit_with_identity(
        self, directory: str | os.PathLike[str], job_file: str | os.PathLike[str],
    ) -> QueueSubmissionIdentity:
        """Submit once to the owner-local queue and return the detached identity."""
        from ._queue_control import queue_control_error, queue_submission_identity, queue_submit_identity_args

        args = queue_submit_identity_args(directory, job_file)
        try:
            reply = self._call(args, strict_json=True)
        except EngineError as exc:
            raise queue_control_error(exc) from None
        return queue_submission_identity(reply)

    def queue_cancel_before_claim(
        self, directory: str | os.PathLike[str], submission: QueueSubmissionIdentity, *, attempt: int,
    ) -> QueueCancellationReceipt:
        """Cancel only a queued/retrying exact task, never a running worker."""
        from ._queue_control import queue_cancel_before_claim_args, queue_cancellation_receipt, queue_control_error

        args = queue_cancel_before_claim_args(directory, submission, attempt)
        try:
            reply = self._call(args, strict_json=True)
        except EngineError as exc:
            raise queue_control_error(exc) from None
        return queue_cancellation_receipt(reply, submission.job, attempt)

    def queue_result_pinned(
        self, directory: str | os.PathLike[str], job: str, *, expect_plan: str, expect_task: str,
    ) -> QueuePinnedResult:
        """Read one matched committed result; never start, retry or modify a job."""
        from ._formula_replay import replay_formula_error
        from ._queue_pinned_result import queue_pinned_result, queue_pinned_result_args

        args = queue_pinned_result_args(directory, job, expect_plan, expect_task)
        failure = None
        try:
            reply = self._call(args, strict_json=True)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        return queue_pinned_result(reply, job)

    def queue_job_status(self, directory: str | os.PathLike[str], job: str,
                         *, as_of: str | None = None) -> QueueJobStatus:
        """Read payload-free progress for one known job; never claim or advance it."""
        args = _queue_job_status_args(directory, job, as_of)
        try:
            response = self._call(args, strict_json=True)
        except EngineError as exc:
            raise _queue_job_status_error(exc) from None
        return _queue_job_status_report(response, as_of)

    def queue_result(self, directory: str | os.PathLike[str], job: str) -> QueueResult:
        """Read one known successful result without running the job again."""
        if not isinstance(job, str) or not _QUEUE_JOB_ID.fullmatch(job):
            raise EngineError("invalid_input")
        report = self._call(
            ["queue-result", "--dir", _local_path(directory), "--job", job], strict_json=True,
        )
        if (
            not isinstance(report, dict)
            or report.keys() != {"job", "status", "result"}
            or report["job"] != job
            or report["status"] != "succeeded"
            or not isinstance(report["result"], dict)
        ):
            raise EngineError("invalid_engine_response")
        return cast(QueueResult, report)

    @staticmethod
    def _pack_args(pinned_packs: _PinnedPacks, *, flag: str = "--pack") -> list[str]:
        if isinstance(pinned_packs, (str, bytes)) or not isinstance(pinned_packs, Sequence):
            raise EngineError("invalid_input")
        if len(pinned_packs) > _MAX_PINNED_PACKS:
            raise EngineError("limit")
        args: list[str] = []
        for i, entry in enumerate(pinned_packs):
            if i == _MAX_PINNED_PACKS:
                raise EngineError("limit")
            if not isinstance(entry, (tuple, list)) or len(entry) != 2:
                raise EngineError("invalid_input")
            path, digest = entry
            if not isinstance(digest, str) or not _SHA256.fullmatch(digest):
                raise EngineError("invalid_input")
            try:
                local = os.fspath(path)
                if not isinstance(local, str) or not local or "\x00" in local:
                    raise ValueError("invalid path")
                absolute = str(Path(local).absolute())
                os.fsencode(absolute)
            except (TypeError, ValueError, OSError) as exc:
                raise EngineError("invalid_input") from exc
            args.extend([flag, absolute, digest])
        return args

    def _formula(
        self,
        command: str,
        formula: str | os.PathLike[str] | Mapping[str, Any],
        inputs: Mapping[str, Any] | None,
        pinned_packs: _PinnedPacks,
    ) -> dict[str, Any]:
        pack_args = self._pack_args(pinned_packs)
        with tempfile.TemporaryDirectory(prefix="atomloom-") as tmp:
            root = Path(tmp)
            if isinstance(formula, Mapping):
                document = root / "formula.json"
                document.write_text(json.dumps(dict(formula), allow_nan=False), encoding="utf-8")
            else:
                document = Path(formula).absolute()
            args = [command, str(document)]
            if inputs is not None:
                objects = root / "inputs.json"
                objects.write_text(json.dumps(dict(inputs), allow_nan=False), encoding="utf-8")
                args += ["--input", str(objects)]
            if command == "contract":
                return self._call([*args, *pack_args], strict_json=True)
            return self._call([*args, *pack_args])

    def plan_action_sequence(self, spec: BrowserInput) -> dict[str, Any]:
        """Inspect the complete sequence without authorizing any stage."""
        with sequence_files(spec) as run:
            return run.plan(self._call(run.args, strict_json=True))

    def replay_action_sequence(
        self, spec: BrowserInput, *, replies: BrowserInput, expect_scope: str | None = None,
    ) -> dict[str, Any]:
        """Replay the verified prefix on local replies. No connections or drivers are used."""
        with sequence_files(spec, replies=replies, expect_scope=expect_scope, replay=True) as run:
            plan = run.plan(self._call(run.args, strict_json=True))
            return run.receipt(plan, self._call(run.replay_args(), strict_json=True))

    def plan_browser(self, formula: BrowserInput, inputs: BrowserInput) -> dict[str, Any]:
        """Resolve browser targets from an immutable snapshot without starting a browser."""
        with browser_files(formula, inputs) as run:
            return run.plan(self._call(run.args, strict_json=True))

    def replay_browser(
        self, formula: BrowserInput, inputs: BrowserInput, *, replies: BrowserInput, expect_scope: str | None = None,
    ) -> dict[str, Any]:
        """Check a browser plan and replay only the supplied local observations."""
        with browser_files(formula, inputs, replies=replies, expect_scope=expect_scope, replay=True) as run:
            plan = run.plan(self._call(run.args, strict_json=True))
            return run.receipt(plan, self._call(run.replay_args(), strict_json=True))

    def replay_http_sequence(
        self, formula: HTTPReplayInput, inputs: HTTPReplayInput, *, manifest: HTTPReplayInput, replies: HTTPReplayInput,
    ) -> dict[str, Any]:
        """Replay the permitted GETs using only local response fixtures."""
        with replay_files(formula, inputs, manifest, replies, action=False) as run:
            return run.outputs(self._call(run.args, strict_json=True))

    def replay_http_action(
        self, formula: HTTPReplayInput, inputs: HTTPReplayInput, *, manifest: HTTPReplayInput, replies: HTTPReplayInput,
        expect_plan: str | None = None,
    ) -> HTTPActionReceipt:
        """Replay a conditional POST offline and check the returned receipt."""
        with replay_files(formula, inputs, manifest, replies, action=True, expect_plan=expect_plan) as run:
            return run.receipt(self._call(run.args, strict_json=True))

    def run(
        self, formula: str | os.PathLike[str] | Mapping[str, Any], inputs: Mapping[str, Any],
        *, pinned_packs: _PinnedPacks = (),
    ) -> dict[str, Any]:
        """Run with optional ordered (local path, SHA-256 pin) dependencies."""
        return self._formula("run", formula, inputs, pinned_packs)

    def validate(
        self, formula: str | os.PathLike[str] | Mapping[str, Any],
        inputs: Mapping[str, Any] | None = None,
        *, pinned_packs: _PinnedPacks = (),
    ) -> dict[str, Any]:
        """Validate a formula and optional inputs with pinned dependencies."""
        return self._formula("validate", formula, inputs, pinned_packs)

    def explain(
        self, formula: str | os.PathLike[str] | Mapping[str, Any],
        *, pinned_packs: _PinnedPacks = (),
    ) -> dict[str, Any]:
        """Inspect a plan without running it, with optional pinned dependencies."""
        return self._formula("explain", formula, None, pinned_packs)

    def contract(
        self, formula: str | os.PathLike[str] | Mapping[str, Any],
        *, pinned_packs: _PinnedPacks = (),
    ) -> dict[str, Any]:
        """Read the compiled JSON input/output contract without running steps."""
        return _contract_report(self._formula("contract", formula, None, pinned_packs))

    def check_workspace(self, path: str | os.PathLike[str], *, expect_workspace: str | None = None) -> dict[str, Any]:
        """Check the contract and inputs without running, optionally pinning the exact file bytes."""
        args = ["check-workspace", _local_path(path), *_workspace_pin_args(expect_workspace)]
        return _contract_report(self._call(args, strict_json=True))

    def run_workspace(self, path: str | os.PathLike[str], *, expect_plan: str,
                      expect_workspace: str | None = None) -> dict[str, Any]:
        """Run a pinned pure plan and, if supplied, require the exact workspace bytes."""
        args = _workspace_run_args(path, expect_plan, expect_workspace)
        return _workspace_outputs(self._call(args, strict_json=True))

    def build_workspace_app_pair(
        self, name: str, first: WorkspaceAppMethod, second: WorkspaceAppMethod,
    ) -> bytes:
        """Export two pinned flat methods without saving, serving or invoking them."""
        from ._workspace_app import WORKSPACE_APP_REPLY_LIMIT
        from ._workspace_app_pair import workspace_app_pair_args
        from ._bounded_cli import read_process
        from ._workspace_app_pair import workspace_app_pair_artifact

        args = workspace_app_pair_args(name, first, second)
        raw = read_process(self.binary, args, self.timeout, stdout_limit=WORKSPACE_APP_REPLY_LIMIT)
        return workspace_app_pair_artifact(raw, name, first, second)

    def build_workspace_app(
        self, path: str | os.PathLike[str], *, expect_workspace: str, expect_plan: str,
        output: str, bundle: bool = False,
    ) -> bytes:
        """Build exact one-route local API manifest bytes; do not save or deploy them."""
        from ._workspace_app import WORKSPACE_APP_REPLY_LIMIT, workspace_app_args
        from ._bounded_cli import read_process
        from ._workspace_app import workspace_app_artifact

        args = workspace_app_args(path, expect_workspace, expect_plan, output, bundle)
        raw = read_process(self.binary, args, self.timeout, stdout_limit=WORKSPACE_APP_REPLY_LIMIT)
        return workspace_app_artifact(raw, output, bundle)

    def build_next_workspace(
        self, path: str | os.PathLike[str], *, result: str | os.PathLike[str],
        expect_workspace: str, expect_plan: str, expect_result: str, output: str, input: str,
    ) -> bytes:
        """Return exact private Workspace bytes; never save or run the formula."""
        from ._bounded_cli import read_process
        from ._workspace_next import WORKSPACE_REPLY_LIMIT, workspace_next_args, workspace_next_artifact

        args = workspace_next_args(path, result, expect_workspace, expect_plan, expect_result, output, input)
        raw = read_process(self.binary, args, self.timeout, stdout_limit=WORKSPACE_REPLY_LIMIT)
        return workspace_next_artifact(raw)

    def build_workspace_job(
        self, path: str | os.PathLike[str], *, expect_workspace: str, expect_plan: str,
        job_id: str, max_attempts: int,
    ) -> bytes:
        """Return a private, admitted Worker job artifact without saving or submitting it."""
        from ._workspace_job import build_workspace_job

        return build_workspace_job(
            self.binary, self.timeout, path, expect_workspace, expect_plan, job_id, max_attempts,
        )

    def local_features(self) -> LocalFeatures:
        """Inspect compiled-in local CLI features, not runtime access or permission."""
        return _local_features_report(self._call(["local-features"], strict_json=True))

    def watch_status(self, store: str | os.PathLike[str], formula: str | os.PathLike[str], *,
                   every_seconds: int, expect_plan: str, initial: str | os.PathLike[str] | None = None,
                   config: str | os.PathLike[str] | None = None) -> WatchRecord:
        """Read a pinned local schedule checkpoint without advancing it."""
        args = _watch_args("--status", store, formula, every_seconds, expect_plan, initial, config)
        return _watch_record(self._call(args, strict_json=True), every_seconds)

    def watch_inspect(self, store: str | os.PathLike[str], formula: str | os.PathLike[str], *,
                      every_seconds: int, expect_plan: str, as_of_unix: int,
                      initial: str | os.PathLike[str] | None = None,
                      config: str | os.PathLike[str] | None = None) -> WatchScheduleProjection:
        """Project the current committed snapshot without running or opening a writer."""
        args = _watch_inspect_args(store, formula, every_seconds, expect_plan, as_of_unix, initial, config)
        try:
            value = self._call(args, strict_json=True)
        except EngineError as exc:
            raise _watch_inspect_error(exc) from None
        return _watch_inspect_report(value, every_seconds, as_of_unix)

    def watch_result(self, store: str | os.PathLike[str], formula: str | os.PathLike[str], *,
                           every_seconds: int, expect_plan: str, expect_slot: int, expect_tick: int,
                           initial: str | os.PathLike[str] | None = None,
                           config: str | os.PathLike[str] | None = None) -> WatchResult:
        """Read only the current committed successful result for the exact slot and tick."""
        from ._watch_result import watch_result_args, watch_result_error, watch_result_report

        args = watch_result_args(store, formula, every_seconds, expect_plan, expect_slot, expect_tick,
                                 initial, config)
        failure = None
        try:
            value = self._call(args, strict_json=True)
        except EngineError as exc:
            failure = watch_result_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        return watch_result_report(value, expect_slot, expect_tick)

    def watch_tick(self, store: str | os.PathLike[str], formula: str | os.PathLike[str], *,
                   every_seconds: int, expect_plan: str, initial: str | os.PathLike[str] | None = None,
                   config: str | os.PathLike[str] | None = None) -> WatchTick:
        """Explicitly run at most one due slot of a pinned pure local schedule."""
        args = _watch_args("--once", store, formula, every_seconds, expect_plan, initial, config)
        return _watch_tick_report(self._call(args, strict_json=True), every_seconds)

    def watch_tick_enqueue_worker(
        self, store: str | os.PathLike[str], formula: str | os.PathLike[str], *,
        every_seconds: int, expect_plan: str, worker_document: str | os.PathLike[str],
        expect_worker_plan: str, worker_attempts: int,
        initial: str | os.PathLike[str] | None = None, config: str | os.PathLike[str] | None = None,
    ) -> WatchQueuedTick:
        """Explicitly commit at most one due pure slot and its local Worker admission."""
        from ._watch_queued import (
            WATCH_QUEUED_REPLY_LIMIT, watch_queued_args, watch_queued_error, watch_queued_report,
        )

        args = watch_queued_args(store, formula, every_seconds, expect_plan, worker_document,
                                 expect_worker_plan, worker_attempts, initial, config)
        try:
            reply = self._call(args, strict_json=True, stdout_limit=WATCH_QUEUED_REPLY_LIMIT)
        except EngineError as exc:
            raise watch_queued_error(exc) from None
        return watch_queued_report(reply, every_seconds, expect_worker_plan)

    def watch_worker_service_status(
        self, store: str | os.PathLike[str], package: str | os.PathLike[str], *,
        expect_package: str,
    ) -> WorkerServiceSnapshot:
        """Read one explicitly pinned committed local snapshot without starting or changing the service."""
        from ._worker_service_snapshot import run_snapshot, snapshot_args

        return run_snapshot(self.binary, snapshot_args(store, package, expect_package),
                            self.timeout, expect_package)

    def watch_worker_service(
        self, store: str | os.PathLike[str], formula: str | os.PathLike[str], *,
        every_seconds: int, initial: str | os.PathLike[str], config: str | os.PathLike[str],
        expect_plan: str, worker_document: str | os.PathLike[str], expect_worker_plan: str,
        worker_attempts: int, node: str, max_slots: int, wall_timeout_seconds: float,
    ) -> WatchWorkerServiceReport:
        """Explicitly run one bounded owner-private native service; no auto-retry.

        A timeout can leave durable admissions/claims. Only the caller can
        reopen with the identical binding. The report is terminal counts.
        """
        from ._watch_worker_service import service_args, run_service

        args, timeout = service_args(store, formula, every_seconds, initial, config,
                                     expect_plan, worker_document, expect_worker_plan,
                                     worker_attempts, node, max_slots, wall_timeout_seconds)
        return run_service(self.binary, args, timeout, max_slots)

    def event_arm(self, store: str | os.PathLike[str], run_id: str, formula: str | os.PathLike[str],
                  *, source: str, kind: str, not_before: str, deadline: str, expect_plan: str) -> EventStatus:
        """Explicitly stage one pinned pure formula in the local event store."""
        args = _local_run_plan_args("event-arm", store, run_id, formula, expect_plan)
        args += _event_arm_options(source, kind, not_before, deadline)
        return _event_step_report(self._call(args, strict_json=True), run_id, expect_plan)

    def event_signal(self, store: str | os.PathLike[str], run_id: str, formula: str | os.PathLike[str],
                     event: str | os.PathLike[str], *, revision: int, expect_plan: str) -> EventSignalStatus:
        """Submit one trusted local event envelope, without running the formula."""
        args = _local_run_plan_args("event-signal", store, run_id, formula, expect_plan)
        args += [*_event_revision(revision), "--event", _local_path(event)]
        return cast(EventSignalStatus, _event_step_report(self._call(args, strict_json=True), run_id, expect_plan, signal=True))

    def event_tick(self, store: str | os.PathLike[str], run_id: str, formula: str | os.PathLike[str],
                   *, revision: int, expect_plan: str) -> EventStatus:
        """Explicitly advance one pinned pure local run by its current revision."""
        args = _local_run_plan_args("event-tick", store, run_id, formula, expect_plan)
        return _event_step_report(self._call(args + _event_revision(revision), strict_json=True), run_id, expect_plan)

    def event_cancel(self, store: str | os.PathLike[str], run_id: str, formula: str | os.PathLike[str],
                     *, revision: int, expect_plan: str) -> EventStatus:
        """Cancel a waiting or queued pure run; use event_status if the reply is lost."""
        args = _event_cancel_args(store, run_id, formula, revision, expect_plan)
        try:
            reply = self._call(args, strict_json=True)
        except EngineError as exc:
            raise _event_cancel_error(exc) from None
        return _event_cancel_report(reply, run_id, expect_plan, revision)

    def event_status(self, store: str | os.PathLike[str], run_id: str, *, at: str | None = None) -> EventStatus:
        """Inspect an existing local event gate without advancing it or reading event data."""
        args = _local_run_args("event-status", store, run_id, at)
        return _event_read_report(self._call(args, strict_json=True), run_id, at)

    def event_result(self, store: str | os.PathLike[str], run_id: str) -> dict[str, Any]:
        """Explicitly read the result of an existing successfully completed event run."""
        args = _local_run_args("event-result", store, run_id)
        return _event_result_report(self._call(args, strict_json=True))

    def _checkpoint_call(self, args: list[str]) -> Any:
        try:
            return self._call(args, strict_json=True)
        except EngineError as exc:
            raise EngineError(exc.code) from None

    def checkpoint_start(
        self,
        store: str | os.PathLike[str],
        id: str,
        formula: str | os.PathLike[str],
        input_path: str | os.PathLike[str],
        *,
        expect_plan: str,
        steps: int,
        bytes: int,
        retries: int,
        timeout_ms: int,
        workers: int | None = None,
    ) -> CheckpointStatus:
        """Save typed input and fixed budgets. Omit workers for the CLI default of one."""
        args = _checkpoint_start_args(
            store, id, formula, input_path, expect_plan, steps, bytes, retries, timeout_ms, workers,
        )
        return _checkpoint_status_report(self._checkpoint_call(args), id, expect_plan, 1)

    def checkpoint_advance(
        self,
        store: str | os.PathLike[str],
        id: str,
        formula: str | os.PathLike[str],
        *,
        expect_plan: str,
        revision: int,
    ) -> CheckpointStatus:
        """Advance exactly one eligible top-level boundary under the persisted policy."""
        args = _checkpoint_advance_args(store, id, formula, expect_plan, revision)
        return _checkpoint_status_report(self._checkpoint_call(args), id, expect_plan, revision + 1)

    def checkpoint_status(self, store: str | os.PathLike[str], id: str) -> CheckpointStatus:
        """Read an existing owner-local checkpoint without opening a writer."""
        args = _local_run_args("checkpoint-status", store, id)
        return _checkpoint_status_report(self._checkpoint_call(args), id)

    def checkpoint_result(self, store: str | os.PathLike[str], id: str) -> dict[str, _JSONValue]:
        """Read committed final outputs without executing the plan."""
        args = _local_run_args("checkpoint-result", store, id)
        return _checkpoint_result_report(self._checkpoint_call(args))


    def checkpoint_result_pinned(
        self, store: str | os.PathLike[str], id: str, *, expect_plan: str, expect_revision: int,
    ) -> CheckpointPinnedResult:
        """Read one final snapshot; the trusted store choice is not bound by these selectors."""
        from ._checkpoint_pinned_result import MAX_CHECKPOINT_RESULT_REPLY, checkpoint_pinned_result, checkpoint_pinned_result_args
        from ._formula_replay import replay_formula_error

        args = checkpoint_pinned_result_args(store, id, expect_plan, expect_revision)
        failure = None
        try:
            reply = self._call(args, strict_json=True, stdout_limit=MAX_CHECKPOINT_RESULT_REPLY)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        return checkpoint_pinned_result(reply, id, expect_plan, expect_revision)

    def checkpoint_task_status(
        self, store: str | os.PathLike[str], id: str, *, expect_plan: str, expect_task: str,
    ) -> CheckpointTaskStatus:
        """Read only metadata for a matched task, not input or outcome values."""
        from ._checkpoint_task import checkpoint_task_args, checkpoint_task_status_report
        from ._formula_replay import replay_formula_error

        args = checkpoint_task_args(store, id, expect_plan, expect_task, result=False)
        failure = None
        try:
            reply = self._call(args, strict_json=True, stdout_limit=1024)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        return checkpoint_task_status_report(reply, id, expect_plan, expect_task)

    def checkpoint_task_result(
        self, store: str | os.PathLike[str], id: str, *, expect_plan: str, expect_task: str, expect_revision: int,
    ) -> CheckpointTaskResult:
        """Read one exact final task result, without advancing the trusted local store."""
        from ._checkpoint_task import checkpoint_task_args, checkpoint_task_result_report
        from ._checkpoint_pinned_result import MAX_CHECKPOINT_RESULT_REPLY
        from ._formula_replay import replay_formula_error

        args = checkpoint_task_args(store, id, expect_plan, expect_task, result=True, revision=expect_revision)
        failure = None
        try:
            reply = self._call(args, strict_json=True, stdout_limit=MAX_CHECKPOINT_RESULT_REPLY)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        return checkpoint_task_result_report(reply, id, expect_plan, expect_task, expect_revision)

    def synthesize_expression(
        self,
        goal: str | os.PathLike[str],
        train: str | os.PathLike[str],
        validation: str | os.PathLike[str],
        *,
        out: str | os.PathLike[str],
    ) -> ExpressionDraftReport:
        """Search bounded pure expressions and freeze a candidate to a new explicit file."""
        args = [
            "synthesize-expression", _local_path(goal), _local_path(train),
            _local_path(validation), "--out", _local_path(out),
        ]
        try:
            reply = self._call(args, strict_json=True)
        except EngineError as exc:
            raise EngineError(exc.code) from None
        if (
            not isinstance(reply, dict)
            or reply.keys() != {"schema", "sha256", "plan_sha256", *_EXPRESSION_SEARCH_CAPS}
            or type(reply["schema"]) is not int
            or reply["schema"] != 1
            or any(not isinstance(reply[key], str) or not _SHA256.fullmatch(reply[key])
                   for key in ("sha256", "plan_sha256"))
            or any(type(reply[key]) is not int or not 1 <= reply[key] <= cap
                   for key, cap in _EXPRESSION_SEARCH_CAPS.items())
            or max(reply["candidates"], reply["calls"]) > reply["search_states"]
        ):
            raise EngineError("invalid_engine_response")
        return {
            "artifact_sha256": reply["sha256"], "plan_sha256": reply["plan_sha256"],
            "calls": reply["calls"], "candidates": reply["candidates"],
            "search_states": reply["search_states"],
        }

    def verify_expression(
        self,
        artifact: str | os.PathLike[str],
        holdout: str | os.PathLike[str],
        *,
        expected_sha256: str,
    ) -> ExpressionVerification:
        """Evaluate the pinned expression on independent local holdouts without promotion."""
        if not isinstance(expected_sha256, str) or not _SHA256.fullmatch(expected_sha256):
            raise EngineError("invalid_input")
        args = ["verify-expression", _local_path(artifact), expected_sha256, _local_path(holdout)]
        try:
            reply = self._call(args, strict_json=True)
        except EngineError as exc:
            raise EngineError(exc.code) from None
        counts = ("correct", "wrong", "missing", "violations")
        if (
            not isinstance(reply, dict)
            or reply.keys() != {"schema", "sha256", "plan_sha256", "passed", "cases", *counts}
            or type(reply["schema"]) is not int
            or reply["schema"] != 1
            or reply["sha256"] != expected_sha256
            or not isinstance(reply["plan_sha256"], str)
            or not _SHA256.fullmatch(reply["plan_sha256"])
            or type(reply["passed"]) is not bool
            or type(reply["cases"]) is not int
            or not 2 <= reply["cases"] <= _MAX_EXPRESSION_CASES
            or any(type(reply[key]) is not int or not 0 <= reply[key] <= reply["cases"] for key in counts)
            or sum(reply[key] for key in counts) != reply["cases"]
            or reply["passed"] != (reply["correct"] == reply["cases"])
        ):
            raise EngineError("invalid_engine_response")
        return {
            "artifact_sha256": expected_sha256, "plan_sha256": reply["plan_sha256"], "passed": reply["passed"],
            "cases": reply["cases"], "correct": reply["correct"], "wrong": reply["wrong"],
            "missing": reply["missing"], "violations": reply["violations"],
        }

    def synthesize_fanout(
        self,
        goal: str | os.PathLike[str],
        train: str | os.PathLike[str],
        validation: str | os.PathLike[str],
        *,
        out: str | os.PathLike[str],
    ) -> FanoutDraftReport:
        """Search bounded pure drafts and freeze the candidate to a new owner-selected file."""
        args = [
            "synthesize-fanout", _local_path(goal), _local_path(train),
            _local_path(validation), "--out", _local_path(out),
        ]
        try:
            reply = self._call(args, strict_json=True)
        except EngineError as exc:
            raise EngineError(exc.code) from None
        if (
            not isinstance(reply, dict)
            or reply.keys() != {"sha256", "plan_sha256", "candidates"}
            or any(not isinstance(reply[key], str) or not _SHA256.fullmatch(reply[key])
                   for key in ("sha256", "plan_sha256"))
            or type(reply["candidates"]) is not int
            or not 1 <= reply["candidates"] <= _MAX_FANOUT_CANDIDATES
        ):
            raise EngineError("invalid_engine_response")
        return {
            "artifact_sha256": reply["sha256"], "plan_sha256": reply["plan_sha256"],
            "candidates": reply["candidates"],
        }

    def verify_fanout(
        self,
        artifact: str | os.PathLike[str],
        holdout: str | os.PathLike[str],
        *,
        sha256: str,
    ) -> FanoutVerification:
        """Evaluate the exact pinned draft against a separate holdout without promoting it."""
        if not isinstance(sha256, str) or not _SHA256.fullmatch(sha256):
            raise EngineError("invalid_input")
        args = ["verify-fanout", _local_path(artifact), sha256, _local_path(holdout), "--summary"]
        try:
            reply = self._call(args, strict_json=True)
        except EngineError as exc:
            raise EngineError(exc.code) from None
        counts = ("correct", "wrong", "missing", "violations")
        if (
            not isinstance(reply, dict)
            or reply.keys() != {"schema", "sha256", "plan_sha256", "passed", "cases", *counts}
            or type(reply["schema"]) is not int
            or reply["schema"] != 1
            or reply["sha256"] != sha256
            or not isinstance(reply["plan_sha256"], str)
            or not _SHA256.fullmatch(reply["plan_sha256"])
            or type(reply["passed"]) is not bool
            or type(reply["cases"]) is not int
            or not 2 <= reply["cases"] <= _MAX_FANOUT_CASES
            or any(type(reply[key]) is not int or not 0 <= reply[key] <= reply["cases"] for key in counts)
            or sum(reply[key] for key in counts) != reply["cases"]
            or reply["passed"] != (reply["correct"] == reply["cases"])
        ):
            raise EngineError("invalid_engine_response")
        return {
            "artifact_sha256": sha256, "plan_sha256": reply["plan_sha256"], "passed": reply["passed"],
            "cases": reply["cases"], "correct": reply["correct"], "wrong": reply["wrong"],
            "missing": reply["missing"], "violations": reply["violations"],
        }

    def compare_hub_pack_operation(
        self, operation: str, cases: str | os.PathLike[str], *,
        expect_cases: str, baseline: HubPackRevision, candidate: HubPackRevision,
    ) -> HubPackOperationComparison:
        """Compare one exact operation on pinned local cases; never install either pack."""
        from ._formula_replay import replay_formula_error
        from ._hub_operation_compare import hub_operation_compare_args, hub_operation_comparison

        args, bindings = hub_operation_compare_args(operation, cases, expect_cases, baseline, candidate)
        failure = None
        try:
            row = self._call(args, strict_json=True)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        return hub_operation_comparison(row, bindings)

    def compare_hub_pack_reviews(
        self, baseline_path: str | os.PathLike[str], candidate_path: str | os.PathLike[str],
        *, expect_baseline: str, expect_candidate: str,
    ) -> HubPackReviewComparison:
        """Compare exact pinned local Hub receipts without running or installing packs."""
        from ._formula_replay import replay_formula_error
        from ._hub_review_compare import hub_review_compare_args, hub_review_comparison

        args = hub_review_compare_args(baseline_path, candidate_path, expect_baseline, expect_candidate)
        failure = None
        try:
            row = self._call(args, strict_json=True)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        return hub_review_comparison(row, expect_baseline, expect_candidate)

    def select_budgeted_scored_experiment(self, spec, validation, *, scorer, candidates, artifact) -> BudgetedExperimentSelection:
        """Select on validation only; retain the emitted artifact pin independently."""
        from ._budgeted_scored_experiment import _LIMIT, selection_args, selection_report
        from ._bounded_cli import read_process
        args, pins = selection_args(spec, validation, scorer, candidates, artifact)
        return selection_report(read_process(self.binary, args, self.timeout, stdout_limit=_LIMIT), pins)

    def verify_budgeted_scored_experiment(self, artifact, holdout, *, expect_artifact: str) -> BudgetedExperimentEvaluation:
        """Verify the already frozen winner; never select a replacement."""
        from ._budgeted_scored_experiment import _LIMIT, evaluation_args, evaluation_report
        from ._bounded_cli import read_process
        args = evaluation_args(artifact, holdout, expect_artifact)
        return evaluation_report(read_process(self.binary, args, self.timeout, stdout_limit=_LIMIT), expect_artifact)

    def verify_scored_holdout_groups(
        self, artifact: str | os.PathLike[str], holdout: str | os.PathLike[str], *, expect_artifact: str,
    ) -> ScoredHoldoutGroupsReport:
        """Verify only the exact artifact's frozen winner on its pinned holdout groups."""
        from ._formula_replay import replay_formula_error
        from ._scored_holdout_groups import scored_holdout_groups_args, scored_holdout_groups_report

        args = scored_holdout_groups_args(artifact, holdout, expect_artifact)
        failure = None
        try:
            row = self._call(args, strict_json=True)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        return scored_holdout_groups_report(row, expect_artifact)

    def verify_case_materialization(
        self, materializer: str | os.PathLike[str], inputs: str | os.PathLike[str],
        cases: str | os.PathLike[str], *, expect_plan: str, expect_inputs: str, expect_cases: str,
    ) -> CaseMaterializationReceipt:
        """Reproduce a pinned local case suite in one pure run; return only its count."""
        from ._case_materialization import materialization_args, materialization_receipt
        from ._formula_replay import replay_formula_error

        args = materialization_args(materializer, inputs, cases, expect_plan, expect_inputs, expect_cases)
        failure = None
        try:
            row = self._call(args, strict_json=True)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        return materialization_receipt(row)

    def replay_formula(
        self, contract: str | os.PathLike[str], formula: str | os.PathLike[str],
        cases: str | os.PathLike[str], *, expect_plan: str, expect_cases: str,
    ) -> FormulaReplayReport:
        """Replay one reviewed pure formula on pinned local cases; return redacted metadata."""
        from ._formula_replay import replay_formula_args, replay_formula_error, replay_formula_report

        args = replay_formula_args(contract, formula, cases, expect_plan, expect_cases)
        failure = None
        try:
            row = self._call(args, strict_json=True)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        if failure is not None:
            raise failure
        return replay_formula_report(row, expect_plan, expect_cases)

    def compare_app_request_admission(
        self, suite: str | os.PathLike[str], path: str, *,
        baseline_manifest: str | os.PathLike[str], baseline_lock: str | os.PathLike[str],
        candidate_manifest: str | os.PathLike[str], candidate_lock: str | os.PathLike[str],
        expect_baseline_lock: str, expect_candidate_lock: str, expect_baseline_plan: str,
        expect_candidate_plan: str, expect_suite: str,
    ) -> AppAdmissionReport:
        """Compare pinned request admission for one pure JSON POST route; never dispatch it."""
        from ._app_admission import REPLY_LIMIT, admission_args, admission_report

        pins = (expect_baseline_lock, expect_candidate_lock, expect_baseline_plan,
                expect_candidate_plan, expect_suite)
        args = admission_args((suite, baseline_manifest, baseline_lock, candidate_manifest,
                               candidate_lock), path, pins)
        from ._bounded_cli import read_process

        raw = read_process(self.binary, args, self.timeout, stdout_limit=REPLY_LIMIT)
        return admission_report(raw, path, pins)

    def compare_drafts_split(
        self, contract: str | os.PathLike[str], incumbent: str | os.PathLike[str],
        candidate: str | os.PathLike[str], regression: str | os.PathLike[str],
        fresh: str | os.PathLike[str], *, expect_incumbent: str, expect_candidate: str,
        expect_contract: str, expect_regression: str, expect_fresh: str,
    ) -> DraftSplitReport:
        """Compare both pinned pure plans on separately pinned oracle suites."""
        from ._bounded_cli import read_process
        from ._draft_split import SPLIT_REPLY_LIMIT, draft_split_args, draft_split_report

        args = draft_split_args((contract, incumbent, candidate, regression, fresh),
                                (expect_incumbent, expect_candidate, expect_contract, expect_regression, expect_fresh))
        raw = read_process(self.binary, args, self.timeout, stdout_limit=SPLIT_REPLY_LIMIT)
        return draft_split_report(raw, expect_incumbent, expect_candidate)

    def draft_workspace(
        self, formula: str | os.PathLike[str], inputs: str | os.PathLike[str], *,
        expect_file: str, expect_plan: str, expect_inputs: str,
    ) -> bytes:
        """Check a pinned pure formula and explicit sample, then return exact Workspace bytes."""
        from ._bounded_cli import read_process
        from ._draft_workspace import DRAFT_WORKSPACE_LIMIT, draft_workspace_args, draft_workspace_artifact

        args = draft_workspace_args(formula, inputs, expect_file, expect_plan, expect_inputs)
        raw = read_process(self.binary, args, self.timeout, stdout_limit=DRAFT_WORKSPACE_LIMIT)
        return draft_workspace_artifact(raw, expect_file, expect_inputs)

    def reference_draft_workspace(
        self, artifact: str | os.PathLike[str], fresh: str | os.PathLike[str],
        sample: str | os.PathLike[str], *, expect_artifact: str, expect_fresh: str,
        expect_sample: str, expect_plan: str,
    ) -> bytes:
        """Verify pinned fresh pure cases, then return exact editable Workspace bytes."""
        from ._bounded_cli import read_process
        from ._reference_draft_workspace import (
            DRAFT_WORKSPACE_LIMIT, reference_workspace_args, reference_workspace_artifact,
        )

        args = reference_workspace_args(artifact, fresh, sample, expect_artifact, expect_fresh,
                                        expect_sample, expect_plan)
        raw = read_process(self.binary, args, self.timeout, stdout_limit=DRAFT_WORKSPACE_LIMIT)
        return reference_workspace_artifact(raw, expect_sample)

    def literal_chain_candidates(
        self, goal: str | os.PathLike[str], *, expect_goal: str,
        expect_catalog: str | None = None,
    ) -> LiteralCandidateReport:
        """Compile a bounded unscored literal chain family, never execute it."""
        from ._bounded_cli import read_process
        from ._literal_candidates import LITERAL_REPLY_LIMIT, literal_candidate_args, literal_candidate_report

        args, request = literal_candidate_args("chain", goal, expect_goal, expect_catalog)
        raw = read_process(self.binary, args, self.timeout, stdout_limit=LITERAL_REPLY_LIMIT)
        return literal_candidate_report(raw, "chain", request, expect_goal, expect_catalog)

    def literal_expression_candidates(
        self, goal: str | os.PathLike[str], *, expect_goal: str,
        expect_catalog: str | None = None,
    ) -> LiteralCandidateReport:
        """Compile a bounded unscored literal expression family, never execute it."""
        from ._bounded_cli import read_process
        from ._literal_candidates import LITERAL_REPLY_LIMIT, literal_candidate_args, literal_candidate_report

        args, request = literal_candidate_args("expression", goal, expect_goal, expect_catalog)
        raw = read_process(self.binary, args, self.timeout, stdout_limit=LITERAL_REPLY_LIMIT)
        return literal_candidate_report(raw, "expression", request, expect_goal, expect_catalog)

    def draft_int_literal_grid(
        self, request: str | os.PathLike[str], incumbent: str | os.PathLike[str],
        report: str | os.PathLike[str], *, expect_request: str, expect_file: str,
        expect_report: str, expect_incumbent: str, first: int, second: int,
    ) -> IntLiteralGridDraft:
        """Compile one reviewed grid tuple; return exact detached JSON without running cases."""
        from ._bounded_cli import read_process
        from ._int_literal_grid_draft import GRID_DRAFT_REPLY_LIMIT, grid_draft_args, grid_draft_report

        args = grid_draft_args(
            request, incumbent, report, expect_request, expect_file, expect_report, expect_incumbent,
            first, second,
        )
        raw = read_process(self.binary, args, self.timeout, stdout_limit=GRID_DRAFT_REPLY_LIMIT)
        return grid_draft_report(raw, expect_incumbent, (first, second))

    def audit_int_literal_grid(
        self, request: str | os.PathLike[str], incumbent: str | os.PathLike[str], *,
        expect_request: str, expect_file: str, expect_incumbent: str,
    ) -> IntLiteralGridReport:
        """Evaluate a pinned pure calibration grid; return only scores and plan identities."""

        from ._bounded_cli import read_process
        from ._int_literal_grid import GRID_REPLY_LIMIT, int_literal_grid_args, int_literal_grid_report

        args = int_literal_grid_args(request, incumbent, expect_request, expect_file, expect_incumbent)
        raw = read_process(self.binary, args, self.timeout, stdout_limit=GRID_REPLY_LIMIT)
        return int_literal_grid_report(raw, expect_incumbent)

    def audit_draft_relations(
        self, contract: str | os.PathLike[str], policy: str | os.PathLike[str],
        roster: str | os.PathLike[str], blind: str | os.PathLike[str], *,
        expect_policy: str, expect_roster: str, expect_blind: str,
    ) -> DraftRelationReport:
        """Run the fixed pure blind relation audit and return only ordinal metadata."""
        from ._draft_relations import DRAFT_RELATIONS_REPLY_LIMIT, draft_relation_args

        args = draft_relation_args(contract, policy, roster, blind, expect_policy, expect_roster, expect_blind)
        from ._bounded_cli import read_process
        from ._draft_relations import draft_relation_report

        raw = read_process(self.binary, args, self.timeout, stdout_limit=DRAFT_RELATIONS_REPLY_LIMIT)
        return draft_relation_report(raw)

    def audit_validation_behavior(
        self, contract: str | os.PathLike[str], cases: str | os.PathLike[str],
        candidates: Sequence[ValidationBehaviorCandidate], *, expect_cases: str,
    ) -> ValidationBehaviorReport:
        """Compare a fixed pure shortlist on pinned validation cases; return metadata only."""
        from ._formula_replay import replay_formula_error
        from ._validation_behavior import validation_behavior_args, validation_behavior_report

        args, pins = validation_behavior_args(contract, cases, candidates, expect_cases)
        failure = None
        try:
            reply = self._call(args, strict_json=True)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        return validation_behavior_report(reply, pins)

    def review_draft_families(
        self,
        contract: str | os.PathLike[str],
        cases: str | os.PathLike[str],
        candidates: Sequence[FamilyReviewCandidate],
    ) -> FamilyReviewReport:
        """Review a fixed, independently pinned pure shortlist on local family folds."""
        from ._family_review import family_review_args, family_review_error, family_review_report

        args, pins = family_review_args(contract, cases, candidates)
        try:
            reply = self._call(args, strict_json=True)
        except EngineError as exc:
            raise family_review_error(exc) from None
        return family_review_report(reply, pins)

    def draft_cache_pair(
        self, source: str, *, source_sha256: str, plan_sha256: str, first: str, second: str,
    ) -> CachePairDraftReport:
        """Compile a review-only CACHE draft from exact portable JSON text."""
        from ._cache_pair_draft import (
            CACHE_PAIR_REPLY_LIMIT, cache_pair_args, cache_pair_error, cache_pair_report,
        )

        args, body = cache_pair_args(source, source_sha256, plan_sha256, first, second)
        failure = None
        try:
            reply = self._call(args, strict_json=True, stdin_bytes=body, stdout_limit=CACHE_PAIR_REPLY_LIMIT)
        except EngineError as exc:
            failure = cache_pair_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        return cache_pair_report(reply, source_sha256, plan_sha256, first, second)

    def import_definition_draft(
        self, bundle: str | os.PathLike[str], definition: str | os.PathLike[str], *,
        profile: Literal["v1", "v2"], expect_bundle: str, expect_entry_plan: str,
        expect_source: str, expect_definition_plan: str, operation: str,
    ) -> ImportedDefinitionDraft:
        """Prepare a pinned source-only definition import without installing it."""
        from ._definition_draft import DEFINITION_REPLY_LIMIT, definition_recheck_error
        from ._definition_import import (
            definition_import_args, definition_import_sources, imported_root_document,
            verify_definition_import_prefix,
        )

        pins = (expect_bundle, expect_entry_plan, expect_source, expect_definition_plan, operation)
        args = definition_import_args(bundle, definition, profile, *pins)
        from ._bounded_cli import read_process
        from ._definition_import import definition_import_report

        raw = read_process(self.binary, args, self.timeout, stdout_limit=DEFINITION_REPLY_LIMIT)
        draft = definition_import_report(raw, *pins)
        target, source = definition_import_sources(args)
        verify_definition_import_prefix(draft, profile, target, source)
        failure = None
        try:
            before = self.compile_text(target)
            incoming = self.compile_text(source)
            combined = self.compile_text(draft.formula)
            named = imported_root_document(draft, profile, before, incoming, combined)
            reply = self._pure_protocol("contract", {"formula": named})
            if reply.keys() != {"protocol", "request_id", "state", "plan_hash", "contract"}:
                raise EngineError("invalid_engine_response")
            named_contract = _contract_report(reply["contract"])
            if reply["plan_hash"] != named_contract["plan_hash"]:
                raise EngineError("invalid_engine_response")
        except EngineError as exc:
            failure = definition_recheck_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        if named_contract["plan_hash"] != expect_definition_plan:
            raise EngineError("invalid_engine_response")
        return draft

    def definition_contract(
        self, bundle: str | os.PathLike[str], *, expect_bundle: str, expect_entry_plan: str, operation: str,
    ) -> NamedDefinitionContract:
        """Inspect one exact named definition without running or returning its source."""
        from ._definition_contract import DEFINITION_CONTRACT_LIMIT, definition_contract_args
        from ._bounded_cli import read_process
        from ._definition_contract import definition_contract_report

        pins = (expect_bundle, expect_entry_plan, operation)
        args = definition_contract_args(bundle, *pins)
        raw = read_process(self.binary, args, self.timeout, stdout_limit=DEFINITION_CONTRACT_LIMIT)
        return definition_contract_report(raw, *pins)

    def derive_definition_draft(
        self, source: str | os.PathLike[str], *, expect_source: str, expect_entry_plan: str,
        operation: str, expect_definition_plan: str,
    ) -> DefinitionDraft:
        """Detach one named definition and recompile it without executing or saving."""
        from ._definition_draft import (
            DEFINITION_REPLY_LIMIT, definition_draft_args, definition_recheck_error, recheck_definition_plan,
        )
        from ._bounded_cli import read_process
        from ._definition_draft import definition_draft_report

        binding = (expect_source, expect_entry_plan, operation, expect_definition_plan)
        args = definition_draft_args(source, *binding)
        raw = read_process(self.binary, args, self.timeout, stdout_limit=DEFINITION_REPLY_LIMIT)
        draft = definition_draft_report(raw, *binding)
        failure = None
        try:
            plan = (self.compile_text(draft.formula))["plan_hash"]
        except EngineError as exc:
            failure = definition_recheck_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        return recheck_definition_plan(draft, plan)

    def derive_output_draft(
        self, source: str | os.PathLike[str], *, source_sha256: str, plan_sha256: str,
        output: str, name: str,
    ) -> OutputDraft:
        """Derive one reviewed editable output without running or writing it."""
        from ._output_draft import output_draft_args, output_draft_error, output_draft_report

        args = output_draft_args(source, source_sha256, plan_sha256, output, name)
        failure = None
        try:
            reply = self._call(args, strict_json=True)
        except EngineError as exc:
            failure = output_draft_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        return output_draft_report(reply, source_sha256, plan_sha256, output, name)

    def tune_int_literal(self, request, incumbent, *, incumbent_sha256: str, incumbent_plan_sha256: str):
        """Return a reviewed literal draft and exact receipt bytes without writing files."""
        from ._tuning import tuning_args, tuning_report

        args = tuning_args(request, incumbent, incumbent_sha256, incumbent_plan_sha256)
        try:
            reply = self._call(args, strict_json=True)
        except EngineError as exc:
            raise EngineError(exc.code) from None
        return tuning_report(reply, incumbent_sha256, incumbent_plan_sha256)

    def verify_int_literal_tuning(self, receipt, incumbent, candidate, regression, fresh, *, receipt_sha256: str):
        """Verify a pinned tuning receipt with distinct local suites; return aggregates only."""
        from ._tuning import verified_tuning_report, verify_tuning_args

        args = verify_tuning_args(receipt, incumbent, candidate, regression, fresh, receipt_sha256)
        try:
            reply = self._call(args, strict_json=True)
        except EngineError as exc:
            raise EngineError(exc.code) from None
        return verified_tuning_report(reply)

    def verify_fanout_receipt(
        self,
        artifact: str | os.PathLike[str],
        receipt: str | os.PathLike[str],
        *,
        artifact_sha256: str,
        receipt_sha256: str,
    ) -> FanoutReceiptReport:
        """Check independently pinned local records without re-reading or rerunning holdouts."""
        if any(not isinstance(pin, str) or not _SHA256.fullmatch(pin)
               for pin in (artifact_sha256, receipt_sha256)):
            raise EngineError("invalid_input")
        args = [
            "verify-fanout-receipt", _local_path(artifact), artifact_sha256,
            _local_path(receipt), receipt_sha256,
        ]
        try:
            reply = self._call(args, strict_json=True)
        except EngineError as exc:
            raise EngineError(exc.code) from None
        if (
            not isinstance(reply, dict)
            or reply.keys() != {
                "schema", "artifact_sha256", "receipt_sha256", "plan_sha256",
                "holdout_sha256", "cases", "correct",
            }
            or type(reply["schema"]) is not int
            or reply["schema"] != 1
            or reply["artifact_sha256"] != artifact_sha256
            or reply["receipt_sha256"] != receipt_sha256
            or any(not isinstance(reply[key], str) or not _SHA256.fullmatch(reply[key])
                   for key in ("plan_sha256", "holdout_sha256"))
            or type(reply["cases"]) is not int
            or not 2 <= reply["cases"] <= _MAX_FANOUT_CASES
            or type(reply["correct"]) is not int
            or reply["correct"] != reply["cases"]
        ):
            raise EngineError("invalid_engine_response")
        return cast(FanoutReceiptReport, reply)

    def verify_local_handoff(
        self,
        contract: str | os.PathLike[str],
        candidate: str | os.PathLike[str],
        oracle: str | os.PathLike[str],
        job: str | os.PathLike[str],
        *,
        review: str | os.PathLike[str],
        sha256: str,
    ) -> LocalHandoffReport:
        """Check a pinned local review against its oracle, without executing or queuing the job."""
        if not isinstance(sha256, str) or not _SHA256.fullmatch(sha256):
            raise EngineError("invalid_input")
        report = self._call([
            "verify-local-handoff",
            _local_path(contract), _local_path(candidate), _local_path(oracle), _local_path(job),
            "--review", _local_path(review), "--sha256", sha256,
        ], strict_json=True)
        if (
            not isinstance(report, dict)
            or report.keys() != {"status", "plan_sha256", "review_sha256", "case_count"}
            or report["status"] != "review_checked"
            or not isinstance(report["plan_sha256"], str)
            or not _SHA256.fullmatch(report["plan_sha256"])
            or report["review_sha256"] != sha256
            or type(report["case_count"]) is not int
            or not 1 <= report["case_count"] <= _MAX_LOCAL_HANDOFF_CASES
        ):
            raise EngineError("invalid_engine_response")
        return cast(LocalHandoffReport, report)

    def import_arazzo(self, workflow, openapi, mapping, *, source_alias: str, workflow_id: str):
        """Compile the local Arazzo subset for review, without fetching or running."""
        from ._arazzo import import_args, import_report

        args = import_args(workflow, openapi, mapping, source_alias, workflow_id)
        return import_report(self._call(args, strict_json=True), workflow_id)

    def import_arazzo_workspace(
        self, workflow, openapi, mapping, *, source_alias: str, workflow_id: str, expect_plan: str, sample,
    ):
        """Return a checked editable workspace, without writing or executing it."""
        from ._arazzo import workspace_args, workspace_report

        args = workspace_args(workflow, openapi, mapping, source_alias, workflow_id, expect_plan, sample)
        return workspace_report(self._call(args, strict_json=True), workflow_id)

    def app_contract(self, manifest: str | os.PathLike[str], *, lock: str | os.PathLike[str] | None = None,
                     pinned_packs: _PinnedPacks = ()) -> AppContract:
        """Read a local compiled HTTP contract without serving or dispatching."""
        return _app_contract_report(self._call(_app_contract_args(manifest, lock, pinned_packs), strict_json=True))

    def compare_app_contracts(self, baseline: LockedAppRevision, candidate: LockedAppRevision) -> AppContractComparison:
        """Compare two independently locked pure apps without invoking their routes."""
        args = _app_contract_compare_args(baseline, candidate)
        try:
            report = self._call(args, strict_json=True)
        except EngineError as exc:
            raise _app_contract_compare_error(exc) from None
        return _app_contract_compare_report(report, args[4], args[8])

    def export_app_route_workspace(
        self, manifest: str | os.PathLike[str], target: str, sample: bytes, *,
        lock: str | os.PathLike[str], lock_sha256: str, expect_plan: str, pinned_packs: _PinnedPacks = (),
    ) -> bytes:
        """Compile one reviewed JSON POST route into exact private Workspace bytes."""
        from ._app_route_workspace import DRAFT_WORKSPACE_LIMIT, route_workspace_args, route_workspace_artifact

        args = route_workspace_args(manifest, target, sample, lock, lock_sha256, expect_plan, pinned_packs)
        from ._bounded_cli import read_process

        raw = read_process(self.binary, args, self.timeout, stdout_limit=DRAFT_WORKSPACE_LIMIT, stdin_bytes=sample)
        return route_workspace_artifact(raw, sample)

    def app_check_request(
        self, manifest: str | os.PathLike[str], method: str, target: str, inputs: Mapping[str, _JSONValue],
        *, lock: str | os.PathLike[str], lock_sha256: str, expect_plan: str, pinned_packs: _PinnedPacks = (),
    ) -> AppRequestAdmission:
        """Check input guards for an exact locked POST route without executing it."""
        from ._app_check_request import _MAX_ADMISSION_REPLY, app_check_request_args, app_request_admission
        from ._formula_replay import replay_formula_error

        args, body = app_check_request_args(manifest, method, target, inputs, lock,
                                            lock_sha256, expect_plan, pinned_packs)
        failure = None
        try:
            reply = self._call(args, stdin_bytes=body, strict_json=True, stdout_limit=_MAX_ADMISSION_REPLY)
        except EngineError as exc:
            failure = replay_formula_error(exc)
        except RecursionError:
            failure = EngineError("invalid_engine_response")
        if failure is not None:
            raise failure
        return app_request_admission(reply, target, expect_plan)

    def app_invoke(
        self, manifest: str | os.PathLike[str], method: str, target: str, inputs: Mapping[str, _JSONValue],
        *, lock: str | os.PathLike[str], lock_sha256: str, expect_plan: str, pinned_packs: _PinnedPacks = (),
        reviewed_route: AppRouteContract | None = None,
    ) -> dict[str, _JSONValue]:
        """Invoke one pinned pure route; optionally recheck a reviewed closed-object body.

        The trusted native CLI still verifies the lock and selected output.
        Reviewed route metadata does not identify the named CLI output key.
        """
        args, body = _app_invoke_request(manifest, method, target, inputs, lock, lock_sha256, expect_plan, pinned_packs)
        guard = _checked_app_reviewed_route(reviewed_route, method, target, expect_plan)
        try:
            result = self._call(args, strict_json=True, stdin_bytes=body)
        except EngineError as exc:
            if guard is not None and exc.code == "invalid_engine_response":
                raise EngineError("invalid_engine_response") from None
            raise
        return _app_invoke_outputs(result, guard)

    def export_app_openapi(
        self, manifest: str | os.PathLike[str], lock: str | os.PathLike[str], *,
        expect_lock: str, operation_ids: bool = False, pinned_packs: _PinnedPacks = (),
    ) -> bytes:
        """Return exact OpenAPI JSON for an independently pinned local app lock."""
        from ._app_openapi import OPENAPI_REPLY_LIMIT, openapi_args, openapi_artifact

        args = openapi_args(manifest, lock, expect_lock, operation_ids, pinned_packs)
        from ._bounded_cli import read_process

        raw = read_process(self.binary, args, self.timeout, stdout_limit=OPENAPI_REPLY_LIMIT)
        return openapi_artifact(raw, operation_ids)

    def build_app_lock(
        self, manifest: str | os.PathLike[str], *, expect_manifest: str, pinned_packs: _PinnedPacks = (),
    ) -> bytes:
        """Compile a pre-pinned local manifest and return exact lock bytes without serving it."""
        from ._pinned_app_lock import APP_LOCK_LIMIT, app_lock_artifact, build_app_lock_args

        args, pins = build_app_lock_args(manifest, expect_manifest, pinned_packs)
        from ._bounded_cli import read_process

        raw = read_process(self.binary, args, self.timeout, stdout_limit=APP_LOCK_LIMIT)
        return app_lock_artifact(raw, expect_manifest, pins)

    def verify_pinned_app_lock(
        self, manifest: str | os.PathLike[str], lock: str | os.PathLike[str], *,
        expect_manifest: str, expect_lock: str, pinned_packs: _PinnedPacks = (),
    ) -> AppLockVerification:
        """Compare independently pinned local files without dispatching any route."""
        from ._pinned_app_lock import _COMPARISON_LIMIT, app_lock_comparison, verify_app_lock_args

        args = verify_app_lock_args(manifest, lock, expect_manifest, expect_lock, pinned_packs)
        from ._bounded_cli import read_process

        raw = read_process(self.binary, args, self.timeout, stdout_limit=_COMPARISON_LIMIT)
        return app_lock_comparison(raw)

    def verify_app_lock(
        self,
        manifest: str | os.PathLike[str],
        lock: str | os.PathLike[str],
        *,
        pinned_packs: _PinnedPacks = (),
    ) -> AppLockVerification:
        """Compare a local app with a prior lock without running its handler."""
        args = ["verify-app-lock", _local_path(manifest), "--lock", _local_path(lock)]
        args.extend(self._pack_args(pinned_packs, flag="--pinned-pack"))
        report = self._call(args, strict_json=True)
        if not isinstance(report, dict) or report.keys() != {"status", "changed"}:
            raise EngineError("invalid_engine_response")
        changed = report["changed"]
        if (
            not isinstance(changed, list)
            or len(changed) > len(_APP_LOCK_CATEGORIES)
            or changed != [name for name in _APP_LOCK_CATEGORIES if name in changed]
            or report["status"] != ("changed" if changed else "unchanged")
        ):
            raise EngineError("invalid_engine_response")
        return cast(AppLockVerification, report)

    def replay_app(
        self,
        manifest: str | os.PathLike[str],
        suite: str | os.PathLike[str],
        *,
        pinned_packs: _PinnedPacks = (),
        lock: str | os.PathLike[str] | None = None,
    ) -> AppReplayReport:
        """Replay a local pure handler without a listener, optionally checking a prior lock."""
        args = ["replay-app", _local_path(manifest), _local_path(suite)]
        if lock is not None:
            args.extend(["--lock", _local_path(lock)])
        args.extend(self._pack_args(pinned_packs, flag="--pinned-pack"))
        report = self._call(args, strict_json=True)
        if (
            not isinstance(report, dict)
            or report.keys() != {"passed", "cases", "mismatches"}
            or type(report["passed"]) is not bool
            or type(report["cases"]) is not int
            or not 1 <= report["cases"] <= _MAX_APP_REPLAY_CASES
            or not isinstance(report["mismatches"], list)
        ):
            raise EngineError("invalid_engine_response")
        mismatches = report["mismatches"]
        if len(mismatches) > report["cases"] or report["passed"] != (not mismatches):
            raise EngineError("invalid_engine_response")
        previous = 0
        for pos in mismatches:
            if type(pos) is not int or not previous < pos <= report["cases"]:
                raise EngineError("invalid_engine_response")
            previous = pos
        return cast(AppReplayReport, report)

    def check_app(
        self, manifest: str | os.PathLike[str],
        *, packs: Sequence[str | os.PathLike[str]] = (),
    ) -> dict[str, Any]:
        args = ["check-app", str(Path(manifest).absolute())]
        for pack in packs:
            args.extend(["--pack", str(Path(pack).absolute())])
        return self._call(args)

from ._http_replay import HTTPActionReceipt, HTTPReplayInput, replay_files
from ._browser_replay import BrowserInput, browser_files
from ._action_sequence import sequence_files
from ._inspection import FormulaInspection, InspectedStep, PortSource, inspection_payload, inspection_report, text_inspection_inputs, text_inspection_report
from ._output_draft import OutputDraft
from ._definition_draft import DefinitionDraft
from ._definition_contract import NamedDefinitionContract, NamedFormulaContract
from ._definition_import import ImportedDefinitionDraft
from ._cache_pair_draft import CachePairDraftReport
from ._family_review import FamilyReviewCandidate, FamilyReviewFold, FamilyReviewReport
from ._case_materialization import CaseMaterializationReceipt
from ._scored_holdout_groups import ScoredHoldoutGroupsReport
from ._budgeted_scored_experiment import BudgetedExperimentCandidate, ExperimentCounters, BudgetedExperimentScore, BudgetedExperimentSelection, BudgetedExperimentEvaluation
from ._hub_review_compare import HubPackReviewComparison, HubPackReviewDelta
from ._hub_operation_compare import HubPackDependency, HubPackOperationCase, HubPackOperationComparison, HubPackRevision
from ._formula_replay import FormulaReplayCase, FormulaReplayReport
from ._draft_split import DraftSplitReport, DraftSplitSide, DraftSplitSuite, verify_draft_split_receipt
from ._app_check_request import AppRequestAdmission
from ._checkpoint_pinned_result import CheckpointPinnedResult
from ._checkpoint_task import CheckpointTaskResult, CheckpointTaskStatus
from ._queue_pinned_result import QueuePinnedResult
from ._watch_result import WatchResult, WatchResultValue
from ._watch_queued import WatchQueuedRecord, WatchQueuedTick, WatchWorkerReceipt

__all__.extend(["WatchQueuedRecord", "WatchQueuedTick", "WatchWorkerReceipt"])
from ._validation_behavior import (ValidationBehaviorCandidate, ValidationBehaviorPlan,
                                   ValidationBehaviorReport, ValidationBehaviorWitness)
from ._queue_control import (
    QueueCancellationReceipt, QueueCheckedJobIdentity, QueueJobIdentityMatch, QueueSubmissionIdentity,
)
from .async_engine import (
    AsyncEngine, CompletedStep, ExecutionTrace, TracedRunError, TracedRunReport, _trace_payload, _trace_report,
)

__all__.extend(["BrowserInput", "HTTPActionReceipt", "HTTPReplayInput"])

__all__.extend(["FormulaInspection", "InspectedStep", "PortSource"])

__all__.extend(["AsyncEngine", "CompletedStep", "ExecutionTrace", "TracedRunError", "TracedRunReport"])

from ._prefix import PrefixCapabilities, PrefixReply, PrefixRun

__all__.extend(["PrefixCapabilities", "PrefixReply", "PrefixRun"])

__all__.extend(["FamilyReviewCandidate", "FamilyReviewFold", "FamilyReviewReport"])

__all__.extend(["FormulaReplayCase", "ValidationBehaviorCandidate", "ValidationBehaviorPlan", "ValidationBehaviorReport", "ValidationBehaviorWitness", "FormulaReplayReport"])

__all__.extend(["QueuePinnedResult", "QueueCancellationReceipt", "QueueCheckedJobIdentity", "QueueJobIdentityMatch", "QueueSubmissionIdentity"])

__all__.extend(["WatchResult", "WatchResultValue"])

__all__.append("CaseMaterializationReceipt")
__all__.append("ScoredHoldoutGroupsReport")
__all__.extend(("HubPackReviewComparison", "HubPackReviewDelta"))
__all__.extend(("HubPackDependency", "HubPackOperationCase", "HubPackOperationComparison", "HubPackRevision"))

__all__.append("CheckpointPinnedResult")

__all__.append("AppRequestAdmission")

__all__.extend(("CheckpointTaskResult", "CheckpointTaskStatus"))

from ._jsonl_fold import JSONLFoldResult

__all__.append("JSONLFoldResult")

__all__.extend(["DraftSplitReport", "DraftSplitSide", "DraftSplitSuite", "verify_draft_split_receipt"])

__all__.append("DefinitionDraft")

__all__.append("ImportedDefinitionDraft")

__all__.extend(["NamedDefinitionContract", "NamedFormulaContract"])

from ._workspace_app_pair import WorkspaceAppMethod

__all__.append("WorkspaceAppMethod")

from ._draft_relations import DraftRelationCandidate, DraftRelationPair, DraftRelationReport

__all__.extend(["DraftRelationCandidate", "DraftRelationPair", "DraftRelationReport"])

from ._int_literal_grid import (
    IntLiteralGridAxis, IntLiteralGridBudget, IntLiteralGridReport, IntLiteralGridScore, IntLiteralGridTrial,
)

__all__.extend([
    "IntLiteralGridAxis", "IntLiteralGridBudget", "IntLiteralGridReport", "IntLiteralGridScore", "IntLiteralGridTrial",
])

from ._int_literal_grid_draft import IntLiteralGridDraft

__all__.append("IntLiteralGridDraft")

from ._app_admission import AppAdmissionOutcome, AppAdmissionReport

__all__.extend(["AppAdmissionOutcome", "AppAdmissionReport"])

from ._watch_worker_service import WatchWorkerServiceReport

__all__.append("WatchWorkerServiceReport")

from ._pure_app_session import PureAppMethod, PureAppSession

__all__.extend(["PureAppMethod", "PureAppSession"])

from ._async_pure_app_session import AsyncPureAppSession

__all__.append("AsyncPureAppSession")

from ._literal_candidates import LiteralCandidate, LiteralCandidateReport
__all__.extend(["LiteralCandidate", "LiteralCandidateReport"])

from ._worker_service_snapshot import WorkerServiceSnapshot

__all__.append("WorkerServiceSnapshot")

__all__.extend(("BudgetedExperimentCandidate", "ExperimentCounters", "BudgetedExperimentScore", "BudgetedExperimentSelection", "BudgetedExperimentEvaluation"))
