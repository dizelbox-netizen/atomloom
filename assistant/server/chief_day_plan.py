"""Дневные планы управляющего. Каждый этап исполняет штатная очередь задач."""

from __future__ import annotations

import json
import logging
import re
import sqlite3
from datetime import date

from server import chief_of_staff as chief, results, review, store

LIST_MARKER = re.compile(r"^(?:(?:[-*+•]|\d+[.)])\s+)?(?:\[[ xX]\](?:\s+|$))?")
_LOG = logging.getLogger(__name__)


def _load(conn, area: str, day: date) -> dict:
    key = day.isoformat()
    row = conn.execute("SELECT data FROM day_plans WHERE area=? AND day=?", (area, key)).fetchone()
    return json.loads(row[0]) if row else {
        "area": area, "day": key, "revision": 0, "state": "draft", "steps": [],
    }


def _save(conn, plan: dict) -> None:
    plan["revision"] += 1
    conn.execute("""
        INSERT INTO day_plans(area, day, state, data) VALUES (?, ?, ?, ?)
        ON CONFLICT(area, day) DO UPDATE SET state=excluded.state, data=excluded.data
    """, (plan["area"], plan["day"], plan["state"], chief._json(plan)))


def _check_revision(plan: dict, revision: int) -> None:
    if plan["revision"] != revision:
        raise chief.Conflict("План изменился. Обновите его перед сохранением или запуском.")


def _status(task_id: str) -> str:
    task = store.read_task(task_id)
    if not task:
        return "NEEDS_CLARIFICATION"
    if task.get("status") == "archived" and task.get("archived_from") == "done":
        task = task | {"status": "done"}
    if task.get("status") == "beta":
        return "WAITING_OWNER"
    status = chief._task_state(task)
    run_id = task.get("run_id")
    if status == "DONE" and run_id and review.requires_review(task):
        # Автоматическое ревью запускает CLI release. Движок завершает задачу через finish.
        if task.get("assignee") == "engine" or any(
            event.get("run_id") == run_id and event.get("actor") == "engine"
            for event in task.get("history", [])
        ):
            return status
        record = results.read_result_full(task_id) or {}
        if ((record.get("meta") or {}).get("attempt_id") != run_id
                or (record.get("result") or {}).get("outcome") not in {"verified", "completed_unverified"}):
            return "VERIFYING"
    return status


def _view(plan: dict) -> dict:
    steps = []
    for step in plan["steps"]:
        status = "PLANNED"
        if plan["state"] == "done":
            status = "DONE"
        elif task_id := step.get("task_id"):
            status = _status(task_id)
        steps.append(step | {"status": status})
    return plan | {"steps": steps}


def get_plan(area: str, day: date) -> dict:
    with chief._db() as conn:
        return _view(_load(conn, area, day))


def save_plan(area: str, day: date, revision: int, text: str) -> dict:
    lines = [LIST_MARKER.sub("", line.strip()).strip() for line in text.splitlines()]
    steps = [line for line in lines if line]
    if not steps:
        raise ValueError("Добавьте хотя бы один пункт плана")
    with chief._db(write=True) as conn:
        plan = _load(conn, area, day)
        _check_revision(plan, revision)
        if plan["state"] != "draft":
            raise chief.Conflict("Редактировать можно черновик до запуска")
        plan["steps"] = [{"text": step, "task_id": None} for step in steps]
        _save(conn, plan)
        return _view(plan)


def control(area: str, day: date, revision: int, action: str) -> dict:
    previous, next_state = {
        "start": ("draft", "running"), "pause": ("running", "paused"),
        "resume": ("paused", "running"),
    }[action]
    with chief._db(write=True) as conn:
        plan = _load(conn, area, day)
        _check_revision(plan, revision)
        if plan["state"] != previous or not plan["steps"]:
            raise chief.Conflict("Это действие недоступно в текущем состоянии плана")
        if area == "personal" and next_state == "running":
            raise chief.Denied("Для личных задач требуется изолированный профиль исполнения")
        plan["state"] = next_state
        _save(conn, plan)
        return _view(plan)


def advance(area: str, day: date) -> dict | None:
    with chief._db(write=True) as conn:
        plan = _load(conn, area, day)
        if plan["state"] != "running":
            return None
        previous = None
        for number, step in enumerate(plan["steps"], start=1):
            if task_id := step.get("task_id"):
                if _status(task_id) != "DONE":
                    return None
                previous = task_id
                continue
            marker = f"chief-day-plan:{area}:{day.isoformat()}:{number}"
            task = next((task for task in store.list_tasks()
                         if marker in (task.get("context_links") or [])), None)
            created = task is None
            if created:
                text = (f"{step['text']}\n\n"
                        f"Личный управляющий. План за {day:%d.%m.%Y}, "
                        f"пункт {number} из {len(plan['steps'])}. Выполните этот пункт и приложите "
                        "результат и способ его проверки. При нехватке данных задайте вопрос в карточке. "
                        "Для внешних действий действуют штатные согласования.")
                if previous:
                    text += f"\n\nПеред работой прочитайте результат предыдущего этапа в задаче {previous}."
                task = store.create_task(text=text, source=chief.SKILL,
                                         context_links=[marker, f"chief-area:{area}"],
                                         allow_duplicate=True)
            step["task_id"] = task["id"]
            _save(conn, plan)
            return task if created else None
        plan["state"] = "done"
        _save(conn, plan)
        return None


def tick() -> list[dict]:
    with chief._db() as conn:
        active = conn.execute("SELECT area, day FROM day_plans WHERE state='running' ORDER BY day").fetchall()
    created = []
    for area, day in active:
        try:
            if task := advance(area, date.fromisoformat(day)):
                created.append(task)
        except (OSError, sqlite3.OperationalError):
            _LOG.exception("Не удалось продвинуть дневной план %s за %s", area, day)
    return created
