"""Exact, read-only receipts for an owner-local task-bound checkpoint."""
from __future__ import annotations

from dataclasses import dataclass, field
import os
from typing import Literal

from . import EngineError, _JSONValue, _SHA256, _checkpoint_numbers, _checkpoint_status_report, _local_run_args
from ._checkpoint_pinned_result import checkpoint_pinned_result

_STATUS_FIELDS = {"id", "plan_sha256", "revision", "completed", "total", "done"}


@dataclass(frozen=True)
class CheckpointTaskStatus:
    id: str
    plan_sha256: str
    revision: int
    completed: int
    total: int
    done: bool
    task_sha256: str


@dataclass(frozen=True)
class CheckpointTaskResult(CheckpointTaskStatus):
    done: Literal[True]
    result: dict[str, _JSONValue] = field(repr=False)


def checkpoint_task_args(
    store: str | os.PathLike[str], id: str, plan: str, task: str, *,
    result: bool, revision: int | None = None,
) -> list[str]:
    if type(id) is not str or any(type(pin) is not str or not _SHA256.fullmatch(pin) for pin in (plan, task)):
        raise EngineError("invalid_input")
    extra = _checkpoint_numbers(("--revision", revision, (1 << 64) - 1)) if result else []
    args = None
    try:
        args = _local_run_args("checkpoint-task-result" if result else "checkpoint-task-status", store, id)
    except EngineError:
        pass
    if args is None:
        raise EngineError("invalid_input")
    return args + ["--expect-plan", plan, "--expect-task", task] + extra


def _task_envelope(raw: object, task: str, *, result: bool) -> dict:
    fields = _STATUS_FIELDS | {"task_sha256"}
    if result:
        fields.add("result")
    if (type(raw) is not dict or any(type(k) is not str for k in raw) or raw.keys() != fields
            or type(raw["id"]) is not str or type(raw["plan_sha256"]) is not str
            or type(raw["task_sha256"]) is not str or raw["task_sha256"] != task):
        raise EngineError("invalid_engine_response")
    return {k: v for k, v in raw.items() if k != "task_sha256"}


def checkpoint_task_status_report(raw: object, id: str, plan: str, task: str) -> CheckpointTaskStatus:
    row = _checkpoint_status_report(_task_envelope(raw, task, result=False), id, plan)
    return CheckpointTaskStatus(id, plan, row["revision"], row["completed"], row["total"], row["done"], task)


def checkpoint_task_result_report(
    raw: object, id: str, plan: str, task: str, revision: int,
) -> CheckpointTaskResult:
    row = checkpoint_pinned_result(_task_envelope(raw, task, result=True), id, plan, revision)
    return CheckpointTaskResult(id, plan, revision, row.completed, row.total, True, task, row.result)
