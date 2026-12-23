"""Explicit source-bound reference verification and editable Workspace handoff."""
from __future__ import annotations

import os

from . import EngineError
from ._draft_workspace import DRAFT_WORKSPACE_LIMIT, _workspace_artifact
from ._pinned_app_lock import _path, _pin, app_lock_stdout

_Path = str | os.PathLike[str]


def reference_workspace_args(artifact: _Path, fresh: _Path, sample: _Path,
                             artifact_pin: str, fresh_pin: str, sample_pin: str,
                             plan_pin: str) -> list[str]:
    if not all(_pin(p) for p in (artifact_pin, fresh_pin, sample_pin, plan_pin)):
        raise EngineError("invalid_input")
    # Do not open, resolve symlinks, glob or read any file here; the trusted
    # native command performs its ordered artifact/fresh/sample pin checks.
    return [
        "reference-draft-workspace", _path(artifact), artifact_pin, _path(fresh), fresh_pin,
        _path(sample), sample_pin, "--expect-plan", plan_pin,
    ]


def reference_workspace_artifact(raw: bytes, sample_pin: str) -> bytes:
    # The four-field Workspace format has no separate plan receipt. The
    # pinned native command binds the canonical document to the artifact and
    # compiled plan. Independently validate the transport and sample bytes;
    # never reopen the artifact or compile/run the returned formula here.
    # Native reference artifacts are bounded at 64KiB, including the formula.
    return _workspace_artifact(raw, sample_pin, file_pin=None, formula_limit=64 << 10)


def reference_workspace_response(code: int, stdout: bytes, stderr: bytes,
                                 sample_pin: str) -> bytes:
    return reference_workspace_artifact(app_lock_stdout(code, stdout, stderr), sample_pin)
