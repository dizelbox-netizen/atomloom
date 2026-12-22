"""Exact private Worker job artifacts from the stock local CLI."""
from __future__ import annotations

import os

from . import EngineError, _QUEUE_JOB_ID, _SHA256, _decode_strict_json, _local_path
from ._bounded_cli import read_process

# cmd/atomloom/queue_run.go: queueCLIJobBytes, including the CLI's terminal LF.
_MAX_JOB_BYTES = (512 << 10) + 4096


def _artifact(raw: bytes, job_id: str, attempts: int) -> bytes:
    if not raw.startswith(b"{") or not raw.endswith(b"}\n") or b"\n" in raw[:-1] or b"\r" in raw:
        raise EngineError("invalid_engine_response")
    try:
        job = _decode_strict_json(raw[:-1])
    except (ValueError, UnicodeError, RecursionError):
        job = None
    if (
        type(job) is not dict
        or job.keys() != {"schema", "id", "formula", "inputs", "max_attempts"}
        or type(job["schema"]) is not int or job["schema"] != 1
        or type(job["id"]) is not str or job["id"] != job_id
        or type(job["formula"]) is not dict or type(job["inputs"]) is not dict
        or type(job["max_attempts"]) is not int or job["max_attempts"] != attempts
    ):
        raise EngineError("invalid_engine_response")
    # The queue's strict Go decoder measures depth from the whole job object.
    # This guards malformed CLI output, not a second admission check.
    pending = [(job, 0)]
    while pending:
        value, depth = pending.pop()
        if depth > 48:
            raise EngineError("invalid_engine_response")
        if type(value) is dict:
            pending.extend((child, depth + 1) for child in value.values())
        elif type(value) is list:
            pending.extend((child, depth + 1) for child in value)
    return raw


def build_workspace_job(
    binary: str, timeout: float, workspace: str | os.PathLike[str], workspace_pin: str,
    plan_pin: str, job_id: str, attempts: int,
) -> bytes:
    if os.name != "posix":
        raise EngineError("policy_denied")
    if (
        type(workspace_pin) is not str or not _SHA256.fullmatch(workspace_pin)
        or type(plan_pin) is not str or not _SHA256.fullmatch(plan_pin)
        or type(job_id) is not str or not _QUEUE_JOB_ID.fullmatch(job_id)
        or type(attempts) is not int or not 1 <= attempts <= 16
    ):
        raise EngineError("invalid_input")
    try:
        path = _local_path(workspace)
    except EngineError:
        raise EngineError("invalid_input") from None
    args = [
        "workspace-job", path, "--expect-workspace", workspace_pin, "--expect-plan",
        plan_pin, "--id", job_id, "--max-attempts", str(attempts),
    ]
    return _artifact(read_process(binary, args, timeout, stdout_limit=_MAX_JOB_BYTES), job_id, attempts)
