"""Персистентный TTL-кэш (SQLite/WAL) для внешних и тяжёлых запросов."""
from __future__ import annotations

import hashlib
import json
import sqlite3
import threading
import time
from typing import Any

from server import config

_LOCK = threading.RLock()


def _connect() -> sqlite3.Connection:
    config.META.mkdir(parents=True, exist_ok=True)
    conn = sqlite3.connect(config.CACHE_DB, timeout=10)
    conn.execute("pragma journal_mode=wal")
    conn.execute("pragma synchronous=normal")
    conn.execute("""
      create table if not exists cache (
        key text primary key,
        value text not null,
        expires_at real not null,
        created_at real not null,
        hits integer not null default 0
      )
    """)
    return conn


def key(*parts: Any) -> str:
    raw = json.dumps(parts, ensure_ascii=False, sort_keys=True, default=str)
    return hashlib.sha256(raw.encode("utf-8")).hexdigest()


def get(k: str) -> Any | None:
    with _LOCK, _connect() as conn:
        conn.execute("delete from cache where expires_at <= ?", (time.time(),))
        row = conn.execute(
            "select value, expires_at from cache where key=?", (k,)).fetchone()
        if not row:
            return None
        value, expires_at = row
        if expires_at <= time.time():
            conn.execute("delete from cache where key=?", (k,))
            return None
        conn.execute("update cache set hits=hits+1 where key=?", (k,))
        try:
            return json.loads(value)
        except json.JSONDecodeError:
            return value


def set_value(k: str, value: Any, ttl_s: int | None = None) -> None:
    ttl = int(ttl_s or config.CACHE_DEFAULT_TTL_S)
    now = time.time()
    with _LOCK, _connect() as conn:
        conn.execute(
            "insert into cache(key,value,expires_at,created_at,hits) "
            "values(?,?,?,?,0) on conflict(key) do update set "
            "value=excluded.value, expires_at=excluded.expires_at, "
            "created_at=excluded.created_at",
            (k, json.dumps(value, ensure_ascii=False), now + ttl, now))
        # мягкая очистка по объёму: сначала наименее используемые/старые
        count = conn.execute("select count(*) from cache").fetchone()[0]
        if count > config.CACHE_MAX_ENTRIES:
            conn.execute("""
              delete from cache where key in (
                select key from cache order by hits asc, created_at asc limit ?
              )
            """, (count - config.CACHE_MAX_ENTRIES,))


def get_or_set(k: str, factory, *, ttl_s: int | None = None) -> tuple[Any, bool]:
    cached = get(k)
    if cached is not None:
        return cached, True
    value = factory()
    set_value(k, value, ttl_s)
    return value, False


def delete_prefix(prefix: str) -> int:
    with _LOCK, _connect() as conn:
        cur = conn.execute("delete from cache where key like ?", (prefix + "%",))
        return cur.rowcount


def clear() -> int:
    with _LOCK, _connect() as conn:
        cur = conn.execute("delete from cache")
        return cur.rowcount


def stats() -> dict:
    with _LOCK, _connect() as conn:
        conn.execute("delete from cache where expires_at <= ?", (time.time(),))
        total, hits = conn.execute(
            "select count(*), coalesce(sum(hits),0) from cache").fetchone()
        return {"db": str(config.CACHE_DB), "entries": int(total), "hits": int(hits)}
