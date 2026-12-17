"""Read-only projections for the board. Markdown and the result registry win."""
import json
import sqlite3
import threading
import time
from contextlib import closing
from dataclasses import dataclass
from pathlib import Path

from server import config, store

_lock = threading.Lock()
_root = None
_rows = {}
_generation = object()


@dataclass(frozen=True)
class BoardSnapshot:
    generation: object
    versions: dict | None
    results_stamp: str
    checked: float
    data: tuple


_snapshot: BoardSnapshot | None = None


def invalidate():
    # Can be called while a writer holds the Markdown lock. No lock inversion.
    global _generation
    _generation = object()


def _stamp(st):
    return f"{st.st_ino}:{st.st_mtime_ns}:{st.st_ctime_ns}:{st.st_size}"


def _verification_stamp(card):
    if card.get("verification") != "verified":
        return ""
    tid = str(card.get("id", ""))
    if not tid or Path(tid).name != tid or tid.startswith("."):
        return ""
    try:
        return _stamp((config.RESULTS / (tid + ".json")).stat())
    except OSError:
        return "missing"


def read(project, *, reuse=False):
    """Stat each file once. Load only new versions, including out-of-band edits."""
    global _root, _rows, _snapshot
    root = (str(config.TASKS), str(config.ASSISTANT_DB_DIR), str(config.RESULTS))
    with _lock:
        generation = _generation
        observed = store.observed_tasks() if reuse else None
        previous = _snapshot if _root == root else None
        now = time.monotonic()
        try:
            results_stamp = _stamp(config.RESULTS.stat())
        except OSError:
            results_stamp = "missing"
        # Штатная запись результатов идёт через replace, меняющий каталог.
        # Для прямой правки на месте дополнительно сверяем файлы раз в 3 с.
        reuse_markers = (reuse and previous is not None and previous.results_stamp == results_stamp
                         and now - previous.checked < 3)
        if (reuse_markers and previous.generation is generation and observed
                and previous.versions is observed.versions):
            return previous.data
        config.ASSISTANT_DB_DIR.mkdir(parents=True, exist_ok=True)
        with closing(sqlite3.connect(config.ASSISTANT_DB_DIR / "board-v2.db", timeout=1)) as conn:
            if _root != root:
                conn.execute("create table if not exists cards (path text primary key, "
                             "stamp text, version text, marker text, card text)")
                _rows = {p: (s, v, m, json.loads(c)) for p, s, v, m, c in conn.execute(
                    "select path,stamp,version,marker,card from cards")}
                _root = root
                _snapshot = None
            rows = {}
            changes = []
            for path, st in (observed.files if observed else store.task_files()):
                name = str(path)
                stamp = _stamp(st)
                old = _rows.get(name)
                if old and old[0] == stamp and (reuse_markers or not old[2] or old[2] == _verification_stamp(
                        {"id": old[3]["id"], "verification": "verified"})):
                    rows[name] = old
                    continue
                try:
                    task = store._parse_task_cached(path, file_version=True, stat=st)
                except OSError:
                    continue
                if not task.get("id"):
                    continue
                version = task.pop("_file_version")
                marker = _verification_stamp(task)
                card = project(task)
                rows[name] = (stamp, version, marker, card)
                changes.append((name, stamp, version, marker,
                                json.dumps(card, ensure_ascii=False, separators=(",", ":"))))
            gone = _rows.keys() - rows.keys()
            if changes or gone:
                with conn:
                    conn.executemany("delete from cards where path=?", ((key,) for key in gone))
                    conn.executemany("insert or replace into cards values(?,?,?,?,?)", changes)
            _rows = rows
            if previous and not changes and not gone:
                result = previous.data
            else:
                ordered = sorted(rows.values(), key=lambda row: row[3].get("updated") or "", reverse=True)
                result = [r[3] for r in ordered], [(c["id"], v, c.get("verification"))
                                                   for _, v, _, c in ordered]
            _snapshot = BoardSnapshot(generation, observed.versions if observed else None, results_stamp,
                                      previous.checked if reuse_markers else now, result)
            return result
