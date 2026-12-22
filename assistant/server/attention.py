"""Центр «Нужен ты» (промпт 09/30, задача T1505).

Единый приоритизированный агрегатор блокирующих решений владельца:
уточнения задач (waits_owner), приостановленные задачи (blocked),
непройденные гейты качества (quality) и заявки на гранты policy
(внешние/разрушающие действия ждут разрешения). Шум уведомлений сюда
не попадает: показываются только пункты, где без решения владельца
работа стоит.

Адаптеры только ЧИТАЮТ исходные подсистемы — состояние решения остаётся
в задаче (notes/status/quality) и в policy-грантах; attention-центр —
индекс и интерфейс, не второй источник истины (п. 2-3 промпта).
Идентификаторы пунктов стабильны (attention_id = хэш origin), поэтому
решения и snooze переживают перезапуск и не дублируются между вызовами.

Ранжирование прозрачное: score = base(urgency) + blocking + risk + wait,
объяснение хранится в item["ranking"] — оценку можно проверить руками,
непрозрачной эвристики нет (п. 4 промпта).

Действия act (answer/resume/drop/waive/approve/reject) исполняют
реальный эффект в ИСХОДНОЙ подсистеме и записывают решение в реестр;
повторный act с тем же выбором при той же ревизии источника идемпотентен
— внешний эффект не повторяется (п. 5 промпта). snooze прячет пункт до
срока. Действия — только владельца: вызов от имени агента отклоняется
(PermissionError → 403 на уровне API).
"""
from __future__ import annotations

import hashlib
import json
import threading
from datetime import datetime, timedelta, timezone
from functools import wraps
from pathlib import Path

from server import config, quality, scoring, store

SCHEMA_VERSION = "1.0"

ORIGINS = ("task_clarify", "task_blocked", "quality_gate", "policy_grant")
CHOICES = dict(
    task_clarify=("answer",),
    task_blocked=("resume", "drop"),
    quality_gate=("waive",),
    policy_grant=("approve", "reject"),
)

URGENCY_BASE = dict(urgent=40, high=30, normal=20, low=10)
BLOCKING_BONUS = dict(high=20, medium=8, low=0)
RISK_BONUS = dict(high=10, medium=5, low=0)
# +2 к весу за каждый час ожидания, максимум 30: старые пункты не вытесняют
# новые бесконечно, но и не теряются (прозрачно в ranking.wait)
WAIT_BONUS_PER_HOUR = 2.0
WAIT_BONUS_MAX = 30.0

_MAX_TEXT = 2000
_MAX_ITEMS = 200

_LOCK = threading.RLock()


def _locked(func):
    @wraps(func)
    def wrapped(*args, **kwargs):
        with _LOCK:
            return func(*args, **kwargs)
    return wrapped


# --- хранилище решений и snooze ----------------------------------------------

def _dir() -> Path:
    config.ATTENTION.mkdir(parents=True, exist_ok=True)
    return config.ATTENTION


def _decisions_path() -> Path:
    return _dir() / "decisions.jsonl"


def _snoozes_path() -> Path:
    return _dir() / "snoozes.json"


def _read_decisions() -> list:
    p = _decisions_path()
    if not p.exists():
        return []
    out = []
    for line in p.read_text(encoding="utf-8").splitlines():
        try:
            row = json.loads(line)
        except ValueError:
            continue
        if isinstance(row, dict) and row.get("attention_id"):
            out.append(row)
    return out


def _read_snoozes() -> dict:
    p = _snoozes_path()
    if not p.exists():
        return dict()
    try:
        data = json.loads(p.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return dict()
    return data if isinstance(data, dict) else dict()


def _write_snoozes(data: dict) -> None:
    store.atomic_write_text(
        _snoozes_path(),
        json.dumps(data, ensure_ascii=False, indent=1) + "\n")


def _attention_id(origin_type: str, origin_id: str) -> str:
    raw = origin_type + ":" + origin_id
    return "a-" + hashlib.sha256(raw.encode("utf-8")).hexdigest()[:12]


def _iso(dt: datetime) -> str:
    if dt.tzinfo is None:
        dt = dt.replace(tzinfo=timezone.utc)
    return dt.isoformat()


def _parse_iso(value: str) -> datetime | None:
    try:
        dt = datetime.fromisoformat(str(value or "").replace("Z", "+00:00"))
    except ValueError:
        return None
    if dt.tzinfo is None:
        dt = dt.replace(tzinfo=timezone.utc)
    return dt


# --- адаптеры источников (только чтение исходных подсистем) -------------------

def _items_from_tasks(tasks: list) -> list:
    """Уточнения (waits_owner с открытой clarify-формой или owner_question)
    и приостановленные задачи (blocked). Один вопрос = одна карточка:
    attention_id выводится от источника, повторные сборки не плодят дублей."""
    items = []
    for t in tasks:
        status = str(t.get("status") or "")
        tid = str(t.get("id") or "")
        rev = int(t.get("rev") or 0)
        if status == "waits_owner":
            try:
                pending = store.pending_clarify_text(tid)
            except Exception:
                pending = None
            # T3272 (владелец 04.12): сырой фенс clarify в «Нужен ты»
            # выглядел битым кодом — показываем человекочитаемые вопросы;
            # не разобрался блок — прежнее поведение.
            from server import clarify
            question = (clarify.question_text(pending or "").strip()
                        or (pending or str(t.get("owner_question") or "")).strip())
            if question:
                items.append(_make_item(
                    origin_type="task_clarify",
                    origin_id=tid + ":clarify",
                    task_id=tid, origin_revision=rev,
                    title=str(t.get("title") or tid),
                    reason=question[:_MAX_TEXT],
                    urgency="high", blocking="high", risk="medium",
                    recommended_action="ответить на вопрос в чате задачи",
                    choices=[dict(id="answer", title="Ответить",
                                  requires_text=True)]))
        elif status == "blocked":
            reason = (str(t.get("result") or "").strip()
                      or "задача приостановлена исполнителем")
            items.append(_make_item(
                origin_type="task_blocked",
                origin_id=tid + ":blocked",
                task_id=tid, origin_revision=rev,
                title=str(t.get("title") or tid),
                reason=reason[:_MAX_TEXT],
                urgency="normal", blocking="medium", risk="low",
                recommended_action="вернуть в очередь или отменить",
                choices=[dict(id="resume", title="Вернуть в очередь"),
                         dict(id="drop", title="Отменить")]))
    return items


def _items_from_quality(tasks: list) -> list:
    """Непройденные гейты качества: release задачи блокируется, пока
    проверка не пройдена или не прощена владельцем (quality.blocking)."""
    items = []
    for t in tasks:
        if str(t.get("status")) in ("done", "dropped", "archived"):
            continue
        for c in quality.blocking(t):
            items.append(_make_item(
                origin_type="quality_gate",
                origin_id=str(t.get("id") or "") + ":" + str(c.get("id") or "?"),
                task_id=str(t.get("id") or ""),
                origin_revision=int(t.get("rev") or 0),
                title=str(c.get("title") or c.get("id") or "проверка"),
                reason="проверка «%s» в статусе %s — релиз задачи заблокирован"
                       % (c.get("title") or c.get("id"),
                          c.get("status") or "pending"),
                urgency="normal", blocking="medium", risk="medium",
                recommended_action="прогнать проверку или простить с причиной",
                choices=[dict(id="waive", title="Простить (waive)",
                              requires_text=True)]))
    return items


def _items_from_grants() -> list:
    """Заявки на гранты policy: внешнее/разрушающее действие агента ждёт
    решения владельца — работа агента стоит (status=requested)."""
    from server import policy
    items = []
    try:
        grants = policy.grants_list()
    except Exception:
        return items
    for g in grants:
        if str(g.get("status") or "") != "requested":
            continue
        what = str(g.get("summary") or g.get("target") or g.get("op") or "")
        items.append(_make_item(
            origin_type="policy_grant",
            origin_id=str(g.get("id") or ""),
            task_id=str(g.get("task_id") or ""),
            origin_revision=0,
            title="Запрос разрешения: " + what[:120],
            reason="агент %s просит разрешение: %s (%s)"
                   % (g.get("by") or g.get("agent") or "агент",
                      g.get("op") or "?",
                      g.get("tool") or g.get("target") or "-"),
            urgency="high", blocking="high", risk="high",
            recommended_action="одобрить или отклонить заявку",
            choices=[dict(id="approve", title="Одобрить"),
                     dict(id="reject", title="Отклонить")]))
    return items


# --- модель пункта и ранжирование ----------------------------------------------

def _make_item(*, origin_type, origin_id, task_id, origin_revision, title,
               reason, urgency, blocking, risk, recommended_action, choices):
    if origin_type not in ORIGINS:
        raise ValueError("origin_type — одно из %s" % "|".join(ORIGINS))
    if urgency not in URGENCY_BASE:
        raise ValueError("urgency — одна из %s" % "|".join(URGENCY_BASE))
    return dict(
        attention_id=_attention_id(origin_type, origin_id),
        schema_version=SCHEMA_VERSION,
        origin_type=origin_type,
        origin_id=origin_id,
        origin_revision=origin_revision,
        task_id=task_id or "",
        title=title,
        reason=reason,
        urgency=urgency,
        blocking=blocking,
        risk=risk,
        recommended_action=recommended_action,
        choices=choices,
        status="open",
        ranking=None,
    )


def _waiting_hours(task: dict) -> float:
    """Часов с последнего обновления задачи (бонус ожидания в ranking)."""
    dt = _parse_iso(str((task or dict()).get("updated") or ""))
    if dt is None:
        return 0.0
    return max(0.0, (datetime.now(timezone.utc) - dt).total_seconds() / 3600.0)


def _rank(item: dict, waiting_hours: float) -> dict:
    """Прозрачный скоринг (п. 4 промпта): base по срочности + бонус
    блокирующего эффекта + риск + бонус за время ожидания. Объяснение —
    в item["ranking"]: каждую компоненту можно проверить руками."""
    base = URGENCY_BASE[item["urgency"]]
    blocking = BLOCKING_BONUS.get(item["blocking"], 0)
    risk = RISK_BONUS.get(item["risk"], 0)
    wait = round(min(WAIT_BONUS_MAX, WAIT_BONUS_PER_HOUR * waiting_hours), 1)
    return dict(
        score=round(base + blocking + risk + wait, 1),
        base=base, blocking=blocking, risk=risk, wait=wait,
        waiting_hours=round(waiting_hours, 1),
        explanation="urgency=%s(%d) + blocking=%s(%d) + risk=%s(%d) + wait %.1fч(+%.1f)"
                    % (item["urgency"], base, item["blocking"], blocking,
                       item["risk"], risk, waiting_hours, wait))


def _open_items(*, use_snapshot=False) -> list:
    """Живые открытые пункты всех источников, отсортированные по score."""
    tasks = [t for t in store.list_tasks(queue_order=False, use_snapshot=use_snapshot)
             if t.get("status") not in ("done", "dropped", "archived")]
    tasks.sort(key=lambda t: (scoring.compute_score(t)[0], t.get("created", "")), reverse=True)
    by_id = dict((str(t.get("id")), t) for t in tasks)
    items = (_items_from_tasks(tasks) + _items_from_quality(tasks)
             + _items_from_grants())
    for it in items:
        t = by_id.get(it.get("task_id") or "")
        hours = _waiting_hours(t) if t else 0.0
        it["ranking"] = _rank(it, hours)
        it["created_at"] = str(t.get("updated") or "") if t else store.now_iso()
        it["updated_at"] = store.now_iso()
    items.sort(key=lambda x: x["ranking"]["score"], reverse=True)
    return items[:_MAX_ITEMS]


def _snooze_active(snooze: dict) -> bool:
    dt = _parse_iso(str((snooze or dict()).get("until") or ""))
    return dt is not None and dt > datetime.now(timezone.utc)


def _summary(pending: list) -> dict:
    by_origin = dict()
    for it in pending:
        by_origin[it["origin_type"]] = by_origin.get(it["origin_type"], 0) + 1
    return dict(
        pending=len(pending),
        urgent=sum(1 for it in pending if it["blocking"] == "high"),
        by_origin=by_origin)


def list_items(filter: str = "pending", group_by: str = "") -> dict:
    """Список пунктов: pending (открытые без активного snooze), urgent
    (только высокий блокирующий эффект), all — как pending (решённые
    пункты исчезают из живого индекса; история — в decisions.jsonl)."""
    if filter not in ("urgent", "pending", "all"):
        raise ValueError("filter — urgent|pending|all")
    snoozes = _read_snoozes()
    open_items = _open_items()
    pending = [it for it in open_items
               if not _snooze_active(snoozes.get(it["attention_id"]))]
    items = [it for it in pending
             if filter != "urgent" or it["blocking"] == "high"]
    out = dict(schema_version=SCHEMA_VERSION, filter=filter,
               items=items, count=len(items), summary=_summary(pending))
    if group_by == "task":
        groups = dict()
        for it in items:
            groups.setdefault(it.get("task_id") or "", []).append(it)
        out["groups"] = [dict(task_id=tid, count=len(rows), items=rows)
                         for tid, rows in
                         sorted(groups.items(), key=lambda kv: -len(kv[1]))]
    return out


def count() -> dict:
    """Компактный счётчик для бейджа UI и Telegram-подборок: открытые
    пункты без активного snooze."""
    snoozes = _read_snoozes()
    return _summary([it for it in _open_items(use_snapshot=True)
                     if not _snooze_active(snoozes.get(it["attention_id"]))])


# --- действия -------------------------------------------------------------------

def _find_open(attention_id: str) -> dict:
    for it in _open_items():
        if it["attention_id"] == attention_id:
            return it
    raise KeyError(attention_id)


def _decision_exists(attention_id: str, choice: str, origin_revision) -> dict | None:
    """Идемпотентность (п. 5, тесты раздела 7): тот же выбор при той же
    ревизии источника означает, что эффект уже применён — повторять нельзя."""
    for row in _read_decisions():
        if row.get("attention_id") != attention_id or row.get("choice") != choice:
            continue
        if origin_revision is None or row.get("source_revision") == origin_revision:
            return row
    return None


@_locked
def act(attention_id: str, choice: str, *, by: str = "owner",
        note: str = "", expected_revision=None) -> dict:
    """Решение владельца по пункту: исполняет реальный эффект в исходной
    подсистеме и записывает решение в реестр (decisions.jsonl). Повторный
    вызов с тем же выбором при той же ревизии — no-op (repeated=True).
    Агент действием владельца быть не может (PermissionError)."""
    if by != "owner":
        raise PermissionError("действия центра доступны только владельцу")
    if choice not in ("answer", "resume", "drop", "waive", "approve", "reject"):
        raise ValueError("choice — answer|resume|drop|waive|approve|reject")
    try:
        item = _find_open(attention_id)
    except KeyError:
        # пункт уже решён и исчез из живого индекса: если тот же выбор уже
        # записан — это повторный вызов, эффект не повторяем (идемпотентность)
        prev = _decision_exists(attention_id, choice, None)
        if prev is not None:
            return dict(decision=prev, repeated=True)
        raise
    if choice not in CHOICES[item["origin_type"]]:
        raise ValueError("для %s допустимо: %s"
                         % (item["origin_type"],
                            "|".join(CHOICES[item["origin_type"]])))
    origin_revision = int(item.get("origin_revision") or 0)
    if (expected_revision is not None
            and int(expected_revision) != origin_revision):
        raise store.RevisionConflict(
            "ревизия источника уже %s, ожидалась %s — перечитайте "
            "/api/attention и повторите"
            % (origin_revision, expected_revision))
    prev = _decision_exists(attention_id, choice, origin_revision)
    if prev is not None:
        return dict(decision=prev, repeated=True)
    effect = _apply(item, choice, note=note)
    decision = dict(
        attention_id=attention_id, choice=choice, actor=by,
        at=store.now_iso(), source_revision=origin_revision,
        note=str(note or "")[:1000], effect=effect)
    with _decisions_path().open("a", encoding="utf-8") as f:
        f.write(json.dumps(decision, ensure_ascii=False) + "\n")
    snoozes = _read_snoozes()
    if attention_id in snoozes:
        snoozes.pop(attention_id)
        _write_snoozes(snoozes)
    return dict(decision=decision, repeated=False)


def _answer_note(task_id: str, note: str) -> str:
    """Сформировать ответ владельца в формате clarify-карточки, чтобы он
    снял вопрос (clarify.is_answer): заголовок карточки + "N. вопрос — ответ".
    Если текст уже в формате карточки (как шлёт ClarifyCard) — не трогаем;
    свободный текст раскладываем по вопросам: по строке на вопрос, одна
    строка отвечает на все вопросы этой карточки."""
    from server import clarify, note_kind
    text = str(note or "").strip()
    if not text:
        return text
    task = store.read_task(task_id) or dict()
    card = clarify.pending_view(task.get("notes") or [], task_id)
    if not card:
        return text
    payload = clarify.parse_payload(card.get("json") or "") or dict()
    if clarify.is_answer(text, payload):
        return text
    title = clarify._answer_title(payload.get("title") or "") or "Ответ"
    lines = [line.strip() for line in text.splitlines() if line.strip()]
    answers = lines
    if len(answers) < len(payload.get("questions") or []):
        answers = [text] * len(payload.get("questions") or [])
    out = [title, ""]
    for i, q in enumerate(payload.get("questions") or []):
        out.append("%d. %s — %s" % (i + 1, q.get("text") or "", answers[i]))
    return "\n".join(out)


def _apply(item: dict, choice: str, *, note: str = "") -> dict:
    """Реальный эффект в исходной подсистеме: ответ дописывается в чат
    задачи, blocked меняет статус, гейт прощается через quality.waive_check,
    грант решается через policy.decide_grant. Циклических событий нет:
    пункт исчезает сам, когда исходное состояние меняется."""
    origin = item["origin_type"]
    task_id = item.get("task_id") or ""
    if origin == "task_clarify" and choice == "answer":
        text = _answer_note(task_id, str(note or ""))
        if not text:
            raise ValueError("для ответа нужен текст (note)")
        from server import loom
        if result := loom.answer_attention(store.read_task(task_id) or {}, text):
            return result
        store.append_note(task_id, text)
        return dict(kind="note_appended", task_id=task_id)
    if origin == "task_blocked":
        if choice == "resume":
            store.update_task(task_id, status="open")
            store.append_log(task_id,
                             "Центр «Нужен ты»: возвращена в очередь владельцем")
            return dict(kind="status_open", task_id=task_id)
        store.update_task(task_id, status="dropped")
        store.append_log(task_id, "Центр «Нужен ты»: отменена владельцем")
        return dict(kind="status_dropped", task_id=task_id)
    if origin == "quality_gate" and choice == "waive":
        reason = str(note or "").strip()
        if not reason:
            raise ValueError("waive требует причину (note)")
        check_id = item["origin_id"].split(":", 1)[1]
        quality.waive_check(task_id, check_id, reason, by="owner")
        return dict(kind="check_waived", task_id=task_id, check_id=check_id)
    if origin == "policy_grant":
        from server import policy
        grant_id = item["origin_id"]
        if choice == "approve":
            policy.decide_grant(grant_id, "grant", by="owner", comment=note)
            return dict(kind="grant_granted", grant_id=grant_id)
        policy.decide_grant(grant_id, "deny", by="owner", comment=note)
        return dict(kind="grant_denied", grant_id=grant_id)
    raise ValueError("недопустимое действие для %s" % origin)


@_locked
def snooze(attention_id: str, until_s: int = 3600, *, by: str = "owner") -> dict:
    """Спрятать пункт до срока (настройка допустимой частоты напоминаний,
    п. 7): список его не показывает, пока snooze активен; истёкший гаснет
    сам при следующем чтении."""
    if by != "owner":
        raise PermissionError("snooze доступен только владельцу")
    until_s = int(until_s)
    if not 60 <= until_s <= 7 * 24 * 3600:
        raise ValueError("until_s — от 60 до %d" % (7 * 24 * 3600))
    _find_open(attention_id)
    snoozes = _read_snoozes()
    until = _iso(datetime.now(timezone.utc) + timedelta(seconds=until_s))
    snoozes[attention_id] = dict(until=until, by=by, at=store.now_iso())
    _write_snoozes(snoozes)
    return dict(attention_id=attention_id, until=until)


# --- дайджест -------------------------------------------------------------------

_ORIGIN_LABELS = (
    ("task_clarify", "Ждут ответа"),
    ("policy_grant", "Запросы разрешений"),
    ("quality_gate", "Гейты качества"),
    ("task_blocked", "Приостановлены"),
)


def _plural(n: int) -> str:
    if n % 10 == 1 and n % 100 != 11:
        return "%d пункт"
    if n % 10 in (2, 3, 4) and not 11 <= n % 100 <= 14:
        return "%d пункта"
    return "%d пунктов"


def _plural_word(n: int) -> str:
    return _plural(n) % n


def _clip_lines(text: str, limit: int = 4000) -> str:
    """Обрезка дайджеста до лимита ЦЕЛЫМИ строками (не разрезая посередине).
    Если первая строка сама длиннее лимита — режется по лимиту: пустой
    дайджест при непустом списке пунктов хуже обрезанной строки."""
    if len(text) <= limit:
        return text
    out = []
    size = 0
    for line in text.splitlines():
        if size + len(line) + 1 > limit:
            if not out:
                out.append(line[:limit])
            break
        out.append(line)
        size += len(line) + 1
    return "\n".join(out)


def digest(limit: int = 10) -> dict:
    """Компактная подборка для Telegram/почты (п. 7, п. 9 промпта):
    только открытые пункты, группировка по типу источника. Пуш выполняет
    вызывающая сторона (notify/telegram), центр даёт готовый текст."""
    snoozes = _read_snoozes()
    pending = [it for it in _open_items()
               if not _snooze_active(snoozes.get(it["attention_id"]))]
    if not pending:
        return dict(text="Нужен ты: пусто — все решения приняты.", count=0)
    by_origin = dict()
    for it in pending:
        by_origin.setdefault(it["origin_type"], []).append(it)
    lines = []
    for origin, label in _ORIGIN_LABELS:
        rows = by_origin.get(origin) or []
        if not rows:
            continue
        lines.append("%s — %d:" % (label, len(rows)))
        for it in rows[:limit]:
            line = "- %s: %s" % (str(it["title"])[:80], str(it["reason"])[:120])
            if it.get("task_id"):
                line += " [%s]" % it["task_id"]
            lines.append(line)
        if len(rows) > limit:
            lines.append("и ещё %d" % (len(rows) - limit))
    head = "Нужен ты: ждут решения — " + _plural_word(len(pending)) + "."
    return dict(text=head + "\n\n" + _clip_lines("\n".join(lines)), count=len(pending))
