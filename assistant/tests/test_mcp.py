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
    stub = tmp_path / "stub_mcp.py"
    stub.write_text(STUB, encoding="utf-8")
    cfg = tmp_path / ".mcp.json"
    cfg.write_text(json.dumps({"mcpServers": {
        "stub": {"command": sys.executable, "args": [str(stub)]}}}),
        encoding="utf-8")
    monkeypatch.setattr(config, "MCP_CONFIG", cfg)
    return cfg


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
