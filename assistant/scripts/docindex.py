#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""docindex — локальный полнотекстовый индекс документации (SQLite FTS5).

Задача 2026-10-23-T221: поисковый индекс по документации Confluence
(список пространств — state/knowledge/doc-spaces-top500.json) для решения
задач, ответов по дежурству и проверки автодокументации.

Использование:
  docindex.py add-file <pages.jsonl>          — добавить страницы из JSONL
      (строки: {"id","space","title","url","text","updated"})
  docindex.py search "весовые товары" [-n 5]  — поиск
  docindex.py stats                            — статистика
  docindex.py clear                            — очистить

Индекс: state/databases/confluence/docindex.db
"""
from __future__ import annotations

import json
import os
import re
import sqlite3
import sys
from pathlib import Path

STATE = Path(os.environ.get("ASSISTANT_STATE_DIR") or Path(__file__).resolve().parents[1] / "state").expanduser()
DB = STATE / "databases" / "confluence" / "docindex.db"


def connect() -> sqlite3.Connection:
    if (STATE / "knowledge/docindex/docindex.db").exists():
        raise RuntimeError("Сначала перенесите старый индекс через scripts/data-layout.py")
    DB.parent.mkdir(parents=True, exist_ok=True)
    con = sqlite3.connect(DB)
    con.execute("CREATE VIRTUAL TABLE IF NOT EXISTS pages USING fts5("
                "title, text, space, url, page_id UNINDEXED, updated UNINDEXED)")
    return con


TAG = re.compile(r"<[^>]+>")


def strip_html(html: str) -> str:
    text = TAG.sub(" ", html)
    return re.sub(r"\s+", " ", text).strip()


def _clean(s: str) -> str:
    # Safari/JS может вернуть «сиротские» суррогаты эмодзи — убираем
    return s.encode("utf-8", "ignore").decode("utf-8")


def upsert(con: sqlite3.Connection, p: dict) -> None:
    con.execute("DELETE FROM pages WHERE page_id = ?", (str(p["id"]),))
    con.execute("INSERT INTO pages(title, text, space, url, page_id, updated) "
                "VALUES (?,?,?,?,?,?)",
                (_clean(p.get("title", "")), _clean(p.get("text", "")),
                 _clean(p.get("space", "")), _clean(p.get("url", "")),
                 str(p["id"]), _clean(p.get("updated", ""))))


def cmd_add_file(path: str) -> None:
    con = connect()
    n = 0
    with open(path, encoding="utf-8") as f:
        for line in f:
            line = line.strip()
            if not line:
                continue
            try:
                upsert(con, json.loads(line))
                n += 1
            except (json.JSONDecodeError, KeyError):
                continue
    con.commit()
    print(f"added {n} pages")


def cmd_search(query: str, limit: int = 5) -> None:
    con = connect()
    toks = [t for t in re.findall(r"[\wа-яё]+", query.lower(), re.I)
            if len(t) >= 3]
    if not toks:
        print("пустой запрос")
        return
    # русский без стемминга: префиксные формы (весовые → весов*)
    toks = [t[:6] + "*" if len(t) > 6 else t for t in toks]
    q = " OR ".join(toks)
    try:
        rows = con.execute(
            "SELECT title, snippet(pages, 1, '»', '«', '…', 24), space, url, "
            "bm25(pages) FROM pages WHERE pages MATCH ? ORDER BY bm25(pages) "
            "LIMIT ?", (q, limit)).fetchall()
    except sqlite3.OperationalError as e:
        print(f"ошибка запроса: {e}")
        return
    if not rows:
        print("ничего не найдено")
        return
    for title, snip, space, url, _ in rows:
        print(f"# {title} [{space}]\n  {snip}\n  {url}\n")


def cmd_stats() -> None:
    con = connect()
    total = con.execute("SELECT count(*) FROM pages").fetchone()[0]
    spaces = con.execute("SELECT space, count(*) FROM pages GROUP BY space "
                         "ORDER BY 2 DESC LIMIT 15").fetchall()
    print(f"страниц: {total}")
    for s, c in spaces:
        print(f"  {c:5d}  {s}")


def cmd_clear() -> None:
    con = connect()
    con.execute("DELETE FROM pages")
    con.commit()
    print("очищено")


if __name__ == "__main__":
    if len(sys.argv) < 2:
        print(__doc__)
        sys.exit(1)
    cmd = sys.argv[1]
    if cmd == "add-file" and len(sys.argv) > 2:
        cmd_add_file(sys.argv[2])
    elif cmd == "search" and len(sys.argv) > 2:
        cmd_search(" ".join(sys.argv[2:]),
                   int(sys.argv[-1]) if sys.argv[-1].isdigit() and
                   len(sys.argv) > 3 else 5)
    elif cmd == "stats":
        cmd_stats()
    elif cmd == "clear":
        cmd_clear()
    else:
        print(__doc__)
        sys.exit(1)
