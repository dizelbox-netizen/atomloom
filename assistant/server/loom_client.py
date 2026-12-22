"""Local AtomLoom transport. Only the host supplies source snapshots and checkpoints."""
from __future__ import annotations

import json
import os
import re
import secrets
import stat
import threading
from contextlib import contextmanager
from pathlib import Path
from typing import Protocol

import httpx

from server import config, store

DEV = Path.home() / ".local" / "state" / "atomloom-dev"
MAX_BYTES = 4 << 20
PROTOCOL = 2
UPGRADE_MESSAGE = "Обновите локальный сервис AtomLoom и перезапустите ассистент."
managed_socket: Path | None = None
_socket_lock = threading.Lock()
_in_flight = 0


@contextmanager
def _borrow_socket():
    """A rolling host update never interrupts or replays an active call."""
    global _in_flight
    with _socket_lock:
        path = socket_path()
        _in_flight += 1
    try:
        yield path
    finally:
        with _socket_lock:
            _in_flight -= 1


def activate_socket(path: Path, previous: Path | None):
    global managed_socket
    with _socket_lock:
        if managed_socket != previous or previous is not None and _in_flight:
            raise LoomError("host_busy")
        managed_socket = path


def retire_socket(path: Path) -> bool:
    global managed_socket
    with _socket_lock:
        if managed_socket != path:
            return False
        managed_socket = None
        return True


class LoomError(Exception):
    def __init__(self, code: str, node: str = "", *, stage: str = "", message: str = ""):
        super().__init__(code)
        self.code, self.node = code, node
        self.stage, self.message = stage, message


class Engine(Protocol):
    def call(self, action: str, **fields) -> dict: ...


def enabled() -> bool:
    return managed_socket is not None or os.getenv("ASSISTANT_ATOMLOOM") == "1"


def socket_path() -> Path:
    return managed_socket or Path(os.getenv("ASSISTANT_ATOMLOOM_SOCKET", str(DEV / "host.sock")))


def snapshot() -> list[dict[str, str]]:
    try:
        tasks = store.list_tasks(queue_order=False)
    except (OSError, ValueError) as exc:
        raise LoomError("source_unavailable") from exc
    if len(tasks) > 20000:
        raise LoomError("limit")
    if any(not isinstance(t.get("id"), str) or not isinstance(t.get("status"), str) for t in tasks):
        raise LoomError("source_unavailable")
    return [{"id": t["id"], "status": t["status"]} for t in tasks]


def _unique_object(pairs):
    data = dict(pairs)
    if len(data) != len(pairs):
        raise LoomError("invalid_response")
    return data


def _invalid_number(_):
    raise LoomError("invalid_response")


def _reply(response: httpx.Response, request_id: str) -> dict:
    # The original host responds with 405 to /v2 before dispatch. Never
    # downgrade, even on connection loss or an unrecognizable reply.
    if response.status_code in (404, 405):
        raise LoomError("host_upgrade_required", message=UPGRADE_MESSAGE)
    raw = bytearray()
    for chunk in response.iter_bytes():
        if len(raw) + len(chunk) > MAX_BYTES:
            raise LoomError("limit")
        raw.extend(chunk)
    try:
        data = json.loads(raw.decode("utf-8"), object_pairs_hook=_unique_object,
                          parse_constant=_invalid_number, parse_float=_invalid_number)
    except (ValueError, RecursionError) as exc:
        raise LoomError("invalid_response") from exc
    if (not isinstance(data, dict) or type(data.get("protocol")) is not int
            or data["protocol"] != PROTOCOL or data.get("request_id") != request_id):
        raise LoomError("invalid_response")
    if (response.status_code == 200 and data.get("state") == "completed"
            and isinstance(data.get("result"), dict) and "error" not in data):
        return data["result"]
    detail = data.get("error")
    if (response.status_code != 422 or data.get("state") != "failed" or "result" in data
            or not isinstance(detail, dict) or not detail.get("code")
            or any(not isinstance(detail.get(k, ""), str) for k in ("code", "node", "stage", "message"))):
        raise LoomError("invalid_response")
    raise LoomError(detail["code"], detail.get("node", ""),
                    stage=detail.get("stage", ""), message=detail.get("message", ""))


class LocalEngine:
    def call(self, action: str, **fields) -> dict:
        bundle = fields.pop("dependencies", None)
        if bundle:
            from server.loom_connectors import dispatch
            return dispatch(self, action, bundle, fields)
        return self._request(action, **fields)

    def _request(self, action: str, **fields) -> dict:
        if not enabled() and action not in ("cancel", "status"):
            raise LoomError("disabled")
        with _borrow_socket() as path:
            return self._request_at(path, action, **fields)

    def _request_at(self, path: Path, action: str, **fields) -> dict:
        try:
            info = path.lstat()
            parent = path.parent.lstat()
            if (not path.is_absolute() or not stat.S_ISSOCK(info.st_mode)
                    or not stat.S_ISDIR(parent.st_mode)
                    or any(o.st_uid != os.getuid() or o.st_mode & 0o077 for o in (info, parent))):
                raise LoomError("unsafe_socket")
            if action in ("run", "simulate"):
                document = fields.get("document")
                if not isinstance(document, dict):
                    raise LoomError("invalid_input", "document")
                # Ad hoc previews and original Python callers have no saved
                # revision. Compile once without execution to obtain their pin.
                pinned = "expect_plan" in fields
                if not pinned:
                    fields["expect_plan"] = self.validate(document).get("hash")
                pin = fields["expect_plan"]
                if not isinstance(pin, str) or not re.fullmatch("[0-9a-f]{64}", pin):
                    raise LoomError("invalid_input", "expect_plan")
                steps = document.get("steps")
                if action == "run" and isinstance(steps, list) and any(
                    isinstance(step, dict) and step.get("use") == "assistant.statuses@1.0.0"
                    for step in steps
                ):
                    if pinned:
                        if fields.get("connectors"):
                            checked = self._request("validate", document=document, expect_plan=pin,
                                                    connectors=fields["connectors"])
                            if checked.get("valid") is not True or checked.get("connectors") != fields["connectors"]:
                                raise LoomError("invalid_response")
                        else:
                            self.check_plan(document, pin)
                    fields["statuses"] = snapshot()
            request_id = secrets.token_hex(16)
            try:
                body = json.dumps(dict(fields, action=action, protocol=PROTOCOL, request_id=request_id),
                                  allow_nan=False, separators=(",", ":")).encode()
            except (ValueError, TypeError, RecursionError) as exc:
                raise LoomError("invalid_input") from exc
            if len(body) > MAX_BYTES:
                raise LoomError("limit")
            with httpx.Client(transport=httpx.HTTPTransport(uds=str(path)), timeout=12,
                              trust_env=False) as client:
                with client.stream("POST", "http://localhost/v2", content=body,
                                   headers={"Content-Type": "application/json"}) as response:
                    result = _reply(response, request_id)
        except (OSError, httpx.HTTPError) as exc:
            raise LoomError("host_unavailable") from exc
        if "expect_plan" in fields and result.get("hash") != fields["expect_plan"]:
            raise LoomError("version_drift")
        if action in ("run", "simulate") and result.get("mode") != action:
            raise LoomError("invalid_response")
        return result

    def check_plan(self, document: dict, expected: str, *, dependencies=None) -> None:
        """Check host compatibility and the saved pin without starting a run."""
        result = self.call("validate", document=document, expect_plan=expected,
                           **({"dependencies": dependencies} if dependencies else {}))
        if result.get("valid") is not True or result.get("inputs_checked") is not False:
            raise LoomError("incompatible")

    def catalog(self) -> dict:
        """Discover the current registry and the host's static effect ceilings."""
        return self.check_catalog(self.call("catalog"))

    @staticmethod
    def check_catalog(data: dict) -> dict:
        if (data.get("protocol") != 1 or data.get("schema_version") != 1
                or not isinstance(data.get("atoms"), list) or not isinstance(data.get("operators"), list)):
            raise LoomError("incompatible")
        return data

    def validate(self, document: dict, *, inputs: dict | None = None, dependencies=None) -> dict:
        """Compile without invoking sources, tools, models or the task queue."""
        if inputs is not None and not isinstance(inputs, dict):
            raise LoomError("invalid_input", "inputs", stage="inputs")
        fields = {} if inputs is None else {"input": inputs}
        if dependencies:
            fields["dependencies"] = dependencies
        result = self.call("validate", document=document, **fields)
        check_inputs = inputs is not None
        if result.get("valid") is not True or result.get("inputs_checked") is not check_inputs:
            raise LoomError("incompatible")
        return result


def readiness() -> str:
    if not enabled():
        return "disabled"
    if not socket_path().exists() and not (DEV / "bin/atomloom-host").exists():
        return "not_built"
    if not config.STATE.is_dir() or not os.access(config.STATE, os.W_OK):
        return "storage_unavailable"
    try:
        LocalEngine().catalog()
    except LoomError as exc:
        return exc.code
    return "ready"
