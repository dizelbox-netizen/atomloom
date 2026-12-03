"""Автопланировщик дня (промпт 14/30, задача T1510, волна P1).

Реалистичный дневной план из активных задач очереди, ручной доступности
(календарной интеграции нет — свободные слоты не выдумываются), оценок
длительности и буфера под непредвиденное. План хранится как DailyPlan в
state/day-plans/<day>.json (не только в чате); до accept он черновик.
Внешние встречи и календарь план не меняет никогда — расхождения с
реальностью показываются как конфликты. Перестройка (replan) пересчитывает
только оставшиеся пункты; история ревизий — в самом плане.
"""
from __future__ import annotations

import json
import re
import threading
from datetime import date, datetime, timezone
from functools import wraps
from pathlib import Path
from zoneinfo import ZoneInfo

from server import config, scoring, store

SCHEMA_VERSION = "1.0"
TZ = "Europe/Moscow"

PLAN_STATUSES = ("draft", "accepted", "done")
ITEM_STATUSES = ("planned", "accepted", "done", "skipped", "moved")
BLOCK_KINDS = ("meeting", "focus", "break")
OWNERS = ("agent", "owner")

# Оценка длительности без измерений: диапазон, а не вымышленная точная цифра.
DEFAULT_EST = (30, 60)
DEFAULT_EST_BASIS = "нет измерений — диапазон 30–60 мин по умолчанию"
DEFAULT_BUFFER_MIN = 30
_MAX_ITEMS = 50
_MAX_BLOCKS = 30
_MAX_TEXT = 200

_TIME_RE = re.compile(r"^([01]\d|2[0-3]):[0-5]\d$")
_DAY_RE = re.compile(r"^\d{4}-\d{2}-\d{2}$")
_DAYPLAN_LOCK = threading.RLock()


def _locked(func):
    @wraps(func)
    def wrapped(*args, **kwargs):
        with _DAYPLAN_LOCK:
            return func(*args, **kwargs)
    return wrapped


def _check_day(value):
    day = str(value or "").strip()
    if not _DAY_RE.fullmatch(day):
        raise ValueError("дата должна быть в формате ГГГГ-ММ-ДД")
    date.fromisoformat(day)  # проверка реальности даты (13-й месяц отклонится)
    return day


def _minutes(value):
    h, m = str(value).split(":", 1)
    return int(h) * 60 + int(m)


def _hhmm(minutes):
    return "%02d:%02d" % (minutes // 60, minutes % 60)


# --- хранилище ---------------------------------------------------------------

def _dir():
    config.DAY_PLANS.mkdir(parents=True, exist_ok=True)
    return config.DAY_PLANS


def _path(day):
    return _dir() / (_check_day(day) + ".json")


def _read(day):
    p = _path(day)
    if not p.exists():
        return None
    try:
        data = json.loads(p.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return None
    if not isinstance(data, dict) or data.get("day") != day:
        return None
    return data


def _write(plan):
    store.atomic_write_text(
        _path(plan["day"]),
        json.dumps(plan, ensure_ascii=False, indent=1) + "\n")


def _now_iso():
    return datetime.now(timezone.utc).isoformat(timespec="seconds")


def today() -> str:
    return datetime.now(ZoneInfo(TZ)).date().isoformat()


# --- источники: задачи --------------------------------------------------------

_OWNER_TAGS = set(("владелец", "owner", "ручная", "вручную"))


def _due(task):
    """Жёсткий дедлайн из urgency due:ГГГГ-ММ-ДД; «скоро» — желательный срок."""
    u = str(task.get("urgency") or "")
    if u.startswith("due:"):
        raw = u[4:].strip()
        try:
            return date.fromisoformat(raw[:10]), "hard"
        except ValueError:
            return None, "hard"
    if u == "soon":
        return None, "desirable"
    return None, "none"


def _estimate(task):
    raw = task.get("duration_min")
    try:
        d = int(raw)
    except (TypeError, ValueError):
        d = None
    if d and d > 0:
        return d, d, "duration_min из задачи"
    return DEFAULT_EST[0], DEFAULT_EST[1], DEFAULT_EST_BASIS


def _title(task):
    for line in str(task.get("text") or "").splitlines():
        line = line.strip()
        if line and not line.startswith(("#", "---", "```")):
            return line[:_MAX_TEXT]
    return str(task.get("id") or "без названия")


def _candidate_tasks():
    """Активные задачи: open/in_progress — работа агентов, waits_owner и
    помеченные тегом владельца — время владельца («Нужен ты»). Шаблоны
    навыков в план не попадают."""
    out = []
    for t in store.list_tasks():
        st = t.get("status")
        if st not in ("open", "in_progress", "waits_owner"):
            continue
        if t.get("kind") == "skill" and st == "scheduled":
            continue
        if t.get("archived_from"):
            continue
        tags = set(str(x or "").lower() for x in (t.get("tags") or []))
        owner = "owner" if st == "waits_owner" or tags & _OWNER_TAGS else "agent"
        out.append(dict(task=t, owner=owner))
    return out


def _item_from_task(task, owner):
    est_lo, est_hi, basis = _estimate(task)
    due, deadline_kind = _due(task)
    priority, reason = scoring.compute_score(task)
    blocking = bool(due and due <= date.fromisoformat(today()))
    return dict(
        item_id="t-" + str(task.get("id")),
        title=_title(task),
        linked_task_id=task.get("id"),
        kind="task",
        owner=owner,
        earliest=None,
        latest=due.isoformat() if due else None,
        est_lo=est_lo,
        est_hi=est_hi,
        est_basis=basis,
        priority=priority,
        deadline_kind=deadline_kind,
        blocking=blocking,
        status="planned",
        slot=None,
        note=reason,
    )


# --- размещение по доступности -------------------------------------------------

def _sort_key(item):
    """Сначала жёсткие дедлайны (сегодня/просроченные — первыми), затем
    желательные сроки, затем по приоритету скоринга."""
    if item.get("deadline_kind") == "hard":
        if item.get("latest"):
            return (0, item["latest"], -item.get("priority", 0))
        return (1, "", -item.get("priority", 0))
    if item.get("deadline_kind") == "desirable":
        return (2, "", -item.get("priority", 0))
    return (3, "", -item.get("priority", 0))


def _block_minutes(block):
    return _minutes(block["end"]) - _minutes(block["start"])


def _overlaps(a, b):
    return _minutes(a["start"]) < _minutes(b["end"]) and \
        _minutes(b["start"]) < _minutes(a["end"])


def _active_items(plan):
    return [it for it in plan["items"] if it.get("status") in ("planned", "moved", "accepted")]


def _allocate(plan):
    """Раскладка активных пунктов по фокус-блокам доступности.

    Без доступности слоты не выдумываются: у пунктов slot=None и явная
    пометка. Перегрузка показывается как перегрузка (load.overloaded),
    фиктивный план не строится. Буфер DEFAULT_BUFFER_MIN резервируется
    от суммарного фокус-времени.
    """
    plan["assumptions"] = list(dict.fromkeys(
        [a for a in (plan.get("assumptions") or []) if "Календарь" in a]))
    plan["conflicts"] = []
    busy = {}
    for it in plan["items"]:
        if it.get("status") in ("done", "skipped"):
            busy[it["item_id"]] = it
    accepted = [it for it in plan["items"] if it.get("status") == "accepted"]
    active = [it for it in plan["items"] if it.get("status") in ("planned", "moved")]
    focus = sorted((b for b in plan["availability"] if b.get("kind") == "focus"),
                   key=lambda b: _minutes(b["start"]))
    meetings = [b for b in plan["availability"] if b.get("kind") == "meeting"]

    for f in focus:
        for m in plan["availability"]:
            if m.get("kind") == "meeting" and _overlaps(f, m):
                plan["conflicts"].append(
                    "Фокус-блок %s–%s пересекается со встречей «%s»"
                    % (f["start"], f["end"], m.get("label") or "без названия"))

    available = sum(max(0, _block_minutes(b)) for b in focus)
    accepted_min = sum(_minutes(it["slot"]["end"]) - _minutes(it["slot"]["start"])
                       for it in accepted if it.get("slot"))
    buffer_min = int(plan.get("buffer_min") or 0)
    usable = max(0, available - buffer_min) - accepted_min
    required = sum(int(it.get("est_hi") or 0) for it in active)
    plan["load"] = dict(required_min=required, available_min=usable,
                        accepted_min=accepted_min, buffer_min=buffer_min,
                        overloaded=required > usable)
    plan.setdefault("assumptions", [])
    if not plan["availability"]:
        plan["assumptions"].append(
            "Календарь не подключён, доступность не задана: свободные слоты "
            "не выдумываются — задайте блоки времени вручную.")
    plan["assumptions"] = list(dict.fromkeys(plan["assumptions"]))
    for it in active:
        if it.get("deadline_kind") == "hard" and it.get("latest") and it["latest"] < plan["day"]:
            plan["conflicts"].append(
                "Дедлайн %s уже прошёл: %s" % (it["latest"], it["title"]))
    if not focus:
        for it in active:
            it["slot"] = None
            it["note"] = "нет фокус-блоков доступности — время не назначено"
        return
    spent = 0
    bi = 0
    cur = _minutes(focus[0]["start"]) if focus else 0
    for it in sorted(active, key=_sort_key):
        need = max(5, int(it.get("est_lo") or 5))
        if spent + need > usable:
            it["slot"] = None
            it["note"] = "не хватает часов доступности — пункт вне сегодняшнего плана"
            continue
        placed = False
        while bi < len(focus) and not placed:
            b_end = _minutes(focus[bi]["end"])
            while cur + need <= b_end:
                slot = dict(start=_hhmm(cur), end=_hhmm(cur + need))
                if not any(_overlaps(slot, m) for m in meetings):
                    it["slot"] = slot
                    spent += need
                    cur += need
                    placed = True
                    break
                cur += 15
            if not placed:
                bi += 1
                if bi < len(focus):
                    cur = _minutes(focus[bi]["start"])
        if not placed:
            it["slot"] = None
            it["note"] = "не влезает в свободные фокус-блоки — перегрузка дня"


# --- публичные операции ---------------------------------------------------------

def _check_revision(plan, revision):
    if int(plan.get("revision") or 0) != int(revision):
        raise chief_conflict()


def chief_conflict():
    from server import chief_of_staff
    return chief_of_staff.Conflict("План изменился. Обновите его перед сохранением.")


def _history_add(plan, action, actor, reason="", changes=None):
    plan.setdefault("history", []).append(dict(
        at=_now_iso(), revision=plan.get("revision", 0), action=action,
        actor=actor, reason=str(reason or ""), changes=changes or []))


def _empty_plan(day):
    return dict(
        schema_version=SCHEMA_VERSION,
        day=_check_day(day),
        timezone=TZ,
        revision=0,
        status="draft",
        availability=[],
        top_outcomes=[],
        items=[],
        buffer_min=DEFAULT_BUFFER_MIN,
        load=dict(required_min=0, available_min=0, accepted_min=0,
                  buffer_min=DEFAULT_BUFFER_MIN, overloaded=False),
        conflicts=[],
        assumptions=["Календарь не подключён: встречи известны только из "
                     "ручных блоков доступности."],
        history=[],
        created_at=_now_iso(),
        updated_at=_now_iso(),
        actor="owner",
        scope="day",
    )


def get_plan(day):
    return _read(_check_day(day))


@_locked
def generate(day, actor="owner", reason=""):
    """Полная сборка плана дня из активных задач; доступность и статусы
    уже подтверждённых пунктов сохраняются. Повторный вызов детерминирован:
    тот же набор задач даёт тот же план (ревизия растёт)."""
    prev = _read(day) or _empty_plan(day)
    kept = {}
    for it in prev.get("items") or []:
        tid = it.get("linked_task_id")
        if tid and it.get("status") in ("done", "skipped", "accepted"):
            kept[tid] = it
    plan = _empty_plan(day)
    plan["revision"] = prev.get("revision", 0)
    plan["availability"] = prev.get("availability") or []
    plan["buffer_min"] = prev.get("buffer_min") or DEFAULT_BUFFER_MIN
    plan["status"] = prev.get("status") or "draft"
    plan["created_at"] = prev.get("created_at") or _now_iso()
    items = []
    for cand in _candidate_tasks()[:_MAX_ITEMS]:
        task = cand["task"]
        tid = task.get("id")
        if tid in kept:
            items.append(kept.pop(tid))
            continue
        items.append(_item_from_task(task, cand["owner"]))
    items.extend(kept.values())  # подтверждённые пункты по исчезнувшим задачам
    plan["items"] = items
    ranked = sorted(_active_items(plan), key=_sort_key)
    plan["top_outcomes"] = [
        dict(title=it["title"], item_id=it["item_id"],
             reason=it.get("note") or "")
        for it in ranked[:3]]
    _allocate(plan)
    plan["revision"] += 1
    plan["updated_at"] = _now_iso()
    plan["actor"] = actor
    _history_add(plan, "generate", actor, reason,
                 changes=["items: %d" % len(plan["items"])])
    _write(plan)
    return plan


@_locked
def set_availability(day, revision, blocks, actor="owner"):
    """Ручной ввод доступности (календаря нет): блоки meeting/focus/break.
    Встречи вводятся вручную как kind=meeting; план их никогда не создаёт
    и не переносит сам."""
    plan = _read(day)
    if not plan:
        plan = _empty_plan(day)
    _check_revision(plan, revision)
    if not isinstance(blocks, list) or len(blocks) > _MAX_BLOCKS:
        raise ValueError("blocks должен быть списком до %d блоков" % _MAX_BLOCKS)
    clean = []
    seen_ids = set()
    for i, b in enumerate(blocks):
        if not isinstance(b, dict):
            raise ValueError("блок %d: должен быть объектом" % (i + 1))
        start = str(b.get("start") or "")
        end = str(b.get("end") or "")
        kind = str(b.get("kind") or "focus")
        if not _TIME_RE.fullmatch(start) or not _TIME_RE.fullmatch(end):
            raise ValueError("блок %d: время в формате ЧЧ:ММ" % (i + 1))
        if _minutes(end) <= _minutes(start):
            raise ValueError("блок %d: конец должен быть позже начала" % (i + 1))
        if kind not in BLOCK_KINDS:
            raise ValueError("блок %d: kind должен быть %s" % (i + 1, "/".join(BLOCK_KINDS)))
        bid = str(b.get("block_id") or "b%d" % (i + 1))
        if bid in seen_ids:
            raise ValueError("блок %d: дублирующийся block_id %s" % (i + 1, bid))
        seen_ids.add(bid)
        clean.append(dict(block_id=bid, start=start, end=end, kind=kind,
                          label=str(b.get("label") or "")[:200]))
    plan["availability"] = clean
    _allocate(plan)
    plan["revision"] += 1
    plan["updated_at"] = _now_iso()
    plan["actor"] = actor
    _history_add(plan, "availability", actor, "", changes=["blocks: %d" % len(clean)])
    _write(plan)
    return plan


@_locked
def accept(day, revision, actor="owner"):
    """Подтверждение плана владельцем. Внешние встречи и календарь не
    затрагиваются: accept меняет только статус самого плана."""
    plan = _read(day)
    if not plan:
        raise KeyError(day)
    _check_revision(plan, revision)
    if plan.get("status") == "done":
        raise chief_conflict()
    plan["status"] = "accepted"
    for it in plan.get("items") or []:
        if it.get("status") == "planned":
            it["status"] = "accepted"
    plan["revision"] += 1
    plan["updated_at"] = _now_iso()
    plan["actor"] = actor
    _history_add(plan, "accept", actor)
    _write(plan)
    return plan


@_locked
def replan(day, revision, reason="", actor="owner"):
    """Инкрементальная перестройка: пункты done/skipped/accepted/planned
    остаются (у оставшихся пересчитывается раскладка), новые активные задачи
    добавляются, исчезнувшие — убираются с записью в историю. История
    ревизий сохраняется."""
    plan = _read(day)
    if not plan:
        raise KeyError(day)
    _check_revision(plan, revision)
    old_by_id = dict((it.get("item_id"), it) for it in plan.get("items") or [])
    old_tasks = set(it.get("linked_task_id") for it in plan.get("items") or [])
    items = []
    for it in plan.get("items") or []:
        if it.get("status") in ("done", "skipped", "accepted", "planned", "moved"):
            items.append(it)
    kept_tasks = set(it.get("linked_task_id") for it in items)
    dropped, added = [], []
    candidates = _candidate_tasks()[:_MAX_ITEMS]
    cand_ids = set(c["task"].get("id") for c in candidates)
    for it in list(items):
        tid = it.get("linked_task_id")
        if (it.get("status") in ("planned", "moved") and tid not in cand_ids):
            items.remove(it)
            dropped.append(it.get("title"))
    for cand in candidates:
        tid = cand["task"].get("id")
        if tid in old_tasks:
            continue
        items.append(_item_from_task(cand["task"], cand["owner"]))
        added.append(tid)
    plan["items"] = items
    ranked = sorted(_active_items(plan), key=_sort_key)
    plan["top_outcomes"] = [
        dict(title=it["title"], item_id=it["item_id"],
             reason=it.get("note") or "")
        for it in ranked[:3]]
    _allocate(plan)
    plan["revision"] += 1
    plan["updated_at"] = _now_iso()
    plan["actor"] = actor
    changes = []
    if dropped:
        changes.append("убраны: " + ", ".join(dropped[:10]))
    if added:
        changes.append("добавлены: " + ", ".join(added[:10]))
    _history_add(plan, "replan", actor, reason, changes=changes)
    _write(plan)
    return plan


@_locked
def patch_item(day, revision, item_id, action, start=None, end=None,
               actor="owner"):
    """Ручное действие над пунктом: move (перенести на слот), skip,
    complete, reopen. Задачи обновляются только штатным API очереди —
    здесь меняется лишь пункт плана."""
    plan = _read(day)
    if not plan:
        raise KeyError(day)
    _check_revision(plan, revision)
    item = next((it for it in plan["items"] if it.get("item_id") == item_id), None)
    if not item:
        raise KeyError(item_id)
    changes = [item_id + ": " + action]
    if action == "move":
        if not _TIME_RE.fullmatch(str(start or "")) or not _TIME_RE.fullmatch(str(end or "")):
            raise ValueError("время слота в формате ЧЧ:ММ")
        if _minutes(end) <= _minutes(start):
            raise ValueError("конец слота должен быть позже начала")
        item["slot"] = dict(start=start, end=end)
        item["status"] = "moved"
        item["note"] = "перенесено владельцем"
    elif action == "skip":
        item["status"] = "skipped"
        item["note"] = "отложено владельцем"
    elif action == "complete":
        item["status"] = "done"
    elif action == "reopen":
        item["status"] = "planned"
    else:
        raise ValueError("действие должно быть move/skip/complete/reopen")
    _allocate(plan)
    plan["revision"] += 1
    plan["updated_at"] = _now_iso()
    plan["actor"] = actor
    _history_add(plan, "item:" + action, actor, "", changes=changes)
    _write(plan)
    return plan


def summary_text(plan):
    """Короткий план «Сегодня» для Telegram/чата: топ-результаты, блоки,
    «Нужен ты». Без выдуманных деталей."""
    lines = ["План на %s (rev %d, %s)" % (plan["day"], plan.get("revision", 0),
                                         plan.get("status", ""))]
    outcomes = plan.get("top_outcomes") or []
    if outcomes:
        lines.append("")
        lines.append("Главное сегодня:")
        for i, o in enumerate(outcomes, start=1):
            lines.append("%d. %s" % (i, o.get("title") or ""))
    scheduled = sorted(
        (it for it in plan.get("items") or []
         if it.get("slot") and it.get("status") not in ("done", "skipped")),
        key=lambda it: (it["slot"] or dict()).get("start", ""))
    if scheduled:
        lines.append("")
        lines.append("Блоки времени:")
        for it in scheduled:
            lines.append("%s–%s %s" % (it["slot"]["start"], it["slot"]["end"],
                                       it["title"]))
    needs = [it for it in plan.get("items") or [] if it.get("owner") == "owner"
             and it.get("status") not in ("done", "skipped")]
    load = plan.get("load") or dict()
    if needs or load.get("overloaded") or plan.get("conflicts"):
        lines.append("")
        lines.append("Нужен ты:")
        for it in needs:
            lines.append("- %s (требует вашего решения/времени)" % it["title"])
        if load.get("overloaded"):
            lines.append("Перегрузка: задач на %s мин, доступно %s мин"
                         % (load.get("required_min"), load.get("available_min")))
        for c in plan.get("conflicts") or []:
            lines.append("Конфликт: " + str(c))
    return "\n".join(lines)
