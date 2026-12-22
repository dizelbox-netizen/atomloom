"""Правила входящих (уточнение владельца 03.12, T2916): «как в Outlook» —
что делать с типовыми письмами/постами автоматически.

Правило хранится в state/inbox_items/_rules.json (рядом с элементами
Inbox): {id, enabled, source, field, op, value, action, created}.
Коллектор применяет правила сразу при сборе (poll_once/poll_chatzone):

- действие «seen» — письмо помечается прочитанным в ящике (EWS IsRead).
  Правила настраивает владелец, это его заранее данное поручение;
- «archive» — элемент сразу уходит в архив (не показывается в «Новых»);
- «seen_archive» — архив и синхронизация прочтения с ящиком.

Сопоставление: field sender|subject|channel против значения элемента,
op contains|equals|starts (регистронезависимо). Источник правила:
source email|chatzone|any. Полный журнал — история элемента.
"""
from __future__ import annotations

import json
import re
import threading
from pathlib import Path

from server import config, inbox_triggers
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


def load_rules(*, strict=False) -> list:
    try:
        data = json.loads(_path().read_text(encoding="utf-8"))
    except FileNotFoundError:
        return []
    except (OSError, ValueError):
        if strict:
            raise
        return []
    rules = data.get("rules") if isinstance(data, dict) else None
    if strict and (not isinstance(rules, list) or any(not isinstance(r, dict) for r in rules)):
        raise ValueError("Повреждены правила входящих")
    if not isinstance(rules, list):
        return []
    rules = [r for r in rules if isinstance(r, dict)]
    # Старые id строились из первых 24 символов с заменой кириллицы на
    # дефисы. При совпадении удаление по id затрагивало сразу два правила.
    reserved = {str(r.get("id") or "") for r in rules}
    used = set()
    for rule in rules:
        rid = str(rule.get("id") or "")
        if not rid or rid in used:
            rid = _unique_id(rid or "rule", reserved)
            reserved.add(rid)
            rule["id"] = rid
        used.add(rid)
    return rules


def legacy_list():
    """Legacy clients can only represent single-condition rules."""
    return [r for r in load_rules() if "groups" not in r]


def _unique_id(base: str, reserved: set) -> str:
    rid = base
    suffix = 2
    while rid in reserved:
        rid = f"{base}-{suffix}"
        suffix += 1
    return rid


def _save(rules: list) -> None:
    _path().parent.mkdir(parents=True, exist_ok=True)
    atomic_write_text(
        _path(),
        json.dumps({"rules": rules}, ensure_ascii=False, indent=2) + "\n")


def validate(rule: dict) -> list:
    errors = []
    if "enabled" in rule and not isinstance(rule["enabled"], bool):
        errors.append("enabled должно быть логическим значением")
    if "groups" in rule:
        if rule.get("action") not in ACTIONS:
            return ["Для запуска скила нужен обработчик событий."]
        try:
            inbox_triggers.validate(rule.get("source"), rule["groups"], local=True)
        except ValueError as exc:
            errors.append(str(exc))
        return errors
    if str(rule.get("source") or "") not in SOURCES:
        errors.append("source: разрешены %s" % ", ".join(SOURCES))
    if str(rule.get("field") or "") not in FIELDS:
        errors.append("field: разрешены %s" % ", ".join(FIELDS))
    if str(rule.get("op") or "") not in OPS:
        errors.append("op: разрешены %s" % ", ".join(OPS))
    if not isinstance(rule.get("value"), str) or not rule["value"].strip():
        errors.append("value не может быть пустым")
    if len(str(rule.get("value") or "")) > _MAX_VALUE:
        errors.append("value длиннее %s знаков" % _MAX_VALUE)
    if str(rule.get("action") or "") not in ACTIONS:
        errors.append("action: разрешены %s" % ", ".join(ACTIONS))
    return errors


def add_rule(rule: dict) -> dict:
    """Добавить правило (решение владельца); возвращает сохранённое
    правило с id. Ошибки валидации — ValueError."""
    if "groups" in rule:
        raise ValueError("Используйте конструктор правил")
    errs = validate(rule)
    if errs:
        raise ValueError("; ".join(errs))
    with _LOCK:
        rules = load_rules(strict=True)
        if len(rules) >= _MAX_RULES:
            raise ValueError("правил не больше %s" % _MAX_RULES)
        key = (str(rule["source"]), str(rule["field"]), str(rule["op"]),
               str(rule["value"]).strip().casefold())
        if any((str(r.get("source")), str(r.get("field")),
                str(r.get("op")),
                str(r.get("value")).strip().casefold()) == key for r in rules):
            raise ValueError("такое правило уже есть")
        rid = "rule-" + re.sub(r"[^a-z0-9]", "-",
                               str(rule.get("value") or "").lower())[:24]
        saved = dict(
            id=_unique_id(rid, {str(r.get("id")) for r in rules}),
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
        rules = load_rules(strict=True)
        kept = [r for r in rules if "groups" in r or str(r.get("id")) != str(rule_id)]
        if len(kept) == len(rules):
            raise LookupError("правило не найдено: %s" % rule_id)
        _save(kept)
        return dict(deleted=str(rule_id), remaining=len(kept))


def matches(rule: dict, item: dict) -> bool:
    """Совпадение правила с элементом: источник, поле, операция."""
    if not rule.get("enabled", True) or validate(rule):
        return False
    if rule["source"] not in ("any", item.get("source")):
        return False
    if "groups" in rule:
        return inbox_triggers.evaluate(rule, item)["matched"]
    field = rule["field"]
    if field == "subject":
        # «Тема/текст»: «равно» и «начинается с» применяются к каждому
        # полю отдельно. Короткий preview не заменяет доступное тело.
        values = (item.get("subject") or item.get("title"),
                  item.get("body") or item.get("text") or item.get("preview"))
    else:
        values = (item.get(field),)
    needle = rule["value"].strip().casefold()
    for value in values:
        hay = str(value or "").casefold()
        if rule["op"] == "equals" and hay == needle:
            return True
        if rule["op"] == "starts" and hay.startswith(needle):
            return True
        if rule["op"] == "contains" and needle in hay:
            return True
    return False


def matching_rules(item: dict) -> list:
    """Только подбор. Inbox объединит действия до первой записи элемента."""
    return [rule for rule in load_rules() if rule.get("action") in ACTIONS and matches(rule, item)]
