"""Exercise the installed SDK and real local CLI through in-process ASGI."""
import asyncio
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
from unittest.mock import AsyncMock, patch

from atomloom import AsyncEngine
from bridge import ASGI_PATH, BODY_LIMIT, FRAME_LIMIT, NATIVE_PATH, create_app

LOCK_PIN = "b2e27ea3bd63a3dd3b4d6acc1f7cb5087ecc8be0adfdf7c90bed5777ceb3d026"
PLAN_PIN = "b0a122fdc107dd21037ce9e86d63a5db2dd8509247f2f4913d930aa7719b3687"
SECRET = "synthetic-body-must-not-appear"
APP = {
    "schema": 2, "name": "asgi-locked-totals",
    "operations": {"local.total@1.0.0": {
        "schema": 1, "name": "synthetic-total", "inputs": {"entries": "records"},
        "steps": [{"id": "sum", "use": "records.sum@1.0.0",
                   "with": {"rows": {"ref": "inputs.entries"}, "key": {"value": "n"}}}],
        "outputs": {"total": {"ref": "steps.sum"}},
    }},
    "routes": [{"method": "POST", "path": NATIVE_PATH, "use": "local.total@1.0.0", "format": "json",
                "output": "total", "request_records": {
                    "entries": {"max_items": 2, "fields": {"tag": "string", "n": "int64"}},
                }}],
}


async def request(app, frames, *, method="POST", path=ASGI_PATH, raw_path=None, query=b"",
                  headers=((b"content-type", b"application/json"),)):
    events, reads = [], 0
    frames = iter(frames)

    async def receive():
        nonlocal reads
        reads += 1
        return next(frames)

    async def send(event):
        events.append(event)

    await asyncio.wait_for(app({"type": "http", "asgi": {"version": "3.0"}, "method": method,
                                "path": path, "raw_path": raw_path if raw_path is not None else path.encode(),
                                "query_string": query, "headers": headers}, receive, send), 6)
    if not events:
        return reads, None, None
    assert len(events) == 2 and events[0]["type"] == "http.response.start"
    assert events[1]["type"] == "http.response.body"
    assert (b"cache-control", b"no-store") in events[0]["headers"]
    assert SECRET.encode() not in events[1]["body"]
    return reads, events[0]["status"], json.loads(events[1]["body"])


def frame(body, more=False):
    return {"type": "http.request", "body": body, "more_body": more}


def encode(n, delta):
    return json.dumps({"entries": [{"n": n, "tag": SECRET}, {"n": delta, "tag": "delta"}]}).encode()


async def check(cli, directory):
    manifest, lock = (directory/"app.json", directory/"app.lock.json")
    manifest.write_text(json.dumps(APP, separators=(",", ":")), encoding="utf-8")
    p = subprocess.run([cli, "app-lock", manifest], capture_output=True, timeout=5, check=True)
    assert not p.stderr
    lock.write_bytes(p.stdout)
    raw_pin = sha256(p.stdout).hexdigest()
    plan = json.loads(p.stdout)["routes"][0]["plan_sha256"]
    # Approved pins for this exact checked-in synthetic fixture.
    assert raw_pin == LOCK_PIN and plan == PLAN_PIN
    config = dict(binary=cli, manifest=manifest, lock=lock, lock_sha256=LOCK_PIN, expect_plan=PLAN_PIN)
    app = create_app(**config)
    want = {"status": "admitted", "method": "POST", "path": NATIVE_PATH, "plan_sha256": plan}

    def files():
        return {p.name:(p.read_bytes(),p.stat().st_mtime_ns) for p in directory.iterdir()}

    before = files()
    original = AsyncEngine._local_command
    calls = []

    async def observe(self, args, **kwargs):
        assert args[0] == "app-check-request" and kwargs["strict_json"] is True
        assert args[2:4] == ["POST", NATIVE_PATH]
        calls.append(args[0])
        return await original(self, args, **kwargs)

    with patch.object(AsyncEngine, "_local_command", observe), patch.object(
        AsyncEngine, "app_invoke", new_callable=AsyncMock, side_effect=AssertionError("unexpected execution")
    ) as dispatch:
        raw = encode(9223372036854775807, 1)
        for kwargs, status in [
            ({"method":"GET"},405), ({"path":"/other"},404), ({"query":b"route=/unexpected"},404),
            ({"raw_path":b"/%63heck-request"},404), ({"headers":[]},415),
            ({"headers":[(b"content-type",b"application/json")]*2},415),
        ]:
            count, http, _ = await request(app, [], **kwargs)
            assert (count,http) == (0,status) and not calls
        invalid = (b'{"entries":[],"expected_plan":"other"}',b'{"entries":[],"entries":[]}',
                   b'{"entries":[{"n":true,"tag":"t"}]}',b'{"entries":[{"n":9223372036854775808,"tag":"t"}]}')
        for value in invalid:
            assert await request(app,[frame(value)]) == (1,400,{"error":"invalid_input"})
        assert await request(app,[frame(b"x"*(BODY_LIMIT+1))]) == (1,413,{"error":"limit"})
        assert await request(app,[frame(b"",True)]*FRAME_LIMIT) == (FRAME_LIMIT,413,{"error":"limit"})
        assert await request(app,[frame(b"{",True),{"type":"http.disconnect"}]) == (2,None,None) and not calls
        # A signed-boundary total overflows if executed. The endpoint only admits input.
        assert await request(app,[frame(raw[:10],True),frame(raw[10:])]) == (2,200,want)
        assert await request(app,[frame(encode(-9223372036854775808,-1))]) == (1,200,want)
        assert len(calls) == 2
        too_many=json.dumps({"entries":[{"n":1,"tag":SECRET}]*3}).encode()
        assert await request(app,[frame(too_many)]) == (1,422,{"error":"limit"})
        assert len(calls) == 3
        stale = create_app(**dict(config,expect_plan="0"*64))
        assert await request(stale,[frame(raw)]) == (1,503,{"error":"engine_unavailable"})
        assert len(calls) == 4
        dispatch.assert_not_called()
    assert files() == before

    # Independent CLI control, not an ASGI path or fallback.
    rejected = subprocess.run([cli,"app-invoke",manifest,"POST",NATIVE_PATH,"--lock",lock,
        "--lock-sha256",raw_pin,"--expect-plan",plan],input=raw,capture_output=True,timeout=5)
    assert rejected.returncode != 0 and not rejected.stdout
    assert json.loads(rejected.stderr)["code"] == "invalid_input" and SECRET.encode() not in rejected.stderr
    assert files() == before


if __name__ == "__main__":
    cli = Path(sys.argv[1]).resolve(strict=True)
    with TemporaryDirectory(prefix="asgi-synthetic-admission-") as d:
        asyncio.run(check(cli, Path(d)))
    print("In-process ASGI + installed SDK: fixed guarded admission only, no dispatch or state changes.")
