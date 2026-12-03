"""Контакты и Relationship Context (промпт 11/30, волна P1, T1509):
безопасная контекстная карточка контакта из разрешённых переписок,
обязательств и задач.

Хранилище — markdown+frontmatter в state/contacts/contacts/ (контакты) и
state/contacts/facts/ (факты), паттерн store — как в knowledge.py: файл —
источник правды, атомарная запись, история в frontmatter.

Ключевые правила:
- ContactRef объединяет идентификаторы (email/handle) с явным merge;
  одинаковое имя НЕ означает одного человека — объединение только вручную.
- Карточка показывает только факты с источниками (source_ref на задачу);
  личностных характеристик и выводов нет — только подтверждённые факты.
- Scope-изоляция: personal — только владелец; project:<имя> с acl[] —
  только перечисленные акторы и владелец.
- Свежесть: факт старше CONTACTS_FACT_TTL_DAYS без подтверждения — stale
  (пометка, не удаление); задача-источник удалена — факт unavailable и в
  активный контекст не попадает.
"""
from __future__ import annotations

import json
import re
import secrets
import threading
from datetime import datetime, timedelta, timezone
from pathlib import Path

from server import config
from server.store import _parse_frontmatter, atomic_write_text

SCHEMA_VERSION = 1
SCOPES = ("global", "project", "personal")
FACT_KINDS = ("commitment", "topic", "question", "fact")
FACT_STATUSES = ("active", "stale", "removed")
IDENT_RE = re.compile(r"^(email|handle|phone):[^\s]+$")

# Лексика обязательств в задачах/заметках (эвристика агрегатора).
COMMITMENT_WORDS = (
    "обязан", "обещал", "обещаю", "сделаю", "возьмусь", "возьму на себя",
    "выполню", "предоставлю", "отправлю", "срок", "к ", "дедлайн",
)

_FACT_TTL_DAYS = int(getattr(config, "CONTACTS_FACT_TTL_DAYS", 90))

_LOCK = threading.RLock()


def enabled() -> bool:
    return bool(getattr(config, "CONTACTS_ENABLED", True))


def _contacts_dir() -> Path:
    return Path(config.STATE) / "contacts" / "contacts"


def _facts_dir() -> Path:
    return Path(config.STATE) / "contacts" / "facts"


def _now() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%S+00:00")


def _parse_ts(value) -> datetime | None:
    try:
        dt = datetime.fromisoformat(str(value).replace("Z", "+00:00"))
    except (TypeError, ValueError):
        return None
    return dt if dt.tzinfo else dt.replace(tzinfo=timezone.utc)


def _encode(value):
    if isinstance(value, bool):
        return "true" if value else "false"
    if isinstance(value, (list, tuple)):
        return json.dumps(list(value), ensure_ascii=False)
    if isinstance(value, int):
        return str(value)
    return json.dumps(str(value), ensure_ascii=False)


def _dump(entry: dict, fields: tuple, body: str, directory: Path) -> None:
    order = ["id", "schema_version"] + list(fields) + [
        "created", "updated", "version", "history"]
    lines = ["---"]
    for key in order:
        if key in entry and entry[key] is not None:
            lines.append("%s: %s" % (key, _encode(entry[key])))
    lines.append("---")
    directory.mkdir(parents=True, exist_ok=True)
    atomic_write_text(
        directory / (str(entry["id"]) + ".md"),
        "\n".join(lines) + "\n\n" + str(entry.get("body") or "") + "\n")


def _read(p: Path) -> dict | None:
    try:
        raw = p.read_text(encoding="utf-8")
    except (OSError, UnicodeError):
        return None
    meta, body = _parse_frontmatter(raw)
    if not meta.get("id"):
        return None
    entry = dict(meta)
    entry["body"] = body.strip()
    try:
        entry["version"] = int(meta.get("version") or 1)
    except (TypeError, ValueError):
        entry["version"] = 1
    return entry


def _bump(entry: dict, action: str, actor: str, extra: dict | None = None) -> None:
    entry["updated"] = _now()
    entry["version"] = int(entry.get("version") or 1) + 1
    rec = dict(at=entry["updated"], action=action, by=str(actor or "agent"))
    if extra:
        rec.update(extra)
    entry.setdefault("history", []).append(rec)


# --- Валидация --------------------------------------------------------------

def _identifier_errors(identifiers) -> list:
    errors = []
    if not isinstance(identifiers, (list, tuple)) or not identifiers:
        return ["identifiers: непустой список строк вида email:x|handle:x"]
    for ident in identifiers:
        if not isinstance(ident, str) or not IDENT_RE.match(ident.strip()):
            errors.append("identifier %r: ожидается email:…/handle:…/phone:…"
                          % (ident,))
    return errors


def _scope_allowed(scope: str, acl, actor: str) -> bool:
    """personal — только владелец; project с acl[] — акторы из списка
    и владелец; global — всем."""
    scope = str(scope or "global").strip().lower()
    if scope == "personal" or scope.startswith("personal:"):
        return actor == "owner"
    if scope.startswith("project"):
        if actor == "owner":
            return True
        return actor in {str(a).strip() for a in (acl or []) if str(a).strip()}
    return True


def validate_contact(payload: dict) -> list:
    errors = []
    scope = str(payload.get("scope") or "global").strip().lower()
    if scope.split(":", 1)[0] not in SCOPES:
        errors.append("scope: разрешены %s[:имя]" % ", ".join(SCOPES))
    errors.extend(_identifier_errors(payload.get("identifiers")))
    if not str(payload.get("display_name") or "").strip():
        errors.append("display_name не может быть пустым")
    return errors


def validate_fact(payload: dict) -> list:
    errors = []
    kind = str(payload.get("kind") or "").strip()
    if kind not in FACT_KINDS:
        errors.append("kind: разрешены %s" % ", ".join(FACT_KINDS))
    if not str(payload.get("text") or "").strip():
        errors.append("text не может быть пустым")
    source = str(payload.get("source_ref") or "").strip()
    if not source:
        errors.append("source_ref обязателен: карточка показывает только "
                      "факты с источниками")
    elif not source.startswith("task:") or not source[5:].strip():
        errors.append("source_ref: ожидается task:<task_id>")
    if payload.get("observed_at") and _parse_ts(payload["observed_at"]) is None:
        errors.append("observed_at: дата ISO 8601")
    if payload.get("identifier") and not IDENT_RE.match(
            str(payload["identifier"]).strip()):
        errors.append("identifier: ожидается email:…/handle:…/phone:…")
    return errors


# --- CRUD -------------------------------------------------------------------

def _new_id(prefix: str) -> str:
    return "%s-%s" % (prefix, datetime.now(timezone.utc).strftime("%Y%m%d%H%M%S%f")[-10:])


_CONTACT_FIELDS = ("scope", "identifiers", "display_name", "merge_history",
                   "acl", "merged_into")
_FACT_FIELDS = ("contact_id", "kind", "text", "source_ref", "observed_at",
                "status", "related_entity_ids", "identifier")


def create_contact(payload: dict, actor: str = "owner") -> dict:
    errs = validate_contact(payload)
    if errs:
        raise ValueError("; ".join(errs))
    with _LOCK:
        contact = dict(id=_new_id("c"), schema_version=SCHEMA_VERSION)
        for f in _CONTACT_FIELDS:
            v = payload.get(f)
            if v is not None:
                contact[f] = list(v) if isinstance(v, tuple) else v
        contact.setdefault("scope", "global")
        contact["identifiers"] = [i.strip() for i in contact.get("identifiers", [])]
        contact["created"] = _now()
        contact["updated"] = contact["created"]
        contact["version"] = 1
        contact["history"] = [dict(at=contact["created"], action="created",
                                   by=str(actor or "owner"))]
        _dump(contact, _CONTACT_FIELDS, "", _contacts_dir())
        return contact


def add_fact(contact_id: str, payload: dict, actor: str = "owner") -> dict:
    errs = validate_fact(payload)
    if errs:
        raise ValueError("; ".join(errs))
    with _LOCK:
        contact = get_contact(contact_id, actor=actor)
        if contact is None:
            raise LookupError("контакт %s не найден" % contact_id)
        fact = dict(id=_new_id("f"), schema_version=SCHEMA_VERSION,
                    contact_id=contact_id,
                    kind=str(payload["kind"]).strip(),
                    text=str(payload["text"]).strip(),
                    source_ref=str(payload["source_ref"]).strip(),
                    observed_at=str(payload.get("observed_at") or _now()),
                    status="active")
        for f in ("related_entity_ids", "identifier"):
            if payload.get(f):
                fact[f] = str(payload[f]).strip() if f == "identifier" \
                    else list(payload[f])
        fact["created"] = _now()
        fact["updated"] = fact["created"]
        fact["version"] = 1
        fact["history"] = [dict(at=fact["created"], action="created",
                                by=str(actor or "owner"))]
        _dump(fact, _FACT_FIELDS, "", _facts_dir())
        _bump(contact, "fact_added", actor, {"fact_id": fact["id"]})
        _write_contact(contact)
        return fact


def _write_contact(contact: dict) -> None:
    _dump(contact, _CONTACT_FIELDS, str(contact.get("body") or ""), _contacts_dir())


def _write_fact(fact: dict) -> None:
    _dump(fact, _FACT_FIELDS, str(fact.get("body") or ""), _facts_dir())


def get_contact(contact_id: str, *, actor: str = "owner") -> dict | None:
    p = _contacts_dir() / (contact_id + ".md")
    if not p.exists():
        return None
    contact = _read(p)
    if contact is None or not _scope_allowed(contact.get("scope", "global"),
                                             contact.get("acl"), actor):
        return None
    return contact


def list_contacts(q: str = "", scope: str = "", actor: str = "owner") -> list:
    out = []
    if not _contacts_dir().exists():
        return out
    for p in sorted(_contacts_dir().glob("*.md")):
        contact = _read(p)
        if contact is None:
            continue
        if not _scope_allowed(contact.get("scope", "global"),
                              contact.get("acl"), actor):
            continue
        if contact.get("merged_into"):
            continue
        if scope and not contact.get("scope", "global").startswith(scope):
            continue
        if q:
            hay = " ".join([str(contact.get("display_name") or "")]
                           + [str(i) for i in contact.get("identifiers", [])]
                           ).lower()
            if q.lower() not in hay:
                continue
        out.append(contact)
    return out


def list_facts(contact_id: str, *, actor: str = "owner") -> list:
    facts = []
    if not _facts_dir().exists():
        return facts
    for p in sorted(_facts_dir().glob("*.md")):
        fact = _read(p)
        if fact is None or fact.get("contact_id") != contact_id:
            continue
        if fact.get("status") == "removed":
            continue
        facts.append(fact)
    return facts


# --- Merge / split ----------------------------------------------------------

def merge_contacts(primary_id: str, other_id: str, *, actor: str = "owner",
                   confirm: bool = False) -> dict:
    """Явное объединение контактов: идентификаторы и факты other уходят в
    primary, other помечается merged_into. Требует confirm=true."""
    if not confirm:
        raise ValueError("merge требует подтверждения (confirm=true)")
    if primary_id == other_id:
        raise ValueError("нельзя объединить контакт с самим собой")
    with _LOCK:
        primary = get_contact(primary_id, actor=actor)
        other = get_contact(other_id, actor=actor)
        if primary is None:
            raise LookupError("контакт %s не найден" % primary_id)
        if other is None:
            raise LookupError("контакт %s не найден" % other_id)
        if other.get("merged_into"):
            raise ValueError("контакт %s уже объединён в %s"
                             % (other_id, other["merged_into"]))
        now = _now()
        merged_ids = [i for i in other.get("identifiers", [])
                      if i not in primary.get("identifiers", [])]
        primary.setdefault("identifiers", []).extend(merged_ids)
        primary.setdefault("merge_history", []).append(
            dict(at=now, merged=other_id, by=actor, identifiers=merged_ids))
        _bump(primary, "merged", actor, {"merged": other_id})
        _write_contact(primary)

        other["merged_into"] = primary_id
        other.setdefault("merge_history", []).append(
            dict(at=now, merged_into=primary_id, by=actor))
        _bump(other, "merged_into", actor, {"merged_into": primary_id})
        _write_contact(other)

        if _facts_dir().exists():
            for p in sorted(_facts_dir().glob("*.md")):
                fact = _read(p)
                if fact is None or fact.get("contact_id") != other_id:
                    continue
                fact["contact_id"] = primary_id
                _bump(fact, "contact_rebind", actor,
                      {"from": other_id, "to": primary_id})
                _write_fact(fact)
        return primary


def split_contact(contact_id: str, identifiers: list, *, actor: str = "owner",
                  confirm: bool = False) -> dict:
    """Разделение ошибочно объединённого контакта: перечисленные
    идентификаторы и их факты уходят в новый контакт. История merge/split
    сохраняется у обоих."""
    if not confirm:
        raise ValueError("split требует подтверждения (confirm=true)")
    if not identifiers:
        raise ValueError("identifiers: непустой список строк вида email:x|handle:x")
    errs = _identifier_errors(identifiers)
    if errs:
        raise ValueError("; ".join(errs))
    with _LOCK:
        contact = get_contact(contact_id, actor=actor)
        if contact is None:
            raise LookupError("контакт %s не найден" % contact_id)
        moved_ids = [i for i in contact.get("identifiers", []) if i in identifiers]
        if not moved_ids:
            raise ValueError("перечисленных идентификаторов нет у контакта")
        contact["identifiers"] = [i for i in contact.get("identifiers", [])
                                  if i not in identifiers]
        now = _now()
        contact.setdefault("merge_history", []).append(
            dict(at=now, split=moved_ids, by=actor))
        _bump(contact, "split", actor, {"split": moved_ids})
        _write_contact(contact)

        new_contact = dict(id=_new_id("c"), schema_version=SCHEMA_VERSION,
                           scope=contact.get("scope", "global"),
                           display_name=str(contact.get("display_name") or ""),
                           identifiers=moved_ids,
                           acl=list(contact.get("acl") or []),
                           merge_history=[dict(at=now, split_from=contact_id,
                                               by=actor)],
                           created=now, updated=now, version=1,
                           history=[dict(at=now, action="created",
                                         by=str(actor or "owner"),
                                         split_from=contact_id)])
        _write_contact(new_contact)

        if _facts_dir().exists():
            for p in sorted(_facts_dir().glob("*.md")):
                fact = _read(p)
                if fact is None or fact.get("contact_id") != contact_id:
                    continue
                fact_ident = str(fact.get("identifier") or "")
                if fact_ident and fact_ident in identifiers:
                    fact["contact_id"] = new_contact["id"]
                    _bump(fact, "contact_rebind", actor,
                          {"from": contact_id, "to": new_contact["id"]})
                    _write_fact(fact)
        return new_contact


# --- Агрегатор контекста ----------------------------------------------------

def _task_matches_contact(task: dict, contact: dict) -> bool:
    idents = [i.split(":", 1)[-1].lower() for i in contact.get("identifiers", [])]
    name = str(contact.get("display_name") or "").strip().lower()
    if not idents or not name:
        return False
    contacts_field = {str(c).strip().lower()
                      for c in (task.get("contacts") or [])}
    if name in contacts_field or any(i in contacts_field for i in idents):
        return True
    hay = " ".join([str(task.get("text") or "")] + [str(n) for n in
                    (task.get("notes") or [])]).lower()
    return any(i in hay for i in idents)


def _task_source_ok(task_id: str) -> bool:
    """Источник-задача удалена/отозвана — факт не активен (п.8 промпта)."""
    from server import store
    try:
        return store.read_task(task_id) is not None
    except Exception:
        return False


def _is_commitment(text: str) -> bool:
    low = str(text or "").lower()
    return any(w in low for w in COMMITMENT_WORDS)


def context_card(contact_id: str, *, actor: str = "owner") -> dict:
    """Агрегат для карточки: обязательства, последние темы, открытые вопросы,
    факты (только с источниками; stale/удалённые источники помечены)."""
    contact = get_contact(contact_id, actor=actor)
    if contact is None:
        raise LookupError("контакт %s не найден" % contact_id)
    now = datetime.now(timezone.utc)
    ttl = timedelta(days=_FACT_TTL_DAYS)

    from server import store
    tasks = [t for t in store.list_tasks() if _task_matches_task_contact(t, contact)]
    commitments, topics, questions = [], [], []
    for t in tasks:
        text = str(t.get("text") or "")
        tid = str(t.get("id"))
        entry = dict(task_id=tid, title=text.strip().splitlines()[0][:160]
                     if text.strip() else tid,
                     status=t.get("status"), updated=t.get("updated"))
        if t.get("status") == "done":
            topics.append(entry)
        elif "?" in text and t.get("status") in ("open", "in_progress",
                                                 "blocked", "review",
                                                 "waits_owner"):
            questions.append(entry)
        elif _is_commitment(text) or any(_is_commitment(str(n))
                                         for n in (task_notes(t))):
            commitments.append(entry)

    facts = []
    for fact in list_facts(contact_id, actor=actor):
        task_id = str(fact.get("source_ref") or "")[5:]
        observed = _parse_ts(fact.get("observed_at"))
        entry = dict(fact_id=fact["id"], kind=fact.get("kind"),
                     text=fact.get("text"), source_ref=fact.get("source_ref"),
                     observed_at=fact.get("observed_at"),
                     status=fact.get("status"))
        if fact.get("status") == "active":
            if not _task_source_ok(task_id):
                entry["availability"] = "unavailable"
            elif observed and (now - observed) > ttl:
                entry["availability"] = "stale"
                fact["status"] = "stale"
                entry["status"] = "stale"
                _bump(fact, "stale", "system", {"reason": "ttl"})
                _write_fact(fact)
            else:
                entry["availability"] = "ok"
        facts.append(entry)

    active_facts = [f for f in facts
                    if f.get("availability") == "ok"]
    return dict(contact=contact, commitments=commitments, topics=topics,
                questions=questions, facts=facts, active_facts=active_facts,
                schema_version=SCHEMA_VERSION,
                generated_at=_now(), actor=actor)


def task_notes(task: dict) -> list:
    return task.get("notes") or []


def _task_matches_task_contact(task: dict, contact: dict) -> bool:
    return _task_matches_contact(task, contact)
