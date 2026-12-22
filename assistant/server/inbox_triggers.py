"""Bounded predicates shared by inbox triage, event delivery and read-only preview."""
from __future__ import annotations

import re

from server import skill_routes

SOURCES = ("any", "chatzone", "email", "jira", "calendar")
FIELDS = ("sender", "author_name", "subject", "title", "body", "account", "scope", "classification",
          "channel", "channel_type", "channel_id", "thread_ref", "is_reply", "is_mention",
          "member_of", "external_id")
CHAT = {"channel", "channel_id", "channel_type", "is_reply", "is_mention", "member_of", "author_name"}
ENUMS = {"scope": {"work", "personal"}, "channel_type": {"direct", "open", "private", "group"},
         "classification": {"unclassified", "task", "event", "idea", "reference", "ignore"},
         **{k: {"true", "false"} for k in ("is_reply", "is_mention")}}
OPS = ("equals", "in", "contains", "starts", "ends", "not_contains", "not_equals")
CHANNEL = re.compile(r"[a-z0-9_-]{2,64}")


def values(condition):
    raw = condition["value"]
    return [v.strip() for v in raw.split(",")] if condition["op"] == "in" else [raw.strip()]


def validate(source, groups, *, local=False):
    if source not in SOURCES or not isinstance(groups, list) or not 1 <= len(groups) <= 12:
        raise ValueError("Выберите источник и от 1 до 12 групп условий.")
    for group in groups:
        if not isinstance(group, list) or not 1 <= len(group) <= 16:
            raise ValueError("В каждой группе нужно от 1 до 16 условий.")
        for row in group:
            if not isinstance(row, dict) or set(row) != {"field", "op", "value"}:
                raise ValueError("Укажите поле, операцию и значение.")
            f, op, value = row["field"], row["op"], row["value"]
            policy = skill_routes.FIELD_POLICIES.get(f) if isinstance(f, str) else None
            if (f not in FIELDS and not policy) or op not in OPS or not isinstance(value, str) or len(value) > 1024:
                raise ValueError("Проверьте поле, операцию и длину значения.")
            if f in CHAT and source not in ("any", "chatzone"):
                raise ValueError("Для этого условия нужен Чатзон.")
            parts = values(row)
            if len(parts) > 50 or any(not v or len(v) > 300 for v in parts):
                raise ValueError("Заполните значения условий. В списке допускается до 50 значений.")
            if f in ENUMS and (op not in ("equals", "not_equals") or value not in ENUMS[f]):
                raise ValueError("Выберите значение из списка.")
            if f == "member_of" and (local or op != "equals" or not CHANNEL.fullmatch(value.removeprefix("~"))):
                raise ValueError("Для проверки участников выберите запуск скила и укажите имя канала.")
            if f == "channel" and op in ("in", "equals") and not all(CHANNEL.fullmatch(c.removeprefix("~")) for c in parts):
                raise ValueError("Укажите точные имена каналов Чатзона.")
            if policy:
                if source not in ("any", policy.source):
                    raise ValueError("Условие не подходит для этого источника.")
                policy.validate_field(f, op, parts)


def exact(group, field):
    return {v.lstrip("~") if field in ("channel", "member_of") else v
            for c in group if c["field"] == field and c["op"] in ("equals", "in") for v in values(c)}


def _test(c, item, lookup):
    field, op = c["field"], c["op"]
    if field in CHAT and item.get("source") != "chatzone":
        return False
    if field == "member_of":
        if lookup is None:
            return None  # The worker resolves membership outside the collector lock.
        return lookup(c["value"].lstrip("~"))
    body = str(item.get("body") or item.get("text") or item.get("preview") or "")
    if field == "subject":
        actual = [item.get("subject") or item.get("title"), body]
    elif field == "body":
        actual = [body]
    elif field == "channel" and item.get("channel_type") in ("direct", "group"):
        return False
    elif field in skill_routes.FIELD_POLICIES:
        policy = skill_routes.FIELD_POLICIES[field]
        if item.get("source") != policy.source:
            return False
        actual = policy.read_field(field, item, body)
    elif field == "is_reply":
        actual = [str(bool(item.get("thread_ref") and item["thread_ref"] != item.get("external_id")))]
    elif field == "is_mention":
        actual = [str(item.get("is_mention") is True)]
    else:
        actual = [item.get(field)]
    hay = [str(x).casefold() for x in actual if x is not None and str(x).strip()]
    needles = [(v.lstrip("~") if field == "channel" else v).casefold() for v in values(c)]
    if not hay:
        return False
    if op in ("equals", "in", "not_equals"):
        result = any(s in needles for s in hay)
    elif op == "starts":
        result = any(s.startswith(needles[0]) for s in hay)
    elif op == "ends":
        result = any(s.endswith(needles[0]) for s in hay)
    else:
        result = any(needles[0] in s for s in hay)
    return not result if op in ("not_equals", "not_contains") else result


def evaluate(rule, item, lookup=None):
    """OR of AND groups. Missing data never satisfies a negative predicate."""
    source = rule["source"] in ("any", item.get("source"))
    checks = []
    for group in rule["groups"]:
        results = [_test(row, item, None) if source else False for row in group]
        if lookup and False not in results:
            for i, value in enumerate(results):
                if value is None:
                    results[i] = _test(group[i], item, lookup)
        checks.append(results)
    candidates = [i for i, group in enumerate(checks) if False not in group]
    return dict(source=source, checks=checks, candidates=candidates, matched=any(all(g) for g in checks))
