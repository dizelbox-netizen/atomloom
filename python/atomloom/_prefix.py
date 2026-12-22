"""Reviewed host-controlled pure-prefix-v1 protocol boundary."""
from __future__ import annotations

import asyncio
import json
import re
import sys
import uuid
from typing import Any, Literal, Mapping, TypedDict, cast

from . import (
    CheckpointStatus, EngineError, _CHECKPOINT_ID, _JSONValue, _SHA256,
    _checkpoint_status_report, _decode_strict_json, _local_path,
)

PROFILE = "pure-prefix-v1"
REQUEST_BYTES = 1 << 20
INPUT_BYTES = 256 << 10
OUTPUT_BYTES = 512 << 10
_REQUEST_ID = re.compile(r"[A-Za-z0-9][A-Za-z0-9._-]{0,95}")


class PrefixCapabilities(TypedDict):
    profile: Literal["pure-prefix-v1"]
    protocol: Literal[1]
    operations: list[Literal["start", "resume"]]


class _PrefixState(TypedDict):
    checkpoint: CheckpointStatus


class PrefixRun(_PrefixState, total=False):
    """A confirmed checkpoint, with outputs only after the final commit."""
    outputs: dict[str, _JSONValue]


class _PrefixReply(_PrefixState):
    profile: Literal["pure-prefix-v1"]
    protocol: Literal[1]
    request_id: str
    status: Literal["waiting", "completed"]


class PrefixReply(_PrefixReply, total=False):
    outputs: dict[str, _JSONValue]


def supported():
    if not sys.platform.startswith(("darwin", "linux", "freebsd")):
        raise EngineError("source_unavailable")


def error_reply(error, *, capabilities=False):
    code = error.code
    if capabilities and code in ("invalid_input", "engine_failed"):
        return EngineError("invalid_version")
    allowed = ("invalid_input", "limit", "source_unavailable", "canceled", "policy_denied",
               "invalid_version", "conflict", "failed", "temporary", "deadline", "queue_deadline", "engine_unavailable",
               "output_limit", "invalid_engine_response")
    return EngineError(code if code in allowed else "invalid_engine_response")


def capability_report(reply):
    if (not isinstance(reply, dict) or reply.keys() != {"profile", "protocol", "operations"}
            or reply["profile"] != PROFILE or type(reply["protocol"]) is not int
            or reply["protocol"] != 1 or reply["operations"] != ["start", "resume"]):
        raise EngineError("invalid_engine_response")
    return cast(PrefixCapabilities, reply)


def _encode(value):
    return json.dumps(value, ensure_ascii=False, allow_nan=False, separators=(",", ":")).encode("utf-8")


def _preflight_json(value, cap):
    """Bound a later exact encoding without encoding or copying the caller's data."""
    remaining = cap
    active = set()

    def spend(size):
        nonlocal remaining
        remaining -= size
        if remaining < 0:
            raise EngineError("limit")

    def walk(item):
        if isinstance(item, str):
            # One UTF-8 byte per codepoint is a lower bound; escapes only grow.
            spend(2 + str.__len__(item))
        elif isinstance(item, (Mapping, list, tuple)):
            is_mapping = isinstance(item, Mapping)
            count = len(item)
            # Start/end delimiters, commas and (for objects) colons. Charge
            # these before iteration to reject wide collections in O(1).
            spend(2 + max(0, count - 1) + (count if is_mapping else 0))
            identity = id(item)
            if identity in active:
                raise ValueError("circular JSON")
            active.add(identity)
            try:
                if is_mapping:
                    for key, child in item.items():
                        # Non-string keys supported by the existing encoder
                        # become quoted strings; let that encoder validate them.
                        spend(2 + str.__len__(key) if isinstance(key, str) else 3)
                        walk(child)
                else:
                    for child in item:
                        walk(child)
            finally:
                active.remove(identity)
        elif item is None or isinstance(item, bool):
            spend(4 if item is None or item is True else 5)
        elif isinstance(item, int):
            if not -(1 << 63) <= item < (1 << 63):
                raise ValueError("number outside int64")
            # log10(2) > 0.3: estimate decimal digits without creating
            # per-integer strings. Include the possible minus sign.
            bits = int.bit_length(item)
            spend(1 + max(0, bits - 1) * 3 // 10 + (item < 0))
        else:
            # Keep the exact encoder and strict decoder authoritative for
            # scalar subclasses, unsupported types and non-integer values.
            spend(1)

    walk(value)


def request(store, id, expect_plan, revision, op, formula, inputs, request_id):
    if (not isinstance(id, str) or not _CHECKPOINT_ID.fullmatch(id) or id.startswith("--")
            or not isinstance(expect_plan, str) or not _SHA256.fullmatch(expect_plan)
            or type(revision) is not int or not 0 <= revision <= 128
            or (op == "start") != (revision == 0) or not isinstance(formula, Mapping)
            or op == "start" and not isinstance(inputs, Mapping)):
        raise EngineError("invalid_input")
    if request_id is None:
        request_id = uuid.uuid4().hex
    if not isinstance(request_id, str) or not _REQUEST_ID.fullmatch(request_id):
        raise EngineError("invalid_input")
    path = _local_path(store)
    supported()
    payload: dict[str, Any] = {"formula": formula}
    if op == "start":
        payload["inputs"] = inputs
    wire = {"profile": PROFILE, "protocol": 1, "request_id": request_id, "op": op, "payload": payload}
    try:
        if op == "start":
            _preflight_json(inputs, INPUT_BYTES)
        _preflight_json(wire, REQUEST_BYTES)
        # Only copy caller mappings after the bounded non-copying pass.
        payload["formula"] = dict(formula)
        if op == "start":
            payload["inputs"] = dict(inputs)
            if len(_encode(payload["inputs"])) > INPUT_BYTES:
                raise EngineError("limit")
        body = _encode(wire)
        if len(body) > REQUEST_BYTES:
            raise EngineError("limit")
        _decode_strict_json(body)
    except (TypeError, ValueError, UnicodeError, RecursionError):
        raise EngineError("invalid_input") from None
    args = ["invoke-prefix", "--store", path, "--id", id, "--expect-plan", expect_plan,
            "--expect-revision", str(revision)]
    return args, body, request_id


def response(reply, id, expect_plan, revision, request_id):
    bad = EngineError("invalid_engine_response")
    if not isinstance(reply, dict):
        raise bad
    status = reply.get("status")
    if status not in ("waiting", "completed"):
        raise bad
    keys = {"profile", "protocol", "request_id", "status", "checkpoint"}
    done = status == "completed"
    if done:
        keys.add("outputs")
    if (reply.keys() != keys or reply["profile"] != PROFILE or type(reply["protocol"]) is not int
            or reply["protocol"] != 1 or reply["request_id"] != request_id):
        raise bad
    checkpoint = _checkpoint_status_report(reply["checkpoint"], id, expect_plan, revision + 1)
    if checkpoint["done"] != done or revision == 0 and (done or checkpoint["completed"] != 0):
        raise bad
    if done:
        _checked_outputs(reply["outputs"])
    return cast(PrefixReply, reply)


def _checked_outputs(outputs):
    if not isinstance(outputs, dict):
        raise EngineError("invalid_engine_response")
    try:
        raw = _encode(outputs)
        if len(raw) > OUTPUT_BYTES:
            raise ValueError
        _decode_strict_json(raw)
    except (TypeError, ValueError, UnicodeError, RecursionError):
        raise EngineError("invalid_engine_response") from None
    return outputs


def _snapshot(value, cap):
    """Freeze caller-owned mappings before the first suspension point."""
    if not isinstance(value, Mapping):
        raise EngineError("invalid_input")
    try:
        _preflight_json(value, cap)
        raw = _encode(dict(value))
        if len(raw) > cap:
            raise EngineError("limit")
        return _decode_strict_json(raw)
    except (TypeError, ValueError, UnicodeError, RecursionError):
        raise EngineError("invalid_input") from None


async def run(engine, store, id, formula, inputs, expect_plan, revision, max_advances, timeout) -> PrefixRun:
    # A 128-step plan has a final, read-only revision of 129.
    if (type(revision) is not int or not 0 <= revision <= 129
            or type(max_advances) is not int or not 0 <= max_advances <= 128
            or type(timeout) not in (int, float) or not 0 < timeout <= 300
            or not isinstance(expect_plan, str) or not _SHA256.fullmatch(expect_plan)
            or (revision == 0) != (inputs is not None)):
        raise EngineError("invalid_input")
    supported()
    loop = asyncio.get_running_loop()
    end = loop.time() + timeout
    path = _local_path(store)
    document = _snapshot(formula, REQUEST_BYTES)
    values = _snapshot(inputs, INPUT_BYTES) if revision == 0 else None

    def check_time():
        if loop.time() >= end:
            raise EngineError("deadline")

    async def drive() -> PrefixRun:
        check_time()
        if revision == 0:
            started = await engine.prefix_start(path, id, document, values, expect_plan=expect_plan)
            saved = started["checkpoint"]
        else:
            saved = await engine.checkpoint_status(path, id)
            if saved["plan_sha256"] != expect_plan or saved["revision"] != revision:
                raise EngineError("conflict")
            # A normal resume checks the plan in the same native command.
            # A read-only visit has no such command, so check the source here.
            if saved["done"] or max_advances == 0:
                check_time()
                checked = await engine.validate(document)
                pin = checked.get("plan_hash")
                if not isinstance(pin, str) or not _SHA256.fullmatch(pin):
                    raise EngineError("invalid_engine_response")
                if pin != expect_plan:
                    raise EngineError("conflict")
            if saved["done"]:
                check_time()
                result = await engine.checkpoint_result(path, id)
                return {"checkpoint": saved, "outputs": _checked_outputs(result)}

        for _ in range(max_advances):
            check_time()
            reply = await engine.prefix_resume(path, id, document, expect_plan=expect_plan, revision=saved["revision"])
            if reply["checkpoint"]["total"] != saved["total"]:
                raise EngineError("invalid_engine_response")
            saved = reply["checkpoint"]
            if saved["done"]:
                return {"checkpoint": saved, "outputs": reply["outputs"]}
        return {"checkpoint": saved}

    # asyncio.wait preserves caller cancellation even if a child completes in
    # the same event-loop turn on Python 3.10/3.11. Drain cancellation so the
    # transport can reap its direct child and release the concurrency slot.
    check_time()
    task = asyncio.create_task(drive())
    try:
        done, _ = await asyncio.wait((task,), timeout=max(0, end - loop.time()))
        if not done:
            raise EngineError("deadline")
        return task.result()
    except BaseException as exc:
        if not task.done():
            task.cancel()
        await asyncio.gather(task, return_exceptions=True)
        if isinstance(exc, EngineError):
            raise error_reply(exc) from None
        raise
