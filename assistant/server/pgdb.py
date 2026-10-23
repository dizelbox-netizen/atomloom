"""Инструмент работы с PostgreSQL (/api/bridge/db + tool db_query).

Подключения задаются переменными окружения ASSISTANT_DB_<ИМЯ> (postgres DSN,
секреты — в .env, не логируются). Псевдоним «default» — ASSISTANT_DB_DEFAULT.
В запросе можно передать и прямой DSN (conn="postgres://..."), он не сохраняется.

Безопасность: по умолчанию ТОЛЬКО чтение (один оператор SELECT/SHOW/WITH/
EXPLAIN/VALUES/TABLE); запись (INSERT/UPDATE/DELETE/DDL) — при явном
write=true в запросе ИЛИ в конфиге подключения (ASSISTANT_DB_<ИМЯ>_WRITE=1).
Statement timeout через таймер отмены, лимит строк в ответе; ошибки из
драйвера маскируются (пароль из DSN не попадает в ответ).
"""
from __future__ import annotations

import os
import re
import threading
import time
from typing import Any

import httpx
import psycopg2
import psycopg2.extras

from server import config

# Генерация плана (EXPLAIN) и служебные операторы чтения
_READONLY_RE = re.compile(r"^\s*(select|show|with|explain|values|table)\b", re.I)
# Что-то, что меняет данные/схему — требует write=true
_WRITE_RE = re.compile(
    r"^\s*(insert|update|delete|merge|create|alter|drop|truncate|"
    r"grant|revoke|comment|vacuum|analyze|reindex|refresh|call|do|copy)\b", re.I)

_MAX_ROWS_DEFAULT = 1000
_TIMEOUT_S_DEFAULT = 30
_TIMEOUT_S_MAX = 120


class DBError(ValueError):
    pass


def _mask_dsn(text: str) -> str:
    """Убирает пароль из строки подключения в тексте ошибки."""
    return re.sub(r"(://[^:/\s]+:)[^@/\s]+(@)", r"\1***\2", str(text))


# --- Динамический кластер oms-shard (256 шардов, 129–384) --------------------
# Алиас вида «oms-shard-<N>» или «oms-shard-<N>@<stg|prod>>» резолвится в
# master-хост через warden на лету (кэш 5 мин — IP меняются при фейловере).
# Креды общие для кластера: ASSISTANT_DB_OMS_SHARD_USER / _PASSWORD в .env,
# окружение по умолчанию — ASSISTANT_DB_OMS_SHARD_ENV (stg).

_SHARD_RE = re.compile(r"^oms-shard-(\d+)(@(stg|prod))?$")
_WARDEN_BASE = {"stg": "https://warden.platform.stg.s.o3.ru",
                "prod": "https://warden.platform.prod.s.o3.ru"}
_SHARD_DSN_CACHE: dict[str, tuple[float, str]] = {}
_SHARD_DSN_TTL_S = 300.0


def _resolve_shard(n: int, env: str) -> str:
    key = f"{env}:{n}"
    now = time.monotonic()
    hit = _SHARD_DSN_CACHE.get(key)
    if hit and now - hit[0] < _SHARD_DSN_TTL_S:
        return hit[1]
    user = os.environ.get("ASSISTANT_DB_OMS_SHARD_USER", "")
    pwd = os.environ.get("ASSISTANT_DB_OMS_SHARD_PASSWORD", "")
    if not user or not pwd:
        raise DBError(
            "oms-shard: задайте ASSISTANT_DB_OMS_SHARD_USER и "
            "ASSISTANT_DB_OMS_SHARD_PASSWORD в .env")
    base = _WARDEN_BASE.get(env)
    if not base:
        raise DBError(f"oms-shard-{n}: неизвестное окружение «{env}» (stg|prod)")
    url = f"{base}/endpoints?service=oms-shard-{n}.pg:bouncer"
    try:
        resp = httpx.get(url, timeout=5.0, verify=False)
        arr = resp.json()
    except Exception as e:  # warden недоступен — честная ошибка, не падение
        raise DBError(f"oms-shard-{n}@{env}: warden недоступен: {type(e).__name__}")
    if not isinstance(arr, list) or not arr:
        raise DBError(f"oms-shard-{n}@{env}: warden не знает такой шард "
                      f"(кластер oms-shard, диапазон 129–384)")
    masters = [e for e in arr if e.get("Role") == "master"]
    if not masters:
        raise DBError(f"oms-shard-{n}@{env}: master не найден в ответе warden")
    dsn = f"postgres://{user}:{pwd}@{masters[0]['Address']}/oms-shard-{n}"
    _SHARD_DSN_CACHE[key] = (now, dsn)
    return dsn


def dsn_for(alias: str) -> str | None:
    """DSN подключения по псевдониму: статические из ASSISTANT_DB_<ИМЯ>,
    динамические — шарды oms-shard-<N>[@env] через warden."""
    if not alias:
        alias = "default"
    m = _SHARD_RE.match(alias)
    if m:
        env = m.group(3) or os.environ.get("ASSISTANT_DB_OMS_SHARD_ENV", "stg")
        return _resolve_shard(int(m.group(1)), env)
    key = "ASSISTANT_DB_" + re.sub(r"[^A-Z0-9_]", "_", alias.upper())
    return os.environ.get(key)


def connections() -> list[dict]:
    """Список настроенных подключений по псевдонимам (БЕЗ паролей)."""
    out = []
    for key, val in sorted(os.environ.items()):
        m = re.match(r"^ASSISTANT_DB_([A-Z0-9_]+)$", key)
        if not m or not val:
            continue
        alias = m.group(1).lower()
        # user@host/db — для витрины, без секрета
        safe = _mask_dsn(val)
        writable = os.environ.get(f"ASSISTANT_DB_{m.group(1)}_WRITE", "") == "1"
        out.append({"alias": alias, "dsn": safe, "write": writable})
    return out


def _enforce_mode(sql: str, write: bool, alias: str) -> None:
    """Одно выражение; по умолчанию только чтение."""
    body = sql.strip().rstrip(";")
    # Много выражений запрещены всегда (упрощает контроль)
    if ";" in body:
        raise DBError("запрещено несколько выражений — выполните по одному")
    env_write = os.environ.get(
        "ASSISTANT_DB_" + re.sub(r"[^A-Z0-9_]", "_", (alias or "default").upper()) + "_WRITE",
        "") == "1"
    if _WRITE_RE.match(body) or not _READONLY_RE.match(body):
        if not (write or env_write):
            raise DBError(
                "оператор записи/неизвестный тип запрещён: инструмент по умолчанию "
                "read-only; повторите с write=true или задайте ASSISTANT_DB_<ИМЯ>_WRITE=1")


def run_query(conn: str, sql: str, params: list | None = None, *,
              write: bool = False, timeout_s: int = _TIMEOUT_S_DEFAULT,
              max_rows: int = _MAX_ROWS_DEFAULT) -> dict:
    """Выполняет одно выражение SQL, возвращает columns/rows/rowcount."""
    if not sql or not sql.strip():
        raise DBError("пустой sql")
    timeout_s = max(1, min(int(timeout_s or _TIMEOUT_S_DEFAULT), _TIMEOUT_S_MAX))
    max_rows = max(1, min(int(max_rows or _MAX_ROWS_DEFAULT), 100000))

    dsn = conn if "://" in conn or "=" in conn else (dsn_for(conn) or "")
    if not dsn:
        raise DBError(
            f"подключение «{conn or 'default'}» не настроено: задайте переменную "
            f"окружения ASSISTANT_DB_<ИМЯ> (postgres DSN) в .env")

    _enforce_mode(sql, write, conn if "://" not in conn else "")

    result: dict[str, Any] = {}
    cancelled = threading.Event()

    def _cancel():
        # по таймауту отменяем выполняющийся запрос на сервере
        try:
            if not cancelled.is_set():
                pg.cancel()
        except Exception:
            pass

    pg = None
    timer: threading.Timer | None = None
    try:
        pg = psycopg2.connect(dsn, connect_timeout=10,
                              options=f"-c statement_timeout={timeout_s * 1000}")
        pg.set_session(readonly=not (write or _WRITE_RE.match(sql) is not None))
        timer = threading.Timer(timeout_s + 2, _cancel)
        timer.daemon = True
        timer.start()
        with pg.cursor(cursor_factory=psycopg2.extras.RealDictCursor) as cur:
            cur.execute(sql, params or None)
            if cur.description is not None:
                rows = cur.fetchmany(max_rows)
                result["columns"] = [d.name for d in cur.description]
                result["rows"] = rows
                result["rowcount"] = len(rows)
                result["truncated"] = cur.rowcount in (-1, None) and len(rows) == max_rows
            else:
                pg.commit()
                result["rowcount"] = cur.rowcount
                result["columns"], result["rows"] = [], []
        result["ok"] = True
        return result
    except DBError:
        raise
    except psycopg2.Error as e:
        raise DBError(_mask_dsn(str(e).splitlines()[0] if str(e) else "ошибка PostgreSQL"))
    except Exception as e:
        raise DBError(_mask_dsn(f"{type(e).__name__}: {e}"))
    finally:
        cancelled.set()
        if timer:
            timer.cancel()
        if pg:
            pg.close()


# --- Инструмент автономного движка (реестр tools) ---------------------------

def _tool_handler(args: dict, ctx: dict):
    return run_query(
        conn=str(args.get("conn") or "default"),
        sql=str(args.get("sql") or ""),
        params=args.get("params"),
        write=bool(args.get("write", False)),
        timeout_s=int(args.get("timeout_s") or _TIMEOUT_S_DEFAULT),
        max_rows=int(args.get("max_rows") or _MAX_ROWS_DEFAULT),
    )


def register_tool() -> None:
    from server.tools.registry import register
    register(
        "db_query",
        "Выполнить SQL к PostgreSQL (/api/bridge/db). По умолчанию read-only; "
        "запись — write=true. Подключения: ASSISTANT_DB_<ИМЯ> в .env (или DSN в conn).",
        {"conn": {"type": "string", "description": "псевдоним подключения или DSN"},
         "sql": {"type": "string"},
         "params": {"type": "array"},
         "write": {"type": "boolean"},
         "timeout_s": {"type": "integer"},
         "max_rows": {"type": "integer"}},
        ["sql"],
    )(_tool_handler)
