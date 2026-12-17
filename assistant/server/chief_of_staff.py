"""Реестр дел, решения владельца и передача работы штатной очереди."""

from __future__ import annotations

import hashlib
import json
import os
import re
import sqlite3
from contextlib import contextmanager
from datetime import datetime, timedelta, timezone
from typing import Literal
from urllib.parse import urlsplit
from uuid import uuid4

from pydantic import BaseModel, ConfigDict, Field, field_validator, model_validator

from server import config, knowledge, profiles, quality, store

SKILL = "chief-of-staff"
LEGACY_SKILL = "мой-клон"
KINDS = ("Task", "Project", "Commitment", "WaitingFor", "Event", "Idea",
         "Decision", "FollowUp", "Routine", "Reference")
STATES = ("INBOX", "NEEDS_CLARIFICATION", "PLANNED", "IN_PROGRESS",
          "WAITING_EXTERNAL", "WAITING_OWNER", "VERIFYING", "DONE", "DEFERRED",
          "CANCELLED", "ARCHIVED")
TERMINAL = {"DONE", "CANCELLED", "ARCHIVED"}
TASK_STATES = {
    "open": "PLANNED", "scheduled": "PLANNED", "in_progress": "IN_PROGRESS",
    "waits_owner": "WAITING_OWNER", "blocked": "NEEDS_CLARIFICATION",
    "review": "VERIFYING", "needs_review": "VERIFYING", "done": "DONE",
    "failed": "NEEDS_CLARIFICATION",
    "dropped": "CANCELLED", "archived": "ARCHIVED",
}
CATEGORIES = ("classify", "draft", "registry", "internal_task", "email_send")
SOURCES = ("owner", "telegram", "email", "chatzone", "jit", "task", "skill",
           "document", "note", "calendar")
FEEDBACK = ("approved", "edited", "rejected", "misinterpreted", "insufficient",
            "always_ask", "delegated")
MAX_APPROVAL_AGE = timedelta(hours=24)
_ID_RE = re.compile(r"^[A-Za-z0-9-]{1,80}$")


class Conflict(ValueError):
    pass


class Denied(ValueError):
    pass


class Entry(BaseModel):
    model_config = ConfigDict(str_strip_whitespace=True, extra="forbid")
    type: str = "Reference"
    title: str = Field(min_length=1, max_length=250)
    description: str = Field(default="", max_length=4000)
    area: Literal["work", "personal"]
    project_id: str | None = None
    source: str = "owner"
    event_id: str = Field(min_length=1, max_length=300)
    source_url: str = Field(default="", max_length=1200)
    source_thread: str = Field(default="", max_length=300)
    source_channel: str = Field(default="", max_length=300)
    owner: str = Field(default="owner", max_length=250)
    assignee: str = Field(default="", max_length=250)
    priority: Literal["low", "normal", "high", "urgent"] = "normal"
    due_at: datetime | None = None
    next_action: str = Field(default="", max_length=1500)
    plan: str = Field(default="", max_length=8000)
    answer: str = Field(default="", max_length=8000)
    question: str = Field(default="", max_length=1000)
    contacts: list[str] = Field(default_factory=list, max_length=25)
    task_id: str | None = None
    related_id: str | None = None
    event_kind: Literal["new", "update", "reply"] = "new"
    action: Literal["none", "internal_task", "email_send"] = "none"
    skill: str | None = None
    profile: str | None = None
    draft: dict[str, str] = Field(default_factory=dict)
    confirmed: bool = False

    @field_validator("type")
    @classmethod
    def valid_type(cls, value):
        if value not in KINDS:
            raise ValueError("Неизвестный тип дела")
        return value

    @field_validator("source")
    @classmethod
    def valid_source(cls, value):
        if value not in SOURCES:
            raise ValueError("Неизвестный источник")
        return value

    @field_validator("source_url")
    @classmethod
    def safe_url(cls, value):
        if value and (urlsplit(value).scheme not in {"https", "http"}
                      or not urlsplit(value).hostname or urlsplit(value).username):
            raise ValueError("Нужна ссылка HTTP(S) без данных для входа")
        return value

    @field_validator("due_at")
    @classmethod
    def explicit_timezone(cls, value):
        if value and value.utcoffset() is None:
            raise ValueError("Укажите часовой пояс срока")
        return value

    @field_validator("due_at", mode="before")
    @classmethod
    def explicit_due_format(cls, value):
        if value is not None and not isinstance(value, datetime):
            if not isinstance(value, str) or not re.match(r"\d{4}-\d{2}-\d{2}T", value):
                raise ValueError("Укажите срок в формате ISO 8601")
        return value

    @field_validator("task_id", "project_id", "related_id")
    @classmethod
    def valid_id(cls, value):
        if value and not _ID_RE.fullmatch(value):
            raise ValueError("Некорректный идентификатор")
        return value

    @model_validator(mode="after")
    def valid_action(self):
        if self.action == "internal_task" and (self.type != "Task" or not self.next_action):
            raise ValueError("Для запуска требуется дело типа Task и следующее действие")
        if self.action == "email_send" or self.draft:
            if set(self.draft) != {"account", "to", "subject", "body"}:
                raise ValueError("Для письма нужны аккаунт, адресат, тема и текст")
            limits = dict(account=200, to=254, subject=250, body=4000)
            if any((not self.draft[key].strip() and (key != "account" or self.action == "email_send"))
                   or len(self.draft[key]) > limit
                   for key, limit in limits.items()):
                raise ValueError("Заполните поля черновика в пределах лимитов")
            if not re.fullmatch(r"[^\s,;<>@]+@[^\s,;<>@]+", self.draft["to"]):
                raise ValueError("Допускается один точный адрес получателя")
            if "\n" in self.draft["subject"] or "\r" in self.draft["subject"]:
                raise ValueError("Укажите тему одной строкой")
        if (self.event_kind != "new" and not self.related_id
                and not (self.event_kind == "reply" and self.source_thread)):
            raise ValueError("Укажите, к какому делу относится событие")
        return self


def _now() -> datetime:
    return datetime.now(timezone.utc)


def _json(value) -> str:
    return json.dumps(value, ensure_ascii=False, sort_keys=True)


@contextmanager
def _db(*, write: bool = False):
    config.ASSISTANT_DB_DIR.mkdir(parents=True, exist_ok=True)
    path = config.ASSISTANT_DB_DIR / "chief-of-staff.sqlite3"
    try:
        os.close(os.open(path, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600))
    except FileExistsError:
        pass
    conn = sqlite3.connect(path)
    try:
        conn.executescript("""
            CREATE TABLE IF NOT EXISTS entries (
                id TEXT PRIMARY KEY, data TEXT NOT NULL);
            CREATE TABLE IF NOT EXISTS input_events (
                key TEXT PRIMARY KEY, entry_id TEXT NOT NULL, received_at TEXT NOT NULL);
            CREATE TABLE IF NOT EXISTS history (
                seq INTEGER PRIMARY KEY, entry_id TEXT NOT NULL, data TEXT NOT NULL);
            CREATE INDEX IF NOT EXISTS chief_history_entry ON history(entry_id, seq);
            CREATE TABLE IF NOT EXISTS settings (
                key TEXT PRIMARY KEY, data TEXT NOT NULL);
            CREATE TABLE IF NOT EXISTS day_plans (
                area TEXT NOT NULL, day TEXT NOT NULL, state TEXT NOT NULL, data TEXT NOT NULL,
                PRIMARY KEY (area, day));
        """)
        if write:
            conn.execute("BEGIN IMMEDIATE")
        with conn:
            yield conn
    finally:
        conn.close()


def _load(conn, table: str, key: str, default=None):
    column = "id" if table == "entries" else "key"
    row = conn.execute(f"SELECT data FROM {table} WHERE {column} = ?", (key,)).fetchone()
    return json.loads(row[0]) if row else default


def _setting(conn, key: str, value) -> None:
    conn.execute("INSERT INTO settings VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET data=excluded.data",
                 (key, _json(value)))


def _entry(conn, entry_id: str) -> dict:
    row = _load(conn, "entries", entry_id)
    if row is None:
        raise KeyError("Дело не найдено")
    return row


def _save(conn, row: dict, *, event: str, actor: str, **details) -> dict:
    at = _now().isoformat()
    row["revision"] = row.get("revision", 0) + 1
    row["updated_at"] = at
    conn.execute("INSERT INTO entries VALUES (?, ?) ON CONFLICT(id) DO UPDATE SET data=excluded.data",
                 (row["id"], _json(row)))
    audit = dict(at=at, event=event, actor=actor, status=row["status"],
                 requires_approval=row["status"] in {"WAITING_OWNER", "NEEDS_CLARIFICATION"}, **details)
    conn.execute("INSERT INTO history(entry_id, data) VALUES (?, ?)", (row["id"], _json(audit)))
    return row


def _history(conn, entry_id: str) -> list:
    return [json.loads(r[0]) for r in conn.execute(
        "SELECT data FROM history WHERE entry_id=? ORDER BY seq", (entry_id,))]


def _task_state(task: dict) -> str:
    status = task.get("status")
    if status == "done" and quality.blocking(task) and not quality.all_passed(task):
        return "VERIFYING"
    return TASK_STATES.get(status, "NEEDS_CLARIFICATION")


def _project(conn, project_id: str | None, area: str) -> None:
    if project_id:
        project = _entry(conn, project_id)
        if project["area"] != area or project["type"] != "Project":
            raise ValueError("Выберите проект в той же области")


def _task_link(conn, task_id: str | None, area: str, *, owner: bool) -> str | None:
    if not task_id:
        return None
    task = store.read_task(task_id)
    if not task:
        raise ValueError("Связанная задача не найдена")
    if not _task_in_area(task, area, include_unscoped=True):
        raise Denied("Задача относится к другой области")
    classified = _task_in_area(task, area, include_unscoped=False)
    for (raw,) in conn.execute("SELECT data FROM entries"):
        row = json.loads(raw)
        if row.get("task_id") == task_id:
            if row["area"] != area:
                raise Denied("Задача уже связана с делом в другой области")
            classified = True
    if not owner and not classified:
        raise Denied("Владелец должен подтвердить область связанной задачи")
    return task_id


def _policy(conn) -> dict:
    return _load(conn, "settings", "policy", {
        "paused": True, "levels": {key: 1 for key in CATEGORIES}, "revision": 0,
    })


def set_policy(paused: bool, levels: dict[str, int], revision: int) -> dict:
    if set(levels) - set(CATEGORIES) or any(type(v) is not int or not 1 <= v <= 4
                                           for v in levels.values()):
        raise ValueError("Укажите уровень от 1 до 4 для известной категории")
    if levels.get("email_send", 1) > 2:
        raise ValueError("Для почты доступно одобрение конкретного черновика")
    with _db(write=True) as conn:
        current = _policy(conn)
        if revision != current["revision"]:
            raise Conflict("Политика изменилась. Обновите страницу.")
        current["paused"] = paused
        current["levels"].update(levels)
        current["revision"] += 1
        _setting(conn, "policy", current)
        conn.execute("INSERT INTO history(entry_id, data) VALUES (?, ?)", ("policy", _json(
            dict(at=_now().isoformat(), event="policy_changed", actor="owner", policy=current))))
        return current


def get_policy() -> dict:
    with _db() as conn:
        return _policy(conn)


def action_policy(conn, category: str) -> dict:
    settings = _policy(conn)
    return {"level": settings["levels"].get(category, 1), "paused": settings["paused"],
            "revision": settings["revision"]}


def _waiting_thread(conn, entry: Entry) -> dict:
    matches = []
    for (raw,) in conn.execute("SELECT data FROM entries"):
        row = json.loads(raw)
        if (row["area"] == entry.area and row["type"] == "WaitingFor"
                and row["status"] in {"WAITING_EXTERNAL", "VERIFYING"}
                and any(s["source"] == entry.source and s.get("thread") == entry.source_thread
                        for s in row["sources"])):
            matches.append(row)
    if len(matches) != 1:
        raise Conflict("В переписке должно быть одно открытое ожидание. Укажите ID дела.")
    return matches[0]


def ingest(entry: Entry, actor: str, *, owner: bool = False) -> dict:
    key = _json([entry.area, entry.source, entry.event_id])
    source = dict(source=entry.source, event_id=entry.event_id, url=entry.source_url,
                  received_at=_now().isoformat())
    if entry.source_thread:
        source["thread"] = entry.source_thread
    if entry.source_channel:
        source["channel"] = entry.source_channel
    with _db(write=True) as conn:
        existing = conn.execute("SELECT entry_id FROM input_events WHERE key=?", (key,)).fetchone()
        if existing:
            counter = f"duplicates:{entry.area}"
            _setting(conn, counter, _load(conn, "settings", counter, 0) + 1)
            return {"entry": _entry(conn, existing[0]), "duplicate": True}
        _project(conn, entry.project_id, entry.area)
        task_id = _task_link(conn, entry.task_id, entry.area, owner=owner)
        related = _entry(conn, entry.related_id) if entry.related_id else None
        if entry.event_kind == "reply" and related is None:
            related = _waiting_thread(conn, entry)
        if related and related["area"] != entry.area:
            raise Denied("Дела относятся к разным областям")
        if related and not owner and entry.source not in {
            item["source"] for item in related["sources"]
        }:
            raise Denied("Владелец должен подтвердить связь с другим источником")
        linked = None
        if task_id and entry.type == "Task" and entry.action in {"none", "internal_task"}:
            for (raw,) in conn.execute("SELECT data FROM entries"):
                candidate = json.loads(raw)
                if candidate.get("task_id") == task_id and candidate["type"] == "Task":
                    linked = candidate
                    break
        if linked and related and linked["id"] != related["id"]:
            raise Conflict("Указанная задача связана с другим делом")
        if (related and entry.event_kind != "new") or linked:
            row = linked or related
            if row["status"] == "WAITING_EXTERNAL" and entry.event_kind == "reply":
                row.update(status="VERIFYING", next_action="Проверить, закрывает ли ответ ожидание")
            row["sources"].append(source)
            row["last_checked_at"] = _now().isoformat()
        else:
            row = entry.model_dump(mode="json", exclude={"related_id", "event_kind", "confirmed"})
            confirmed = owner and entry.confirmed
            status = "PLANNED" if confirmed else "INBOX"
            if entry.action != "none" and not task_id:
                status = "WAITING_OWNER"
            elif confirmed and entry.type == "WaitingFor":
                status = "WAITING_EXTERNAL"
            if entry.question:
                status = "NEEDS_CLARIFICATION"
            row.update(id=uuid4().hex[:16], status=status, confirmation="confirmed" if confirmed else "proposed",
                       sources=[source], task_id=task_id, created_at=_now().isoformat(),
                       last_checked_at=_now().isoformat())
        _save(conn, row, event="source_" + entry.event_kind, actor=actor, source=source,
              evidence=entry.description if entry.event_kind != "new" else "")
        conn.execute("INSERT INTO input_events VALUES (?, ?, ?)", (key, row["id"], row["updated_at"]))
        if (row["status"] == "WAITING_OWNER" and row["action"] == "internal_task"
                and not row.get("task_id")):
            rule = action_policy(conn, "internal_task")
            if (owner and entry.confirmed and entry.source in {"owner", "telegram"}
                    and not rule["paused"] and rule["level"] >= 3 and not row.get("skill")):
                row["approval"] = dict(at=_now().isoformat(), by="delegated", policy=rule)
                row["status"] = "IN_PROGRESS"
                _save(conn, row, event="delegated", actor="policy", policy=rule)
    return {"entry": row, "duplicate": False}


def _project_task_state(row: dict) -> dict:
    if row.get("task_id"):
        task = store.read_task(row["task_id"])
        if task:
            return row | {"task_status": task["status"], "status": _task_state(task),
                          "task_title": task.get("title", "")}
        return row | {"status": "NEEDS_CLARIFICATION"}
    return row


def view(area: str) -> dict:
    with _db() as conn:
        items = []
        for (raw,) in conn.execute("SELECT data FROM entries"):
            row = json.loads(raw)
            if row["area"] != area:
                continue
            row["effective_policy"] = action_policy(
                conn, row["action"] if row["action"] != "none" else "registry")
            items.append(_project_task_state(row))
        now = _now()
        def sort_key(row):
            deadline = datetime.fromisoformat(row["due_at"]) if row.get("due_at") else datetime.max.replace(tzinfo=timezone.utc)
            return (row["status"] in TERMINAL, deadline,
                    ("urgent", "high", "normal", "low").index(row["priority"]), row["title"])
        items.sort(key=sort_key)
        source_times = {}
        for row in items:
            for source in row["sources"]:
                name = source["source"]
                source_times[name] = max(source_times.get(name, ""),
                                         source.get("received_at", row["created_at"]))
        return dict(entries=items, policy=_policy(conn), sources=source_times,
                    sync=_load(conn, "settings", "sync:" + area, {}),
                    schedule=_load(conn, "settings", "schedule", {}),
                    now=now.isoformat())


def record_sync(area: str, reports: dict[str, str]) -> dict:
    if set(reports) - {"email", "chatzone", "jit"} or set(reports.values()) - {
            "ok", "partial", "unavailable"}:
        raise ValueError("Укажите источник пилота и результат синхронизации")
    with _db(write=True) as conn:
        key = "sync:" + area
        current = _load(conn, "settings", key, {})
        now = _now().isoformat()
        for name, status in reports.items():
            previous = current.get(name, {})
            current[name] = dict(status=status, checked_at=now,
                                 last_success=now if status == "ok" else previous.get("last_success"))
        _setting(conn, key, current)
        return current


def details(entry_id: str) -> dict:
    with _db() as conn:
        return dict(entry=_project_task_state(_entry(conn, entry_id)), history=_history(conn, entry_id))


def _task_in_area(task: dict, area: str, *, include_unscoped: bool) -> bool:
    links = task.get("context_links") or []
    other = "work" if area == "personal" else "personal"
    return "chief-area:" + other not in links and (
        include_unscoped or "chief-area:" + area in links)


def unlinked_tasks(limit: int = 100, *, area: str = "work") -> list[dict]:
    with _db() as conn:
        linked = {json.loads(raw).get("task_id") for (raw,) in conn.execute("SELECT data FROM entries")}
    tasks = store.list_tasks()
    return [
        {"id": t["id"], "title": t.get("title") or str(t.get("text") or "")[:150],
         "status": _task_state(t), "source_status": t.get("status"),
         "question": str(t.get("owner_question") or "")[:300]}
        for t in tasks if t["id"] not in linked and _task_state(t) not in TERMINAL
        and _task_in_area(t, area, include_unscoped=area == "work")
    ][:limit]


def analysis_context(area: str, allowed_sources: set[str]) -> dict:
    """Expose matching keys and active registry entries to a leased skill."""
    board = view(area)
    entries = []
    for row in board["entries"]:
        if row["status"] in TERMINAL:
            continue
        sources = [source for source in row["sources"] if source["source"] in allowed_sources]
        if not sources:
            continue
        entries.append({
            **{key: row[key] for key in ("id", "type", "title", "status", "task_id", "next_action")},
            "sources": sources,
            "plan": row.get("plan", ""), "answer": row.get("answer", ""),
            "rework": row.get("rework"),
        })
    linked_ids = {row["task_id"] for row in board["entries"] if row.get("task_id")}
    tasks = [{"id": task["id"], "title": task.get("title", ""), "status": _task_state(task)}
             for task in store.list_tasks()
             if (task["id"] in linked_ids or _task_in_area(task, area, include_unscoped=False))
             and _task_state(task) not in TERMINAL]
    return {"entries": entries[:100], "tasks": tasks[:100]}


def change(entry_id: str, revision: int, edits: dict) -> dict:
    allowed = {"title", "description", "status", "next_action", "priority", "due_at",
               "assignee", "contacts", "project_id", "task_id", "draft", "type",
               "action", "skill", "profile", "question", "plan", "answer"}
    if set(edits) - allowed:
        raise ValueError("Некоторые поля карточки менять нельзя")
    with _db(write=True) as conn:
        row = _entry(conn, entry_id)
        _check_revision(row, revision)
        if row.get("dispatch"):
            raise Conflict("Сначала подтвердите исход отправки")
        status = edits.get("status", row["status"])
        if status not in STATES:
            raise ValueError("Неизвестный статус")
        if row["action"] == "email_send" and status == "DONE" and row.get("dispatch") != "accepted":
            raise ValueError("Для завершения требуется подтверждённая отправка")
        _project(conn, edits.get("project_id"), row["area"])
        ancestor = edits.get("project_id")
        while ancestor:
            if ancestor == entry_id:
                raise ValueError("Проект не может быть собственным предком")
            ancestor = _entry(conn, ancestor).get("project_id")
        _task_link(conn, edits.get("task_id"), row["area"], owner=True)
        fields = {key: val for key, val in edits.items() if key != "status"}
        previous = {key: row[key] for key in Entry.model_fields if key in row}
        validated = Entry.model_validate(previous | fields).model_dump(mode="json")
        if validated["type"] == "Task" and validated["task_id"] and any(
                candidate["id"] != entry_id and candidate["type"] == "Task"
                and candidate.get("task_id") == validated["task_id"]
                for candidate in (json.loads(raw) for (raw,) in conn.execute("SELECT data FROM entries"))):
            raise Conflict("Эта задача уже связана с другим делом типа «Задача»")
        previous_draft = row.get("draft", {}).get("body")
        for key in fields:
            row[key] = validated[key]
        if fields or status != row["status"]:
            row.pop("approval", None)
            if (row["action"] != "none" and not row.get("task_id")
                    and status in {"INBOX", "PLANNED", "WAITING_OWNER", "IN_PROGRESS"}):
                status = "WAITING_OWNER"
        if row["action"] != "none" and not row.get("task_id") and status == "IN_PROGRESS":
            raise ValueError("Для выполнения воспользуйтесь согласованием")
        row.update(status=status, confirmation="confirmed", last_checked_at=_now().isoformat())
        current_draft = row.get("draft", {}).get("body")
        if previous_draft and current_draft and current_draft != previous_draft:
            return _save(conn, row, event="feedback", actor="owner", outcome="edited",
                         area=row["area"], category="draft", source=row["sources"][0],
                         proposal=previous_draft, corrected=current_draft, repeatable=False,
                         fields=sorted(edits))
        return _save(conn, row, event="edited", actor="owner", fields=sorted(edits))


def _check_revision(row: dict, revision: int) -> None:
    if row["revision"] != revision:
        raise Conflict("Карточка изменилась. Обновите страницу перед решением.")


def decide(entry_id: str, revision: int, decision: str, reason: str = "",
           *, allow_external: bool = False) -> dict:
    if decision not in {"approve", "reject", "defer", "clarify"}:
        raise ValueError("Неизвестное решение")
    with _db(write=True) as conn:
        row = _entry(conn, entry_id)
        _check_revision(row, revision)
        if row.get("task_id"):
            raise Conflict("Решение по исполнению принимает штатная карточка задачи")
        if row["status"] not in {"INBOX", "WAITING_OWNER", "NEEDS_CLARIFICATION", "VERIFYING", "DEFERRED"}:
            raise Conflict("Дело уже рассмотрено")
        if row.get("dispatch") in {"sending", "unknown"}:
            raise Conflict("Исход предыдущей отправки требует сверки")
        category = row["action"]
        audit = action_policy(conn, category)
        next_status = {"reject": "CANCELLED", "defer": "DEFERRED",
                       "clarify": "NEEDS_CLARIFICATION"}.get(decision)
        if decision == "approve":
            if category == "email_send" and (not allow_external or audit["paused"] or audit["level"] < 2):
                raise Denied("Для отправки нужны токен владельца, уровень 2 для почты и действующая политика")
            next_status = "IN_PROGRESS" if category != "none" and not row.get("task_id") else "PLANNED"
            if category == "none":
                if row["status"] == "VERIFYING":
                    next_status = "DONE"
                elif row["type"] == "WaitingFor":
                    next_status = "WAITING_EXTERNAL"
            row["approval"] = dict(at=_now().isoformat(), by="owner", policy=audit)
            row["confirmation"] = "confirmed"
        row.update(status=next_status, last_checked_at=_now().isoformat())
        return _save(conn, row, event=decision, actor="owner", policy=audit, reason=reason[:1500])


def submit_product(entry_id: str, *, plan: str = "", answer: str = "",
                   review: dict | None = None, actor: str = "") -> dict:
    """Агент приносит в карточку готовый план и/или подготовленный ответ.

    Вердикт ревью «ok» (или его отсутствие) переводит дело в WAITING_OWNER —
    «⏳ готово к вашему решению»; «fail» оставляет дело в работе у агента
    (редизайн реестра, апрув владельца 20.11)."""
    plan, answer = plan.strip(), answer.strip()
    if not plan and not answer:
        raise ValueError("Нужен план работ или подготовленный ответ")
    if len(plan) > 8000 or len(answer) > 8000:
        raise ValueError("План и ответ — не длиннее 8000 знаков")
    review = review or {}
    verdict = review.get("verdict", "")
    if verdict and verdict not in {"ok", "fail"}:
        raise ValueError("Вердикт ревью — ok или fail")
    if verdict == "fail" and not review.get("note", "").strip():
        raise ValueError("К вердикту «fail» приложите замечание ревью")
    with _db(write=True) as conn:
        row = _entry(conn, entry_id)
        if row["status"] in TERMINAL:
            raise Conflict("Дело уже закрыто")
        if plan:
            row["plan"] = plan
        if answer:
            row["answer"] = answer
        row.pop("rework", None)
        row["confirmation"] = "proposed"
        if verdict != "fail":
            review = review | {"verdict": verdict or "ok", "at": _now().isoformat(), "by": actor}
            row["review"] = review
            if not row.get("task_id"):
                row["status"] = "WAITING_OWNER"
        else:
            row["review"] = review | {"at": _now().isoformat(), "by": actor}
            if not row.get("task_id") and row["status"] == "WAITING_OWNER":
                row["status"] = "INBOX"
        return _save(conn, row, event="product_ready", actor=actor or "agent",
                     review=verdict or "ok", has_plan=bool(plan), has_answer=bool(answer))


def request_rework(entry_id: str, revision: int, reason: str) -> dict:
    """Владелец просит переформулировать план/ответ — запрос ждёт агента."""
    reason = reason.strip()
    if not reason:
        raise ValueError("Опишите, что переформулировать")
    with _db(write=True) as conn:
        row = _entry(conn, entry_id)
        _check_revision(row, revision)
        if row["status"] in TERMINAL:
            raise Conflict("Дело уже закрыто")
        if not (row.get("plan") or row.get("answer")):
            raise Conflict("В карточке пока нет плана или ответа")
        if row.get("rework"):
            raise Conflict("Переформулирование уже запрошено — дождитесь обновлённого плана/ответа")
        row["rework"] = dict(at=_now().isoformat(), reason=reason[:1500])
        row["confirmation"] = "proposed"
        if not row.get("task_id") and row["status"] == "WAITING_OWNER":
            row["status"] = "INBOX"  # дело возвращается агенту на доработку
        return _save(conn, row, event="rework_requested", actor="owner", reason=reason[:1500])


def attention() -> dict:
    """Счётчик дел, ждущих решения владельца, — для бейджа меню «Мои дела»."""
    with _db() as conn:
        counts = {"work": 0, "personal": 0}
        for (raw,) in conn.execute("SELECT data FROM entries"):
            row = json.loads(raw)
            if not row.get("task_id") and row["status"] in {"WAITING_OWNER", "NEEDS_CLARIFICATION"}:
                counts[row["area"]] += 1
        return counts


def _linked_task(row: dict) -> tuple[dict, bool]:
    marker = "chief-entry:" + row["id"]
    for task in store.list_tasks():
        if marker in (task.get("context_links") or []):
            return task, False
    links = [marker, "chief-area:" + row["area"]]
    if row["source_url"]:
        links.append(row["source_url"])
    text = "\n\n".join(value for value in (row["title"], row["next_action"], row["description"]) if value)
    if row["skill"]:
        skill = store.read_skill(row["skill"])
        if not skill or not skill.get("enabled") or skill.get("email_result"):
            raise Denied("Выбранный навык недоступен или настроен на внешнюю отправку")
        task = store.run_skill(row["skill"], inputs={"incoming": text} if any(
            f["name"] == "incoming" for f in skill.get("inputs", [])) else None,
            context_links=links)
        if not task:
            raise ValueError("Навык не создал экземпляр")
        return task, True
    if row["profile"] and not profiles.get(row["profile"]):
        raise ValueError("Профиль исполнителя не найден")
    runner = profiles.pick_agent(row["profile"]) if row["profile"] else None
    needs = profiles.needs_for(row["profile"]) if row["profile"] else None
    return store.create_task(text=text, source="chief-of-staff", context_links=links, runner=runner,
                             needs=needs, importance=row["priority"], allow_duplicate=True), True


def execute_internal(entry_id: str) -> tuple[dict, dict | None]:
    with _db(write=True) as conn:
        row = _entry(conn, entry_id)
        if row["action"] != "internal_task" or row["status"] != "IN_PROGRESS" or row.get("task_id"):
            return row, None
        approval = row.get("approval")
        if not approval:
            raise Conflict("Требуется разрешение на запуск")
        rule = action_policy(conn, "internal_task")
        expired = _now() - datetime.fromisoformat(approval["at"]) > MAX_APPROVAL_AGE
        revoked = approval["by"] == "delegated" and (rule["paused"] or rule["level"] < 3)
        if expired or revoked:
            row.update(status="WAITING_OWNER")
            row.pop("approval")
            return _save(conn, row, event="approval_invalid", actor="policy", policy=rule), None
        try:
            if row["area"] == "personal":
                raise Denied("Для личных задач требуется изолированный профиль исполнения")
            task, created = _linked_task(row)
        except (Denied, ValueError) as exc:
            row["status"] = "NEEDS_CLARIFICATION"
            return _save(conn, row, event="execution_blocked", actor="server", reason=str(exc)), None
        row["task_id"] = task["id"]
        return _save(conn, row, event="task_linked", actor="server", task_id=task["id"],
                     tool="Task Registry", policy=rule), task if created else None


def pending_internal() -> list[str]:
    with _db() as conn:
        items = (json.loads(r[0]) for r in conn.execute("SELECT data FROM entries"))
        return [r["id"] for r in items if r["action"] == "internal_task"
                and r["status"] == "IN_PROGRESS" and not r.get("task_id")]


def execute_email(entry_id: str, send) -> dict:
    """Reserve once. An interrupted transport call stays reserved for manual verification."""
    with _db(write=True) as conn:
        row = _entry(conn, entry_id)
        if (row["action"] != "email_send" or row["status"] != "IN_PROGRESS"
                or row.get("dispatch")):
            raise Conflict("Нет нового согласованного письма")
        approval = row.get("approval") or {}
        rule = action_policy(conn, "email_send")
        if (approval.get("by") != "owner" or rule["paused"] or rule["level"] < 2
                or rule["revision"] != approval["policy"]["revision"]
                or _now() - datetime.fromisoformat(approval["at"]) > MAX_APPROVAL_AGE):
            raise Denied("Согласование изменилось или истекло")
        if row["area"] != "work":
            raise Denied("Подключение личной почты для отправки отсутствует")
        row["dispatch"] = "sending"
        row["dispatch_started_at"] = _now().isoformat()
        _save(conn, row, event="send_reserved", actor="server", tool="SMTP", policy=rule)
    try:
        result = send(row["draft"])
    except Exception:
        result = None
    with _db(write=True) as conn:
        row = _entry(conn, entry_id)
        if row["dispatch"] != "sending":
            return row
        row["dispatch"] = "accepted" if result else "unknown"
        row["status"] = "DONE" if result else "VERIFYING"
        return _save(conn, row, event="send_result", actor="server", tool="SMTP",
                     result=row["dispatch"], policy=rule)


def reconcile_email(entry_id: str, revision: int, accepted: bool, evidence: str) -> dict:
    if not evidence.strip():
        raise ValueError("Укажите доказательство проверки отправки")
    with _db(write=True) as conn:
        row = _entry(conn, entry_id)
        _check_revision(row, revision)
        if row.get("dispatch") == "sending":
            reserved = datetime.fromisoformat(row["dispatch_started_at"])
            if _now() - reserved < timedelta(minutes=5):
                raise Conflict("Дождитесь завершения вызова SMTP")
        elif row.get("dispatch") != "unknown":
            raise Conflict("У письма уже есть результат")
        row["dispatch"] = "accepted" if accepted else "failed"
        row["status"] = "DONE" if accepted else "CANCELLED"
        return _save(conn, row, event="send_verified", actor="owner", evidence=evidence[:1500])


def record_feedback(entry_id: str, revision: int, outcome: str, reason: str,
                    corrected: str = "", repeatable: bool = False) -> dict:
    if outcome not in FEEDBACK:
        raise ValueError("Неизвестная оценка")
    with _db(write=True) as conn:
        row = _entry(conn, entry_id)
        _check_revision(row, revision)
        category = "draft" if row.get("draft") else (
            "registry" if row["action"] == "none" else row["action"])
        return _save(conn, row, event="feedback", actor="owner", outcome=outcome,
                     area=row["area"], category=category, source=row["sources"][0],
                     proposal=row.get("draft", {}).get("body") or row["next_action"],
                     reason=reason[:1500], corrected=corrected[:4000], repeatable=repeatable)


def rules(area: str, category: str = "") -> list:
    scope = f"skill:{SKILL}" if area == "work" else f"personal:{SKILL}"
    entries = knowledge.list_entries(scope=scope, kind="rule", include_legacy=False)
    return [entry for entry in entries if entry.get("scope") == scope
            and (not category or entry.get("applies_to") == [category])]


def applicable_rules(area: str, category: str) -> dict:
    now = _now()
    active = [r for r in rules(area, category) if r["status"] == "validated"
              and (not r.get("valid_until") or knowledge._date(r["valid_until"])
                   and knowledge._date(r["valid_until"]) > now)]
    grouped = {}
    for row in active:
        key = (tuple(row.get("applies_to") or []), row["title"].casefold())
        grouped.setdefault(key, []).append(row)
    conflicts = [group[0]["title"] for group in grouped.values()
                 if len({item["body"] for item in group}) > 1]
    return {"rules": [group[0] for group in grouped.values()
                      if group[0]["title"] not in conflicts], "conflicts": conflicts}


def save_rule(area: str, category: str, data: dict) -> dict:
    if not knowledge.enabled():
        raise Denied("Память знаний выключена")
    if category not in CATEGORIES:
        raise ValueError("Неизвестная категория правила")
    rule_id = data.get("id")
    title, body = data["title"].strip(), data["body"].strip()
    source = data["source"].strip()
    if not (title and body and source):
        raise ValueError("Для правила нужны название, текст и источник решения")
    scope = f"skill:{SKILL}" if area == "work" else f"personal:{SKILL}"
    fields = dict(scope=scope, kind="rule", status="validated", title=title, body=body,
                  applies_to=[category], source=source, actor="owner",
                  checked_at=_now().isoformat())
    with knowledge._LOCK:
        if rule_id:
            current = next((row for row in rules(area, category) if row["id"] == rule_id), None)
            if not current:
                raise KeyError("Правило в этой области не найдено")
            if data.get("version") != current["version"]:
                raise Conflict("Версия правила изменилась")
            if data.get("retire"):
                return knowledge.decide(rule_id, "supersede", comment=source)
            return knowledge.update(rule_id, fields)
        if data.get("retire"):
            raise ValueError("Укажите правило для отзыва")
        return knowledge.create(fields)


REVIEWS = ("morning", "day", "evening", "weekly")
REVIEW_NAMES = dict(morning="Утренний обзор", day="Дневной обзор",
                    evening="Вечерняя сводка", weekly="Обзор недели")


def set_schedule(times: dict[str, str], zone: str, telegram: bool, pilot_minutes: int = 0) -> dict:
    from zoneinfo import ZoneInfo, ZoneInfoNotFoundError

    try:
        ZoneInfo(zone)
    except (ValueError, ZoneInfoNotFoundError) as exc:
        raise ValueError("Укажите часовой пояс IANA") from exc
    if set(times) - set(REVIEWS) or any(not re.fullmatch(r"(?:[01]\d|2[0-3]):[0-5]\d", t)
                                         for t in times.values()):
        raise ValueError("Укажите время обзора в формате ЧЧ:ММ")
    if pilot_minutes and not 15 <= pilot_minutes <= 1440:
        raise ValueError("Интервал рабочего пилота от 15 до 1440 минут")
    schedule = dict(times=times, zone=zone, telegram=telegram, pilot_minutes=pilot_minutes,
                    changed_at=_now().isoformat())
    with _db(write=True) as conn:
        _setting(conn, "schedule", schedule)
    return schedule


def _summary(row: dict, now: datetime) -> dict:
    counts = dict(active=0, waiting_owner=0, waiting_external=0, overdue=0, done=0, ideas=0)
    for entry in row["entries"]:
        state = entry["status"]
        if state == "DONE":
            counts["done"] += 1
        if state in TERMINAL:
            continue
        counts["active"] += 1
        counts["waiting_owner"] += state in {"WAITING_OWNER", "NEEDS_CLARIFICATION"}
        counts["waiting_external"] += state == "WAITING_EXTERNAL"
        counts["ideas"] += entry["type"] == "Idea"
        counts["overdue"] += bool(entry["due_at"] and datetime.fromisoformat(entry["due_at"]) < now)
    return counts


def _reconcile_task_status() -> None:
    with _db(write=True) as conn:
        for (raw,) in conn.execute("SELECT data FROM entries").fetchall():
            row = json.loads(raw)
            if not row.get("task_id"):
                continue
            task = store.read_task(row["task_id"])
            observed = _task_state(task) if task else "NEEDS_CLARIFICATION"
            if row.get("observed_status") != observed:
                row["observed_status"] = observed
                _save(conn, row, event="task_status", actor="server", observed=observed,
                      task_id=row["task_id"], tool="Task Registry")


def _reconcile_pending_mail(now: datetime) -> None:
    with _db(write=True) as conn:
        for (raw,) in conn.execute("SELECT data FROM entries").fetchall():
            row = json.loads(raw)
            if row["action"] != "email_send" or row["status"] != "IN_PROGRESS":
                continue
            approval = row.get("approval")
            if row.get("dispatch") == "sending":
                if now - datetime.fromisoformat(row["dispatch_started_at"]) > timedelta(minutes=5):
                    row["status"] = "VERIFYING"
                    _save(conn, row, event="send_interrupted", actor="server", tool="SMTP")
            elif approval and now - datetime.fromisoformat(approval["at"]) > timedelta(minutes=2):
                row.pop("approval")
                row["status"] = "WAITING_OWNER"
                _save(conn, row, event="approval_invalid", actor="policy")


def _pilot_tick(schedule: dict, now: datetime) -> dict | None:
    minutes = schedule.get("pilot_minutes", 0)
    if not minutes:
        return None
    interval = minutes * 60
    occurrence = datetime.fromtimestamp(int(now.timestamp()) // interval * interval, timezone.utc)
    if occurrence <= datetime.fromisoformat(schedule["changed_at"]):
        return None
    key = occurrence.isoformat()
    with _db(write=True) as conn:
        if (_policy(conn)["paused"] or _load(conn, "settings", "schedule") != schedule
                or _load(conn, "settings", "last_pilot", "") >= key):
            return None
        current = store.read_skill(SKILL)
        if not current or not current["enabled"] or current.get("email_result"):
            return None
        if any(t.get("schedule_parent") == f"skill:{SKILL}"
               and t["status"] in {"open", "in_progress", "waits_owner", "review", "needs_review"}
               for t in store.list_tasks()):
            return None
        existing = store.find_scheduled_occurrence(f"skill:{SKILL}", key)
        task = existing or store.run_skill(SKILL, schedule_occurrence=key, trigger="schedule",
                                           inputs={"area": "work", "use_pilot_sources": True,
                                                   "register_suggestions": True})
        _setting(conn, "last_pilot", key)
        return None if existing else task


def tick(now: datetime | None = None) -> tuple[list[dict], list[dict]]:
    """Short maintenance pass; reads linked tasks and recovers approved dispatches."""
    from zoneinfo import ZoneInfo

    from server import chief_day_plan

    if not (config.ASSISTANT_DB_DIR / "chief-of-staff.sqlite3").exists():
        return [], []
    tasks = chief_day_plan.tick()
    for entry_id in pending_internal():
        _, task = execute_internal(entry_id)
        if task:
            tasks.append(task)
    _reconcile_task_status()
    now = now or _now()
    _reconcile_pending_mail(now)
    with _db() as conn:
        schedule = _load(conn, "settings", "schedule")
        paused = _policy(conn)["paused"]
    if not schedule or paused:
        return tasks, []
    pilot = _pilot_tick(schedule, now)
    if pilot:
        tasks.append(pilot)
    local = now.astimezone(ZoneInfo(schedule["zone"]))
    due = {}
    for kind, value in schedule["times"].items():
        hour, minute = (int(x) for x in value.split(":"))
        at = local.replace(hour=hour, minute=minute, second=0, microsecond=0)
        if kind == "weekly":
            at -= timedelta(days=at.weekday())  # Monday in the selected timezone.
        if at > local:
            at -= timedelta(days=7 if kind == "weekly" else 1)
        if at > datetime.fromisoformat(schedule["changed_at"]):
            due[kind] = at
    if not due and not schedule["telegram"]:
        return tasks, []
    # Reviews sent to Telegram contain counts only, and only for the work scope.
    board = view("work")
    counts = _summary(board, now)
    signature = hashlib.sha256(_json([
        counts, [(e["id"], e["revision"], e["status"]) for e in board["entries"]
                 if e["status"] != "ARCHIVED"],
    ]).encode()).hexdigest()
    notices = []
    with _db(write=True) as conn:
        if _policy(conn)["paused"] or _load(conn, "settings", "schedule") != schedule:
            return tasks, []
        if schedule["telegram"]:
            _urgent_notices(conn, board["entries"], now, notices)
        _decision_notices(conn, board["entries"], notices)
        for kind, at in due.items():
            key = f"review:{kind}"
            last = _load(conn, "settings", key, {})
            if last.get("at") and datetime.fromisoformat(last["at"]) >= at:
                continue
            _setting(conn, key, {"at": at.isoformat(), "signature": signature})
            if signature == last.get("signature") or not (counts["active"] or counts["done"]):
                continue
            highlights = [dict(id=e["id"], title=e["title"], due_at=e["due_at"],
                               status=e["status"], next_action=e["next_action"])
                          for e in board["entries"] if e["status"] not in TERMINAL][:5]
            notice = dict(at=at.isoformat(), kind=kind, title=REVIEW_NAMES[kind],
                          counts=counts, telegram=schedule["telegram"], highlights=highlights)
            conn.execute("INSERT INTO history(entry_id, data) VALUES (?, ?)", ("reviews", _json(
                dict(event="review", actor="scheduler", **notice))))
            notices.append(notice)
    return tasks, notices


def _urgent_notices(conn, entries: list[dict], now: datetime, notices: list[dict]) -> None:
    key = "urgent_entries"
    previous = _load(conn, "settings", key, {})
    current = {}
    for row in entries:
        if row["priority"] != "urgent" or row["status"] in TERMINAL | {"DEFERRED"}:
            continue
        needs_owner = row["status"] in {"WAITING_OWNER", "NEEDS_CLARIFICATION"} and not row.get("task_id")
        overdue = bool(row["due_at"] and datetime.fromisoformat(row["due_at"]) < now)
        if not needs_owner and not overdue:
            continue
        code = "decision" if needs_owner else "overdue"
        signature = [code, row["due_at"]]
        current[row["id"]] = signature
        if previous.get(row["id"]) == signature:
            continue
        title = "Срочно нужно решение" if needs_owner else "Просрочено срочное дело"
        notice = dict(at=now.isoformat(), kind="urgent", title=title, telegram=True,
                      chief_entry_id=row["id"])
        conn.execute("INSERT INTO history(entry_id, data) VALUES (?, ?)",
                     (row["id"], _json(dict(event="urgent", actor="scheduler", **notice))))
        notices.append(notice)
    if current != previous:
        _setting(conn, key, current)


def _decision_notices(conn, entries: list[dict], notices: list[dict]) -> None:
    """Каждое дело, впервые попавшее в «⏳ готово к вашему решению», шлёт
    один сигнал (дедуп по ревизии карточки, редизайн реестра 20.11)."""
    key = "decision_entries"
    previous = _load(conn, "settings", key, {})
    current = dict(previous)
    for row in entries:
        if row.get("task_id") or row["priority"] == "urgent":
            continue  # срочные уже сигналят через _urgent_notices
        if row["status"] not in {"WAITING_OWNER", "NEEDS_CLARIFICATION"}:
            continue
        signature = [row["status"], row["revision"]]
        if previous.get(row["id"]) == signature:
            current[row["id"]] = signature
            continue
        current[row["id"]] = signature
        notice = dict(at=_now().isoformat(), kind="decision",
                      title="Дело готово к вашему решению", telegram=True,
                      chief_entry_id=row["id"], has_product=bool(row.get("plan") or row.get("answer")))
        conn.execute("INSERT INTO history(entry_id, data) VALUES (?, ?)",
                     (row["id"], _json(dict(event="decision_notice", actor="scheduler", **notice))))
        notices.append(notice)
    # дела, ушедшие из ожидания, из дедупа убираем — сигнал повторится при возврате
    gone = set(previous) - {row["id"] for row in entries}
    for entry_id in gone:
        current.pop(entry_id, None)
    if current != previous:
        _setting(conn, key, current)


def history(area: str = "work") -> list:
    with _db() as conn:
        items = []
        for entry_id, raw, title in conn.execute("""
            SELECT h.entry_id, h.data, json_extract(e.data, '$.title')
            FROM history h LEFT JOIN entries e ON h.entry_id = e.id
            WHERE json_extract(e.data, '$.area') = ? OR h.entry_id = 'policy'
                OR (h.entry_id = 'reviews' AND ? = 'work')
            ORDER BY h.seq DESC LIMIT 100
        """, (area, area)):
            record = json.loads(raw)
            for key in ("proposal", "corrected"):
                record.pop(key, None)
            if title:
                record["entry_id"] = entry_id
                record["entry_title"] = title
            items.append(record)
        return items


def metrics(area: str) -> dict:
    with _db() as conn:
        rows = [json.loads(record[0]) for record in conn.execute("SELECT data FROM entries")]
        rows = [row for row in rows if row["area"] == area]
        entry_ids = {row["id"] for row in rows}
        outcomes: dict[str, int] = {}
        questions: set[str] = set()
        corrected: set[str] = set()
        executed = errors = authorized = 0
        for entry_id, encoded in conn.execute("SELECT entry_id, data FROM history"):
            if entry_id in entry_ids:
                record = json.loads(encoded)
                event = record["event"]
                if event == "feedback":
                    outcome = record["outcome"]
                    outcomes[outcome] = outcomes.get(outcome, 0) + 1
                    if outcome in {"edited", "misinterpreted"}:
                        corrected.add(entry_id)
                if record.get("requires_approval") or event == "clarify":
                    questions.add(entry_id)
                completed = event == "task_linked" or (
                    event == "send_result" and record.get("result") == "accepted")
                executed += completed
                authorized += completed and bool(record.get("policy"))
                errors += (event in {"send_interrupted", "execution_blocked"} or
                           (event == "send_result" and record.get("result") == "unknown"))
        return {
            "entries": len(rows), "linked_tasks": sum(bool(row["task_id"]) for row in rows),
            "smtp_accepted": sum(row.get("dispatch") == "accepted" for row in rows),
            "duplicate_deliveries": _load(conn, "settings", f"duplicates:{area}", 0),
            "feedback": outcomes,
            "entries_requiring_owner": len(questions), "corrected_entries": len(corrected),
            "operations_executed": executed, "operations_with_policy": authorized,
            "execution_incidents": errors,
        }
