import json
import sys
import time
from concurrent.futures import ThreadPoolExecutor
from io import StringIO
from queue import Queue
from types import SimpleNamespace

import pytest
from fastapi.testclient import TestClient

from server import config, main, mcp

STUB = """\
import json, os, sys, time
from pathlib import Path
log = Path(sys.argv[1])
failures = int(sys.argv[2])
starts = log.with_suffix('.starts')
attempt = int(starts.read_text()) + 1 if starts.exists() else 1
starts.write_text(str(attempt))
for line in sys.stdin:
    req = json.loads(line)
    with log.open('a') as f:
        f.write(json.dumps(req) + '\\n')
    method = req['method']
    if method == 'notifications/initialized':
        continue
    if method == 'initialize':
        if attempt <= failures:
            time.sleep(30)
        result = {'protocolVersion': '2024-11-05', 'capabilities': {}}
    elif method == 'tools/list':
        result = {'tools': [{'name': 'echo'}]}
    else:
        args = req['params']['arguments']
        if args.get('action') == 'exit':
            os._exit(3)
        if args.get('action') == 'hang':
            time.sleep(30)
        if args.get('action') == 'rpc_error':
            print(json.dumps({'jsonrpc': '2.0', 'id': req['id'],
                              'error': {'code': -1, 'message': 'tool rejected'}}), flush=True)
            continue
        time.sleep(0.01)
        result = {'content': [{'type': 'text', 'text': str(os.getpid()) + ':' + args.get('text', '')}],
                  'isError': args.get('action') == 'tool_error'}
    print(json.dumps({'jsonrpc': '2.0', 'id': req['id'], 'result': result}), flush=True)
"""


@pytest.fixture()
def stdio(tmp_path, monkeypatch):
    mcp.close_sessions()
    with mcp._metrics_lock:
        mcp._init_timeouts.clear()
    stub = tmp_path / "stdio.py"
    stub.write_text(STUB)
    log = tmp_path / "rpc.jsonl"
    cfg = {
        "transport": "stdio",
        "command": sys.executable,
        "args": [str(stub), str(log), "0"],
        "env": {},
    }
    servers = {"stub": cfg}
    monkeypatch.setattr(mcp, "load_servers", lambda: servers)
    yield SimpleNamespace(
        cfg=cfg,
        servers=servers,
        log=log,
        events=lambda: [json.loads(s) for s in log.read_text().splitlines()],
    )
    mcp.close_sessions()
    with mcp._metrics_lock:
        mcp._init_timeouts.clear()


def test_list_and_calls_share_one_handshake(stdio):
    assert mcp.list_tools("stub") == [{"name": "echo"}]
    first = mcp.call("stub", "echo", {"text": "one"})
    second = mcp.call("stub", "echo", {"text": "two"})
    assert first["text"].split(":")[0] == second["text"].split(":")[0]
    events = stdio.events()
    assert [r["method"] for r in events] == [
        "initialize",
        "notifications/initialized",
        "tools/list",
        "tools/call",
        "tools/call",
    ]
    ids = [r["id"] for r in events if "id" in r]
    assert len(ids) == len(set(ids))


def test_concurrent_calls_receive_their_own_response(stdio):
    with ThreadPoolExecutor(max_workers=8) as pool:
        results = list(pool.map(lambda n: mcp.call("stub", "echo", {"text": str(n)}), range(16)))
    assert [r["text"].split(":")[1] for r in results] == [str(n) for n in range(16)]
    assert len({r["text"].split(":")[0] for r in results}) == 1
    assert sum(r["method"] == "initialize" for r in stdio.events()) == 1


def test_dead_process_recreated_on_next_call(stdio):
    mcp.list_tools("stub")
    old = mcp._sessions["stub"].proc
    old.kill()
    old.wait()
    assert mcp.call("stub", "echo", {"text": "new"})["text"].endswith(":new")
    assert mcp._sessions["stub"].proc.pid != old.pid
    assert sum(r["method"] == "initialize" for r in stdio.events()) == 2


@pytest.mark.parametrize(
    "action,error", [("exit", mcp.MCPTransportError), ("hang", mcp.MCPTimeoutError)]
)
def test_failed_tool_is_not_replayed(stdio, action, error):
    with pytest.raises(error):
        mcp.call("stub", "echo", {"action": action}, timeout_s=0.1)
    assert mcp._sessions["stub"].proc is None
    assert sum(r["method"] == "tools/call" for r in stdio.events()) == 1
    assert mcp.stats()["init_timeouts_last_hour"] == 0
    assert mcp.call("stub", "echo", {"text": "recovered"})["text"].endswith(":recovered")


def test_init_timeout_backoff_and_recovery(stdio, monkeypatch):
    stdio.cfg["args"][-1] = "2"
    monkeypatch.setattr(config, "BRIDGE_MCP_INIT_TIMEOUT_S", 0.15)
    monkeypatch.setattr(config, "BRIDGE_MCP_RETRY_BACKOFF_S", 2)
    monkeypatch.setattr(config, "BRIDGE_MCP_RETRY_MAX_BACKOFF_S", 3)
    clock = [time.monotonic()]
    monkeypatch.setattr(mcp, "time", SimpleNamespace(monotonic=lambda: clock[0]))
    for delay in (2, 3):
        with pytest.raises(mcp.MCPTimeoutError):
            mcp.list_tools("stub")
        session = mcp._sessions["stub"]
        assert session.retry_at - clock[0] == delay
        count = len(stdio.events())
        with pytest.raises(mcp.MCPError, match="backoff"):
            mcp.list_tools("stub")
        assert len(stdio.events()) == count
        clock[0] += delay
    assert mcp.stats()["init_timeouts_last_hour"] == 2
    assert mcp.list_tools("stub") == [{"name": "echo"}]
    assert session.failures == 0
    assert session.retry_at == 0
    assert stdio.log.with_suffix(".starts").read_text() == "3"


def test_configuration_change_replaces_process(stdio):
    mcp.list_tools("stub")
    old = mcp._sessions["stub"].proc
    stdio.servers["stub"] = {**stdio.cfg, "env": {"MCP_TEST_CONFIG": "changed"}}
    mcp.list_tools("stub")
    assert old.poll() is not None
    assert mcp._sessions["stub"].proc.pid != old.pid


def test_servers_have_independent_sessions(stdio):
    stdio.servers["second"] = {**stdio.cfg, "args": [*stdio.cfg["args"]]}
    mcp.list_tools("stub")
    mcp.list_tools("second")
    assert mcp._sessions["stub"].proc.pid != mcp._sessions["second"].proc.pid
    assert mcp._sessions["stub"].lock is not mcp._sessions["second"].lock


def test_protocol_and_tool_errors_keep_healthy_session(stdio):
    mcp.list_tools("stub")
    proc = mcp._sessions["stub"].proc
    with pytest.raises(mcp.MCPError, match="tool rejected"):
        mcp.call("stub", "echo", {"action": "rpc_error"})
    assert mcp.call("stub", "echo", {"action": "tool_error"})["ok"] is False
    mcp.list_tools("stub")
    assert mcp._sessions["stub"].proc is proc


def test_shutdown_reaps_process_and_closes_pipes(stdio):
    mcp.list_tools("stub")
    proc = mcp._sessions["stub"].proc
    mcp.close_sessions()
    assert proc.poll() is not None
    assert proc.stdin.closed and proc.stdout.closed
    assert not mcp._sessions
    mcp.close_sessions()


def test_idle_notifications_do_not_accumulate():
    response = {"jsonrpc": "2.0", "id": "expected", "result": {"tools": []}}
    notification = {"jsonrpc": "2.0", "method": "notifications/message", "params": {}}
    lines = [json.dumps(notification)] * 1000 + ["[]", "log noise", json.dumps(response)]
    queue = Queue()
    errors = []
    mcp._pump(StringIO("\n".join(lines)), queue, errors)
    assert queue.qsize() == 2
    assert queue.get_nowait() == response
    assert queue.get_nowait() is None
    assert errors == ["log noise"]


def test_health_reports_sliding_hour(stdio, monkeypatch):
    clock = [10000.0]
    monkeypatch.setattr(mcp, "time", SimpleNamespace(monotonic=lambda: clock[0]))
    mcp._record_init_timeout()
    clock[0] += 3599
    mcp._record_init_timeout()
    monkeypatch.setattr(config, "_SANDBOXED", True)
    with TestClient(main.app) as client:
        assert client.get("/api/health").json()["mcp"]["init_timeouts_last_hour"] == 2
        clock[0] += 1
        assert client.get("/api/health").json()["mcp"]["init_timeouts_last_hour"] == 1
        clock[0] += 3600
        assert client.get("/api/health").json()["mcp"]["init_timeouts_last_hour"] == 0
