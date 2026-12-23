"""Bounded POSIX collection of an owned local CLI reply."""
from __future__ import annotations

import os
import selectors
import signal
import subprocess
import time
from threading import Event
from typing import BinaryIO

from . import EngineError, _decode_strict_json

_MAX_STDERR = 8 << 10
# Give the stock native service and its stock child a bounded cancellation
# window before terminating their isolated owned group.
_OWNED_GROUP_GRACE = 1.25
_OWNED_CANCEL_POLL = 0.05
_NATIVE_ERRORS = frozenset({
    "invalid_input", "invalid_version", "source_unavailable", "limit", "conflict",
    "policy_denied", "canceled", "failed", "temporary", "deadline",
})


def require_owned_service_host() -> None:
    # SIG_IGN can auto-reap children before Popen.wait() and invalidate the
    # PID reservation used by isolated group cleanup. A custom handler may
    # also reap outside Popen. This opt-in transport must fail closed.
    if os.name != "posix" or signal.getsignal(signal.SIGCHLD) != signal.SIG_DFL:
        raise EngineError("policy_denied")


def read_process(
    binary: str, args: list[str], timeout: float, *, stdout_limit: int,
    source: BinaryIO | None = None, stdin_bytes: bytes | None = None,
    owned_service: bool = False, cancel_event: Event | None = None,
) -> bytes:
    if owned_service:
        require_owned_service_host()
    if cancel_event is not None and not owned_service:
        raise EngineError("invalid_input")
    if cancel_event is not None and cancel_event.is_set():
        raise EngineError("canceled")
    if stdin_bytes is not None:
        if source is not None or type(stdin_bytes) is not bytes:
            raise EngineError("invalid_input")
        if os.name != "posix":
            raise EngineError("policy_denied")
    deadline = time.monotonic() + timeout

    def remaining() -> float:
        if cancel_event is not None and cancel_event.is_set():
            raise EngineError("canceled")
        left = deadline - time.monotonic()
        if left <= 0:
            raise EngineError("deadline")
        return left

    input_pipe = subprocess.PIPE if stdin_bytes is not None else subprocess.DEVNULL if source is None else source
    try:
        process = subprocess.Popen(
            [binary, *args], stdin=input_pipe, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
            **({"start_new_session": True} if owned_service else {}),
        )
    except OSError:
        raise EngineError("engine_unavailable") from None
    with process:
        try:
            stdout, stderr = bytearray(), bytearray()
            assert process.stdout is not None and process.stderr is not None
            with selectors.DefaultSelector() as selector:
                selector.register(process.stdout, selectors.EVENT_READ, (stdout, stdout_limit))
                selector.register(process.stderr, selectors.EVENT_READ, (stderr, _MAX_STDERR))
                body = memoryview(stdin_bytes) if stdin_bytes is not None else memoryview(b"")
                input_incomplete = False
                if process.stdin is not None:
                    if body:
                        os.set_blocking(process.stdin.fileno(), False)
                        selector.register(process.stdin, selectors.EVENT_WRITE)
                    else:
                        process.stdin.close()
                while selector.get_map():
                    left = remaining()
                    events = selector.select(min(left, _OWNED_CANCEL_POLL) if cancel_event is not None else left)
                    for key, mask in events:
                        if mask == selectors.EVENT_WRITE:
                            try:
                                body = body[os.write(key.fd, body[:8192]):]
                            except BlockingIOError:
                                continue
                            except BrokenPipeError:
                                # Native may refuse pins before consuming stdin.
                                input_incomplete = True
                                body = body[len(body):]
                            if not body:
                                selector.unregister(key.fileobj)
                                key.fileobj.close()
                            continue
                        buffer, limit = key.data
                        chunk = os.read(key.fd, min(8192, limit - len(buffer) + 1))
                        if not chunk:
                            selector.unregister(key.fileobj)
                            continue
                        if len(buffer) + len(chunk) > limit:
                            raise EngineError("output_limit")
                        buffer.extend(chunk)
            if cancel_event is None:
                code = process.wait(timeout=remaining())
            else:
                # No stdout/stderr descriptors remain, but a caller can
                # still cancel before the direct process has exited.
                while True:
                    try:
                        code = process.wait(timeout=min(remaining(), _OWNED_CANCEL_POLL))
                        break
                    except subprocess.TimeoutExpired:
                        continue
            if code:
                if owned_service and stdout:
                    raise EngineError("invalid_engine_response")
                try:
                    error = _decode_strict_json(bytes(stderr))
                except (ValueError, UnicodeError, RecursionError):
                    error = None
                code = error.get("code") if type(error) is dict else None
                raise EngineError(code if type(code) is str and code in _NATIVE_ERRORS else "engine_failed")
            if stderr or input_incomplete:
                raise EngineError("invalid_engine_response")
            return bytes(stdout)
        except subprocess.TimeoutExpired:
            raise EngineError("deadline") from None
        except OSError:
            raise EngineError("transport_failed") from None
        finally:
            # No worker or helper thread is started. Popen's context reaps this
            # owned child after cleanup, including on timeout or interruption.
            if owned_service:
                # Crucially do not poll()/wait() first: keep the original
                # direct session leader PID unreaped until group cleanup.
                # Once wait() has reaped it (normal reply), never signal that
                # group again. The trusted native service waits its own child.
                if process.returncode is None:
                    try:
                        _stop_owned_group(process.pid)
                    finally:
                        # Explicitly reap even if interrupted while allowing
                        # the TERM grace window; no group signaling after wait.
                        while process.returncode is None:
                            try:
                                process.wait()
                            except KeyboardInterrupt:
                                continue
            elif process.poll() is None:
                try:
                    process.kill()
                except ProcessLookupError:
                    pass


def _stop_owned_group(pid: int) -> None:
    # The caller started exactly this Popen child in a new session and has
    # not reaped it. Its PID is the isolated group ID; no unrelated group is
    # targeted. Stock native invoke inherits the group.
    try:
        os.killpg(pid, signal.SIGTERM)
    except ProcessLookupError:
        return
    try:
        time.sleep(_OWNED_GROUP_GRACE)
    finally:
        try:
            os.killpg(pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
