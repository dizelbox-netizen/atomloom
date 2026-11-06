"""Минимальный MCP-клиент для моста /api/bridge/mcp.

Зачем: claude code умеет MCP-серверы ozon (чатзон, jit/jira, gitlab, confluence
…), а opencode/codex в этой среде — нет. Сервер ассистента живёт вне песочницы
и держит секреты — он проксирует вызовы MCP-инструментов всем агентам по HTTP.

Транспорты:
- stdio: процесс из конфига {command, args, env}; JSON-RPC построчно (MCP stdio);
  процесс стартуется на каждый вызов (простота > скорость).
- http: {url, headers} — одиночный JSON-RPC POST (streamable http / mcp-proxy).

Конфиг (формат claude code): {"mcpServers": {name: {...}}} — путь
ASSISTANT_MCP_CONFIG, иначе assistant/.mcp.json, иначе <репо>/.mcp.json.
"""
from __future__ import annotations

import json
import os
import subprocess
import threading
import uuid
from queue import Empty, Queue

import httpx

from server import config

PROTOCOL_VERSION = "2024-11-05"
_CLIENT_INFO = {"name": "assistant-bridge", "version": "1.0"}


class MCPError(Exception):
    pass


def load_servers(only_enabled: bool = True) -> dict[str, dict]:
    """Нормализованный реестр MCP-серверов из конфига: {name: cfg}.

    only_enabled=True (по умолчанию) — выключенные галочками в «Подключениях»
    (config.MCP_DISABLED) отфильтрованы: мост и агенты видят только их.
    only_enabled=False — весь конфиг (для панели настроек, где галочки и есть).
    """
    p = config.MCP_CONFIG
    if not p or not p.exists():
        return {}
    try:
        data = json.loads(p.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as e:
        raise MCPError(f"битый конфиг MCP ({p}): {e}")
    raw = data.get("mcpServers") if isinstance(data, dict) else None
    if raw is None and isinstance(data, dict):
        raw = {k: v for k, v in data.items() if isinstance(v, dict)}
    out: dict[str, dict] = {}
    for name, cfg in (raw or {}).items():
        if not isinstance(cfg, dict):
            continue
        if cfg.get("command"):
            out[name] = {"transport": "stdio", "command": str(cfg["command"]),
                         "args": [str(a) for a in (cfg.get("args") or [])],
                         "env": {str(k): str(v)
                                 for k, v in (cfg.get("env") or {}).items()}}
        elif cfg.get("url"):
            out[name] = {"transport": "http", "url": str(cfg["url"]),
                         "headers": {str(k): str(v)
                                    for k, v in (cfg.get("headers") or {}).items()}}
    if only_enabled and config.MCP_DISABLED:
        out = {k: v for k, v in out.items() if k not in config.MCP_DISABLED}
    return out


def _rpc(proc, req_id, method, params, timeout_s, out_q):
    line = json.dumps({"jsonrpc": "2.0", "id": req_id,
                       "method": method, "params": params},
                      ensure_ascii=False)
    try:
        proc.stdin.write(line + "\n")
        proc.stdin.flush()
    except (BrokenPipeError, OSError) as e:
        raise MCPError(f"MCP-процесс умер при записи: {e}")
    return _wait_response(req_id, out_q, timeout_s, method)


def _wait_response(req_id, out_q, timeout_s, method):
    import time
    deadline = time.monotonic() + timeout_s
    while True:
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            raise MCPError(f"MCP: таймаут ответа на {method}")
        try:
            msg = out_q.get(timeout=max(0.0, remaining))
        except Empty:
            raise MCPError(f"MCP: таймаут ответа на {method}")
        if msg.get("id") == req_id:
            if "error" in msg:
                err = msg["error"]
                raise MCPError(f"MCP {method}: {err.get('message', err)}")
            return msg.get("result") or {}
        # чужие id/нотификации — пропускаем


def _pump(stdout, out_q, err_buf):
    for line in stdout:
        line = line.strip()
        if not line:
            continue
        try:
            out_q.put(json.loads(line))
        except json.JSONDecodeError:
            if len(err_buf) < 4000:
                err_buf.append(line[:200])


def _session(cfg: dict, err_buf: list):
    """Стартует stdio-процесс и проводит handshake; возвращает (proc, out_q)."""
    env = {**os.environ, **(cfg.get("env") or {})}
    try:
        proc = subprocess.Popen(
            [cfg["command"], *cfg.get("args", [])],
            stdin=subprocess.PIPE, stdout=subprocess.PIPE,
            stderr=subprocess.DEVNULL, text=True, encoding="utf-8",
            errors="replace", env=env, cwd=str(config.ROOT))
    except OSError as e:
        raise MCPError(f"не удалось запустить MCP-сервер "
                       f"{cfg['command']!r}: {e}")
    out_q: Queue = Queue()
    threading.Thread(target=_pump, args=(proc.stdout, out_q, err_buf),
                     daemon=True).start()
    _rpc(proc, 1, "initialize",
         {"protocolVersion": PROTOCOL_VERSION, "capabilities": {},
          "clientInfo": _CLIENT_INFO}, config.BRIDGE_MCP_INIT_TIMEOUT_S, out_q)
    try:
        proc.stdin.write(json.dumps(
            {"jsonrpc": "2.0", "method": "notifications/initialized"}) + "\n")
        proc.stdin.flush()
    except (BrokenPipeError, OSError):
        pass
    return proc, out_q


def _content_text(result: dict) -> str:
    parts = []
    for block in result.get("content") or []:
        if isinstance(block, dict) and block.get("type") == "text":
            parts.append(str(block.get("text") or ""))
    return "\n".join(parts)


def list_tools(server: str, timeout_s: int | None = None) -> list[dict]:
    cfg = load_servers().get(server)
    if not cfg:
        raise MCPError(f"неизвестный MCP-сервер: {server!r}")
    timeout_s = min(timeout_s or config.BRIDGE_MCP_TIMEOUT_S, 120)
    if cfg["transport"] == "http":
        data = _http_rpc(cfg["url"], cfg.get("headers"), "tools/list", {}, timeout_s)
        return data.get("tools") or []
    err_buf: list[str] = []
    proc = None
    try:
        proc, out_q = _session(cfg, err_buf)
        result = _rpc(proc, 2, "tools/list", {}, timeout_s, out_q)
        return result.get("tools") or []
    finally:
        if proc:
            proc.kill()


def call(server: str, tool: str, arguments: dict | None = None,
         timeout_s: int | None = None) -> dict:
    cfg = load_servers().get(server)
    if not cfg:
        raise MCPError(f"неизвестный MCP-сервер: {server!r}")
    if not tool or not str(tool).strip():
        raise MCPError("tool required")
    timeout_s = min(timeout_s or config.BRIDGE_MCP_TIMEOUT_S, 120)
    if cfg["transport"] == "http":
        result = _http_rpc(cfg["url"], cfg.get("headers"), "tools/call",
                           {"name": tool, "arguments": arguments or {}}, timeout_s)
        return {"ok": not result.get("isError"), "text": _content_text(result),
                "raw": result}
    err_buf: list[str] = []
    proc = None
    try:
        proc, out_q = _session(cfg, err_buf)
        result = _rpc(proc, 2, "tools/call",
                      {"name": tool, "arguments": arguments or {}},
                      timeout_s, out_q)
        text = _content_text(result)
        if not text and err_buf:
            text = ""
        return {"ok": not result.get("isError"), "text": text, "raw": result}
    finally:
        if proc:
            proc.kill()


def _http_rpc(url: str, headers: dict, method: str, params: dict,
              timeout_s: int) -> dict:
    body = {"jsonrpc": "2.0", "id": str(uuid.uuid4()), "method": method,
            "params": params}
    try:
        r = httpx.post(url, json=body, headers=headers or None,
                       timeout=timeout_s)
    except httpx.TimeoutException:
        raise MCPError(f"MCP http: таймаут {method}")
    except httpx.HTTPError as e:
        raise MCPError(f"MCP http: {str(e)[:300]}")
    if r.status_code >= 400:
        raise MCPError(f"MCP http {method}: HTTP {r.status_code}: {r.text[:300]}")
    try:
        data = r.json()
    except ValueError:
        raise MCPError(f"MCP http {method}: ответ не JSON")
    if "error" in data:
        err = data["error"]
        raise MCPError(f"MCP {method}: {err.get('message', err)}")
    return data.get("result") or {}
