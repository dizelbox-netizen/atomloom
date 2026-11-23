"""SQLite/WAL-индекс поверх markdown-хранилища задач.

Markdown остаётся источником правды. Индекс ускоряет поиск/фильтрацию и
обновляется на create/update. Битый/отсутствующий индекс не ломает очередь:
при старте он пересобирается из state/tasks.
"""
from __future__ import annotations

import json
import re
import sqlite3
import threading
from contextlib import contextmanager
from pathlib import Path

from server import config

DB = config.META / "tasks.index.db"
_LOCK = threading.RLock()


def _connect() -> sqlite3.Connection:
    config.META.mkdir(parents=True, exist_ok=True)
    conn = sqlite3.connect(DB, timeout=10)
    conn.execute("pragma journal_mode=wal")
    conn.execute("pragma synchronous=normal")
    return conn


@contextmanager
def _db():
    """Connection context, реально закрывающий соединение (sqlite3 context — только транзакция)."""
    conn = _connect()
    try:
        yield conn
        conn.commit()
    finally:
        conn.close()


def _ensure(conn: sqlite3.Connection) -> None:
    conn.executescript("""
    create table if not exists tasks (
      id text primary key,
      status text not null,
      kind text not null,
      text text not null,
      tags text not null,
      created text not null,
      updated text not null,
      history text not null
    );
    create index if not exists idx_tasks_status_updated
      on tasks(status, updated desc);
    create index if not exists idx_tasks_created
      on tasks(created desc);
    create virtual table if not exists tasks_fts using fts5(
      id unindexed, text, tags, tokenize='unicode61'
    );
    """)
    # миграция T984: в старой базе осталась колонка priority — сносим
    # (в запросах не использовалась, но NOT NULL ломал бы новые вставки)
    cols = [r[1] for r in conn.execute("pragma table_info(tasks)")]
    if "priority" in cols:
        conn.execute("alter table tasks drop column priority")


def _row(t: dict) -> tuple:
    return (
        str(t.get("id") or ""), str(t.get("status") or "open"),
        str(t.get("kind") or "normal"), str(t.get("text") or ""),
        json.dumps(t.get("tags") or [], ensure_ascii=False),
        str(t.get("created") or ""), str(t.get("updated") or ""),
        json.dumps(t.get("history") or [], ensure_ascii=False),
    )


def searchable_text(task: dict) -> str:
    """Owner search includes the saved result and journal, not only the brief."""
    from server import store
    parts = [str(task.get(key) or "") for key in ("id", "title", "result")]
    journal = []
    task_id = str(task.get("id") or "")
    if task_id and Path(task_id).name == task_id and not task_id.startswith(".env"):
        path = store._task_path(task_id)
        try:
            if path.resolve().is_relative_to(config.TASKS.resolve()):
                raw = path.read_text(encoding="utf-8")
                body = raw.split("\n---\n", 1)[1] if raw.startswith("---") and "\n---\n" in raw else raw
                from server.task_sections import sections
                journal = [body[section.content:section.end] for section in sections(body)
                           if section.heading == "## Журнал"]
        except (OSError, UnicodeError):
            pass
    parts.append(str(task.get("text") or ""))
    parts.extend(str(note) for note in task.get("notes") or [])
    parts.extend(journal)
    return "\n".join(part for part in parts if part)


def revision() -> tuple:
    """A cheap cache identity that changes after SQLite/WAL writes."""
    stamps = []
    for path in (Path(DB), Path(str(DB) + "-wal")):
        try:
            stat = path.stat()
            stamps.append((stat.st_mtime_ns, stat.st_size))
        except OSError:
            stamps.append(None)
    return (str(DB), *stamps)


def upsert_task(task: dict) -> None:
    if not task or not task.get("id"):
        return
    with _LOCK, _db() as conn:
        _ensure(conn)
        row = _row(task)
        conn.execute(
            "insert into tasks(id,status,kind,text,tags,created,updated,history) "
            "values(?,?,?,?,?,?,?,?) on conflict(id) do update set "
            "status=excluded.status, kind=excluded.kind, text=excluded.text, "
            "tags=excluded.tags, created=excluded.created, updated=excluded.updated, "
            "history=excluded.history", row)
        conn.execute("delete from tasks_fts where id=?", (row[0],))
        conn.execute("insert into tasks_fts(id,text,tags) values(?,?,?)",
                     (row[0], searchable_text(task), row[4]))


def remove_task(task_id: str) -> None:
    with _LOCK, _db() as conn:
        _ensure(conn)
        conn.execute("delete from tasks where id=?", (task_id,))
        conn.execute("delete from tasks_fts where id=?", (task_id,))


def rebuild() -> int:
    from server import store
    # Store writers acquire these locks in this order. Keep the source
    # snapshot and its publication together so an older rebuild cannot
    # overwrite a newly committed result or note in the index.
    with store._WRITE_LOCK, _LOCK:
        return _rebuild_locked()


def _rebuild_locked() -> int:
    from server import store
    tasks = store.list_tasks()
    # дедуп по id: файл задачи может существовать в двух местах (дубль при
    # ручном копировании); без дедупа executemany ниже падает UNIQUE
    # constraint и валит ВЕСЬ старт сервера (инцидент 23.10, T197).
    # Оставляем запись с самым свежим updated.
    dedup: dict[str, dict] = {}
    for t in tasks:
        tid = str(t.get("id") or "")
        if not tid:
            continue
        prev = dedup.get(tid)
        if prev is None or str(t.get("updated") or "") > str(prev.get("updated") or ""):
            dedup[tid] = t
    tasks = list(dedup.values())
    with _db() as conn:
        _ensure(conn)
        conn.execute("delete from tasks")
        conn.execute("delete from tasks_fts")
        conn.executemany(
            "insert into tasks(id,status,kind,text,tags,created,updated,history) "
            "values(?,?,?,?,?,?,?,?)", [_row(t) for t in tasks])
        conn.executemany("insert into tasks_fts(id,text,tags) values(?,?,?)",
                         [(t.get("id"), searchable_text(t),
                           json.dumps(t.get("tags") or [], ensure_ascii=False))
                          for t in tasks])
    return len(tasks)


def search(query: str, *, status: str | None = None, limit: int = 50) -> list[dict]:
    """FTS-поиск; при пустом/некорректном запросе возвращает свежие задачи."""
    with _LOCK, _db() as conn:
        _ensure(conn)
        query = (query or "").strip()
        if not query:
            sql = "select id from tasks where ? is null or status=? order by updated desc limit ?"
            rows = conn.execute(sql, (status, status or "", limit)).fetchall()
        else:
            # quoted FTS phrase avoids syntax errors from user punctuation
            phrase = '"' + query.replace('"', '""') + '"'
            sql = ("select tasks_fts.id from tasks_fts join tasks on tasks.id=tasks_fts.id "
                   "where tasks_fts match ? and (? is null or tasks.status=?) "
                   "order by rank limit ?")
            rows = conn.execute(sql, (phrase, status, status or "", limit)).fetchall()
            if not rows:
                # Фраза целиком в задачах обычно не встречается (T776):
                # fallback — AND-пересечение токенов запроса, ранжируем
                # bm25-рангом FTS5. Без него многословный запрос не находит
                # задачу, в которой все слова есть, но не подряд.
                toks = [t for t in re.split(r"\W+", query, flags=re.UNICODE) if len(t) >= 2]
                if len(toks) >= 2:
                    and_q = " AND ".join(
                        '"' + t.replace('"', '""') + '"' for t in toks)
                    rows = conn.execute(
                        "select tasks_fts.id from tasks_fts join tasks on tasks.id=tasks_fts.id "
                        "where tasks_fts match ? and (? is null or tasks.status=?) "
                        "order by rank limit ?", (and_q, status, status or "", limit)).fetchall()
                if not rows:
                    return []
        ids = [r[0] for r in rows]
    from server import store
    out = []
    for tid in ids:
        t = store.read_task(tid)
        if not t:
            continue
        if status and t.get("status") != status:
            continue
        out.append(t)
    return out


def stats() -> dict:
    try:
        with _LOCK, _db() as conn:
            _ensure(conn)
            total = conn.execute("select count(*) from tasks").fetchone()[0]
            by_status = dict(conn.execute(
                "select status, count(*) from tasks group by status").fetchall())
            oldest_open = conn.execute(
                "select id,created from tasks where status='open' "
                "order by created asc limit 1").fetchone()
            oldest_running = conn.execute(
                "select id,created from tasks where status='in_progress' "
                "order by created asc limit 1").fetchone()
            recent = conn.execute(
                "select id,status,created,updated,history from tasks "
                "order by updated desc limit 200").fetchall()
        from server import store
        now = store.parse_dt(store.now_iso())

        def age(row):
            if not row:
                return None
            try:
                return max(0.0, (now - store.parse_dt(row[1])).total_seconds())
            except (TypeError, ValueError):
                return None

        claim_latencies = []
        terminal_candidates = []
        for task_id, status, created, updated, raw_history in recent:
            try:
                history = json.loads(raw_history or "[]")
            except (TypeError, json.JSONDecodeError):
                history = []
            for entry in history:
                if not isinstance(entry, dict):
                    continue
                if entry.get("to") != "in_progress" or entry.get("reason") == "lease expired":
                    continue
                try:
                    claim_latencies.append(max(0.0, (
                        store.parse_dt(entry["at"]) - store.parse_dt(created)
                    ).total_seconds()))
                except (KeyError, TypeError, ValueError):
                    pass
                break
            if status in ("done", "blocked", "dropped"):
                terminal_at = updated
                for entry in reversed(history):
                    if isinstance(entry, dict) and entry.get("to") == status:
                        terminal_at = entry.get("at") or updated
                        break
                try:
                    terminal_candidates.append((store.parse_dt(terminal_at), {
                        "id": task_id, "status": status, "at": terminal_at,
                    }))
                except (TypeError, ValueError):
                    pass
        last_terminal = (max(terminal_candidates, key=lambda item: item[0])[1]
                         if terminal_candidates else None)
        return {
            "db": str(DB), "tasks": total, "by_status": by_status,
            "oldest_open": ({"id": oldest_open[0], "age_s": age(oldest_open)}
                            if oldest_open else None),
            "oldest_in_progress": (
                {"id": oldest_running[0], "age_s": age(oldest_running)}
                if oldest_running else None),
            "avg_claim_latency_s": (
                round(sum(claim_latencies) / len(claim_latencies), 1)
                if claim_latencies else None),
            "claim_samples": len(claim_latencies),
            "sampled_tasks": len(recent),
            "last_terminal": last_terminal,
        }
    except Exception as e:
        return {"db": str(DB), "error": str(e)}
