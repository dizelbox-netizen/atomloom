"""Explicit bounded native foreground service, not a background scheduler."""
from __future__ import annotations

import asyncio
import math
import os
import threading
from typing import Literal, TypedDict, cast

from . import EngineError, _SHA256, _decode_strict_json
from ._bounded_cli import read_process, require_owned_service_host

_Path = str | os.PathLike[str]
_REPLY_LIMIT = 4 << 10


class WatchWorkerServiceReport(TypedDict):
    """Terminal counts from the trusted native service; no job attestation."""
    reason: Literal["target_reached"]
    max_slots: int
    ticks: int
    schedule_succeeded: int
    schedule_failed: int
    admitted: int
    worker_succeeded: int
    worker_rejected: int
    worker_canceled: int


def _absolute_path(path: _Path) -> str:
    try:
        value = os.fspath(path)
        if type(value) is not str or not value or "\x00" in value or not os.path.isabs(value):
            raise ValueError("explicit absolute local path required")
        os.fsencode(value)
        return value
    except (TypeError, ValueError, OSError) as exc:
        raise EngineError("invalid_input") from exc


def service_args(
    store: _Path, formula: _Path, every_seconds: int, initial: _Path, config: _Path,
    expect_plan: str, worker_document: _Path, expect_worker_plan: str,
    worker_attempts: int, node: str, max_slots: int, wall_timeout_seconds: float,
) -> tuple[list[str], float]:
    require_owned_service_host()
    if (type(every_seconds) is not int or not 1 <= every_seconds <= 30 * 86400
            or type(expect_plan) is not str or _SHA256.fullmatch(expect_plan) is None
            or type(expect_worker_plan) is not str or _SHA256.fullmatch(expect_worker_plan) is None
            or type(worker_attempts) is not int or not 1 <= worker_attempts <= 16
            or type(node) is not str or node not in ("local-a", "local-b")
            or type(max_slots) is not int or not 1 <= max_slots <= 32
            or type(wall_timeout_seconds) not in (int, float)
            or not 0 < wall_timeout_seconds <= 300
            or not math.isfinite(wall_timeout_seconds)):
        raise EngineError("invalid_input")
    return [
        "watch-worker-service", _absolute_path(formula),
        "--state-dir", _absolute_path(store), "--every", f"{every_seconds}s",
        "--initial", _absolute_path(initial), "--config", _absolute_path(config),
        "--expect-plan", expect_plan, "--enqueue-worker", _absolute_path(worker_document),
        "--expect-worker-plan", expect_worker_plan, "--worker-attempts", str(worker_attempts),
        "--node", node, "--max-slots", str(max_slots),
    ], float(wall_timeout_seconds)


def service_report(raw: bytes, target: int) -> WatchWorkerServiceReport:
    try:
        value = _decode_strict_json(raw)
    except (ValueError, UnicodeError, RecursionError):
        raise EngineError("invalid_engine_response") from None
    counts = {
        "max_slots", "ticks", "schedule_succeeded", "schedule_failed", "admitted",
        "worker_succeeded", "worker_rejected", "worker_canceled",
    }
    if (type(value) is not dict or value.keys() != counts | {"reason"}
            or type(value["reason"]) is not str or value["reason"] != "target_reached"
            or any(type(value[k]) is not int or not 0 <= value[k] <= target for k in counts)
            or value["max_slots"] != target or value["ticks"] != target
            or value["schedule_succeeded"] + value["schedule_failed"] != target
            or value["admitted"] != value["schedule_succeeded"]
            or value["worker_succeeded"] + value["worker_rejected"] + value["worker_canceled"] != value["admitted"]):
        raise EngineError("invalid_engine_response")
    return cast(WatchWorkerServiceReport, value)


def run_service(
    binary: str, args: list[str], timeout: float, target: int,
    cancel_event: threading.Event | None = None,
) -> WatchWorkerServiceReport:
    raw = read_process(binary, args, timeout, stdout_limit=_REPLY_LIMIT,
                       owned_service=True, cancel_event=cancel_event)
    return service_report(raw, target)


async def run_service_async(
    binary: str, args: list[str], timeout: float, target: int,
) -> WatchWorkerServiceReport:
    # A dedicated bounded collector thread starts immediately (not queued
    # behind unrelated caller executor tasks). Its caller owns a semaphore
    # slot and cannot return cancellation until collection and cleanup end.
    loop = asyncio.get_running_loop()
    result: asyncio.Future[WatchWorkerServiceReport] = loop.create_future()
    canceled = threading.Event()

    def collect() -> None:
        try:
            value = run_service(binary, args, timeout, target, canceled)
        except BaseException as exc:
            loop.call_soon_threadsafe(result.set_exception, exc)
        else:
            loop.call_soon_threadsafe(result.set_result, value)

    thread = threading.Thread(target=collect, name="atomloom-owned-service", daemon=False)
    thread.start()
    try:
        return await asyncio.shield(result)
    except asyncio.CancelledError:
        canceled.set()
        # Repeated cancellation must not abandon cleanup or release the
        # caller's semaphore while the owned group or collector is alive.
        while not result.done():
            try:
                await asyncio.shield(result)
            except asyncio.CancelledError:
                continue
            except BaseException:
                break
        if result.done() and not result.cancelled():
            result.exception()
        raise
    finally:
        thread.join()
