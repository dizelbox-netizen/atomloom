"""Exercise a read-only in-process ASGI view of a recovered native checkpoint."""
import asyncio
from dataclasses import dataclass, replace
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import sysconfig
import tempfile
from unittest.mock import AsyncMock, patch

import atomloom
from atomloom import AsyncEngine, EngineError

ID = "sqlite-index-audit"
PLAN = "ff94576aa44ad83fbef7be86582b9cc8501ce2acfff1fadf087027c00c21c66d"
WORKSPACE = "4a59f3ee7e3162635a05f89d2e79679b1ad6e12bb827471363d8fd9ce8c9d7f4"
WRONG = "0" * 64


@dataclass(frozen=True)
class Binding:
    store: Path
    task: str
    plan: str = PLAN
    revision: int = 4


def report_app(binary, binding):
    """The host owns this fixed binding. Request data never selects resources."""
    engine = AsyncEngine(binary, timeout=10)

    async def app(scope, receive, send):
        status, body = 404, {"state": "unavailable"}
        if (scope["type"] == "http" and scope["path"] == "/report"
                and scope["method"] == "GET" and not scope["query_string"]):
            request = await receive()
            if request == {"type": "http.request", "body": b"", "more_body": False}:
                pins = {"expect_plan": binding.plan, "expect_task": binding.task}
                try:
                    current = await engine.checkpoint_task_status(binding.store, ID, **pins)
                    if not current.done and current.revision < binding.revision:
                        status, body = 202, {"state": "awaiting"}
                    elif current.done and current.revision == binding.revision:
                        result = await engine.checkpoint_task_result(
                            binding.store, ID, expect_revision=binding.revision, **pins,
                        )
                        rows = result.result.get("changes")
                        if type(rows) is list:
                            status, body = 200, {"state": "succeeded", "changes": len(rows)}
                except EngineError:
                    status, body = 404, {"state": "unavailable"}
        await send({"type": "http.response.start", "status": status,
                    "headers": [(b"content-type", b"application/json"), (b"cache-control", b"no-store")]})
        await send({"type": "http.response.body",
                    "body": json.dumps(body, separators=(",", ":")).encode("ascii")})

    return app


async def request(app, method="GET", path="/report", query=b"", body=b""):
    sent = []

    async def receive():
        return {"type": "http.request", "body": body, "more_body": False}

    async def send(message):
        sent.append(message)

    await app({"type": "http", "method": method, "path": path, "query_string": query}, receive, send)
    start, response = sent
    assert start["type"] == "http.response.start" and response["type"] == "http.response.body"
    assert (b"cache-control", b"no-store") in start["headers"]
    return start["status"], response["body"]


async def reader(binary, binding, phase):
    app = report_app(binary, binding)
    unavailable = (404, b'{"state":"unavailable"}')
    if phase == "pending":
        assert await request(app) == (202, b'{"state":"awaiting"}')
    else:
        for _ in range(2):
            assert await request(app) == (200, b'{"state":"succeeded","changes":2}')

    for changes in ({"task": WRONG}, {"plan": WRONG}, {"revision": 1},
                    {"store": binding.store.parent / "missing"}):
        assert await request(report_app(binary, replace(binding, **changes))) == unavailable
    with patch.object(AsyncEngine, "checkpoint_task_status", new_callable=AsyncMock) as status, \
            patch.object(AsyncEngine, "checkpoint_task_result", new_callable=AsyncMock) as result:
        for change in ({"method": "POST"}, {"path": "/other"}, {"query": b"task=other"},
                       {"body": b'{"revision":4}'}):
            assert await request(app, **change) == unavailable
        status.assert_not_called()
        result.assert_not_called()


def witness(binary, example, root):
    ws = (example / "AtomLoom-Saved-SQLite-Index-Audit-Workspace.json").read_bytes()
    assert hashlib.sha256(ws).hexdigest() == WORKSPACE
    source = json.loads(ws)
    flow, data = root / "reviewed.loom", root / "input.json"
    flow.write_bytes(source["formula"].encode("utf-8"))
    data.write_bytes(source["inputs"].encode("utf-8"))
    store, nonce = root / "store", root / "nonce"
    nonce.write_bytes(os.urandom(32).hex().encode("ascii"))

    def cli(*args, discard=False):
        reply = subprocess.run([binary, *args], cwd=root, stdin=subprocess.DEVNULL,
                               stdout=subprocess.DEVNULL if discard else subprocess.PIPE,
                               stderr=subprocess.PIPE, timeout=12, check=False)
        assert reply.returncode == 0 and not reply.stderr, args[0]
        return None if discard else json.loads(reply.stdout)

    admission = [flow, "--id", ID, "--expect-plan", PLAN, "--input", data, "--nonce-file", nonce,
                 "--steps", "24", "--bytes", "65536", "--retries", "1",
                 "--timeout-ms", "2000", "--workers", "1"]
    review = cli("checkpoint-task-review", *admission)
    assert (review["revision"], review["total"]) == (0, 3) and not store.exists()
    task = review["task_sha256"]
    identity = ["--store", store, "--id", ID, "--expect-plan", PLAN, "--expect-task", task]
    assert cli("checkpoint-task-start", *admission, "--store", store, "--expect-task", task)["revision"] == 1
    cli("checkpoint-task-advance", flow, *identity, "--revision", "1", discard=True)
    pending = cli("checkpoint-task-status", *identity)
    assert (pending["revision"], pending["completed"], pending["done"]) == (2, 1, False)

    def snapshot():
        return {path.name: (path.read_bytes(), path.stat().st_mtime_ns) for path in store.iterdir()}

    def isolated_reader(phase):
        before = snapshot()
        subprocess.run(
            [sys.executable, "-IB", Path(__file__).resolve(), "--reader", binary, store, task, phase],
            cwd=root, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL,
            timeout=25, check=True,
        )
        assert snapshot() == before and not (root / "missing").exists()

    isolated_reader("pending")
    assert cli("checkpoint-task-advance", flow, *identity, "--revision", "2")["revision"] == 3
    assert cli("checkpoint-task-advance", flow, *identity, "--revision", "3")["revision"] == 4
    result = cli("checkpoint-task-result", *identity, "--revision", "4")["result"]
    golden = json.loads((example / "expected.json").read_bytes())
    assert result == golden
    assert [(row["before"], row["after"], row["delta"]) for row in golden["changes"]] == [
        (1, 0, -1), (0, 1, 1),
    ]
    isolated_reader("complete")


def main():
    package = Path(atomloom.__file__).resolve()
    if not any(package.is_relative_to(Path(sysconfig.get_path(kind)).resolve())
               for kind in ("purelib", "platlib")):
        raise SystemExit("Use an installed AtomLoom SDK.")
    if len(sys.argv) == 6 and sys.argv[1] == "--reader":
        _, _, binary, store, task, phase = sys.argv
        assert phase in {"pending", "complete"}
        asyncio.run(reader(Path(binary), Binding(Path(store), task), phase))
        return
    if len(sys.argv) != 3:
        raise SystemExit("usage: check.py TRUSTED_ATOMLOOM SQLITE_EXAMPLE_DIR")
    binary, example = (Path(arg).resolve(strict=True) for arg in sys.argv[1:])
    with tempfile.TemporaryDirectory(prefix="atomloom-asgi-checkpoint-") as tmp:
        witness(binary, example, Path(tmp))
    print("ASGI checkpoint: awaiting at revision 2; after operator resume, exact change count 2.")


if __name__ == "__main__":
    main()
