"""Opt-in ASGI acceptance test for the public AtomLoom stdio SDK.

No import of server.main or state, no socket, no live routes. Set PYTHONPATH
to the public SDK directory and ATOMLOOM_STDIO_TEST_BINARY to a freshly built
trusted atomloom CLI. Ordinary assistant tests skip this module's cases.
"""

import asyncio
import os
import sys
from pathlib import Path
from typing import Literal

import httpx
import pytest
from fastapi import FastAPI, HTTPException


_BINARY = os.environ.get("ATOMLOOM_STDIO_TEST_BINARY")
pytestmark = pytest.mark.skipif(not _BINARY, reason="requires explicit AtomLoom stdio test binary")

_FORMULA = {
    "schema": 1,
    "name": "preview_snapshot",
    "inputs": {"rows": "records", "status": "string"},
    "steps": [
        {
            "id": "filter",
            "use": "records.where_equal@1.0.0",
            "with": {
                "rows": {"ref": "inputs.rows"},
                "field": {"value": "status"},
                "equals": {"ref": "inputs.status"},
            },
        },
        {"id": "count", "use": "records.count@1.0.0", "with": {"rows": {"ref": "steps.filter"}}},
    ],
    "outputs": {"total": {"ref": "steps.count"}},
}
_ROWS = (("synthetic-a", "open"), ("synthetic-b", "done"), ("synthetic-c", "open"))


def _test_app(engine, snapshot):
    from atomloom import EngineError

    app = FastAPI(openapi_url=None, docs_url=None, redoc_url=None)

    @app.get("/preview")
    async def preview(status: Literal["open", "done", "paused"]):
        try:
            outputs = await engine.run(_FORMULA, {"rows": snapshot(), "status": status})
        except EngineError as exc:
            if exc.code == "invalid_input":
                raise HTTPException(422, detail="snapshot_rejected") from None
            if exc.code == "deadline":
                raise HTTPException(504, detail="engine_timeout") from None
            if exc.code == "queue_deadline":
                raise HTTPException(503, detail="engine_busy") from None
            raise HTTPException(502, detail="engine_failed") from None
        total = outputs.get("total")
        if type(total) is not int or total < 0:
            raise HTTPException(502, detail="engine_failed")
        return {"total": total}

    return app


def _snapshot():
    return [{"id": key, "status": status} for key, status in _ROWS]


def _client(app):
    return httpx.AsyncClient(transport=httpx.ASGITransport(app=app), base_url="http://test")


def _fake(tmp_path, script):
    binary = tmp_path / "fake-atomloom"
    binary.write_text("#!" + sys.executable + "\n" + script, encoding="utf-8")
    binary.chmod(0o700)
    return binary


def test_real_go_stdio_across_parallel_fastapi_reads():
    from atomloom import AsyncEngine

    async def check():
        engine = AsyncEngine(Path(_BINARY), parallelism=2, timeout=5)
        assert "run" in (await engine.capabilities())["operations"]
        async with _client(_test_app(engine, _snapshot)) as c:
            statuses = ["open", "done", "paused", "open", "paused", "done", "open", "done"]
            expected = [2, 1, 0, 2, 0, 1, 2, 1]
            responses = await asyncio.gather(*(c.get("/preview", params={"status": s}) for s in statuses))
            assert [(r.status_code, r.json()) for r in responses] == [(200, {"total": n}) for n in expected]
            assert (await c.post("/preview", json={"formula": {}})).status_code == 405
            assert (await c.get("/preview?status=unknown")).status_code == 422
            assert _snapshot() == [{"id": k, "status": s} for k, s in _ROWS]

    asyncio.run(check())


def test_real_go_validation_failure_is_sanitized():
    from atomloom import AsyncEngine

    async def check():
        private_value = "synthetic-not-for-response"
        async with _client(_test_app(AsyncEngine(Path(_BINARY)), lambda: private_value)) as c:
            r = await c.get("/preview?status=open")
            assert (r.status_code, r.json()) == (422, {"detail": "snapshot_rejected"})
            assert private_value not in r.text

    asyncio.run(check())


@pytest.mark.parametrize(
    "script, timeout, status, detail",
    [
        ("import sys\nsys.stdin.buffer.read()\nprint('synthetic private diagnostic')\n", 2, 502, "engine_failed"),
        ("import sys,time\nsys.stdin.buffer.read()\ntime.sleep(30)\n", 0.5, 504, "engine_timeout"),
        (
            "import sys,json\nr=json.load(sys.stdin)\nprint(json.dumps(dict(protocol=1,request_id=r['request_id'],"
            "state='completed',outputs={'total':True})))\n",
            2,
            502,
            "engine_failed",
        ),
    ],
)
def test_engine_transport_failures_are_bounded_and_sanitized(tmp_path, script, timeout, status, detail):
    from atomloom import AsyncEngine

    async def check():
        app = _test_app(AsyncEngine(_fake(tmp_path, script), timeout=timeout), _snapshot)
        async with _client(app) as c:
            r = await c.get("/preview?status=open")
            assert (r.status_code, r.json()) == (status, {"detail": detail})

    asyncio.run(check())


def test_fastapi_queue_backpressure(tmp_path):
    from atomloom import AsyncEngine

    async def check():
        engine = AsyncEngine(
            _fake(tmp_path, "import sys,time\nsys.stdin.buffer.read()\ntime.sleep(30)\n"),
            timeout=0.5,
            parallelism=1,
            queue_timeout=0.1,
        )
        async with _client(_test_app(engine, _snapshot)) as c:
            responses = await asyncio.gather(*(c.get("/preview?status=open") for _ in range(3)))
            assert sorted(r.status_code for r in responses) == [503, 503, 504]

    asyncio.run(check())

