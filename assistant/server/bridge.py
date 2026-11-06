"""Хаб инструментов: REST `/api/bridge/*` для агентов (localhost-only).

Эндпоинты — «руки» агента по сети: exec (shell с реальной сетью, вне
песочницы), fetch (HTTP-прокси), llm (прокси к моделям). tools — Task 3.
Безопасность: только 127.0.0.1 (host сервера); все вызовы с timeout;
тело ответов/вывод НЕ логируются автоматически (только то, что агент
залогировал через инструмент log).
"""
from __future__ import annotations

import os
import signal
import subprocess
import pathlib
import threading
from urllib.parse import urljoin, urlsplit
from uuid import uuid4

import httpx
from fastapi import APIRouter, HTTPException, Request
from pydantic import BaseModel, Field

from server import cache, config, llm, mcp, security

router = APIRouter(prefix="/api/bridge", tags=["bridge"])

# Параллельные exec'и ограничены: каждый занимает нить threadpool (их ~40 на
# весь сервер), массовый свип иначе блокирует все sync-ручки вплоть до UI.
# Слот берём БЕЗ ожидания: ожидающий запрос держит нить threadpool, и при
# шторме запросов они съедают весь пул — отказ должен быть мгновенным.
_EXEC_SLOTS = threading.BoundedSemaphore(6)


class ExecReq(BaseModel):
    cmd: str
    cwd: str | None = None
    timeout_s: int = Field(default=60, ge=1, le=600)


class FetchReq(BaseModel):
    method: str = "GET"
    url: str
    headers: dict[str, str] = {}
    body: str | None = None
    timeout_s: int = Field(default=20, ge=1, le=120)
    use_cache: bool = True
    cache_ttl_s: int | None = Field(default=None, ge=1, le=86400)


class LLMReq(BaseModel):
    provider: str | None = None
    model: str | None = None
    system: str | None = None
    messages: list[dict] = []
    tools: list[dict] | None = None
    temperature: float | None = None


class TTSReq(BaseModel):
    text: str
    voice: str | None = Field(default="Milena", max_length=64)
    rate: int | None = Field(default=155, ge=80, le=300)


class MCPReq(BaseModel):
    server: str
    tool: str
    arguments: dict = {}
    timeout_s: int = Field(default=60, ge=1, le=120)


def _run_exec(req: ExecReq) -> dict:
    if not config.BRIDGE_EXEC_ENABLED:
        return {"ok": False, "error": "exec disabled", "exit_code": -1,
                "stdout": "", "stderr": "", "timed_out": False}
    limit = config.BRIDGE_EXEC_MAX_BYTES
    allowed, reason = security.is_command_allowed(req.cmd)
    if not allowed:
        security.audit("exec", ok=False, error=reason)
        return {"ok": False, "error": reason, "exit_code": -1,
                "stdout": "", "stderr": reason, "timed_out": False}
    cwd = pathlib.Path(req.cwd or str(config.ROOT)).resolve()
    allowed_root = pathlib.Path(config.ROOT).resolve().parent
    if cwd != allowed_root and allowed_root not in cwd.parents:
        reason = "cwd must be inside the workspace root"
        security.audit("exec", ok=False, error=reason)
        return {"ok": False, "error": reason, "exit_code": -1,
                "stdout": "", "stderr": reason, "timed_out": False}
    security.audit("exec", ok=True)
    if not _EXEC_SLOTS.acquire(blocking=False):
        return {"ok": False, "error": "exec busy", "exit_code": -1,
                "stdout": "", "stderr": "too many concurrent exec",
                "timed_out": False}
    try:
        out, err, rc, timed_out = _run_subprocess(
            req.cmd, cwd, min(req.timeout_s, config.BRIDGE_EXEC_MAX_TIMEOUT_S))
    finally:
        _EXEC_SLOTS.release()
    if timed_out:
        return {"exit_code": -1, "stdout": out, "stderr": err or "timeout",
                "timed_out": True}
    out_tr = len(out) > limit
    err_tr = len(err) > limit
    return {"exit_code": rc,
            "stdout": out[:limit] if out_tr else out,
            "stderr": err[:limit] if err_tr else err,
            "timed_out": False}


def _run_subprocess(cmd: str, cwd: pathlib.Path, timeout_s: int) -> tuple[str, str, int, bool]:
    """shell-команда в отдельной группе процессов.

    start_new_session + killpg нужны, чтобы по таймауту гибли и внуки
    (потомки shell): иначе они держат концы пайпов — communicate виснет
    навечно, утекают нить threadpool и файловые дескрипторы (EMFILE).
    """
    proc = subprocess.Popen(
        cmd, shell=True, cwd=str(cwd),
        stdout=subprocess.PIPE, stderr=subprocess.PIPE,
        text=True, encoding="utf-8", errors="replace",
        start_new_session=True)
    try:
        out, err = proc.communicate(timeout=timeout_s)
        return out or "", err or "", proc.returncode, False
    except subprocess.TimeoutExpired:
        try:
            os.killpg(proc.pid, signal.SIGKILL)
        except (ProcessLookupError, PermissionError):
            proc.kill()
        out, err = proc.communicate()
        return out or "", err or "", -1, True


def _run_fetch(req: FetchReq) -> dict:
    scheme = (urlsplit(req.url).scheme or "").lower()
    if scheme not in ("http", "https"):
        return {"ok": False, "error": "unsupported_scheme",
                "message": "только http/https"}
    try:
        security.assert_fetch_allowed(req.url)
    except ValueError as e:
        return {"ok": False, "error": "blocked_by_security",
                "message": str(e)[:200]}
    cache_key = None
    if req.use_cache and req.method.upper() == "GET":
        cache_key = cache.key("http", req.url, req.headers, req.timeout_s)
        cached = cache.get(cache_key)
        if cached is not None:
            return {**cached, "cached": True}
    try:
        method = req.method.upper()
        url = req.url
        headers = dict(req.headers or {})
        body = req.body
        r = None
        seen = {url}
        for hop in range(6):
            # Validate every destination immediately before connecting. Do not
            # let the HTTP client follow redirects without reapplying SSRF rules.
            security.assert_fetch_allowed(url)
            r = httpx.request(method, url, headers=headers or None,
                              content=body, timeout=req.timeout_s,
                              follow_redirects=False)
            if r.status_code not in (301, 302, 303, 307, 308):
                break
            location = r.headers.get("location")
            if not location:
                break
            if hop == 5:
                return {"ok": False, "error": "too_many_redirects"}
            target = urljoin(url, location)
            security.assert_fetch_allowed(target)
            if target in seen:
                return {"ok": False, "error": "redirect_loop"}
            seen.add(target)
            old_parts, new_parts = urlsplit(url), urlsplit(target)
            old_origin = (old_parts.scheme, old_parts.hostname, old_parts.port)
            new_origin = (new_parts.scheme, new_parts.hostname, new_parts.port)
            if old_origin != new_origin:
                headers = {k: v for k, v in headers.items()
                           if k.lower() not in ("authorization", "cookie", "proxy-authorization")}
            if r.status_code == 303 or (
                    r.status_code in (301, 302) and method not in ("GET", "HEAD")):
                method, body = "GET", None
            url = target
        else:
            return {"ok": False, "error": "too_many_redirects"}
        if r is None:
            return {"ok": False, "error": "http_error",
                    "message": "request was not sent"}
    except httpx.TimeoutException:
        return {"ok": False, "error": "timeout"}
    except ValueError as e:
        return {"ok": False, "error": "blocked_by_security",
                "message": str(e)[:200]}
    except httpx.HTTPError as e:
        return {"ok": False, "error": "http_error",
                "message": str(e)[:300]}
    body = r.text
    truncated = len(body) > config.BRIDGE_FETCH_MAX_BYTES
    if truncated:
        body = body[:config.BRIDGE_FETCH_MAX_BYTES]
    result = {"ok": True, "status_code": r.status_code, "body": body,
              "truncated": truncated,
              "content_type": r.headers.get("content-type", "")}
    if cache_key is not None and 200 <= r.status_code < 300:
        cache.set_value(cache_key, result, req.cache_ttl_s)
    return result


def _run_llm_proxy(req: LLMReq) -> dict:
    model = req.model or config.LLM_EXEC_MODEL
    resp = llm.chat(model, req.messages or [], provider=req.provider,
                    system=req.system, tools=req.tools,
                    temperature=req.temperature)
    return {"text": resp.text,
            "calls": [{"name": c.name, "arguments": c.arguments}
                      for c in resp.calls]}


@router.post("/exec")
def bridge_exec(req: ExecReq, request: Request) -> dict:
    security.require_bridge_access(request, "exec")
    res = _run_exec(req)
    if res.get("error") == "exec disabled":
        raise HTTPException(403, "exec disabled")
    return res


@router.post("/fetch")
def bridge_fetch(req: FetchReq, request: Request) -> dict:
    security.require_bridge_access(request, "fetch")
    return _run_fetch(req)


class DBReq(BaseModel):
    conn: str = Field(default="default", max_length=512)
    sql: str = Field(min_length=1, max_length=100_000)
    params: list | None = None
    write: bool = False
    timeout_s: int = Field(default=30, ge=1, le=120)
    max_rows: int = Field(default=1000, ge=1, le=100_000)


@router.post("/db")
def bridge_db(req: DBReq, request: Request) -> dict:
    """SQL к PostgreSQL: по умолчанию read-only, один оператор, с таймаутом
    и лимитом строк (см. server/pgdb.py — подключения в ASSISTANT_DB_<ИМЯ>)."""
    security.require_bridge_access(request, "db")
    from server import pgdb
    try:
        return pgdb.run_query(conn=req.conn, sql=req.sql, params=req.params,
                              write=req.write, timeout_s=req.timeout_s,
                              max_rows=req.max_rows)
    except pgdb.DBError as e:
        raise HTTPException(400, str(e))


@router.get("/db/connections")
def bridge_db_connections(request: Request) -> dict:
    """Настроенные подключения (псевдонимы, БЕЗ паролей)."""
    security.require_bridge_access(request, "db")
    from server import pgdb
    return {"connections": pgdb.connections()}


@router.post("/llm")
def bridge_llm(req: LLMReq, request: Request) -> dict:
    security.require_bridge_access(request, "llm")
    try:
        return _run_llm_proxy(req)
    except ValueError as e:
        # 401/503/timeout провайдера — нормальная деградация, а не краш:
        # раньше прилетало необработанным исключением и пачками сыпало
        # «Exception in ASGI» с полным трейсбеком в server.log
        # (29.10: 77 ошибок внешних LLM API за день).
        raise HTTPException(502, str(e)[:300])


@router.get("/tools")
def bridge_tools(request: Request) -> dict:
    security.require_bridge_access(request, "tools")
    from server.tools import registry
    return {"tools": registry.list_tools()}


@router.get("/audit")
def bridge_audit(request: Request, limit: int = 200) -> dict:
    security.require_bridge_access(request, "audit")
    return {"rows": security.audit_rows(limit=max(1, min(limit, 1000)))}


# --- MCP-мост: MCP-инструменты ozon для агентов без своего MCP ------------

@router.get("/mcp/servers")
def bridge_mcp_servers(request: Request) -> dict:
    security.require_bridge_access(request, "mcp.servers")
    if not config.BRIDGE_MCP_ENABLED:
        raise HTTPException(403, "mcp bridge disabled")
    try:
        servers = mcp.load_servers()
    except mcp.MCPError as e:
        raise HTTPException(500, str(e))
    return {"configured": bool(config.MCP_CONFIG),
            "config_path": str(config.MCP_CONFIG) if config.MCP_CONFIG else None,
            "disabled": sorted(config.MCP_DISABLED),
            "servers": {name: {"transport": cfg["transport"]}
                        for name, cfg in servers.items()}}


@router.get("/mcp/tools")
def bridge_mcp_tools(server: str, timeout_s: int = 30, *, request: Request) -> dict:
    security.require_bridge_access(request, "mcp.tools")
    if not config.BRIDGE_MCP_ENABLED:
        raise HTTPException(403, "mcp bridge disabled")
    try:
        return {"server": server,
                "tools": mcp.list_tools(server, timeout_s=min(timeout_s, 120))}
    except mcp.MCPError as e:
        raise HTTPException(502, str(e))


@router.post("/mcp")
def bridge_mcp_call(req: MCPReq, request: Request) -> dict:
    security.require_bridge_access(request, "mcp")
    if not config.BRIDGE_MCP_ENABLED:
        raise HTTPException(403, "mcp bridge disabled")
    try:
        return mcp.call(req.server, req.tool, req.arguments, req.timeout_s)
    except mcp.MCPError as e:
        raise HTTPException(502, str(e))


def _spawn_say(text: str, voice: str, rate: int) -> int:
    """Запускает озвучку текста голосом macOS в фоне.

    Пишется временный файл в state/runtime; `say` читает его через динамик
    машины владельца. Процесс отсоединён (start_new_session) — эндпоинт
    отвечает сразу, не дожидаясь конца озвучки (длинные тексты не упираются
    в таймаут).
    """
    fname = f"tts-{uuid4().hex[:8]}.txt"
    path = pathlib.Path(config.RUNTIME) / fname
    path.write_text(text, encoding="utf-8")
    proc = subprocess.Popen(
        ["say", "-v", voice, "-r", str(rate), "-f", str(path)],
        stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
        start_new_session=True)
    return proc.pid


@router.post("/tts")
def bridge_tts(req: TTSReq, request: Request) -> dict:
    security.require_bridge_access(request, "tts")
    text = (req.text or "").strip()
    if not text:
        raise HTTPException(400, "text required")
    pid = _spawn_say(text, req.voice or "Milena", req.rate or 155)
    return {"ok": True, "pid": pid}
