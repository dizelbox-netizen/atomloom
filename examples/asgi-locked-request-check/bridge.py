"""In-process ASGI example: one fixed locked-route admission, no served API."""
from dataclasses import asdict
import json
from pathlib import Path

from atomloom import AsyncEngine, EngineError

BODY_LIMIT = 4096
FRAME_LIMIT = 64
ASGI_PATH = "/check-request"
NATIVE_PATH = "/api/totals"


def _unique(pairs):
    out = {}
    for name, value in pairs:
        if name in out:
            raise ValueError("duplicate field")
        out[name] = value
    return out


def _reject_number(_):
    raise ValueError("not an int64")


def _request(raw):
    row = json.loads(raw.decode("utf-8"), object_pairs_hook=_unique,
                     parse_float=_reject_number, parse_constant=_reject_number)
    if type(row) is not dict or row.keys() != {"entries"} or type(row["entries"]) is not list:
        raise ValueError("wrong body")
    for entry in row["entries"]:
        if (type(entry) is not dict or entry.keys() != {"tag", "n"} or type(entry["tag"]) is not str
                or type(entry["n"]) is not int or not -(1 << 63) <= entry["n"] < (1 << 63)):
            raise ValueError("wrong row")
    return row


async def _reply(send, status, body):
    await send({"type": "http.response.start", "status": status,
                "headers": [(b"content-type", b"application/json"), (b"cache-control", b"no-store")]})
    await send({"type": "http.response.body", "body": json.dumps(body, separators=(",", ":")).encode("utf-8")})


def create_app(*, binary, manifest, lock, lock_sha256, expect_plan):
    """All configuration comes from this trusted in-process host, not requests."""
    engine = AsyncEngine(Path(binary).absolute(), parallelism=1, timeout=3, queue_timeout=1)
    manifest, lock = Path(manifest).absolute(), Path(lock).absolute()

    async def app(scope, receive, send):
        if scope.get("type") != "http":
            raise RuntimeError("HTTP scope required")
        if (scope.get("path") != ASGI_PATH or scope.get("raw_path") != ASGI_PATH.encode()
                or scope.get("query_string", b"") != b""):
            return await _reply(send, 404, {"error": "not_found"})
        if scope.get("method") != "POST":
            return await _reply(send, 405, {"error": "method_not_allowed"})
        types = [value for name, value in scope.get("headers", ()) if name.lower() == b"content-type"]
        if types != [b"application/json"]:
            return await _reply(send, 415, {"error": "invalid_media_type"})
        body = bytearray()
        for _ in range(FRAME_LIMIT):
            frame = await receive()
            if frame.get("type") == "http.disconnect":
                return
            if (frame.get("type") != "http.request" or type(frame.get("body", b"")) is not bytes
                    or type(frame.get("more_body", False)) is not bool):
                return await _reply(send, 400, {"error": "invalid_input"})
            part = frame.get("body", b"")
            if len(part) > BODY_LIMIT - len(body):
                return await _reply(send, 413, {"error": "limit"})
            body.extend(part)
            if not frame.get("more_body", False):
                break
        else:
            return await _reply(send, 413, {"error": "limit"})

        try:
            value = _request(body)
        except (ValueError, UnicodeError, RecursionError):
            value = None
        if value is None:
            return await _reply(send, 400, {"error": "invalid_input"})

        try:
            result = await engine.app_check_request(
                manifest, "POST", NATIVE_PATH, value, lock=lock, lock_sha256=lock_sha256, expect_plan=expect_plan,
            )
        except EngineError as exc:
            if exc.code in {"invalid_input", "limit"}:
                return await _reply(send, 422, {"error": exc.code})
            return await _reply(send, 503, {"error": "engine_unavailable"})
        return await _reply(send, 200, asdict(result))

    return app
