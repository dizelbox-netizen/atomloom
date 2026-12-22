"""Минимальный MCP-клиент для моста /api/bridge/mcp.

Зачем: claude code умеет MCP-серверы ozon (чатзон, jit/jira, gitlab, confluence
…), а opencode/codex в этой среде — нет. Сервер ассистента живёт вне песочницы
и держит секреты — он проксирует вызовы MCP-инструментов всем агентам по HTTP.

Транспорты:
- stdio: процесс из конфига {command, args, env}; JSON-RPC построчно (MCP stdio);
  одна сессия на сервер, вызовы сериализуются до завершения ответа.
- http: {url, headers} — одиночный JSON-RPC POST (streamable http / mcp-proxy).

Конфиг (формат claude code): {"mcpServers": {name: {...}}} — путь
ASSISTANT_MCP_CONFIG, иначе assistant/.mcp.json, иначе <репо>/.mcp.json.
"""
from __future__ import annotations

import atexit
import json
import os
import re
import signal
import subprocess
import threading
import time
import uuid
from collections import deque
from queue import Empty, Queue

import httpx

from server import config

PROTOCOL_VERSION = "2024-11-05"
_CLIENT_INFO = {"name": "assistant-bridge", "version": "1.0"}


class MCPError(Exception):
    pass


class MCPTimeoutError(MCPError):
    pass


class MCPTransportError(MCPError):
    pass


# 16.12 (T3949): 429 rate limit внешних систем (jit/jira/confluence/chatzone)
# уходит в 502 агенту, который повторяет вручную — за день 39 таких 502.
# Один автоповтор с учётом Retry-After снимает большинство (короткие окна 1 c).
_RATE_LIMIT_RE = re.compile(r"\b429\b.*?Retry-After:\s*(\d+)", re.I)
_RATE_LIMIT_MAX_WAIT_S = 10.0


def _retry_after_s(msg: str) -> float | None:
    m = _RATE_LIMIT_RE.search(msg)
    if not m:
        return None
    try:
        wait = float(m.group(1))
    except ValueError:
        return None
    return max(1.0, min(wait, _RATE_LIMIT_MAX_WAIT_S))


def _retry_rate_limit(fn, *args, **kwargs):
    try:
        return fn(*args, **kwargs)
    except MCPError as e:
        wait = _retry_after_s(str(e))
        if wait is None:
            raise
        time.sleep(wait)
        return fn(*args, **kwargs)


_sessions: dict[str, _StdioSession] = {}
_sessions_lock = threading.Lock()
_metrics_lock = threading.Lock()
_init_timeouts: deque[float] = deque()


def stats() -> dict:
    """Скользящее окно таймаутов handshake в текущем процессе сервера."""
    cutoff = time.monotonic() - 3600
    with _metrics_lock:
        while _init_timeouts and _init_timeouts[0] <= cutoff:
            _init_timeouts.popleft()
        return {"init_timeouts_last_hour": len(_init_timeouts)}


def _record_init_timeout() -> None:
    with _metrics_lock:
        now = time.monotonic()
        while _init_timeouts and _init_timeouts[0] <= now - 3600:
            _init_timeouts.popleft()
        _init_timeouts.append(now)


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
        raise MCPTransportError(f"MCP-процесс умер при записи: {e}")
    return _wait_response(req_id, out_q, timeout_s, method)


def _wait_response(req_id, out_q, timeout_s, method):
    deadline = time.monotonic() + timeout_s
    while True:
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            raise MCPTimeoutError(f"MCP: таймаут ответа на {method}")
        try:
            msg = out_q.get(timeout=max(0.0, remaining))
        except Empty:
            raise MCPTimeoutError(f"MCP: таймаут ответа на {method}")
        if msg is None:
            raise MCPTransportError(f"MCP-процесс закрыл stdout во время {method}")
        if msg.get("id") == req_id:
            if "error" in msg:
                err = msg["error"]
                raise MCPError(f"MCP {method}: {err.get('message', err)}")
            return msg.get("result") or {}
        # чужие id/нотификации — пропускаем


def _pump(stdout, out_q, err_buf):
    try:
        try:
            for line in stdout:
                line = line.strip()
                if not line:
                    continue
                try:
                    msg = json.loads(line)
                    if isinstance(msg, dict) and "id" in msg and (
                            "result" in msg or "error" in msg):
                        out_q.put(msg)
                except json.JSONDecodeError:
                    if len(err_buf) < 4000:
                        err_buf.append(line[:200])
        except (ValueError, OSError):
            # stdout уже закрыт (сессия завершена/убрана при cleanup) —
            # штатный конец пайпа, а не трейсбек в лог (20.12, T4151)
            pass
    finally:
        out_q.put(None)


def _close_process(proc) -> None:
    try:
        if os.name == "posix":
            os.killpg(proc.pid, signal.SIGKILL)
        else:
            proc.kill()
    except ProcessLookupError:
        pass
    except PermissionError:
        # Песочница может запретить killpg уже завершённой группы.
        if proc.poll() is None:
            proc.kill()
    proc.wait()
    for stream in (proc.stdin, proc.stdout):
        if stream:
            stream.close()


def _session(cfg: dict, err_buf: list):
    """Стартует stdio-процесс и проводит handshake; возвращает (proc, out_q)."""
    env = {**os.environ, **(cfg.get("env") or {})}
    try:
        proc = subprocess.Popen(
            [cfg["command"], *cfg.get("args", [])],
            stdin=subprocess.PIPE, stdout=subprocess.PIPE,
            stderr=subprocess.DEVNULL, text=True, encoding="utf-8",
            errors="replace", env=env, cwd=str(config.ROOT),
            start_new_session=True)
    except OSError as e:
        raise MCPError(f"не удалось запустить MCP-сервер "
                       f"{cfg['command']!r}: {e}")
    out_q: Queue = Queue()
    threading.Thread(target=_pump, args=(proc.stdout, out_q, err_buf),
                     daemon=True).start()
    try:
        _rpc(proc, 1, "initialize",
             {"protocolVersion": PROTOCOL_VERSION, "capabilities": {},
              "clientInfo": _CLIENT_INFO},
             config.BRIDGE_MCP_INIT_TIMEOUT_S, out_q)
        proc.stdin.write(json.dumps(
            {"jsonrpc": "2.0", "method": "notifications/initialized"}) + "\n")
        proc.stdin.flush()
    except Exception as e:
        if isinstance(e, MCPTimeoutError):
            _record_init_timeout()
        _close_process(proc)
        if isinstance(e, OSError):
            raise MCPTransportError(f"MCP-процесс умер при handshake: {e}") from e
        raise
    return proc, out_q


class _StdioSession:
    def __init__(self):
        self.lock = threading.Lock()
        self.cfg = None
        self.proc = None
        self.out_q = None
        self.failures = 0
        self.retry_at = 0.0

    def _close(self):
        if self.proc is not None:
            _close_process(self.proc)
            self.proc = None
            self.out_q = None

    def close(self):
        with self.lock:
            self._close()

    def rpc(self, cfg, method, params, timeout_s):
        with self.lock:
            if self.cfg != cfg:
                self._close()
                self.cfg = cfg
                self.failures = 0
                self.retry_at = 0.0
            if self.proc is not None and self.proc.poll() is not None:
                self._close()
            if self.proc is None:
                remaining = self.retry_at - time.monotonic()
                if remaining > 0:
                    raise MCPError(f"MCP: повтор initialize через {remaining:.1f} с (backoff)")
                try:
                    self.proc, self.out_q = _session(cfg, [])
                except MCPError:
                    self.failures += 1
                    delay = min(config.BRIDGE_MCP_RETRY_BACKOFF_S *
                                2 ** min(self.failures - 1, 10),
                                config.BRIDGE_MCP_RETRY_MAX_BACKOFF_S)
                    self.retry_at = time.monotonic() + delay
                    raise
                self.failures = 0
                self.retry_at = 0.0
            try:
                return _rpc(self.proc, str(uuid.uuid4()), method, params,
                            timeout_s, self.out_q)
            except (MCPTransportError, MCPTimeoutError):
                # Результат tools/call неизвестен: повторять вызов нельзя.
                self._close()
                raise


def _stdio_rpc(server, cfg, method, params, timeout_s):
    with _sessions_lock:
        session = _sessions.setdefault(server, _StdioSession())
    return session.rpc(cfg, method, params, timeout_s)


def reset_session(server: str) -> None:
    """Discard a failed handshake and its backoff after an interactive login."""
    with _sessions_lock:
        session = _sessions.pop(server, None)
    if session:
        session.close()


def close_sessions() -> None:
    """Освободить процессы и их потомков при остановке приложения."""
    with _sessions_lock:
        sessions = list(_sessions.values())
        _sessions.clear()
    for session in sessions:
        session.close()


atexit.register(close_sessions)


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
        data = _retry_rate_limit(_http_rpc, cfg["url"], cfg.get("headers"),
                                 "tools/list", {}, timeout_s)
        return data.get("tools") or []
    result = _retry_rate_limit(_stdio_rpc, server, cfg, "tools/list", {},
                               timeout_s)
    return result.get("tools") or []


def call(server: str, tool: str, arguments: dict | None = None,
         timeout_s: int | None = None) -> dict:
    cfg = load_servers().get(server)
    if not cfg:
        raise MCPError(f"неизвестный MCP-сервер: {server!r}")
    if not tool or not str(tool).strip():
        raise MCPError("tool required")
    timeout_s = min(timeout_s or config.BRIDGE_MCP_TIMEOUT_S, 120)
    if cfg["transport"] == "http":
        result = _retry_rate_limit(
            _http_rpc, cfg["url"], cfg.get("headers"), "tools/call",
            {"name": tool, "arguments": arguments or {}}, timeout_s)
        return {"ok": not result.get("isError"), "text": _content_text(result),
                "raw": result}
    result = _retry_rate_limit(_stdio_rpc, server, cfg, "tools/call",
                               {"name": tool, "arguments": arguments or {}},
                               timeout_s)
    return {"ok": not result.get("isError"), "text": _content_text(result), "raw": result}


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
        retry_after = r.headers.get("retry-after")
        extra = f" Retry-After: {retry_after}" if retry_after else ""
        raise MCPError(f"MCP http {method}: HTTP {r.status_code}: "
                       f"{r.text[:300]}{extra}")
    try:
        data = r.json()
    except ValueError:
        raise MCPError(f"MCP http {method}: ответ не JSON")
    if "error" in data:
        err = data["error"]
        raise MCPError(f"MCP {method}: {err.get('message', err)}")
    return data.get("result") or {}
