import json
import sys

import pytest
from fastapi.testclient import TestClient

from server import config, main, mcp

STUB = """\
import json, sys
for line in sys.stdin:
    line = line.strip()
    if not line:
        continue
    req = json.loads(line)
    m = req.get("method")
    if m == "initialize":
        out = {"jsonrpc": "2.0", "id": req["id"], "result": {
            "protocolVersion": "2024-11-05", "capabilities": {"tools": {}},
            "serverInfo": {"name": "stub", "version": "0"}}}
    elif m == "tools/list":
        out = {"jsonrpc": "2.0", "id": req["id"], "result": {"tools": [
            {"name": "echo", "description": "эхо",
             "inputSchema": {"type": "object",
                             "properties": {"text": {"type": "string"}}}}]}}
    elif m == "tools/call":
        name = req.get("params", {}).get("name", "")
        if name != "echo":  # как настоящий сервер: неизвестное имя — JSON-RPC error
            out = {"jsonrpc": "2.0", "id": req["id"],
                   "error": {"code": -32602,
                             "message": 'MCP tools/call: unknown tool "%s"' % name}}
        else:
            text = (req.get("params", {}).get("arguments") or {}).get("text", "")
            out = {"jsonrpc": "2.0", "id": req["id"], "result": {
                "content": [{"type": "text", "text": "ECHO:" + text}],
                "isError": False}}
    else:
        continue
    sys.stdout.write(json.dumps(out) + "\\n")
    sys.stdout.flush()
"""


@pytest.fixture()
def mcp_config(tmp_path, monkeypatch):
    mcp.close_sessions()
    stub = tmp_path / "stub_mcp.py"
    stub.write_text(STUB, encoding="utf-8")
    cfg = tmp_path / ".mcp.json"
    cfg.write_text(json.dumps({"mcpServers": {
        "stub": {"command": sys.executable, "args": [str(stub)]}}}),
        encoding="utf-8")
    monkeypatch.setattr(config, "MCP_CONFIG", cfg)
    yield cfg
    mcp.close_sessions()


def test_load_servers(mcp_config):
    servers = mcp.load_servers()
    assert "stub" in servers
    assert servers["stub"]["transport"] == "stdio"


def test_list_tools_stdio(mcp_config):
    tools = mcp.list_tools("stub", timeout_s=15)
    assert [t["name"] for t in tools] == ["echo"]


def test_call_stdio(mcp_config):
    res = mcp.call("stub", "echo", {"text": "привет"}, timeout_s=15)
    assert res["ok"] is True
    assert res["text"] == "ECHO:привет"


def test_session_init_failure_kills_process(mcp_config, monkeypatch):
    """assistant-014 (аудит 12.11): при init-failure stdio-процесс обязан
    получить kill/wait в области создания — иначе утечка (proc не возвращён
    вызывающему, его finally не сработает). Мок _rpc кидает после старта
    процесса; после MCPError потомок обязан быть завершён (poll is not None)."""
    from server import mcp as m

    created = []
    orig_popen = m.subprocess.Popen

    def popen_track(*a, **kw):
        proc = orig_popen(*a, **kw)
        created.append(proc)
        return proc

    monkeypatch.setattr(m.subprocess, "Popen", popen_track)

    def boom(*a, **kw):
        raise m.MCPError("initialize timeout")

    monkeypatch.setattr(m, "_rpc", boom)
    with pytest.raises(m.MCPError):
        m.call("stub", "echo", {}, timeout_s=15)
    assert len(created) == 1
    assert created[0].poll() is not None  # kill/wait в _session отработали


def test_unknown_server_raises(mcp_config):
    with pytest.raises(mcp.MCPError):
        mcp.call("nope", "echo", {}, timeout_s=5)


def test_bridge_mcp_endpoints(mcp_config, tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    for d in (config.TASKS, config.META, config.RUNTIME, config.LEASES):
        d.mkdir(parents=True)
    with TestClient(main.app) as c:
        r = c.get("/api/bridge/mcp/servers")
        assert r.status_code == 200
        assert r.json()["servers"]["stub"]["transport"] == "stdio"

        r = c.get("/api/bridge/mcp/tools?server=stub&timeout_s=15")
        assert r.status_code == 200
        assert r.json()["tools"][0]["name"] == "echo"

        r = c.post("/api/bridge/mcp", json={
            "server": "stub", "tool": "echo",
            "arguments": {"text": "桥"}, "timeout_s": 15})
        assert r.status_code == 200
        assert r.json()["text"] == "ECHO:桥"

        r = c.post("/api/bridge/mcp", json={
            "server": "nope", "tool": "x", "arguments": {}})
        assert r.status_code == 502


def test_bridge_mcp_unknown_tool_hints_names(mcp_config, tmp_path, monkeypatch):
    """23.11: 502 «unknown tool» содержит подсказку с реальными именами
    инструментов сервера — агент сразу видит, чем звать, вместо повторных
    угадываний (все 9 MCP-502 дня 23.11 были unknown tool)."""
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    for d in (config.TASKS, config.META, config.RUNTIME, config.LEASES):
        d.mkdir(parents=True)
    with TestClient(main.app) as c:
        r = c.post("/api/bridge/mcp", json={
            "server": "stub", "tool": "no_such_tool", "arguments": {},
            "timeout_s": 15})
        assert r.status_code == 502
        assert "no_such_tool" in r.json().get("detail", "")
        assert "доступные инструменты" in r.json().get("detail", "")
        assert "echo" in r.json().get("detail", "")
