#!/usr/bin/env python3
"""Exercise the explicit two-tool MCP profile against the stock synthetic app."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys

base = Path(__file__).resolve().parents[1] / "workbench-capacity-app"
if len(sys.argv) not in (2, 3):
    raise SystemExit("usage: check.py /absolute/path/to/atomloom [examples-dir]")
if len(sys.argv) == 3:
    base = Path(sys.argv[2]).resolve(strict=True) / base.name
binary = Path(sys.argv[1]).resolve(strict=True)
lock = base / "app.lock.json"
raw = lock.read_bytes()
routes = {row["path"]: row for row in json.loads(raw)["routes"]}
args = [binary, "mcp-stdio-app", base / "app.json", "--lock", lock,
        "--lock-sha256", hashlib.sha256(raw).hexdigest()]


def tool(name, path):
    return ["--tool", name, "POST", path, routes[path]["plan_sha256"]]


def request(i, method, params):
    return {"jsonrpc": "2.0", "id": i, "method": method, "params": params}


cases = json.loads((base / "replay.json").read_bytes())["cases"]
lines = [request(0, "initialize", {"protocolVersion": "2025-11-25", "capabilities": {},
                                  "clientInfo": {"name": "synthetic-pair", "version": "1"}}),
         {"jsonrpc": "2.0", "method": "notifications/initialized"}, request(1, "tools/list", {})]
for i, name, idx in [(2, "summary", 0), (3, "over_limit", 2), (4, "summary", 2),
                     (5, "over_limit", 0), (6, "unknown", 0)]:
    lines.append(request(i, "tools/call", {"name": name, "arguments": cases[idx]["input"]}))

payload = ("\n".join(json.dumps(row) for row in lines) + "\n").encode()


def run(flags):
    return subprocess.run(args + flags, input=payload, capture_output=True, timeout=8)


def require(ok, msg):
    if not ok:
        raise SystemExit(msg)


a, b = tool("summary", "/api/profile"), tool("over_limit", "/api/violations")
p, reversed_pair = run(a + b), run(b + a)
require(p.returncode == reversed_pair.returncode == 0 and not p.stderr and
        not reversed_pair.stderr and p.stdout == reversed_pair.stdout, "pair startup or stable order")
rows = [json.loads(line) for line in p.stdout.splitlines()]
require([x["id"] for x in rows] == list(range(7)), "unexpected replies")
tools = rows[1]["result"]["tools"]
require([x["name"] for x in tools] == ["over_limit", "summary"] and
        [set(x["inputSchema"]["required"]) for x in tools] ==
        [{"capacity", "demands", "window"}, {"demands", "window"}], "incorrect closed tool roster")
for i, idx in [(2, 0), (3, 2)]:
    x = rows[i]["result"]
    expected = {"rows": cases[idx]["expected"]}
    require(x["structuredContent"] == expected == json.loads(x["content"][0]["text"]) and
            all(type(v) is int for row in x["structuredContent"]["rows"] for v in row.values()),
            "incorrect exact native structured/text values")
require(rows[4]["result"]["isError"] is True and rows[5]["result"]["isError"] is True and
        rows[6]["error"]["code"] == -32602, "incorrect wrong-tool/wrong-schema refusal")
bad = run(a + b[:-1] + ["0" * 64])
require(bad.returncode != 0 and not bad.stdout and b"conflict" in bad.stderr, "stale second plan admitted")
print("Locked MCP stdio: two exact approved routes, stable roster, exact int64 and no reply on stale pin.")
