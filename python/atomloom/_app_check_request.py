"""Purely local, redacted admission receipt for one reviewed JSON POST route."""
from __future__ import annotations

from dataclasses import dataclass
import os
from typing import Literal, Mapping

from . import EngineError, _JSONValue, _PinnedPacks, _app_invoke_request
from ._formula_replay import replay_formula_error


_MAX_ADMISSION_REPLY = 1024


@dataclass(frozen=True)
class AppRequestAdmission:
    """Input guards passed. This is not authorization or an execution result."""

    status: Literal["admitted"]
    method: Literal["POST"]
    path: str
    plan_sha256: str


def app_check_request_args(
    manifest: str | os.PathLike[str], method: str, target: str, inputs: Mapping[str, _JSONValue],
    lock: str | os.PathLike[str], lock_sha256: str, expect_plan: str, pinned_packs: _PinnedPacks,
) -> tuple[list[str], bytes]:
    if type(method) is not str or method != "POST" or type(target) is not str or any(
        type(pin) is not str for pin in (lock_sha256, expect_plan)
    ):
        raise EngineError("invalid_input")
    failure = None
    try:
        args, body = _app_invoke_request(manifest, method, target, inputs, lock,
                                         lock_sha256, expect_plan, pinned_packs)
    except EngineError as error:
        failure = replay_formula_error(error)
    except (TypeError, ValueError, OSError, RecursionError):
        failure = EngineError("invalid_input")
    if failure is not None:
        raise failure
    # Reuse only synchronous serialization/argument validation, never app_invoke.
    args[0] = "app-check-request"
    return args, body


def app_request_admission(raw: object, path: str, plan: str) -> AppRequestAdmission:
    if (type(raw) is not dict or any(type(k) is not str for k in raw)
            or raw.keys() != {"status", "method", "path", "plan_sha256"}
            or any(type(x) is not str for x in raw.values())
            or raw["status"] != "admitted" or raw["method"] != "POST"
            or raw["path"] != path or raw["plan_sha256"] != plan):
        raise EngineError("invalid_engine_response")
    return AppRequestAdmission("admitted", "POST", path, plan)
