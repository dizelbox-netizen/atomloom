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
import time
from contextlib import closing, contextmanager
from pathlib import Path

from server import config

DB = config.ASSISTANT_DB_DIR / "tasks.index.db"
_LOCK = threading.RLock()
# До сверки старой базы и после сторонней записи используем JOIN по id.
# В проверенной базе rowid позволяет FTS вернуть ссылки без загрузки журналов.
_aligned_revision = None


def _connect() -> sqlite3.Connection:
    DB.parent.mkdir(parents=True, exist_ok=True)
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


def _reader(timeout=1.0):
    # Писатель при закрытии последнего соединения переносит WAL в базу.
    # Читатель mode=ro не инициирует этот перенос и не меняет версию кэша.
    return sqlite3.connect(DB.resolve().as_uri() + "?mode=ro", uri=True, timeout=timeout)


@contextmanager
def _search_reader():
    with _LOCK:
        if _aligned_revision == revision():
            with closing(_reader()) as conn:
                yield conn, True
        else:
            # Пустая или старая база до фоновой сверки.
            with _db() as conn:
                _ensure(conn)
                yield conn, False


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
    create table if not exists startup_versions (id text primary key, version text);
    create index if not exists idx_tasks_status_updated
      on tasks(status, updated desc);
    create index if not exists idx_tasks_updated
      on tasks(updated desc);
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


# Журнал крупной задачи вырастает до >1 МБ; токенизировать его целиком на
# каждое изменение — сотни миллисекунд чистого питона и SQLite под общим
# локом записи (инцидент T4045 — фризы очереди на десятки секунд).
# В поисковый текст берём только свежий хвост журнала.
JOURNAL_INDEX_TAIL = 200_000


def searchable_text(task: dict, *, include_journal: bool = True) -> str:
    """Owner search includes the saved result and journal, not only the brief."""
    from server import store
    parts = [str(task.get(key) or "") for key in ("id", "title", "result")]
    journal = []
    task_id = str(task.get("id") or "")
    if include_journal and task_id and Path(task_id).name == task_id and not task_id.startswith(".env"):
        path = store._task_path(task_id)
        try:
            if path.resolve().is_relative_to(config.TASKS.resolve()):
                raw = path.read_text(encoding="utf-8")
                body = raw.split("\n---\n", 1)[1] if raw.startswith("---") and "\n---\n" in raw else raw
                from server.task_sections import sections
                journal = [body[section.content:section.end][-JOURNAL_INDEX_TAIL:]
                           for section in sections(body)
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
            stamps.append((stat.st_ino, stat.st_mtime_ns, stat.st_size) if stat.st_size else None)
        except OSError:
            stamps.append(None)
    return (str(DB), *stamps)


@contextmanager
def _index_write(*, reconcile=False):
    """Переносим отметку сверки только после успешного коммита и закрытия WAL."""
    global _aligned_revision
    with _LOCK:
        aligned = reconcile or _aligned_revision == revision()
        with _db() as conn:
            _ensure(conn)
            yield conn, aligned
        if aligned:
            _aligned_revision = revision()


def _sync_task(conn: sqlite3.Connection, task: dict, *, aligned: bool, text: str | None = None) -> None:
    row = _row(task)
    conn.execute(
        "insert into tasks(id,status,kind,text,tags,created,updated,history) "
        "values(?,?,?,?,?,?,?,?) on conflict(id) do update set "
        "status=excluded.status, kind=excluded.kind, text=excluded.text, "
        "tags=excluded.tags, created=excluded.created, updated=excluded.updated, "
        "history=excluded.history where (status,kind,text,tags,created,updated,history) "
        "is not (excluded.status,excluded.kind,excluded.text,excluded.tags,"
        "excluded.created,excluded.updated,excluded.history)", row)
    # В FTS5 поле id не индексируется. После пересборки rowid обеих
    # таблиц совпадают, поэтому при heartbeat проверяем одну строку.
    # Сравниваем и текст журнала: он может измениться без новой ревизии.
    key = conn.execute("select rowid from tasks where id=?", (row[0],)).fetchone()[0]
    if text is None:
        text = searchable_text(task)
    current = conn.execute(
        "select id, text=? and tags=? from tasks_fts where rowid=?",
        (text, row[4], key)).fetchone()
    if current and current[0] == row[0]:
        if current[1]:
            return
        conn.execute("delete from tasks_fts where rowid=?", (key,))
    elif not aligned:
        # Старый индекс мог назначить другой rowid. Чужую запись
        # не заменяем, даже если её номер совпал с новой задачей.
        conn.execute("delete from tasks_fts where id=?", (row[0],))
        if current:
            key = None
    conn.execute("insert into tasks_fts(rowid,id,text,tags) values(?,?,?,?)",
                 (key, row[0], text, row[4]))


def upsert_task(task: dict) -> None:
    if not task or not task.get("id"):
        return
    with _index_write() as (conn, aligned):
        _sync_task(conn, task, aligned=aligned)
        conn.execute("delete from startup_versions where id=?", (task["id"],))


def remove_task(task_id: str) -> None:
    with _index_write() as (conn, aligned):
        conn.execute("delete from startup_versions where id=?", (task_id,))
        if aligned:
            conn.execute("delete from tasks_fts where rowid=(select rowid from tasks where id=?)", (task_id,))
        else:
            conn.execute("delete from tasks_fts where id=?", (task_id,))
        conn.execute("delete from tasks where id=?", (task_id,))


def rebuild(*, attempts: int = 3) -> int:
    """Пересборка индекса из хранилища.

    При старте сервера конкурирующий процесс (двойной спавн при рестарте,
    событие 07.12 14:48: два uvicorn стартовали в одну секунду) может держать
    блокировку tasks.index.db дольше sqlite-timeout — тогда «delete from tasks»
    падает «database is locked» и срывает ВЕСЬ старт. Ретраим короткую полосу,
    поскольку блокировка двойного старта освобождается за секунды.
    """
    from server import store
    for attempt in range(max(1, attempts)):
        try:
            with store._WRITE_LOCK, _LOCK:
                return _rebuild_locked()
        except sqlite3.OperationalError as e:
            if "database is locked" not in str(e).lower() or attempt == attempts - 1:
                raise
            time.sleep(1.5)


def _rebuild_locked() -> int:
    from server import store
    tasks = store.list_tasks(queue_order=False)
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
    with _index_write(reconcile=True) as (conn, _):
        # Полное удаление FTS заново токенизирует каждый старый журнал,
        # даже если ни один файл не менялся. За одну транзакцию убираем
        # осиротевшие строки и проверяем содержимое остальных по rowid.
        conn.execute("begin immediate")
        conn.execute("delete from startup_versions")
        existing = dict(conn.execute("select rowid,id from tasks"))
        invalid = [(key,) for key, tid in conn.execute("select rowid,id from tasks_fts")
                   if tid not in dedup or existing.get(key) != tid]
        conn.executemany("delete from tasks_fts where rowid=?", invalid)
        conn.executemany("delete from tasks where rowid=?",
                         ((key,) for key, tid in existing.items() if tid not in dedup))
        for task in dedup.values():
            _sync_task(conn, task, aligned=True)
    return len(dedup)


def search_refs(query: str, *, status: str | None = None, limit: int = 50) -> list[tuple[str, str]]:
    """FTS-поиск; при пустом/некорректном запросе возвращает свежие задачи."""
    with _search_reader() as (conn, aligned):
        query = (query or "").strip()
        if not query:
            sql = "select id,updated from tasks where ? is null or status=? order by updated desc limit ?"
            rows = conn.execute(sql, (status, status or "", limit)).fetchall()
        else:
            # quoted FTS phrase avoids syntax errors from user punctuation
            phrase = '"' + query.replace('"', '""') + '"'
            join_key = "rowid" if aligned else "id"
            sql = (f"select tasks.id,tasks.updated from tasks_fts join tasks on tasks.{join_key}=tasks_fts.{join_key} "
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
                    rows = conn.execute(sql, (and_q, status, status or "", limit)).fetchall()
                if not rows:
                    return []
        return [(r[0], r[1]) for r in rows]


def search(query: str, *, status: str | None = None, limit: int = 50) -> list[dict]:
    from server import store
    out = []
    for tid, _ in search_refs(query, status=status, limit=limit):
        t = store.read_task(tid)
        if not t:
            continue
        if status and t.get("status") != status:
            continue
        out.append(t)
    return out


def startup_stats() -> dict:
    """Read the last committed counts while FTS reconciles under the writer lock."""
    try:
        with closing(_reader(0.05)) as conn:
            counts = dict(conn.execute("select status, count(*) from tasks group by status"))
            return {"db": str(DB), "tasks": sum(counts.values()), "by_status": counts}
    except (OSError, sqlite3.Error):
        # Первая загрузка или создание схемы. Полный снимок будет после сверки.
        return {"db": str(DB), "by_status": {}}


def stats() -> dict:
    try:
        # В WAL статистика читает последнюю подтверждённую версию независимо
        # от долгого MATCH или обновления индекса в другом потоке.
        with closing(_reader(0.1)) as conn:
            conn.execute("begin")
            by_status = dict(conn.execute("select status, count(*) from tasks group by status"))
            total = sum(by_status.values())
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


def refresh_startup(stop: threading.Event) -> None:
    """Reconcile a persisted index in the background without monopolizing writes.

    A source can change during the scan. Re-read it under the normal write
    lock before publishing, or let the watcher handle a newer revision.
    """
    from server import store
    with _index_write(reconcile=True) as (conn, _):
        existing = dict(conn.execute("select rowid,id from tasks"))
        invalid = [(key,) for key, tid in conn.execute("select rowid,id from tasks_fts")
                   if existing.get(key) != tid]
        conn.executemany("delete from tasks_fts where rowid=?", invalid)
        versions = dict(conn.execute(
            "select v.id,v.version from startup_versions v join tasks t on t.id=v.id "
            "join tasks_fts f on f.rowid=t.rowid and f.id=v.id"))
        previous = {row[0] for row in conn.execute("select id from tasks")}
    tasks = store.list_tasks(file_version=True, queue_order=False)
    if stop.is_set():
        return
    current = {t["id"] for t in tasks}
    for tid in previous - current:
        if stop.is_set():
            return
        with store._WRITE_LOCK:
            if not store.read_task(tid):
                remove_task(tid)
    global _aligned_revision
    with _db() as conn:
        _ensure(conn)
        for task in tasks:
            if stop.is_set():
                return
            tid = task["id"]
            if versions.get(tid) == task["_file_version"]:
                continue
            text = searchable_text(task)
            with store._WRITE_LOCK, _LOCK, conn:
                fresh = store.read_task(tid, file_version=True)
                if not fresh or fresh["_file_version"] != task["_file_version"]:
                    continue
                _sync_task(conn, fresh, aligned=True, text=text)
                conn.execute("insert or replace into startup_versions values(?,?)",
                             (tid, fresh["_file_version"]))
    # Последний commit и закрытие соединения могли перенести WAL в базу.
    with _LOCK:
        _aligned_revision = revision()


def page_texts(ids: list[str]) -> dict:
    """Fetch journal matches by rowid, releasing SQLite before formatting snippets."""
    if not ids:
        return {}
    with closing(_reader()) as conn:
        return dict(conn.execute(
            "select t.id,f.text from tasks t join tasks_fts f on t.rowid=f.rowid and t.id=f.id "
            "where t.id in (" + ",".join("?" for _ in ids) + ")", ids))
