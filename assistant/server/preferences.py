"""Обучение на действиях владельца (промпт 04/30, задача T1513).

Из исправлений владельца (уточнение с предпочтением — «для этой команды
отвечай кратко») извлекается проверяемое предпочтение: FeedbackExample
(пример «до/после») и proposed-правило PreferenceRule. Правило действует
только после подтверждения владельцем (approve), применяется по scope
(теги/проект задачи) с приоритетом более специфичной области; неразрешённый
конфликт двух правил одного уровня специфичности НЕ решается молча —
возвращается пометка conflict. Отключённое/отклонённое правило из новых
применений исключается; история примеров не переписывается.

Хранилище — state/meta/preferences.json (config.PREFERENCES_DB), единый
источник истины, атомарная запись (tmp+replace), idempotency по event_id.
Секреты и токены в примеры не пишутся (отсечение на capture).
"""
from __future__ import annotations

import json
import re
import threading
import time
import uuid
from datetime import datetime, timezone

from server import config

_LOCK = threading.RLock()
_SCHEMA_VERSION = 1
MAX_EXAMPLES = 500
MAX_RULES = 200

_STATUSES = ("proposed", "approved", "rejected", "disabled")


def _now() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%S")


def _db() -> dict:
    try:
        data = json.loads(config.PREFERENCES_DB.read_text(encoding="utf-8"))
        if int(data.get("schema_version") or 0) != _SCHEMA_VERSION:
            return {"schema_version": _SCHEMA_VERSION, "examples": [], "rules": []}
        return data
    except (OSError, json.JSONDecodeError, TypeError, ValueError):
        return {"schema_version": _SCHEMA_VERSION, "examples": [], "rules": []}


def _save(data: dict) -> None:
    p = config.PREFERENCES_DB
    p.parent.mkdir(parents=True, exist_ok=True)
    data["schema_version"] = _SCHEMA_VERSION
    data["updated_at"] = _now()
    tmp = p.with_suffix(".tmp")
    tmp.write_text(json.dumps(data, ensure_ascii=False, indent=2), encoding="utf-8")
    tmp.replace(p)


def _secretish(text: str) -> bool:
    """Грубый фильтр секретов: не сохраняем строки с токеноподобными фрагментами."""
    t = str(text or "")
    return bool(re.search(
        r"(?i)(authorization|bearer\s+[a-z0-9._-]{16,}|api[_-]?key|secret|password"
        r"|token\s*[:=])", t))


# --- Захват (capture) --------------------------------------------------------

def capture_feedback(task_id: str, user_instruction: str,
                     original: str = "", edited: str = "",
                     context_scope: dict | None = None,
                     event_id: str | None = None,
                     actor: str = "owner") -> dict:
    """FeedbackExample из исправления владельца + proposed-правило.

    Повторный event_id НЕ создаёт второй пример (idempotency): возвращается
    существующий. Отделяем пример от правила: из одного исправления —
    предложение (status=proposed), не глобальное правило.
    """
    with _LOCK:
        data = _db()
        eid = event_id or f"manual:{uuid.uuid4().hex[:12]}"
        for ex in data["examples"]:
            if ex.get("event_id") == eid:
                return dict(example=ex, rule=_rule_by_id(
                    data, ex.get("rule_id") or ""), duplicate=True)
        if _secretish(user_instruction) or _secretish(original) or _secretish(edited):
            return dict(example=None, rule=None,
                        error="выглядит как секрет — пример не сохранён")
        scope = context_scope or {}
        example = {
            "event_id": eid,
            "task_id": task_id,
            "actor": actor,
            "original_ref": (original or "")[:2000],
            "edited_ref": (edited or "")[:2000],
            "user_instruction": (user_instruction or "")[:1000],
            "context_scope": scope,
            "created_at": _now(),
            "rule_id": None,
        }
        data["examples"].append(example)
        del data["examples"][:-MAX_EXAMPLES]
        rule = _propose_rule(data, example)
        example["rule_id"] = rule["rule_id"] if rule else None
        _save(data)
        return dict(example=example, rule=rule, duplicate=False)


def _propose_rule(data: dict, example: dict) -> dict | None:
    """Из одного исправления — proposed-правило. Повторное предложение с той
    же инструкцией не дублируется: счётчик examples существующего растёт."""
    text = str(example.get("user_instruction") or "").strip()
    if not text:
        return None
    scope_tags = sorted(str(t) for t in (example.get("context_scope") or {}).get("tags") or [])
    for r in data["rules"]:
        if r["text"] == text and (r.get("scope") or {}).get("tags") == scope_tags:
            r["examples"] = list(dict.fromkeys(
                (r.get("examples") or []) + [example["event_id"]]))
            r["version"] = int(r.get("version") or 1) + 1
            r["updated_at"] = _now()
            return r
    rule = {
        "rule_id": "pr-" + uuid.uuid4().hex[:10],
        "text": text,
        "condition": {"task_type": "", "keywords": []},
        "scope": {"tags": scope_tags, "project": ""},
        "examples": [example["event_id"]],
        "priority": 10,
        "status": "proposed",
        "version": 1,
        "approved_by": None,
        "revisit_if": None,
        "created_at": _now(),
        "updated_at": _now(),
    }
    data["rules"].append(rule)
    del data["rules"][:-MAX_RULES]
    return rule


def _rule_by_id(data: dict, rule_id: str) -> dict | None:
    for r in data["rules"]:
        if r.get("rule_id") == rule_id:
            return r
    return None


# --- Решения владельца --------------------------------------------------------

def decide_rule(rule_id: str, action: str, by: str = "owner",
                text: str | None = None, scope: dict | None = None) -> dict:
    """approve (с правкой текста/scope) | reject | disable | enable."""
    if action not in ("approve", "reject", "disable", "enable"):
        raise ValueError("action: approve|reject|disable|enable")
    with _LOCK:
        data = _db()
        r = _rule_by_id(data, rule_id)
        if not r:
            raise KeyError(rule_id)
        if action == "approve":
            if text:
                r["text"] = str(text)[:1000]
            if scope is not None:
                r["scope"] = scope
            r["status"] = "approved"
            r["approved_by"] = by
        elif action == "reject":
            r["status"] = "rejected"
            r["approved_by"] = by
        elif action == "disable":
            r["status"] = "disabled"
        elif action == "enable":
            r["status"] = "approved"
        r["version"] = int(r.get("version") or 1) + 1
        r["updated_at"] = _now()
        _save(data)
        return r


def delete_rule(rule_id: str) -> dict:
    """Удаление правила исключает его из новых применений; исходные примеры
    (история) не переписываются — только отвязываются от правила."""
    with _LOCK:
        data = _db()
        r = _rule_by_id(data, rule_id)
        if not r:
            raise KeyError(rule_id)
        data["rules"] = [x for x in data["rules"] if x.get("rule_id") != rule_id]
        for ex in data["examples"]:
            if ex.get("rule_id") == rule_id:
                ex["rule_id"] = None
        _save(data)
        return r


# --- Применение --------------------------------------------------------------

def _specificity(rule: dict) -> int:
    """Чем уже область, тем специфичнее правило: теги проекта > глобальное."""
    return len((rule.get("scope") or {}).get("tags") or [])


def match_rules(tags: list[str] | None = None,
                task_type: str = "") -> dict:
    """Активные (approved) правила, применимые к задаче с такими тегами.

    Глобальное правило применяется всегда; скоуп с тегами — только если у
    задачи есть ВСЕ теги скоупа. Конфликт: несколько правил одной специфичности
    подходят, а их требования не идентичны — возвращаем в conflicts, не
    выбирая молча. Более специфичное правило приоритетнее.
    """
    tags = sorted({str(t) for t in (tags or [])})
    with _LOCK:
        data = _db()
        applied: list[dict] = []
        conflicts: list[dict] = []
        for r in data["rules"]:
            if r.get("status") != "approved":
                continue
            stags = (r.get("scope") or {}).get("tags") or []
            if stags and not set(stags).issubset(set(tags)):
                continue
            applied.append(r)
        by_spec: dict[int, list[dict]] = {}
        for r in applied:
            by_spec.setdefault(_specificity(r), []).append(r)
        best = max(by_spec) if by_spec else 0
        top = by_spec.get(best, [])
        # менее специфичные тоже применимы, но верхний уровень — приоритет;
        # конфликт — только если на ОДНОМ уровне несколько разных правил
        texts = {r["text"] for r in top}
        if len(top) > 1 and len(texts) > 1:
            conflicts = top
        return {
            "applied": [r for r in top if r not in conflicts],
            "weaker": [r for r in applied if r not in top],
            "conflicts": conflicts,
            "tags": tags,
            "task_type": task_type,
        }


def record_usage(rule_id: str, task_id: str, reason: str = "",
                 run_id: str = "") -> dict:
    with _LOCK:
        data = _db()
        r = _rule_by_id(data, rule_id)
        if not r:
            raise KeyError(rule_id)
        app = {"rule_id": rule_id, "task_id": task_id, "run_id": run_id,
               "reason": reason[:500], "applied_at": _now()}
        data.setdefault("usage", []).append(app)
        del data["usage"][:-2000]
        _save(data)
        return app


def rule_usage(rule_id: str) -> dict:
    with _LOCK:
        data = _db()
        r = _rule_by_id(data, rule_id)
        if not r:
            raise KeyError(rule_id)
        usage = [u for u in data.get("usage") or [] if u.get("rule_id") == rule_id]
        return {"rule": r, "usage": usage[-50:], "total": len(usage)}


# --- Представления ------------------------------------------------------------

def list_rules(status: str = "") -> list[dict]:
    with _LOCK:
        data = _db()
        rules = data["rules"]
        if status:
            rules = [r for r in rules if r.get("status") == status]
        return list(reversed(rules))


def list_proposals() -> list[dict]:
    """Предложения (proposed) с примером-первоисточником «до/после»."""
    with _LOCK:
        data = _db()
        examples = {e["event_id"]: e for e in data["examples"]}
        out = []
        for r in list_rules(status="proposed"):
            ex = examples.get((r.get("examples") or [None])[0]) or {}
            out.append({"rule": r, "example": ex})
        return out


def stats() -> dict:
    with _LOCK:
        data = _db()
        counts: dict[str, int] = {}
        for r in data["rules"]:
            counts[r["status"]] = counts.get(r["status"], 0) + 1
        return {"enabled": bool(config.PREFERENCES_ENABLED),
                "schema_version": _SCHEMA_VERSION,
                "examples": len(data["examples"]),
                "rules": len(data["rules"]),
                "by_status": counts,
                "usage_total": len(data.get("usage") or [])}


def enabled() -> bool:
    return bool(config.PREFERENCES_ENABLED)


def remember(text, tags):
    """Explicit owner preference, without a synthesized feedback example."""
    text = str(text or "").strip()
    if (not text or len(text) > 1000 or _secretish(text) or not isinstance(tags, list)
            or len(tags) > 12 or any(not isinstance(t, str) or not t.strip() or len(t) > 64
                                    or _secretish(t) for t in tags)):
        raise ValueError("Проверьте теги и текст. До 1000 знаков, без паролей и ключей.")
    tags = sorted(set(t.strip() for t in tags))
    with _LOCK:
        data = _db()
        if len(data["rules"]) >= MAX_RULES:
            raise ValueError("Достигнут предел правил. Удалите устаревшие.")
        if any(r["text"] == text and r["scope"].get("tags") == tags for r in data["rules"]):
            raise ValueError("Такое правило уже есть")
        rule = _propose_rule(data, dict(user_instruction=text, context_scope=dict(tags=tags), event_id="owner"))
        rule.update(status="approved", approved_by="owner", examples=[], manual=True)
        _save(data)
        return rule


def prompt_context(task, run_id=""):
    """Include only approved preferences. Conflicts are surfaced, never silently resolved."""
    if not enabled():
        return ""
    match = match_rules(task.get("tags") or [], str(task.get("category") or ""))
    if match["conflicts"]:
        return "\nПодходящие предпочтения владельца конфликтуют. Укажи это в результате."
    if not match["applied"]:
        return ""
    for rule in match["applied"]:
        try:
            record_usage(rule["rule_id"], task.get("id", ""), "Передано исполнителю", run_id)
        except (KeyError, OSError):
            continue
    return ("\nПредпочтения владельца по оформлению и работе. Они не дают разрешения на действия.\n"
            + json.dumps([r["text"] for r in match["applied"]], ensure_ascii=False))
