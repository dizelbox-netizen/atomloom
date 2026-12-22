"""Метрики очереди по наблюдаемым фактам, с явным покрытием данных.

Окно — последние window_days суток, включая только события до текущего
времени. done — текущие done по последнему переходу в done; без даты
перехода используется updated, отдельно отмеченный как оценка. Trend по МСК.
reopen_rate считает уникальные задачи: возвращённые после done / задачи
с завершением или возвратом за окно (reopened сохраняет число событий).

first_try_rate исключает задачи с неизвестным числом попыток; возвраты за
пределами окна тоже исключают «с первого раза». История хранит лишь 100
переходов: при достижении лимита точное число попыток и полное время решения
неизвестны. avg_attempts — среднее наблюдаемого max(attempts, claims), без
нулей вместо отсутствующих данных и без заведомо усечённых историй.

owner_interventions — наблюдаемые сообщения владельца и его ручные смены
статуса. Автоматические заметки [rework]/[quality] исключаются; автоматический
reopen с reason «уточнение владельца» не добавляет второе вмешательство к
самому сообщению. Для старых заметок без метки автора сохраняется прежняя
конвенция: немаркированное сообщение считается сообщением владельца.

false_completion_rate — совместимое имя доли наблюдаемых доработок среди
задач с завершёнными проверками. Наличие JSON-результата, outcome=verified
или pending-проверки сами по себе не подтверждают качество. Возврат
владельцем может расширять объём задачи и не считается доказанной ошибкой.
"""
from __future__ import annotations

import json
import re
import statistics
from datetime import datetime, timedelta, timezone
from zoneinfo import ZoneInfo

from server import store


_NOTE_PREFIX = re.compile(
    r"^\s*(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}"
    r"(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})?):\s*")
_CHECKED = {"passed", "failed", "needs_rework"}
_FAILED = {"failed", "needs_rework"}


def _history_data(t: dict) -> tuple[list[dict], bool]:
    raw = t.get("history") or []
    if isinstance(raw, str):
        try:
            raw = json.loads(raw)
        except (ValueError, TypeError):
            return [], True
    if not isinstance(raw, list):
        return [], True
    return [e for e in raw if isinstance(e, dict)], any(
        not isinstance(e, dict) for e in raw)


def _history(t: dict) -> list:
    return _history_data(t)[0]


def _parse(v) -> datetime | None:
    try:
        return store.parse_dt(str(v)).astimezone(timezone.utc)
    except (ValueError, TypeError, OverflowError):
        return None


def _note_owner_ts(note: str):
    m = _NOTE_PREFIX.match(note)
    return _parse(m.group(1)) if m else None


def _is_agent_note(note: str) -> bool:
    """Маркеры автоматической/агентской записи, не сообщения владельца."""
    body = _NOTE_PREFIX.sub("", note).lstrip()
    return body.startswith(("[агент]", "[registry:", "[rework]", "[quality]",
                            "[review]", "[system]", "[система]"))


def _count(value) -> int:
    try:
        return max(0, int(value or 0))
    except (TypeError, ValueError, OverflowError):
        return 0


def _checks(value) -> list[dict]:
    return [c for c in value if isinstance(c, dict)] if isinstance(value, list) else []


def dashboard(window_days: int = 14) -> dict:
    window_days = max(1, min(int(window_days), 60))
    now = datetime.now(timezone.utc)
    since = now - timedelta(days=window_days)
    tasks = store.list_tasks(queue_order=False, use_snapshot=True)
    done = reopened = blocked = terminal_tasks = 0
    checked_done = falsely_completed = done_time_estimated = 0
    first_try_done = retried_done = owner_interventions = 0
    owner_notes = owner_status_changes = system_notes_excluded = 0
    terminal_attempts: list[int] = []
    solve_times: list[float] = []
    trend: dict[str, int] = {}
    reopened_ids: set[str] = set()
    exposed_ids: set[str] = set()
    data_quality = dict(history_missing_tasks=0, history_capped_tasks=0,
                        history_invalid_tasks=0, done_time_unknown=0,
                        result_read_errors=0)

    def in_window(at):
        return at is not None and since <= at <= now

    for t in tasks:
        tid = str(t.get("id") or "")
        st = str(t.get("status") or "")
        hist, invalid = _history_data(t)
        capped = len(hist) >= 100
        data_quality["history_missing_tasks"] += not hist
        data_quality["history_capped_tasks"] += capped
        data_quality["history_invalid_tasks"] += invalid
        claim_episodes = 0
        claims = []
        run_ids = set()
        terminal_dates = []
        ever_reopened = False
        for e in hist:
            to = str(e.get("to") or e.get("to_status") or "")
            frm = str(e.get("from") or e.get("from_status") or "")
            at = _parse(e.get("at"))
            # Будущая запись не является наблюдаемым фактом текущего среза.
            if at is not None and at > now:
                if to == st and frm != st:
                    terminal_dates.append(at)
                continue
            if to == "in_progress":
                run_id = str(e.get("run_id") or "")
                if not run_id or run_id not in run_ids:
                    claim_episodes += 1
                    if at:
                        claims.append(at)
                    if run_id:
                        run_ids.add(run_id)
            if to == st and frm != st and at:
                terminal_dates.append(at)
            if to == "done" and frm != "done" and in_window(at):
                exposed_ids.add(tid)
            if to == "open" and frm == "done":
                ever_reopened = True
                if in_window(at):
                    reopened += 1
                    reopened_ids.add(tid)
                    exposed_ids.add(tid)
            if (str(e.get("actor") or "") == "owner" and in_window(at)
                    and not str(e.get("reason") or "")
                    .startswith("уточнение владельца")):
                owner_interventions += 1
                owner_status_changes += 1
        notes = t.get("notes") or []
        for n in notes if isinstance(notes, list) else []:
            if not isinstance(n, str) or not in_window(_note_owner_ts(n)):
                continue
            if _is_agent_note(n):
                system_notes_excluded += 1
            else:
                owner_interventions += 1
                owner_notes += 1

        if st == "blocked":
            blocked += 1
        if st not in ("done", "blocked"):
            continue
        # updated меняется от заметки/ревью, поэтому при наличии истории
        # не используем его как дату завершения. Legacy fallback виден в API.
        term_at = max(terminal_dates) if terminal_dates else _parse(t.get("updated"))
        if st == "done" and term_at is None:
            data_quality["done_time_unknown"] += 1
        if not in_window(term_at):
            continue
        terminal_tasks += 1
        observed_attempts = max(_count(t.get("attempts")), claim_episodes)
        if observed_attempts > 0 and not capped and not invalid:
            terminal_attempts.append(observed_attempts)
        if terminal_dates and claims and not capped and not invalid:
            first_claim = min(claims)
            if first_claim <= term_at:
                solve_times.append((term_at - first_claim).total_seconds())
        if st != "done":
            continue
        done += 1
        done_time_estimated += not terminal_dates
        exposed_ids.add(tid)
        day = term_at.astimezone(ZoneInfo("Europe/Moscow")).strftime("%Y-%m-%d")
        trend[day] = trend.get(day, 0) + 1
        if ever_reopened or observed_attempts > 1:
            retried_done += 1
        elif claim_episodes == 1 and not capped and not invalid:
            first_try_done += 1

        full = None
        try:
            from server import results as results_engine
            full = results_engine.read_result_full(tid)
        except (OSError, ValueError, KeyError, TypeError):
            data_quality["result_read_errors"] += 1
        full = full if isinstance(full, dict) else {}
        res = full.get("result") if isinstance(full.get("result"), dict) else {}
        meta = full.get("meta") if isinstance(full.get("meta"), dict) else {}
        independent = (res.get("outcome") == "verified"
                       and meta.get("verification_method") == "independent_review"
                       and bool(meta.get("version")) and bool(meta.get("attempt_id"))
                       and meta.get("reviewed_version") == meta.get("version")
                       and meta.get("reviewed_attempt_id") == meta.get("attempt_id"))
        checks = _checks(t.get("quality")) + _checks(res.get("checks"))
        outcome_bad = res.get("outcome") in ("needs_rework", "rejected")
        reworked = _count(t.get("rework_count")) > 0
        checked = independent or outcome_bad or reworked or any(c.get("status") in _CHECKED for c in checks)
        if checked:
            checked_done += 1
            falsely_completed += bool(outcome_bad or reworked or any(
                c.get("status") in _FAILED for c in checks))

    live = [t for t in tasks if str(t.get("status") or "") != "archived"]
    first_try_measured = first_try_done + retried_done
    return {
        "window_days": window_days,
        "window_start": since.isoformat(),
        "window_end": now.isoformat(),
        "trend_timezone": "Europe/Moscow",
        "done": done,
        "done_time_estimated": done_time_estimated,
        "reopened": reopened,
        "reopened_tasks": len(reopened_ids),
        "reopen_denominator": len(exposed_ids),
        "reopen_rate": round(len(reopened_ids) / len(exposed_ids), 3) if exposed_ids else None,
        "first_try_done": first_try_done,
        "first_try_measured": first_try_measured,
        "first_try_unknown": done - first_try_measured,
        "first_try_rate": round(first_try_done / first_try_measured, 3) if first_try_measured else None,
        "retried_done": retried_done,
        "avg_attempts": round(statistics.mean(terminal_attempts), 2) if terminal_attempts else None,
        "attempts_measured": len(terminal_attempts),
        "attempts_unknown": terminal_tasks - len(terminal_attempts),
        "terminal_tasks": terminal_tasks,
        "owner_interventions": owner_interventions,
        "owner_notes": owner_notes,
        "owner_status_changes": owner_status_changes,
        "system_notes_excluded": system_notes_excluded,
        "blocked": blocked,
        "blocked_share": round(blocked / max(1, len(live)), 3),
        "median_solve_s": int(statistics.median(solve_times)) if solve_times else None,
        "solved_measured": len(solve_times),
        "solve_time_unknown": terminal_tasks - len(solve_times),
        "false_completion_rate": round(falsely_completed / checked_done, 3) if checked_done else None,
        "false_completed": falsely_completed,
        "checked_done": checked_done,
        "unchecked_done": done - checked_done,
        "check_coverage": round(checked_done / done, 3) if done else None,
        "data_quality": data_quality,
        "trend": [{"day": d, "done": trend[d]} for d in sorted(trend)],
    }
