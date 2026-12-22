"""Универсальный Inbox (промпт 08/30, волна P1, задача T1507).

Единая очередь triage разрешённых событий из почты, рабочих чатов,
Telegram, документов и задач: элемент попадает в очередь идемпотентным
ingest'ом, классифицируется детерминированной эвристикой (task/idea/
event/reference/ignore; неоднозначное — uncertain без действий),
владелец решает судьбу элемента в UI: классифицирует, привязывает к
существующим задачам, создаёт задачу с трассировкой первоисточника
или архивирует.

Хранилище — markdown+frontmatter в state/inbox_items/ (state/ — источник
истины, паттерн contacts.py/commitments.py: файл — правды носитель,
атомарная запись, история событий в frontmatter). state/inbox/ НЕ трогаем:
это каталог загруженных файлов владельца; элементы ссылаются на него
через content_ref.

Правила владельца (server/inbox_rules.py, уточнение 03.12) применяются
сразу при ingest'е: типовое письмо/пост автоматически помечается
прочитанным (EWS IsRead), уходит в архив или и то и другое.

Ключевые правила:
- Стабильный item_id = хэш (source + external_id + content_version):
  повторный ingest того же события не создаёт дубль (п. 4 промпта).
- Классификатор — детерминированная эвристика по лексическим маркерам,
  без LLM (проверяемость в тестах). uncertain никаких действий не
  создаёт (п. 6): карточка ждёт решения владельца.
- Скоуп-изоляция (п. 3): элемент имеет scope personal|work; элемент с
  scope=personal не виден при выборке work (личное письмо недоступно
  рабочей роли).
- Ссылки (linking) — предложение по пересечению токенов с открытыми
  задачами (store.list_tasks); присоединение — явное решение владельца.
- Создание задачи — через штатный store.create_task + append_note с
  трассировкой; повторный вызов не плодит задач (created_task_id).
- Bulk triage — только безопасные действия (archive/classify) с undo
  из history и audit-событиями (п. 9).
- Недоступный источник фиксируется в реестре источников как degraded,
  watermark источника переживает рестарт (п. 10).
"""
from __future__ import annotations

import hashlib
import json
import os
import re
import threading
from copy import deepcopy
from datetime import datetime, timezone
from functools import lru_cache
from pathlib import Path

from server import config, inbox_rules
from server.store import _parse_frontmatter, atomic_write_text

SCHEMA_VERSION = 1

SOURCES = ("email", "telegram", "chat", "document", "task", "manual",
           "chatzone", "jira", "calendar")
ITEM_TYPES = ("message", "document", "attachment")
SCOPES = ("personal", "work")
CLASSES = ("task", "idea", "event", "reference", "ignore")
CLASSIFICATIONS = ("unclassified",) + CLASSES
STATUSES = ("new", "triaged", "archived")
CONFIDENCE = ("high", "medium", "low")

_LOCK = threading.RLock()

_MAX_TEXT = 20_000      # тело события в записи (согласовано с коллектором)
_MAX_INGEST_TEXT = 200_000  # контролируемый отказ на чрезмерном тексте
_MAX_ATTACHMENTS = 10
_MAX_BULK = 100

ITEM_FIELDS = ("source", "external_id", "content_version", "thread_ref",
               "item_type", "sender", "received_at", "title", "preview",
               "content_ref", "permissions", "scope", "classification",
               "confidence", "rationale", "evidence", "processing_status",
               "linked_task_ids", "created_task_id", "account", "channel",
               "snoozed_until", "channel_type", "is_mention", "author_name", "channel_id")


def enabled() -> bool:
    return bool(getattr(config, "INBOX_ENABLED", True))


def _now() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%S+00:00")


def _parse_ts(value) -> datetime | None:
    try:
        dt = datetime.fromisoformat(str(value).replace("Z", "+00:00"))
    except (TypeError, ValueError):
        return None
    return dt if dt.tzinfo else dt.replace(tzinfo=timezone.utc)


def _dir() -> Path:
    p = Path(config.STATE) / "inbox_items"
    p.mkdir(parents=True, exist_ok=True)
    return p


# --- frontmatter-хранилище (паттерн contacts.py/commitments.py) ----------------

def _encode(value):
    if isinstance(value, bool):
        return "true" if value else "false"
    if isinstance(value, (list, tuple, dict)):
        return json.dumps(value, ensure_ascii=False)
    if isinstance(value, int):
        return str(value)
    return json.dumps(str(value), ensure_ascii=False)


def _dump(entry: dict) -> None:
    order = ["item_id", "schema_version"] + list(ITEM_FIELDS) + [
        "created", "updated", "version", "history"]
    lines = ["---"]
    for key in order:
        if key in entry and entry[key] is not None:
            lines.append("%s: %s" % (key, _encode(entry[key])))
    lines.append("---")
    atomic_write_text(
        _dir() / (str(entry["item_id"]) + ".md"),
        "\n".join(lines) + "\n\n" + str(entry.get("body") or "") + "\n")


def _read(p: Path) -> dict | None:
    if p.name.startswith("_"):
        return None
    try:
        raw = p.read_text(encoding="utf-8")
    except (OSError, UnicodeError):
        return None
    meta, body = _parse_frontmatter(raw)
    if not meta.get("item_id"):
        return None
    entry = dict(meta)
    if "is_mention" in entry:
        entry["is_mention"] = entry["is_mention"] in (True, "true")
    entry["body"] = body.strip()
    if entry.get("source") == "chatzone" and str(entry.get("title", "")).startswith("(без текста)"):
        from server.inbox_chatzone import link_title
        label = link_title(entry["body"] or entry.get("preview") or "")
        if label:
            entry["title"] = entry["title"].replace("(без текста)", label, 1)
    try:
        entry["version"] = int(meta.get("version") or 1)
    except (TypeError, ValueError):
        entry["version"] = 1
    return entry


def _bump(entry: dict, action: str, actor: str, extra: dict | None = None) -> None:
    """Событие InboxAction в истории + ревизия (audit для bulk/undo)."""
    entry["updated"] = _now()
    entry["version"] = int(entry.get("version") or 1) + 1
    rec = dict(at=entry["updated"], action=action, by=str(actor or "agent"))
    if extra:
        rec.update(extra)
    entry.setdefault("history", []).append(rec)


def _file_version(path: Path) -> tuple[int, ...]:
    st = path.stat()
    return st.st_ino, st.st_mtime_ns, st.st_ctime_ns, st.st_size


def _read_entry(path: Path, version: tuple[int, ...]) -> dict:
    """Только для чтения. Ошибки чтения не кэшируем."""
    item = _read(path)
    if item is None:
        raise ValueError("нет данных сообщения")
    return item


_cached_entry = lru_cache(maxsize=2048)(_read_entry)


def _entry_for_list(path: Path, version: tuple[int, ...]) -> dict:
    # Не удерживаем в памяти нетипично объёмные сообщения с длинной историей.
    if version[-1] > 64 * 1024:
        return _read_entry(path, version)
    return _cached_entry(path, version)


def _list_all() -> list:
    out = []
    for path in sorted(_dir().glob("*.md")):
        if path.name.startswith(("_", ".")) or path.is_symlink():
            continue
        try:
            out.append(_entry_for_list(path, _file_version(path)))
        except (OSError, ValueError):
            continue
    return out


def get(item_id: str) -> dict | None:
    p = _dir() / (str(item_id) + ".md")
    if not p.exists():
        return None
    return _read(p)


def item_id(source: str, external_id: str, content_version: str = "1") -> str:
    raw = "\x00".join((str(source), str(external_id), str(content_version)))
    return "inb-" + hashlib.sha256(raw.encode("utf-8")).hexdigest()[:10]


# --- валидация ----------------------------------------------------------------

def validate(payload: dict) -> list:
    errors = []
    source = str(payload.get("source") or "").strip()
    if source not in SOURCES:
        errors.append("source: разрешены %s" % ", ".join(SOURCES))
    if not str(payload.get("external_id") or "").strip():
        errors.append("external_id не может быть пустым")
    if not (str(payload.get("title") or "").strip()
            or str(payload.get("text") or "").strip()):
        errors.append("нужен title или text: пустое событие не сохраняется")
    scope = str(payload.get("scope") or "work")
    if scope not in SCOPES:
        errors.append("scope: разрешены %s" % ", ".join(SCOPES))
    item_type = str(payload.get("item_type") or "message")
    if item_type not in ITEM_TYPES:
        errors.append("item_type: разрешены %s" % ", ".join(ITEM_TYPES))
    if payload.get("received_at") and _parse_ts(payload["received_at"]) is None:
        errors.append("received_at: дата ISO 8601")
    cls = str(payload.get("classification") or "")
    if cls and cls not in CLASSIFICATIONS:
        errors.append("classification: разрешены %s"
                      % ", ".join(CLASSIFICATIONS))
    return errors


# --- классификатор (детерминированный, п. 5) ------------------------------------

_URL_RE = re.compile(r"https?://[^\s)>\]]+", re.IGNORECASE)

MARKERS = dict(
    task=("сделай", "сделать", "нужно", "надо", "срочно", "дедлайн",
          "срок", "напомни", "подготовь", "подготовить", "прислать",
          "пришли", "проверь", "исправь", "добавь", "обнови", "задача",
          "поручение", "требуется", "прошу", "выполни"),
    idea=("идея", "идею", "идеи", "предлагаю", "предложение", "давай",
          "а что если", "мысль", "концепция", "почему бы не"),
    event=("встреча", "созвон", "митап", "приглашение",
           "календарь", "встретимся", "собрание", "вебинар",
           "созвонимся"),
    reference=("ссылка", "документ", "документация", "статья", "спека",
               "спецификация", "инструкция", "гайд", "confluence",
               "вики", "презентация", "прочти", "почитать"),
    ignore=("реклама", "спам", "рассылка", "уведомление", "уведомляем",
            "промо", "акция", "подписка", "отписаться"),
)


def _markers_for(low: str) -> dict:
    found = dict()
    for cls, words in MARKERS.items():
        hits = []
        for w in words:
            if re.search(r"(?<![a-zа-яё])%s" % re.escape(w), low):
                hits.append(w)
        if hits:
            found[cls] = hits
    if _URL_RE.search(low):
        found.setdefault("reference", []).append("url")
    return found


def classify_text(title: str, text: str) -> dict:
    """Классификация события по лексическим маркерам (п. 5 промпта):
    возвращает classification, confidence, rationale, evidence. Ноль
    маркеров или ничья классов → uncertain: classification остаётся
    unclassified, confidence=low — неоднозначное не превращается в факт
    (п. 6), карточку решает владелец."""
    low = (str(title or "") + "\n" + str(text or "")).lower()
    found = _markers_for(low)
    if not found:
        return dict(classification="unclassified", confidence="low",
                    rationale="лексические маркеры не найдены — требуется "
                              "решение владельца",
                    evidence=[])
    ranked = sorted(found.items(), key=lambda kv: -len(kv[1]))
    top_cls, top_hits = ranked[0]
    tie = len(ranked) > 1 and len(ranked[1][1]) == len(top_hits)
    if tie:
        classes = ", ".join(sorted(found))
        return dict(classification="unclassified", confidence="low",
                    rationale="равные сигналы разных классов (%s) — "
                              "требуется решение владельца" % classes,
                    evidence=sorted(sum(found.values(), [])))
    confidence = "high" if len(top_hits) >= 2 else "medium"
    return dict(
        classification=top_cls, confidence=confidence,
        rationale="лексика класса «%s»: %s" % (top_cls, ", ".join(top_hits)),
        evidence=top_hits)


# --- ingest (идемпотентный, п. 4) -----------------------------------------------

def ingest(payload: dict, actor: str = "agent") -> dict:
    """Сохранить событие в очереди (идемпотентно): source + external_id +
    content_version → стабильный item_id. Повторный ingest того же
    события возвращает существующий элемент без дубля. Чрезмерный текст —
    контролируемая ошибка ValueError. Автоклассификация — сразу при
    ingest'е (uncertain остаётся unclassified без действий)."""
    errs = validate(payload)
    if errs:
        raise ValueError("; ".join(errs))
    text = str(payload.get("text") or "")
    if len(text) > _MAX_INGEST_TEXT:
        raise ValueError(
            "text превышает %s знаков (%s) — контролируемый отказ: "
            "сохраните содержимое во вложение (state/inbox/) и передайте "
            "content_ref" % (_MAX_INGEST_TEXT, len(text)))
    with _LOCK:
        iid = item_id(payload["source"], payload["external_id"],
                      payload.get("content_version") or "1")
        existing = get(iid)
        if existing is not None:
            return dict(item=existing, repeated=True, created=False)
        cls = classify_text(payload.get("title"), text)
        entry = dict(item_id=iid, schema_version=SCHEMA_VERSION)
        for f in ITEM_FIELDS:
            v = payload.get(f)
            if v is not None:
                entry[f] = v
        entry.setdefault("content_version", "1")
        entry.setdefault("item_type", "message")
        entry.setdefault("permissions", "owner")
        entry.setdefault("scope", "work")
        entry.setdefault("classification", cls["classification"])
        entry.setdefault("confidence", cls["confidence"])
        entry["rationale"] = str(payload.get("rationale") or cls["rationale"])
        entry["evidence"] = cls["evidence"]
        entry.setdefault("processing_status", "new")
        entry["linked_task_ids"] = [
            str(t).strip() for t in (payload.get("linked_task_ids") or [])
            if str(t).strip()][:10]
        entry.setdefault("title", text[:120])
        entry["preview"] = str(payload.get("preview")
                               or text[:200] or entry["title"])
        entry.setdefault("received_at", _now())
        entry["created"] = _now()
        entry["updated"] = entry["created"]
        entry["version"] = 1
        entry["history"] = [dict(at=entry["created"], action="ingested",
                                 by=str(actor or "agent"),
                                 source=entry["source"],
                                 classification=entry["classification"],
                                 confidence=entry["confidence"])]
        rules = inbox_rules.matching_rules(dict(entry, text=text))
        entry["body"] = text[:_MAX_TEXT]
        _store_incoming(entry, rules)
    # Даже при медленном Exchange карточка уже в нужной вкладке, а
    # обработка других входящих не ждёт ответа почтового сервера.
    if any(r["action"] in ("seen", "seen_archive") for r in rules):
        entry = _sync_read_if_needed(entry, "owner")
    return dict(item=entry, repeated=False, created=True)


def _store_incoming(entry: dict, rules: list) -> None:
    """Под _LOCK сохраняем итог сразу, без промежуточной записи в «Новые»."""
    if rules:
        rule_ids = [rule["id"] for rule in rules]
        if any(r["action"] in ("archive", "seen_archive") for r in rules):
            _archive_entry(entry, "owner", rule_ids=rule_ids)
        elif entry["source"] == "email":
            _bump(entry, "rules_applied", "owner", dict(rule_ids=rule_ids))
    _dump(entry)


def apply_pending_rule(item_id: str, rule: dict) -> dict:
    """Повторить пропущенное сохранённое правило только для нетронутой карточки."""
    with _LOCK:
        entry = get(item_id)
        if entry is None:
            raise LookupError(item_id)
        if (entry.get("processing_status") != "new" or entry.get("snoozed_until")
                or entry["version"] != 1
                or [h.get("action") for h in entry.get("history", [])] != ["ingested"]
                or rule not in inbox_rules.matching_rules(entry)):
            return dict(item=entry, repeated=True)
        _store_incoming(entry, [rule])
    if rule["action"] in ("seen", "seen_archive"):
        entry = _sync_read_if_needed(entry, "owner")
    return dict(item=entry, repeated=False)


def apply_rules_now(item_id: str, *, actor: str = "owner") -> dict:
    """Принудительный прогон правил по элементу (кнопка «Обработать по
    правилам», дизайн 21.12): тот же пайплайн, что при первом сборе.
    Скил-правила ставятся в очередь с обходом since — осознанное действие
    владельца; дедуп capture не даёт второго события. Несовпавшее правило
    не применяется. Только для элементов в статусе new."""
    from server import inbox_automation, inbox_rules, inbox_triggers
    with _LOCK:
        entry = get(item_id)
        if entry is None:
            raise LookupError(item_id)
        if entry.get("snoozed_until"):
            raise ValueError("элемент отложен")
        if entry.get("processing_status") != "new":
            raise ValueError("элемент уже обработан")
        rules = [r for r in inbox_rules.load_rules()
                 if r.get("enabled", True)
                 and r.get("source", "any") in ("any", entry.get("source"))]
        matched_legacy = [r for r in rules
                          if r.get("action") in inbox_rules.ACTIONS
                          and inbox_rules.matches(r, entry)]
        matched_skill = [r for r in rules
                         if r.get("action") == "skill" and "groups" in r
                         and inbox_triggers.evaluate(r, entry)["candidates"]]
    # capture берёт repo.LOCK, а воркер доставки (_resolve) держит repo.LOCK
    # и берёт inbox._LOCK — вызов под нашей блокировкой инвертировал бы
    # порядок и дал дедлок (ревью 21.12). Статус проверен выше; если элемент
    # обработают в этом окне, capture сам выйдет по своему статус-чеку.
    inbox_automation.capture(entry, ignore_since=True)
    read_sync = any(r["action"] in ("seen", "seen_archive")
                    for r in matched_legacy)
    with _LOCK:
        entry = get(item_id)
        if entry is None:
            raise LookupError(item_id)
        if matched_legacy and entry.get("processing_status") == "new":
            _store_incoming(entry, matched_legacy)
        applied = [r["id"] for r in matched_legacy]
        queued = [r["id"] for r in matched_skill]
        _bump(entry, "rules_applied_forced", actor,
              dict(rule_ids=applied + queued))
        _dump(entry)
        skipped = [dict(id=r["id"], reason="условия не совпали")
                   for r in rules if r["id"] not in applied + queued]
    # Exchange — вне блокировки: медленный сервер не должен держать инбокс
    # (тот же порядок, что в ingest)
    if read_sync:
        _sync_read_if_needed(entry, actor)
    return dict(applied=applied, queued=queued, skipped=skipped)


# --- скоуп-изоляция ---------------------------------------------------------------

def get_scoped(item_id: str, scope: str = "all") -> dict:
    """Элемент с учётом скоупа: рабочая выборка (scope=work) не видит
    личные элементы (п. 3 промпта) — LookupError → 404 на уровне API."""
    entry = get(item_id)
    if entry is None:
        raise LookupError(item_id)
    if scope not in ("all", "", None) \
            and str(entry.get("scope") or "work") != scope:
        raise LookupError(item_id)
    return entry


# --- действия владельца ------------------------------------------------------------

def _undo_snapshot(entry: dict) -> dict:
    return dict(processing_status=str(entry.get("processing_status") or "new"),
                classification=str(entry.get("classification")
                                   or "unclassified"),
                snoozed_until=str(entry.get("snoozed_until") or ""))


def _is_snoozed(entry: dict, *, now: datetime | None = None) -> bool:
    """Элемент отложен: snoozed_until в будущем (до срока не показывается
    в «Новых», уточнение владельца 03.12 — «отложить на 60 минут»)."""
    until = _parse_ts(entry.get("snoozed_until"))
    if until is None:
        return False
    now = now or datetime.now(timezone.utc)
    return until > now


def snooze(item_id: str, until: str, *, actor: str = "owner") -> dict:
    """Отложить элемент (уточнение владельца 03.12): until — ISO-дата
    возврата в «Новые» (пусто — снять отложение). Решение владельца."""
    with _LOCK:
        entry = get(item_id)
        if entry is None:
            raise LookupError(item_id)
        if str(actor or "") != "owner":
            raise PermissionError("отложить — решение владельца")
        until = str(until or "").strip()
        if until:
            if _parse_ts(until) is None:
                raise ValueError("until: дата ISO 8601")
            if _parse_ts(until) <= datetime.now(timezone.utc):
                raise ValueError("until: дата в прошлом")
        if str(entry.get("snoozed_until") or "") == until:
            return dict(item=entry, repeated=True)
        before = _undo_snapshot(entry)
        entry["snoozed_until"] = until or None
        if not until:
            entry.pop("snoozed_until", None)
        _bump(entry, "snoozed" if until else "unsnoozed", actor,
              dict(until=until or "", undo=before))
        _dump(entry)
    # Синхронизация с ящиком (уточнение владельца 04.12, T3182): «Отложено»
    # у письма помечает его прочитанным (снятие отложки — не помечает);
    # ошибка сети не откатывает решение — фиксируется в истории элемента.
    if until:
        entry = _sync_read_if_needed(entry, actor)
    return dict(item=entry, repeated=False)


def classify_item(item_id: str, classification: str, *, actor: str = "owner",
                  rationale: str = "") -> dict:
    if classification not in CLASSIFICATIONS:
        raise ValueError("classification: разрешены %s"
                         % ", ".join(CLASSIFICATIONS))
    with _LOCK:
        entry = get(item_id)
        if entry is None:
            raise LookupError(item_id)
        if str(actor or "") != "owner":
            raise PermissionError("классификация — решение владельца")
        before = _undo_snapshot(entry)
        if str(entry.get("classification")) == classification \
                and str(entry.get("processing_status")) == "triaged":
            return dict(item=entry, repeated=True)
        entry["classification"] = classification
        entry["confidence"] = "high"
        if rationale:
            entry["rationale"] = str(rationale)[:300]
        entry["processing_status"] = "triaged"
        entry.pop("snoozed_until", None)
        _bump(entry, "classified", actor, dict(classification=classification,
                                               undo=before))
        _dump(entry)
        return dict(item=entry, repeated=False)


def link(item_id: str, task_id: str, *, actor: str = "owner") -> dict:
    """Присоединение к существующей задаче (п. 7): задача должна
    существовать (store.read_task); повторный link — no-op."""
    from server import store
    task_id = str(task_id or "").strip()
    if not task_id:
        raise ValueError("task_id обязателен")
    if store.read_task(task_id) is None:
        raise ValueError("задача не найдена: %s" % task_id)
    with _LOCK:
        entry = get(item_id)
        if entry is None:
            raise LookupError(item_id)
        if str(actor or "") != "owner":
            raise PermissionError("связывание — решение владельца")
        have = [str(t) for t in (entry.get("linked_task_ids") or [])]
        if task_id in have:
            return dict(item=entry, repeated=True)
        entry["linked_task_ids"] = (have + [task_id])[:10]
        _bump(entry, "linked", actor, dict(task_id=task_id))
        _dump(entry)
        return dict(item=entry, repeated=False)


def unlink(item_id: str, task_id: str, *, actor: str = "owner") -> dict:
    with _LOCK:
        entry = get(item_id)
        if entry is None:
            raise LookupError(item_id)
        if str(actor or "") != "owner":
            raise PermissionError("связывание — решение владельца")
        have = [str(t) for t in (entry.get("linked_task_ids") or [])]
        if task_id not in have:
            return dict(item=entry, repeated=True)
        entry["linked_task_ids"] = [t for t in have if t != task_id]
        _bump(entry, "unlinked", actor, dict(task_id=task_id))
        _dump(entry)
        return dict(item=entry, repeated=False)


def suggest_links(item_id: str, limit: int = 5) -> list:
    """Кандидаты на присоединение (п. 7): пересечение токенов (≥4 символа)
    заголовка и тела с текстом открытых задач. Только предложение —
    присоединение делает владелец."""
    entry = get(item_id)
    if entry is None:
        raise LookupError(item_id)
    from server import store
    text = str(entry.get("title") or "") + "\n" + str(entry.get("body") or "")
    tokens = set(w for w in re.findall(r"[a-zа-яё0-9]{4,}", text.lower()))
    if not tokens:
        return []
    out = []
    for t in store.list_tasks():
        tid = str(t.get("id") or "")
        if not tid or tid in (entry.get("linked_task_ids") or []):
            continue
        if str(t.get("status")) in ("done", "blocked"):
            continue
        ttext = str(t.get("text") or "").lower()
        inter = sum(1 for w in tokens if w in ttext)
        if inter >= max(1, len(tokens) // 5):
            out.append(dict(task_id=tid, task_title=ttext[:120],
                            score=inter))
    out.sort(key=lambda c: -c["score"])
    return out[:max(1, int(limit))]


def create_task(item_id: str, *, actor: str = "owner") -> dict:
    """Создать задачу из элемента (п. 8) через штатный store.create_task
    с трассировкой первоисточника (append_note). Повторный вызов не
    плодит задач: возвращает уже созданную (repeated=True)."""
    from server import store
    with _LOCK:
        entry = get(item_id)
        if entry is None:
            raise LookupError(item_id)
        if str(actor or "") != "owner":
            raise PermissionError("создание задачи — решение владельца")
        created = str(entry.get("created_task_id") or "")
        if created and store.read_task(created) is not None:
            return dict(item=entry, task_id=created, repeated=True)
        text = ("Inbox: %s\n%s" % (str(entry.get("title") or ""),
                                    str(entry.get("preview") or ""))).strip()
        task = store.create_task(text=text, source="inbox",
                                 tags=["inbox"])
        tid = str(task.get("id") or "")
        store.append_note(tid, "Источник (inbox-triage): item %s, канал %s, "
                               "external_id %s, первоисточник %s"
                          % (entry["item_id"], entry.get("source"),
                             entry.get("external_id"),
                             str(entry.get("content_ref") or "-")))
        have = [str(t) for t in (entry.get("linked_task_ids") or [])]
        if tid not in have:
            entry["linked_task_ids"] = (have + [tid])[:10]
        entry["created_task_id"] = tid
        before = _undo_snapshot(entry)
        if str(entry.get("processing_status")) == "new":
            entry["processing_status"] = "triaged"
            entry.pop("snoozed_until", None)
        _bump(entry, "task_created", actor, dict(task_id=tid, undo=before))
        _dump(entry)
        return dict(item=entry, task_id=tid, repeated=False)


def _mailbox_seen(entry: dict) -> bool:
    """Письмо уже помечено прочитанным в ящике (в истории есть email_seen):
    повторная пометка (правило seen_archive, Прочитано → Решено) не нужна."""
    return any(str(h.get("action")) == "email_seen"
               for h in entry.get("history") or [])


def _sync_mailbox_read(entry: dict, actor: str) -> dict:
    """Пометить письмо прочитанным в ящике (EWS UpdateItem IsRead=true).
    Внутренний помощник синхронизации: вызывается после решения владельца
    (email-seen, архив/Решено, отложка). Сетевой вызов — без удержания
    общего замка; факт фиксируется в истории элемента. Возвращает ответ
    exchange_mail."""
    from server import email as email_mod
    from server import exchange_mail
    ref = str(entry.get("account") or "").strip()
    account = None
    for a in email_mod._accounts():
        if ref and ref in (str(a.get("name") or ""),
                           str(a.get("login") or ""),
                           str(a.get("id") or "")):
            account = a
            break
    if account is None:
        raise ValueError("аккаунт письма не найден в настройках: %s" % ref)
    result = exchange_mail.mark_read(account, str(entry.get("external_id") or ""))
    with _LOCK:
        cur = get(entry["item_id"]) or entry
        _bump(cur, "email_seen", actor,
              dict(external_id=str(cur.get("external_id") or "")))
        _dump(cur)
    return result


def _sync_mailbox_failed(entry: dict, actor: str, error: Exception) -> None:
    """Неуспешная синхронизация с ящиком: решение владельца не откатывается,
    причина фиксируется в истории элемента (email_seen_failed)."""
    with _LOCK:
        cur = get(entry["item_id"]) or entry
        _bump(cur, "email_seen_failed", actor, dict(error=str(error)[:200]))
        _dump(cur)


def _sync_read_if_needed(entry: dict, actor: str) -> dict:
    """Сбой Exchange оставляет локальное решение в силе и попадает в историю."""
    if entry.get("source") != "email" or _mailbox_seen(entry):
        return entry
    try:
        _sync_mailbox_read(entry, actor)
    except Exception as exc:
        _sync_mailbox_failed(entry, actor, exc)
    return get(entry["item_id"]) or entry


def email_seen(item_id: str, *, actor: str = "owner") -> dict:
    """Пометить письмо прочитанным в ящике (EWS UpdateItem IsRead=true):
    решение владельца; элемент обязан быть source=email с известным
    аккаунтом. Факт фиксируется в истории элемента. Возвращает ответ
    exchange_mail."""
    with _LOCK:
        entry = get(item_id)
        if entry is None:
            raise LookupError(item_id)
        if str(actor or "") != "owner":
            raise PermissionError("пометить прочитанным — решение владельца")
        if entry.get("source") != "email":
            raise ValueError("элемент не из почты: source=%s"
                             % entry.get("source"))
    return _sync_mailbox_read(entry, actor)


def _archive_entry(entry: dict, actor: str, *, rule_ids: list | None = None) -> None:
    extra = dict(undo=_undo_snapshot(entry))
    if rule_ids:
        extra["rule_ids"] = rule_ids
    entry["processing_status"] = "archived"
    entry.pop("snoozed_until", None)
    _bump(entry, "archived", actor, extra)


def archive(item_id: str, *, actor: str = "owner") -> dict:
    with _LOCK:
        entry = get(item_id)
        if entry is None:
            raise LookupError(item_id)
        if str(actor or "") != "owner":
            raise PermissionError("архивация — решение владельца")
        if str(entry.get("processing_status")) == "archived":
            return dict(item=entry, repeated=True)
        _archive_entry(entry, actor)
        _dump(entry)
    return dict(item=_sync_read_if_needed(entry, actor), repeated=False)


def undo(item_id: str, *, actor: str = "owner", expected_version: int | None = None) -> dict:
    """Отмена последнего действия владельца (один уровень): из history
    восстанавливается предшествующее состояние. Повторный undo без нового
    действия — no-op."""
    with _LOCK:
        entry = get(item_id)
        if entry is None:
            raise LookupError(item_id)
        if str(actor or "") != "owner":
            raise PermissionError("отмена — решение владельца")
        if expected_version is not None and entry["version"] != expected_version:
            return dict(item=entry, reverted=None, repeated=True)
        for rec in reversed(entry.get("history") or []):
            if isinstance(rec, dict) and rec.get("action") == "undo":
                break
            snap = (rec.get("undo") or dict()) if isinstance(rec, dict) \
                else dict()
            if snap:
                entry["processing_status"] = snap.get(
                    "processing_status", entry.get("processing_status"))
                entry["classification"] = snap.get(
                    "classification", entry.get("classification"))
                if "snoozed_until" in snap:
                    if snap["snoozed_until"]:
                        entry["snoozed_until"] = snap["snoozed_until"]
                    else:
                        entry.pop("snoozed_until", None)
                _bump(entry, "undo", actor,
                      dict(reverted=rec.get("action"),
                           at_of_reverted=rec.get("at")))
                _dump(entry)
                return dict(item=entry, reverted=rec.get("action"),
                            repeated=False)
        return dict(item=entry, reverted=None, repeated=True)


# --- bulk triage (п. 9) --------------------------------------------------------------

BULK_ACTIONS = ("archive", "classify", "email-seen")


def bulk(ids: list, action: str, value="", *, actor: str = "owner") -> dict:
    """Массовое безопасное действие (п. 9): archive, classify (value —
    класс) или email-seen (пометить выбранные письма прочитанными).
    Лимит _MAX_BULK id; результат по-элементный; каждое действие
    undo-способно (undo по элементу).
    email-seen (уточнение владельца 08.12, T3437): письмо помечается
    прочитанным в ящике (best effort — сбой шлюза фиксируется в истории,
    T3182) и карточка уходит в архив — из «Новых» она должна исчезать."""
    if action not in BULK_ACTIONS:
        raise ValueError("action: разрешены %s" % ", ".join(BULK_ACTIONS))
    ids = [str(i).strip() for i in (ids or []) if str(i).strip()]
    if not ids:
        raise ValueError("ids не может быть пустым")
    if len(ids) > _MAX_BULK:
        raise ValueError("bulk ограничен %s элементами, получено %s"
                         % (_MAX_BULK, len(ids)))
    if action == "classify" and value not in CLASSES:
        raise ValueError("classify: value — один из %s" % ", ".join(CLASSES))
    results = []
    for iid in ids:
        try:
            if action == "archive":
                res = archive(iid, actor=actor)
            elif action == "email-seen":
                entry = get(iid)
                if entry is None:
                    raise LookupError(iid)
                if entry.get("source") != "email":
                    raise ValueError("элемент не из почты: source=%s"
                                     % entry.get("source"))
                res = archive(iid, actor=actor)
            else:
                res = classify_item(iid, value, actor=actor)
            row = dict(item_id=iid, ok=True, repeated=bool(res.get("repeated")))
            item = res["item"]
            if action in ("archive", "email-seen") and item.get("source") == "email":
                # Локальный архив успешен даже при отказе Exchange.
                row["mailbox_seen"] = _mailbox_seen(item)
            results.append(row)
        except (LookupError, ValueError, PermissionError) as e:
            results.append(dict(item_id=iid, ok=False, error=str(e)))
    return dict(action=action, results=results,
                ok_count=sum(1 for r in results if r["ok"]))


# --- список и счётчики --------------------------------------------------------------

def _direct_key(item: dict) -> tuple[str, str, str] | None:
    """Границы диалога задаёт ID автора, имя и корень треда могут меняться."""
    if item.get("source") != "chatzone" or item.get("channel_type") != "direct":
        return None
    sender = item.get("sender")
    if not isinstance(sender, str) or not sender.strip():
        return None
    return str(item.get("scope") or "work"), str(item.get("account") or ""), sender


class _RowCounts:
    """Одинаковый подсчёт строк для списка и лёгкого счётчика меню."""

    def __init__(self):
        self.summary = dict(total=0, new=0, triaged=0, archived=0, snoozed=0, unclassified=0)
        self.dialogs = set()
        self.unclassified = set()

    def add(self, status, classification, dialog):
        if status == "new":
            # Достаточно одного сообщения без категории, в том числе более раннего.
            if classification == "unclassified" and dialog not in self.unclassified:
                self.summary["unclassified"] += 1
                if dialog is not None:
                    self.unclassified.add(dialog)
            if dialog is not None:
                if dialog in self.dialogs:
                    return
                self.dialogs.add(dialog)
        self.summary["total"] += 1
        if status in (*STATUSES, "snoozed"):
            self.summary[status] += 1


def list_items(filter: str = "new", scope: str = "all",
               *, now: datetime | None = None, group_direct: bool = False) -> dict:
    """Очередь triage: filter — new|triaged|archived|snoozed|all; scope —
    all|personal|work (рабочая выборка не видит личные элементы).
    Отложенные (snoozed_until в будущем) скрыты из «new» и видны
    в «snoozed» и «all». В режиме group_direct у последнего нового сообщения
    доступны direct_earlier с остальными постами. Правила работают с отдельными постами."""
    if filter not in ("new", "triaged", "archived", "snoozed", "all"):
        raise ValueError("filter — new|triaged|archived|snoozed|all")
    if scope not in ("all", "personal", "work"):
        raise ValueError("scope — all|personal|work")
    # Список и счётчики строим по одному снимку и на один момент времени.
    # Отложенное сообщение относится только к одной вкладке до срока возврата.
    now = now or datetime.now(timezone.utc)
    counts = _RowCounts()
    entries = []
    for entry in _list_all():
        if scope != "all" and (entry.get("scope") or "work") != scope:
            continue
        status = "snoozed" if _is_snoozed(entry, now=now) else entry.get("processing_status")
        dialog = _direct_key(entry) if group_direct and status == "new" else None
        counts.add(status, entry.get("classification"), dialog)
        if filter == "all" or status == filter:
            ts = _parse_ts(entry.get("received_at"))
            entries.append((ts.timestamp() if ts else 0.0, dialog, entry))

    rows = []
    latest = {}
    for _, dialog, entry in sorted(entries, key=lambda row: row[0], reverse=True):
        # Группировку и изменения клиента не переносим в кэш исходных сообщений.
        item = deepcopy(entry)
        if dialog is not None:
            if dialog in latest:
                latest[dialog].setdefault("direct_earlier", []).append(item)
                continue
            latest[dialog] = item
        rows.append(item)
    return dict(schema_version=SCHEMA_VERSION, filter=filter, scope=scope,
                items=rows, count=len(rows), summary=counts.summary)


@lru_cache(maxsize=8192)
def _count_fields(path: Path, file_key: tuple[int, ...]):
    """Для больших архивов сохраняем поля счётчика дольше, чем полные записи."""
    item = _entry_for_list(path, file_key)
    return (item.get("processing_status"), item.get("classification"),
            _parse_ts(item.get("snoozed_until")), _direct_key(item))


def count(*, now: datetime | None = None) -> dict:
    now = now or datetime.now(timezone.utc)
    counts = _RowCounts()
    with os.scandir(_dir()) as entries:
        for entry in entries:
            if entry.name.startswith(("_", ".")) or not entry.name.endswith(".md"):
                continue
            try:
                if not entry.is_file(follow_symlinks=False):
                    continue
                st = entry.stat(follow_symlinks=False)
                version = st.st_ino, st.st_mtime_ns, st.st_ctime_ns, st.st_size
                status, classification, until, dialog = _count_fields(Path(entry.path), version)
            except (OSError, ValueError):
                continue
            counts.add("snoozed" if until and until > now else status, classification, dialog)
    return {key: counts.summary[key] for key in ("new", "unclassified", "total")}


# --- источники: degraded и watermark (п. 10) ------------------------------------------

def _sources_path() -> Path:
    return _dir() / "_sources.json"


def _load_sources() -> dict:
    p = _sources_path()
    try:
        return json.loads(p.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return dict()


def _save_sources(data: dict) -> None:
    atomic_write_text(_sources_path(),
                      json.dumps(data, ensure_ascii=False, indent=2) + "\n")


def set_source_status(source: str, *, ok: bool, error: str = "",
                      watermark: str = "", ingested: int = 0) -> dict:
    """Heartbeat/degraded источника (п. 10): недоступность фиксируется,
    watermark сохраняется и переживает рестарт. Неизвестный источник —
    ValueError."""
    if source not in SOURCES:
        raise ValueError("source: разрешены %s" % ", ".join(SOURCES))
    with _LOCK:
        data = _load_sources()
        prev = data.get(source) or dict()
        rec = dict(ok=bool(ok), error=str(error or "")[:300],
                   at=_now(),
                   watermark=str(watermark or prev.get("watermark") or ""))
        if ingested or "generation" in prev:
            rec["generation"] = int(prev.get("generation", 0)) + int(ingested > 0)
        data[source] = rec
        _save_sources(data)
        return dict(source=source, **rec,
                    degraded_changed=bool(prev.get("ok", True)) != bool(ok))


def notify_source_change(source: str) -> None:
    """Notify an open inbox of a background resolution without clearing an error."""
    with _LOCK:
        data = _load_sources()
        if source in data:
            rec = data[source]
            rec["generation"] = int(rec.get("generation", 0)) + 1
            _save_sources(data)


def get_sources() -> list:
    data = _load_sources()
    known = dict((s, data.get(s)
                  or dict(ok=True, error="", at="", watermark=""))
                 for s in SOURCES)
    return [dict(source=s, **known[s]) for s in sorted(known)]


def _eligible(entry, rule):
    if entry.get("processing_status") != "new" or entry.get("snoozed_until"):
        return False
    if rule["action"] == "seen":
        return entry["source"] == "email" and not _mailbox_seen(entry)
    return True


def preview_rule(rule, scope):
    if not isinstance(rule, dict) or inbox_rules.validate(rule):
        raise ValueError("Проверьте источник, условие и действие правила")
    matches, targets, examples = 0, [], []
    for item in list_items(filter="all", scope=scope)["items"]:
        if not inbox_rules.matches(rule, item):
            continue
        matches += 1
        can_apply = _eligible(item, rule)
        if can_apply:
            targets.append(dict(id=item["item_id"], version=item["version"]))
        if len(examples) < 5:
            examples.append(dict(title=item.get("title", "")[:150], eligible=can_apply))
    return dict(matches=matches, targets=targets, examples=examples)


def apply_history(rule, scope, targets):
    """Only act on saved rules and the exact versions selected in preview."""
    if scope not in ("all", "work", "personal") or not isinstance(targets, list) or not 1 <= len(targets) <= 100:
        raise ValueError("Выберите от 1 до 100 сообщений в указанной области")
    if isinstance(rule, dict) and "groups" in rule:
        from server.inbox_automation import _public
        stored = next((r for r in inbox_rules.load_rules() if r["id"] == rule.get("id")), None)
        if not stored or _public(stored) != rule:
            raise ValueError("Правило изменилось. Повторите проверку")
        rule = stored
    if (not isinstance(rule, dict) or inbox_rules.validate(rule) or rule not in inbox_rules.load_rules()
            or not rule.get("enabled", True)):
        raise ValueError("Правило изменилось. Повторите проверку")
    if not all(isinstance(t, dict) and re.fullmatch(r"inb-[0-9a-f]{10}", str(t.get("id")))
               and type(t.get("version")) is int for t in targets):
        raise ValueError("Неверный список сообщений")
    applied, failed, reversible = 0, 0, []
    for target in targets:
        with _LOCK:
            try:
                item = get_scoped(target["id"], scope)
            except LookupError:
                continue
            if (item["version"] != target["version"] or not _eligible(item, rule)
                    or rule not in inbox_rules.matching_rules(item)):
                continue
            _store_incoming(item, [rule])
            applied += 1
        if rule["action"] in ("seen", "seen_archive") and item["source"] == "email":
            item = _sync_read_if_needed(item, "owner")
            failed += int(not _mailbox_seen(item))
        if rule["action"] != "seen":
            reversible.append(dict(id=target["id"], version=item["version"]))
    return dict(applied=applied, skipped=len(targets)-applied, read_failed=failed, reversible=reversible)


def explain_rules(item_id, scope):
    item = get_scoped(item_id, scope)
    applied = {rid for event in item.get("history", []) for rid in event.get("rule_ids", [])}
    rows = []
    for rule in inbox_rules.load_rules():
        if rule["id"] in applied:
            reason = "Сработало при обработке. Последующие действия видны в истории."
        elif not rule.get("enabled", True):
            reason = "Правило отключено."
        elif rule["source"] not in ("any", item["source"]):
            reason = "Другой источник."
        elif rule.get("action") == "skill":
            from server.inbox_triggers import evaluate
            result = evaluate(rule, item)
            reason = ("Местные условия совпали. Участие в канале проверяется при обработке."
                      if result["candidates"] and not result["matched"] else
                      "Условия запуска скила совпадают." if result["matched"] else "Условия запуска не совпадают.")
        elif "groups" in rule and not inbox_rules.matches(rule, item):
            reason = "Условия не совпадают."
        elif not inbox_rules.matches(rule, item):
            reason = {"subject": "Тема и сохранённый текст не совпали.", "sender": "Отправитель не совпал.",
                      "channel": "Канал не совпал."}[rule["field"]]
        elif _eligible(item, rule):
            reason = "Сейчас подходит. В истории нет применения этого правила."
        else:
            reason = "Условие совпало. Для текущего состояния действие недоступно."
        rows.append(dict(id=rule["id"], value=rule.get("name") or rule.get("value"), reason=reason))
    return dict(rows=rows)
