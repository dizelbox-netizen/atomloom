"""Правила входящих (уточнение владельца 03.12, T2916): «как в Outlook» —
что делать с типовыми письмами/постами автоматически.

Правило хранится в state/inbox_items/_rules.json (рядом с элементами
Inbox): {id, enabled, source, field, op, value, action, created}.
Коллектор применяет правила сразу при сборе (poll_once/poll_chatzone):

- действие «seen» — письмо помечается прочитанным в ящике (EWS IsRead
  через inbox.email_seen) — заранее данное владельцем поручение: правило
  владелец настроил сам, поэтому действия выполняются от actor="owner";
- «archive» — элемент сразу уходит в архив (не показывается в «Новых»);
- «seen_archive» — оба шага (пометить прочитанным и скрыть в архив).

Сопоставление: field sender|subject|channel против значения элемента,
op contains|equals|starts (регистронезависимо). Источник правила:
source email|chatzone|any. Полный журнал — история элемента.
"""
from __future__ import annotations

import json
import re
import threading
from pathlib import Path

from server import config
from server.store import atomic_write_text

_LOCK = threading.RLock()

SOURCES = ("email", "chatzone", "any")
FIELDS = ("sender", "subject", "channel")
OPS = ("contains", "equals", "starts")
ACTIONS = ("seen", "archive", "seen_archive")
_MAX_RULES = 100
_MAX_VALUE = 300


def _path() -> Path:
    return Path(config.STATE) / "inbox_items" / "_rules.json"


def load_rules() -> list:
    try:
        data = json.loads(_path().read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return []
    return data.get("rules") if isinstance(data, dict) else []


def _save(rules: list) -> None:
    _path().parent.mkdir(parents=True, exist_ok=True)
    atomic_write_text(
        _path(),
        json.dumps({"rules": rules}, ensure_ascii=False, indent=2) + "\n")


def validate(rule: dict) -> list:
    errors = []
    if str(rule.get("source") or "") not in SOURCES:
        errors.append("source: разрешены %s" % ", ".join(SOURCES))
    if str(rule.get("field") or "") not in FIELDS:
        errors.append("field: разрешены %s" % ", ".join(FIELDS))
    if str(rule.get("op") or "") not in OPS:
        errors.append("op: разрешены %s" % ", ".join(OPS))
    if not str(rule.get("value") or "").strip():
        errors.append("value не может быть пустым")
    if len(str(rule.get("value") or "")) > _MAX_VALUE:
        errors.append("value длиннее %s знаков" % _MAX_VALUE)
    if str(rule.get("action") or "") not in ACTIONS:
        errors.append("action: разрешены %s" % ", ".join(ACTIONS))
    return errors


def add_rule(rule: dict) -> dict:
    """Добавить правило (решение владельца); возвращает сохранённое
    правило с id. Ошибки валидации — ValueError."""
    errs = validate(rule)
    if errs:
        raise ValueError("; ".join(errs))
    with _LOCK:
        rules = load_rules()
        if len(rules) >= _MAX_RULES:
            raise ValueError("правил не больше %s" % _MAX_RULES)
        key = (str(rule["source"]), str(rule["field"]), str(rule["op"]),
               str(rule["value"]).strip().lower())
        if any((str(r.get("source")), str(r.get("field")),
                str(r.get("op")),
                str(r.get("value")).strip().lower()) == key for r in rules):
            raise ValueError("такое правило уже есть")
        rid = "rule-" + re.sub(r"[^a-z0-9]", "-",
                               str(rule.get("value") or "").lower())[:24]
        saved = dict(
            id=rid,
            enabled=bool(rule.get("enabled", True)),
            source=str(rule["source"]),
            field=str(rule["field"]),
            op=str(rule["op"]),
            value=str(rule["value"]).strip()[:_MAX_VALUE],
            action=str(rule["action"]),
        )
        rules.append(saved)
        _save(rules)
        return saved


def delete_rule(rule_id: str) -> dict:
    with _LOCK:
        rules = load_rules()
        kept = [r for r in rules if str(r.get("id")) != str(rule_id)]
        if len(kept) == len(rules):
            raise LookupError("правило не найдено: %s" % rule_id)
        _save(kept)
        return dict(deleted=str(rule_id), remaining=len(kept))


def matches(rule: dict, item: dict) -> bool:
    """Совпадение правила с элементом: источник, поле, операция."""
    if not rule.get("enabled", True):
        return False
    src = str(rule.get("source") or "any")
    if src != "any" and src != str(item.get("source") or ""):
        return False
    field = str(rule.get("field") or "")
    value = str(item.get(field) or "")
    needle = str(rule.get("value") or "").strip().lower()
    hay = value.lower()
    op = str(rule.get("op") or "contains")
    if op == "equals":
        return hay == needle
    if op == "starts":
        return hay.startswith(needle)
    return needle in hay


def _do_action(item_id: str, action: str) -> dict:
    """Действие правила от имени владельца: правило — заранее данное
    владельцем поручение (настройка правил — его решение в UI), поэтому
    actor="owner". seen = письмо прочитано в ящике (EWS IsRead)."""
    from server import inbox
    done = dict(seen=False, archived=False)
    if action in ("seen", "seen_archive"):
        inbox.email_seen(item_id, actor="owner")
        done["seen"] = True
    if action in ("archive", "seen_archive"):
        res = inbox.archive(item_id, actor="owner")
        done["archived"] = bool(not res.get("repeated"))
    return done


def apply_rules(item_id: str, item: dict) -> list:
    """Применить подходящие правила к только что собранному элементу.
    Возвращает список сработавших правил; сбой одного правила не валит
    остальные (ошибка фиксируется в результате элемента)."""
    from server import inbox
    applied = []
    for rule in load_rules():
        if not matches(rule, item):
            continue
        try:
            done = _do_action(item_id, str(rule.get("action") or ""))
        except Exception as ex:  # noqa: BLE001 — один сбой не валит очередь
            applied.append(dict(rule_id=str(rule.get("id")),
                                error="%s: %s" % (type(ex).__name__,
                                                  str(ex)[:200])))
            continue
        applied.append(dict(rule_id=str(rule.get("id")), **done))
    return applied
