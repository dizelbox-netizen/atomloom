"""Хаб инструментов: REST `/api/bridge/*` для агентов (localhost-only).

Эндпоинты — «руки» агента по сети: exec (shell с реальной сетью, вне
песочницы), fetch (HTTP-прокси), llm (прокси к моделям). tools — Task 3.
Безопасность: только 127.0.0.1 (host сервера); все вызовы с timeout;
тело ответов/вывод НЕ логируются автоматически (только то, что агент
залогировал через инструмент log).
"""
from __future__ import annotations

import difflib
import logging
import os
import re
import signal
import subprocess
import pathlib
import threading
import time
from urllib.parse import urljoin, urlsplit
from uuid import uuid4

import httpx
from fastapi import APIRouter, HTTPException, Request
from pydantic import BaseModel, Field

from server import cache, config, llm, mcp, policy, security

router = APIRouter(prefix="/api/bridge", tags=["bridge"])

log = logging.getLogger("bridge")

# Параллельные exec'и ограничены: каждый занимает нить threadpool (их ~40 на
# весь сервер), массовый свип иначе блокирует все sync-ручки вплоть до UI.
# Слот берём БЕЗ ожидания: ожидающий запрос держит нить threadpool, и при
# шторме запросов они съедают весь пул — отказ должен быть мгновенным.
_EXEC_SLOTS = threading.BoundedSemaphore(6)


def _policy_ctx(request: Request, req=None) -> policy.Context:
    """Атрибуция вызова: токен → owner; X-Assistant-Agent (+опц. task) или
    поля agent/task тела запроса → агент с живой арендой; иначе anonymous."""
    return policy.context_for(request,
                              agent=getattr(req, "agent", "") or "",
                              task_id=getattr(req, "task", "") or "")


def _pcheck(ctx: policy.Context, cls: str, what: str) -> None:
    try:
        policy.check(ctx, cls, what=what)
    except policy.PolicyDenied as e:
        security.audit(what, ok=False, status_code=403, error=e.reason)
        raise HTTPException(403, e.message)


def _untrusted_of(res: dict, text: str, source: str) -> dict:
    scan = policy.scan_untrusted(text, source=source)
    res["untrusted"] = scan["untrusted"]
    if scan["untrusted"]:
        res["untrusted_findings"] = scan["findings"]
    return res


class ExecReq(BaseModel):
    cmd: str
    cwd: str | None = None
    timeout_s: int = Field(default=60, ge=1, le=600)
    # атрибуция для Policy Engine (альтернатива заголовкам X-Assistant-*)
    agent: str = Field(default="", max_length=64)
    task: str = Field(default="", max_length=64)


class FetchReq(BaseModel):
    method: str = "GET"
    url: str
    headers: dict[str, str] = {}
    body: str | None = None
    timeout_s: int = Field(default=20, ge=1, le=120)
    use_cache: bool = True
    cache_ttl_s: int | None = Field(default=None, ge=1, le=86400)
    agent: str = Field(default="", max_length=64)
    task: str = Field(default="", max_length=64)


class LLMReq(BaseModel):
    provider: str | None = None
    model: str | None = None
    system: str | None = None
    messages: list[dict] = []
    tools: list[dict] | None = None
    temperature: float | None = None
    agent: str = Field(default="", max_length=64)
    task: str = Field(default="", max_length=64)


class TTSReq(BaseModel):
    text: str
    voice: str | None = Field(default="Milena", max_length=64)
    rate: int | None = Field(default=155, ge=80, le=300)
    agent: str = Field(default="", max_length=64)
    task: str = Field(default="", max_length=64)


class MCPReq(BaseModel):
    server: str
    tool: str
    arguments: dict = {}
    timeout_s: int = Field(default=60, ge=1, le=120)
    # destructive-инструменты требуют явного подтверждения + живой аренды
    confirm: bool = False
    agent: str = Field(default="", max_length=64)
    task: str = Field(default="", max_length=64)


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
    # 04.12 (T3288): null-байт в cmd ронял Popen ValueError'ом до 500
    # («embedded null byte») — проверяем вход заранее и отдаём чистый 400.
    if "\x00" in req.cmd or "\x00" in (req.cwd or ""):
        reason = "cmd contains null byte"
        security.audit("exec", ok=False, error=reason)
        raise HTTPException(400, reason)
    security.audit("exec", ok=True)
    if not _EXEC_SLOTS.acquire(blocking=False):
        return {"ok": False, "error": "exec busy", "exit_code": -1,
                "stdout": "", "stderr": "too many concurrent exec",
                "timed_out": False}
    try:
        out, err, rc, timed_out = _run_subprocess(
            req.cmd, cwd, min(req.timeout_s, config.BRIDGE_EXEC_MAX_TIMEOUT_S),
            limit)
    finally:
        _EXEC_SLOTS.release()
    if timed_out:
        return {"exit_code": -1, "stdout": out, "stderr": err or "timeout",
                "timed_out": True}
    return {"exit_code": rc, "stdout": out, "stderr": err, "timed_out": False}


def _run_subprocess(cmd: str, cwd: pathlib.Path, timeout_s: int,
                    limit: int) -> tuple[str, str, int, bool]:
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
    out_buf: list = []
    err_buf: list = []
    cap = limit + 1

    def _drain(stream, store: list) -> None:
        # Ограничение чтения в потоке (assistant-014, аудит 12.11): копим не
        # больше cap символов, остаток дренируем (не читай — ребёнок встанет
        # на полном пайпе). communicate() накапливал весь вывод до обрезки.
        got = 0
        try:
            while True:
                chunk = stream.read(65536)
                if not chunk:
                    break
                if got < cap:
                    piece = chunk[:cap - got]
                    store.append(piece)
                    got += len(piece)
        finally:
            stream.close()

    t_out = threading.Thread(target=_drain, args=(proc.stdout, out_buf),
                             daemon=True)
    t_err = threading.Thread(target=_drain, args=(proc.stderr, err_buf),
                             daemon=True)
    t_out.start()
    t_err.start()
    timed_out = False
    try:
        rc = proc.wait(timeout=timeout_s)
    except subprocess.TimeoutExpired:
        timed_out = True
        try:
            os.killpg(proc.pid, signal.SIGKILL)
        except (ProcessLookupError, PermissionError):
            proc.kill()
        rc = proc.wait()
    t_out.join(timeout=5)
    t_err.join(timeout=5)
    return "".join(out_buf)[:limit], "".join(err_buf)[:limit], rc, timed_out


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
        status_code = 0
        resp_headers = None
        raw = b""
        enc = "utf-8"
        seen = {url}
        for hop in range(6):
            # Validate every destination immediately before connecting. Do not
            # let the HTTP client follow redirects without reapplying SSRF rules.
            security.assert_fetch_allowed(url)
            # Потоковое чтение (assistant-014, аудит 12.11): тело копим до
            # BRIDGE_FETCH_MAX_BYTES+1 байт, остаток не читаем — раньше
            # httpx.request накапливал весь ответ в памяти до обрезки.
            with httpx.stream(method, url, headers=headers or None,
                              content=body, timeout=req.timeout_s,
                              follow_redirects=False) as resp:
                status_code = resp.status_code
                resp_headers = resp.headers
                if status_code in (301, 302, 303, 307, 308):
                    location = resp_headers.get("location")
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
                    if status_code == 303 or (
                            status_code in (301, 302) and method not in ("GET", "HEAD")):
                        method, body = "GET", None
                    url = target
                    continue
                enc = resp.charset_encoding or "utf-8"
                cap = config.BRIDGE_FETCH_MAX_BYTES + 1
                chunks = []
                got = 0
                for chunk in resp.iter_bytes():
                    if got >= cap:
                        break
                    piece = chunk[:cap - got]
                    chunks.append(piece)
                    got += len(piece)
                raw = b"".join(chunks)
                break
        else:
            return {"ok": False, "error": "too_many_redirects"}
        if resp_headers is None:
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
    truncated = len(raw) > config.BRIDGE_FETCH_MAX_BYTES
    try:
        body_out = raw[:config.BRIDGE_FETCH_MAX_BYTES].decode(enc, errors="replace")
    except LookupError:
        body_out = raw[:config.BRIDGE_FETCH_MAX_BYTES].decode("utf-8", errors="replace")
    result = {"ok": True, "status_code": status_code, "body": body_out,
              "truncated": truncated,
              "content_type": resp_headers.get("content-type", "")}
    if cache_key is not None and 200 <= status_code < 300:
        cache.set_value(cache_key, result, req.cache_ttl_s)
    return result


def _run_llm_proxy(req: LLMReq) -> dict:
    model = req.model or config.LLM_EXEC_MODEL
    if req.provider:
        # явный провайдер — как просили, без фолбэка (ошибка видна как есть)
        resp = llm.chat(model, req.messages or [], provider=req.provider,
                        system=req.system, tools=req.tools,
                        temperature=req.temperature)
    else:
        # T1273: без явного провайдера — штатный фолбэк по ролям (T499):
        # выключенные владельцем (llm.disabled) и ненастроенные провайдеры
        # не кандидаты; раньше били напрямую в LLM_EXEC_PROVIDER и сыпали
        # 502 (19.11: 11×502 по выключенному anthropic за 20:55-20:59 МСК).
        resp = llm.chat_with_fallback(model, req.messages or [], role="exec",
                                      system=req.system, tools=req.tools,
                                      temperature=req.temperature)
    return {"text": resp.text,
            "calls": [{"name": c.name, "arguments": c.arguments}
                      for c in resp.calls]}


@router.post("/exec")
def bridge_exec(req: ExecReq, request: Request) -> dict:
    security.require_bridge_access(request, "exec")
    # Произвольный shell — High Risk: владелец или агент с живой арендой;
    # unattributed — только в compat-период (POLICY_UNATTRIBUTED_EXEC, audit).
    _pcheck(_policy_ctx(request, req), policy.CLASS_HIGH_RISK, "bridge/exec")
    res = _run_exec(req)
    if res.get("error") == "exec disabled":
        raise HTTPException(403, "exec disabled")
    return res


@router.post("/fetch")
def bridge_fetch(req: FetchReq, request: Request) -> dict:
    security.require_bridge_access(request, "fetch")
    ctx = _policy_ctx(request, req)
    # GET/HEAD = чтение; POST/PUT/PATCH/DELETE = внешнее действие (External)
    try:
        policy.check_http_method(ctx, req.method, what="bridge/fetch")
    except policy.PolicyDenied as e:
        security.audit("fetch", ok=False, status_code=403, error=e.reason)
        raise HTTPException(403, e.message)
    res = _run_fetch(req)
    if res.get("ok"):
        _untrusted_of(res, str(res.get("body") or "")[:4000], req.url)
    return res


class DBReq(BaseModel):
    conn: str = Field(default="default", max_length=512)
    sql: str = Field(min_length=1, max_length=100_000)
    params: list | None = None
    write: bool = False
    timeout_s: int = Field(default=30, ge=1, le=120)
    max_rows: int = Field(default=1000, ge=1, le=100_000)
    agent: str = Field(default="", max_length=64)
    task: str = Field(default="", max_length=64)


@router.post("/db")
def bridge_db(req: DBReq, request: Request) -> dict:
    """SQL к PostgreSQL: по умолчанию read-only, один оператор, с таймаутом
    и лимитом строк (см. server/pgdb.py — подключения в ASSISTANT_DB_<ИМЯ>)."""
    security.require_bridge_access(request, "db")
    if req.write:
        # запись в PostgreSQL — Modify: без владельца/живой аренды отказ
        _pcheck(_policy_ctx(request, req), policy.CLASS_MODIFY,
                "bridge/db write=true")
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
    ctx = _policy_ctx(request, req)
    # прокси к моделям ассистента — штатный канал агентов (Read); граница —
    # Data Egress Policy: секреты к внешней модели не уходят (ниже)
    outgoing = str(req.system or "") + " " + " ".join(
        str(m.get("content") or "") for m in (req.messages or []))
    try:
        policy.check_secrets_egress(ctx, outgoing, dest=req.provider or "llm")
    except policy.PolicyDenied as e:
        security.audit("llm", ok=False, status_code=403, error=e.reason)
        raise HTTPException(403, e.message)
    try:
        return _run_llm_proxy(req)
    except ValueError as e:
        # 401/503/timeout провайдера — нормальная деградация, а не краш:
        # раньше прилетало необработанным исключением и пачками сыпало
        # «Exception in ASGI» с полным трейсбеком в server.log
        # (29.10: 77 ошибок внешних LLM API за день).
        # Причина — в warning-лог: в access-строке 502 причины не видно,
        # разбор отказов дня (навык анализ-ассистента) без неё невозможен.
        log.warning("bridge/llm 502: провайдер %s модель %s: %s",
                    req.provider, req.model, str(e)[:200])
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
        log.warning("bridge/mcp tools 502: сервер %s: %s", server, str(e)[:200])
        raise HTTPException(502, str(e))


@router.post("/mcp")
def bridge_mcp_call(req: MCPReq, request: Request) -> dict:
    security.require_bridge_access(request, "mcp")
    if not config.BRIDGE_MCP_ENABLED:
        raise HTTPException(403, "mcp bridge disabled")
    ctx = _policy_ctx(request, req)
    try:
        # assistant-007: destructive/публикации — грант владельца; confirm
        # агента сам по себе согласием не является. Грантовая проверка ДО
        # check_mcp: без гранта отказ owner_grant_required с авто-заявкой
        # (вместо менее понятного «нужен confirm»). Возврат op == '' значит
        # «грант не требуется / проверка не применялась».
        grant_op = policy.check_mcp_grant(ctx, req.server, req.tool,
                                          req.arguments)
        # живой грант заменяет confirm агента: согласие уже дано владельцем
        confirmed = req.confirm or (grant_op != "" and bool(ctx.grant))
        cls = policy.check_mcp(ctx, req.server, req.tool, confirm=confirmed)
    except policy.PolicyDenied as e:
        security.audit("mcp", ok=False, status_code=403, error=e.reason)
        raise HTTPException(403, e.message)
    try:
        res = mcp.call(req.server, req.tool, req.arguments, req.timeout_s)
    except mcp.MCPError as e:
        msg = str(e)
        log.warning("bridge/mcp call 502: сервер %s инструмент %s: %s",
                    req.server, req.tool, msg[:200])
        # 23.11: все 502 дня — «unknown tool»: агент угадывает имя вместо
        # GET /api/bridge/mcp/tools. Подсказываем реальные имена в самом 502,
        # чтобы следующий вызов был сразу верным (список — до 40 имён).
        if "unknown tool" in msg.lower():
            try:
                names = [t.get("name") or "?" for t in
                         mcp.list_tools(req.server, timeout_s=15)]
                if names:
                    # 03.12: одного списка мало — агенты продолжали звать
                    # неверное имя (get_job_log 4 раза за 14 с при реальном
                    # get_job_log_errors). Ближайшие по диффу имена — первыми,
                    # полный список — следом.
                    close = difflib.get_close_matches(req.tool, names, n=2,
                                                      cutoff=0.6)
                    if close:
                        msg += (" | возможно, имелся в виду: %s"
                                % ", ".join(close))
                    msg += (" | доступные инструменты сервера %s: %s"
                            % (req.server, ", ".join(names[:40])))
            except Exception:
                pass  # подсказка не должна ломать сам 502
        elif "http error 429" in msg.lower():
            # 07.12: 4 из 6 MCP-502 дня — jit «HTTP Error 429: Too Many
            # Requests» при разовых вызовах в разных задачах. Подсказываем
            # бэкофф прямо в 502, чтобы агент не долбил повторами.
            msg += (" | HTTP 429 (rate limit внешней системы) — повторите "
                    "с бэкоффом (например, через 60 с), не сразу")
        raise HTTPException(502, msg)
    res["policy_class"] = cls
    res["grant_op"] = grant_op
    # one-shot публикация использована: повторная потребует нового согласия
    if grant_op and ctx.grant.get("one_shot"):
        policy.consume_grant(str(ctx.grant.get("id") or ""))
    # ответ инструмента — недоверенные данные: помечаем injection-паттерны
    return _untrusted_of(res, str(res.get("text") or ""),
                         req.server + ":" + req.tool)


_SAY_VOICES_TTL_S = 300  # say -v ? стоит ~50 мс, но кэш всё равно честнее
_say_voices_cache: dict = dict(ts=0.0, voices=[])


def installed_say_voices() -> list:
    """Установленные системные голоса macOS (say -v ?), кэш 5 минут (T684).

    На не-macOS или при ошибке say — пустой список. Используется
    /api/system/say-voices и резолвом голоса в _spawn_say.
    """
    now = time.time()
    if now - _say_voices_cache["ts"] < _SAY_VOICES_TTL_S:
        return _say_voices_cache["voices"]
    try:
        p = subprocess.run(["say", "-v", "?"], capture_output=True, text=True,
                           timeout=5)
        if p.returncode != 0:
            raise RuntimeError((p.stderr or "say failed")[:120])
        lines = p.stdout.splitlines()
    except (OSError, subprocess.SubprocessError, RuntimeError):
        lines = []
    voices = []
    for line in lines:
        # «Milena              ru_RU    # Люблю говорить по-русски.»
        m = re.match(r"^(.+?)\s{2,}(\S+)\s*(?:#\s*(.*))?$", line.strip())
        if m:
            voices.append(dict(name=m.group(1).strip(), lang=m.group(2),
                               sample=(m.group(3) or "").strip()))
    _say_voices_cache.update(ts=now, voices=voices)
    return voices


# Мужские русские системные голоса macOS (T684: фолбэк сохраняет род
# выбранного нейроголоса — для «Дмитрия» ищем мужской голос, а не Milena).
_MALE_RU_SAY_RE = re.compile(
    r"yuri|yuriy|maxim|dmitry|dmitriy|pavel|aleksandr|alexander|artemiy|ivan|filipp",
    re.IGNORECASE)


def _resolve_say_voice(voice: str) -> str:
    """Резолв имени голоса say (T684, уточнение владельца): в диагностике
    «голос say» — тот же список, что у нейроголоса (нейро-id вроде
    «ru-RU-SvetlanaNeural»), поэтому неустановленное имя заменяем ближайшим
    установленным русским системным голосом — с сохранением рода: мужские
    нейро-id («ru-RU-DmitryNeural») резолвим в мужской русский голос, если
    он установлен. Без say (не-macOS) имя уходит как есть; macOS иначе
    молча подставила бы голос по умолчанию."""
    voices = installed_say_voices()
    if not voices or any(v["name"] == voice for v in voices):
        return voice
    ru = [v["name"] for v in voices if v["lang"].lower().startswith("ru")]
    male = next((n for n in ru if _MALE_RU_SAY_RE.search(n)), None)
    # «Светлана»/женское нейро-имя — женский голос (первый русский);
    # мужское — мужской, при отсутствии мужского — первый русский.
    want_male = not voice.lower().startswith("ru-ru-svetlana")
    resolved = (male if want_male else None) or (ru[0] if ru else None)
    if resolved and resolved != voice:
        log.info("say voice %r не установлен — говорим %r", voice, resolved)
        return resolved
    return voice


def _spawn_say(text: str, voice: str, rate: int) -> int:
    """Запускает озвучку текста голосом macOS в фоне.

    Пишется временный файл в state/runtime; `say` читает его через динамик
    машины владельца. Процесс отсоединён (start_new_session) — эндпоинт
    отвечает сразу, не дожидаясь конца озвучки (длинные тексты не упираются
    в таймаут). Голос резолвится через _resolve_say_voice (T684).
    """
    voice = _resolve_say_voice(voice)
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
    _pcheck(_policy_ctx(request, req), policy.CLASS_EXTERNAL, "bridge/tts")
    text = (req.text or "").strip()
    if not text:
        raise HTTPException(400, "text required")
    pid = _spawn_say(text, req.voice or "Milena", req.rate or 155)
    return {"ok": True, "pid": pid}

# --- Типизированный путь исполнения (этап 01/T513) ---------------------------

class ToolCallReq(BaseModel):
    tool: str = Field(max_length=128)
    args: dict = {}
    agent: str = Field(default="", max_length=64)
    task: str = Field(default="", max_length=64)


@router.post("/tools/call")
def bridge_tools_call(req: ToolCallReq, request: Request) -> dict:
    """Вызов инструмента из реестра (server/tools): проверка аргументов по
    схеме + Policy Engine по классу побочных эффектов. Это основной
    контролируемый путь исполнения; произвольный shell (/exec) — High Risk
    с отдельной политикой."""
    security.require_bridge_access(request, "tools.call")
    from server.tools import registry
    t = registry.TOOLS.get(req.tool)
    if t is None:
        raise HTTPException(404, "unknown tool: " + req.tool)
    ok, err = registry.validate_args(t, req.args)
    if not ok:
        raise HTTPException(400, err)
    _pcheck(_policy_ctx(request, req), registry.tool_class(req.tool, req.args),
            "tools/" + req.tool)
    res = registry.dispatch(req.tool, req.args,
                            ctx=dict(task_id=req.task, on_line=None))
    result_text = "" if res.get("result") is None else str(res.get("result"))
    # ответ инструмента — недоверенные данные
    return _untrusted_of(res, result_text[:4000], req.tool)
