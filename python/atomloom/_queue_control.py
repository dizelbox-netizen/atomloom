"""Strict metadata boundary for explicit owner-local queue control."""
from __future__ import annotations

import os
from dataclasses import dataclass
from typing import Literal

from . import EngineError, _QUEUE_JOB_ID, _SHA256, _local_path

_Path = str | os.PathLike[str]
_CODES = frozenset({
    "invalid_input", "invalid_version", "policy_denied", "source_unavailable", "conflict",
    "limit", "canceled", "temporary", "failed", "deadline", "queue_deadline",
    "engine_unavailable", "engine_failed", "output_limit", "transport_failed",
    "invalid_engine_response",
})


@dataclass(frozen=True)
class QueueSubmissionIdentity:
    job: str
    attempt: int
    status: Literal["queued"]
    plan_sha256: str
    task_sha256: str


@dataclass(frozen=True)
class QueueCancellationReceipt:
    job: str
    attempt: int
    status: Literal["canceled"]
    code: Literal["canceled"]


_JobStatus = Literal["queued", "running", "retrying", "succeeded", "rejected", "canceled"]
_JOB_STATUSES = frozenset(("queued", "running", "retrying", "succeeded", "rejected", "canceled"))


@dataclass(frozen=True)
class QueueCheckedJobIdentity:
    plan_sha256: str
    task_sha256: str


@dataclass(frozen=True)
class QueueJobIdentityMatch:
    status: _JobStatus
    attempt: int


def _pin(value: object) -> bool:
    return type(value) is str and _SHA256.fullmatch(value) is not None


def queue_check_job_args(job_file: _Path) -> list[str]:
    return ["queue-check-job", "--job", _path(job_file)]


def queue_match_job_args(directory: _Path, job: str, plan: str, task: str) -> list[str]:
    if (type(job) is not str or _QUEUE_JOB_ID.fullmatch(job) is None
            or not _pin(plan) or not _pin(task)):
        raise EngineError("invalid_input")
    return ["queue-match-job", "--dir", _path(directory), "--job", job,
            "--expect-plan", plan, "--expect-task", task]


def queue_checked_job_identity(raw: object) -> QueueCheckedJobIdentity:
    if (type(raw) is not dict or raw.keys() != {"plan_sha256", "task_sha256"}
            or not _pin(raw["plan_sha256"]) or not _pin(raw["task_sha256"])):
        raise EngineError("invalid_engine_response")
    return QueueCheckedJobIdentity(raw["plan_sha256"], raw["task_sha256"])


def queue_job_identity_match(raw: object) -> QueueJobIdentityMatch:
    if type(raw) is not dict or raw.keys() != {"status", "attempt"}:
        raise EngineError("invalid_engine_response")
    status, attempt = raw["status"], raw["attempt"]
    if (type(status) is not str or status not in _JOB_STATUSES
            or type(attempt) is not int or not 0 <= attempt <= 16
            or status == "queued" and attempt != 0
            or status in ("running", "retrying", "succeeded") and attempt == 0
            or status == "retrying" and attempt == 16):
        raise EngineError("invalid_engine_response")
    return QueueJobIdentityMatch(status, attempt)


def _path(value: _Path) -> str:
    try:
        return _local_path(value)
    except EngineError:
        raise EngineError("invalid_input") from None


def _identity(job: object, attempt: object, status: object,
              plan: object, task: object) -> bool:
    return (type(job) is str and _QUEUE_JOB_ID.fullmatch(job) is not None
            and type(attempt) is int and attempt == 0
            and type(status) is str and status == "queued"
            and type(plan) is str and _SHA256.fullmatch(plan) is not None
            and type(task) is str and _SHA256.fullmatch(task) is not None)


def queue_submit_identity_args(directory: _Path, job_file: _Path) -> list[str]:
    return ["queue-submit", "--dir", _path(directory), "--job", _path(job_file), "--include-identity"]


def queue_submission_identity(raw: object) -> QueueSubmissionIdentity:
    if (type(raw) is not dict or raw.keys() != {"job", "attempt", "status", "plan_sha256", "task_sha256"}
            or not _identity(raw["job"], raw["attempt"], raw["status"], raw["plan_sha256"], raw["task_sha256"])):
        raise EngineError("invalid_engine_response")
    return QueueSubmissionIdentity(raw["job"], 0, "queued", raw["plan_sha256"], raw["task_sha256"])


def queue_cancel_before_claim_args(
    directory: _Path, submission: QueueSubmissionIdentity, attempt: int,
) -> list[str]:
    if (type(submission) is not QueueSubmissionIdentity
            or not _identity(submission.job, submission.attempt, submission.status,
                             submission.plan_sha256, submission.task_sha256)
            or type(attempt) is not int or not 0 <= attempt <= 15):
        raise EngineError("invalid_input")
    return ["queue-cancel", "--dir", _path(directory), "--job", submission.job,
            "--expect-plan", submission.plan_sha256, "--expect-task", submission.task_sha256,
            "--attempt", str(attempt)]


def queue_cancellation_receipt(raw: object, job: str, attempt: int) -> QueueCancellationReceipt:
    if (type(raw) is not dict or raw.keys() != {"job", "attempt", "status", "code"}
            or raw["job"] != job or type(raw["attempt"]) is not int or raw["attempt"] != attempt
            or raw["status"] != "canceled" or raw["code"] != "canceled"):
        raise EngineError("invalid_engine_response")
    return QueueCancellationReceipt(job, attempt, "canceled", "canceled")


def queue_control_error(error: EngineError) -> EngineError:
    code = error.code
    return EngineError(code if isinstance(code, str) and code in _CODES else "engine_failed")
