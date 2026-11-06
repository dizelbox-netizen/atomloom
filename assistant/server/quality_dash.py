"""Дашборд качества очереди (T427/P4-17).

Метрики считаются из фактов — истории статусов в файлах задач (history),
никаких LLM-оценок:
- reopen_rate — доля задач за окно, переоткрытых владельцем после done;
- blocked_share — доля заблокированных среди живых (не archived) задач;
- median_solve_s — медиана от первого claim до терминального статуса;
- trend — завершённые (done) задачи по дням за последние 7 суток.

Пустые данные честно дают 0/None — вранья «нет данных = отлично» нет.
"""
from __future__ import annotations

import json
import statistics
from datetime import datetime, timedelta, timezone

from server import store


def _history(t: dict) -> list:
    h = t.get("history") or []
    if isinstance(h, str):
        try:
            h = json.loads(h)
        except (ValueError, TypeError):
            return []
    return h if isinstance(h, list) else []


def _parse(v) -> datetime | None:
    try:
        return store.parse_dt(str(v))
    except (ValueError, TypeError):
        return None


def dashboard(window_days: int = 14) -> dict:
    now = datetime.now(timezone.utc)
    since = now - timedelta(days=window_days)
    tasks = store.list_tasks()
    done = reopened = blocked = solved_known = 0
    solve_times: list[float] = []
    trend: dict[str, int] = {}
    for t in tasks:
        st = str(t.get("status") or "")
        created = _parse(t.get("created"))
        updated = _parse(t.get("updated"))
        hist = _history(t)
        term_at = None
        for e in hist:
            to = str(e.get("to_status") or "")
            at = _parse(e.get("at"))
            if to == "done" and at:
                term_at = at
            if (to == "open" and str(e.get("from_status") or "") == "done"
                    and at and at >= since):
                reopened += 1
        if st == "blocked":
            blocked += 1
        if st == "done":
            if updated and updated >= since:
                done += 1
                day = updated.strftime("%Y-%m-%d")
                trend[day] = trend.get(day, 0) + 1
        if term_at and created:
            first_claim = None
            for e in hist:
                if str(e.get("to_status") or "") == "in_progress":
                    at = _parse(e.get("at"))
                    if at and (first_claim is None or at < first_claim):
                        first_claim = at
            if first_claim and term_at >= first_claim:
                solve_times.append((term_at - first_claim).total_seconds())
                solved_known += 1
    live = [t for t in tasks if str(t.get("status") or "") != "archived"]
    return {
        "window_days": window_days,
        "done": done,
        "reopened": reopened,
        "reopen_rate": round(reopened / max(1, done + reopened), 3),
        "blocked": blocked,
        "blocked_share": round(blocked / max(1, len(live)), 3),
        "median_solve_s": int(statistics.median(solve_times)) if solve_times else None,
        "solved_measured": solved_known,
        "trend": [{"day": d, "done": trend[d]} for d in sorted(trend)],
    }
