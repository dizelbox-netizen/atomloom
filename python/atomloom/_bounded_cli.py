"""Bounded POSIX collection of an owned local CLI reply."""
from __future__ import annotations

import os
import selectors
import subprocess
import time
from typing import BinaryIO

from . import EngineError, _decode_strict_json

_MAX_STDERR = 8 << 10
_NATIVE_ERRORS = frozenset({
    "invalid_input", "invalid_version", "source_unavailable", "limit", "conflict",
    "policy_denied", "canceled", "failed", "temporary", "deadline",
})


def read_process(
    binary: str, args: list[str], timeout: float, *, stdout_limit: int,
    source: BinaryIO | None = None, stdin_bytes: bytes | None = None,
) -> bytes:
    if stdin_bytes is not None:
        if source is not None or type(stdin_bytes) is not bytes:
            raise EngineError("invalid_input")
        if os.name != "posix":
            raise EngineError("policy_denied")
    deadline = time.monotonic() + timeout

    def remaining() -> float:
        left = deadline - time.monotonic()
        if left <= 0:
            raise EngineError("deadline")
        return left

    input_pipe = subprocess.PIPE if stdin_bytes is not None else subprocess.DEVNULL if source is None else source
    try:
        process = subprocess.Popen(
            [binary, *args], stdin=input_pipe, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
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
                    events = selector.select(remaining())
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
            if process.wait(timeout=remaining()):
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
            if process.poll() is None:
                try:
                    process.kill()
                except ProcessLookupError:
                    pass
