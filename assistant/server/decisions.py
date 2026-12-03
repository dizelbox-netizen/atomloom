"""Реестр решений (промпт 20/30, волна P0, T1496): управляемое хранилище
существенных решений с аргументами, альтернативами, областью действия и
условиями пересмотра.

Надстройка над Knowledge Engine (server/knowledge.py) — НЕ параллельный
ADR Store: каждая запись реестра — запись знаний kind=decision (или
kind=rejected для отклонённых идей) в state/knowledge/entries/ со всей
механикой движка (статусы, версии, история, revisit_if, scope).

Четыре типа записей (decision_type):
- accepted   — принятое решение владельца (статус validated);
- proposed   — предложение решения, ещё не подтверждённое владельцем;
- rejected   — отклонённая идея (kind=rejected, память отклонённых);
- exception  — временное исключение из правила (constraints/valid_until).

Неподтверждённое предложение агента не является решением владельца:
запись от агента всегда сохраняется как proposed, независимо от запрошенного
типа; решение владельца — через POST /api/knowledge/entries/item/decision
(validate) либо повторное создание от владельца.

Поиск (search) — гибридный, как search_rejected: структурные поля
(service, code_ref) + нормализованная тема + пересечение токенов. Перед
выдачей рекомендации агент вызывает search по соответствующему scope и не
переформулирует старое отклонённое предложение без новых обстоятельств:
совпадение помечается already_decided с причиной и условием пересмотра.
Предложение пересмотра (propose_revisit) — НОВАЯ proposed-запись, связанная
с решением (revisits); старое решение не отменяется и не меняется.

ACL (промпт п.3.9): personal-скоуп виден только владельцу (как в knowledge);
project-скоуп с полем acl — только перечисленным акторам и владельцу.
"""
from __future__ import annotations

import re
import threading

from server import context
from server import knowledge as knowledge_engine

TYPES = ("accepted", "proposed", "rejected", "exception")

_DECISION_STATUS = {"accepted": "validated", "proposed": "proposed",
                    "rejected": "rejected", "exception": "validated"}

_STOP = {"и", "в", "на", "с", "для", "по", "от", "до", "the", "a", "of", "to"}


def normalize_topic(topic: str) -> str:
    """Ключ похожести: нижний регистр, без пунктуации, без стоп-слов,
    отсортированные токены — «Redis для кэширования» ≈ «кэширование redis»."""
    tokens = [t for t in context._tokens(str(topic or ""))
              if t not in _STOP and len(t) > 1]
    return " ".join(sorted(set(tokens)))


def _list_errors(payload: dict) -> list:
    errors = []
    for f in ("alternatives", "rejected_options", "related_tasks"):
        if f in payload and payload[f] is not None:
            v = payload[f]
            if not isinstance(v, (list, tuple)) or any(
                    not isinstance(x, str) or not x.strip() for x in v):
                errors.append("%s: список непустых строк" % f)
    if "normative" in payload and not isinstance(payload["normative"], bool):
        errors.append("normative: boolean")
    return errors


def validate(payload: dict) -> list:
    errors = knowledge_engine.validate(payload)
    errors.extend(_list_errors(payload))
    d_type = str(payload.get("decision_type") or "").strip()
    if d_type not in TYPES:
        errors.append("decision_type: разрешены %s" % ", ".join(TYPES))
        return errors
    if not str(payload.get("topic") or "").strip():
        errors.append("topic не может быть пустым")
    if not str(payload.get("reason") or "").strip():
        errors.append("reason не может быть пустым")
    if d_type in ("accepted", "exception") and not str(
            payload.get("choice") or "").strip():
        errors.append("decision_type=%s: choice (что решили) обязателен" % d_type)
    if d_type == "rejected":
        if not str(payload.get("decided_by") or "").strip():
            errors.append("decision_type=rejected: decided_by обязателен")
        if not str(payload.get("revisit_if") or "").strip():
            errors.append("decision_type=rejected: revisit_if обязателен")
    if d_type == "exception" and not (payload.get("valid_until")
                                      or payload.get("constraints")):
        errors.append("decision_type=exception: нужен valid_until или constraints")
    if payload.get("valid_until") and knowledge_engine._date(
            payload["valid_until"]) is None:
        errors.append("valid_until: дата ISO 8601")
    return errors


def _assemble_body(payload: dict) -> str:
    parts = []
    problem = str(payload.get("problem") or "").strip()
    if problem:
        parts.append("Проблема: " + problem)
    choice = str(payload.get("choice") or "").strip()
    if choice:
        parts.append("Решение: " + choice)
    reason = str(payload.get("reason") or "").strip()
    if reason:
        parts.append("Почему: " + reason)
    body = str(payload.get("body") or "").strip()
    if body:
        parts.append(body)
    return "\n\n".join(parts)


def create(payload: dict, actor: str = "owner") -> dict:
    if not str(payload.get("title") or "").strip():
        payload = dict(payload)
        payload["title"] = str(payload.get("topic") or "").strip()
    errs = validate(payload)
    if errs:
        raise ValueError("; ".join(errs))
    d_type = str(payload["decision_type"]).strip()
    # предложение агента — не решение владельца: не-владелец не может
    # создать сразу принятую запись или временное исключение
    note = ""
    if actor != "owner" and d_type in ("accepted", "exception"):
        d_type = "proposed"
        note = ("запрошен тип %s, но подтверждение владельца обязательно — "
                "запись сохранена как proposed" % payload["decision_type"])
    entry = dict(payload)
    entry["kind"] = "rejected" if d_type == "rejected" else "decision"
    entry["decision_type"] = d_type
    entry["status"] = _DECISION_STATUS[d_type]
    entry["topic_norm"] = normalize_topic(payload.get("topic"))
    if not str(entry.get("title") or "").strip():
        entry["title"] = str(payload.get("topic") or "").strip()
    entry["body"] = _assemble_body(payload)
    # решение владельца фиксируется сразу (кто и когда решил); агентские
    # записи ждут validate (decided_at поставит knowledge.decide)
    if d_type in ("accepted", "exception") and actor == "owner":
        entry.setdefault("decided_by", str(actor))
        entry.setdefault("decided_at", knowledge_engine._now())
    if note:
        entry["body"] = (entry["body"] + "\n\n(" + note + ")").strip()
    created = knowledge_engine.create(entry)
    if note:
        created.setdefault("history", []).append(
            dict(at=created["updated"], action="type-downgraded",
                 by=str(actor), comment=note))
        knowledge_engine._write(created)
    return created


def can_view(entry: dict, actor: str) -> bool:
    actor = str(actor or "owner")
    if knowledge_engine.is_personal_scope(entry.get("scope")):
        return actor == "owner"
    acl = entry.get("acl")
    if isinstance(acl, (list, tuple)) and acl:
        return actor == "owner" or actor in acl
    return True


def view(entry: dict, actor: str = "owner") -> dict | None:
    if not can_view(entry, actor):
        return None
    item = knowledge_engine.context_view(entry)
    item["decision_summary"] = _summary(item)
    return item


def _summary(entry: dict) -> str:
    d_type = str(entry.get("decision_type") or entry.get("kind") or "")
    reason = str(entry.get("reason") or "").strip()
    revisit = str(entry.get("revisit_if") or "").strip()
    label = {"accepted": "Принятое решение", "proposed": "Предложение решения",
             "rejected": "Отклонённая идея",
             "exception": "Временное исключение"}.get(d_type, d_type)
    parts = [label]
    if reason:
        parts.append("почему: %s" % reason)
    if revisit:
        parts.append("пересмотреть, если: %s" % revisit)
    return ". ".join(parts) + "." if parts else ""


def search(scope: str = "", query: str = "", service: str = "",
           code_ref: str = "", d_type: str = "", status: str = "",
           actor: str = "owner", limit: int = 20) -> list:
    """Гибридный поиск решений реестра (service/code_ref/тема/текст).
    Совпадение помечается already_decided: повторная формулировка старого
    решения видна с причиной и условием пересмотра."""
    q_tokens = set(context._tokens(query))
    q_norm = set(normalize_topic(query).split())
    no_filter = not (scope or q_tokens or q_norm or service or code_ref
                     or d_type or status)
    scored: list = []
    seen: set = set()
    for kind in ("decision", "rejected"):
        for e in knowledge_engine.list_entries(kind=kind, include_legacy=False):
            if e["id"] in seen:
                continue
            seen.add(e["id"])
            if not can_view(e, actor):
                continue
            if d_type and str(e.get("decision_type") or "") != d_type:
                continue
            if status and str(e.get("status") or "") != status:
                continue
            sc = str(e.get("scope") or "")
            if scope and sc != scope and not sc.startswith(scope + ":"):
                continue
            score = 0.0
            why: list = []
            e_service = str(e.get("service") or "").strip().lower()
            if service and e_service and service.strip().lower() == e_service:
                score += 3.0
                why.append("service=%s" % e_service)
            ref_path, _, ref_sym = str(code_ref or "").partition(":")
            e_ref_path, _, e_ref_sym = str(e.get("code_ref") or "").partition(":")
            ref_path = ref_path.strip().lower().strip("/")
            ref_sym, e_ref_sym = ref_sym.strip().lower(), e_ref_sym.strip().lower()
            if ref_path and e_ref_path and (e_ref_path == ref_path or
                                            e_ref_path.endswith("/" + ref_path)):
                score += 2.0
                why.append("code_ref=%s" % e_ref_path)
            if ref_sym and e_ref_sym and ref_sym == e_ref_sym:
                score += 2.0
                why.append("symbol=%s" % e_ref_sym)
            topic_norm = set(str(e.get("topic_norm") or "").split())
            topic_hit = q_norm & topic_norm
            if topic_hit:
                score += 2.5 * len(topic_hit) / max(1, len(q_norm or topic_hit))
                why.append("topic:%s" % ", ".join(sorted(topic_hit)[:5]))
            if q_tokens:
                text = " ".join([str(e.get("title") or ""), str(e.get("body") or ""),
                                 " ".join(e.get("alternatives") or []),
                                 " ".join(e.get("rejected_options") or [])])
                overlap = q_tokens & set(context._tokens(text))
                score += 2.0 * len(overlap) / len(q_tokens)
                if overlap:
                    why.append("text:%s" % ", ".join(sorted(overlap)[:5]))
            if score <= 0 and not no_filter:
                continue
            hit = view(e, actor)
            if hit is None:
                continue
            hit["match_score"] = round(score, 3)
            hit["match_reason"] = why
            hit["already_decided"] = str(hit.get("status") or "") in (
                "validated", "rejected", "superseded", "archived")
            hit["needs_revisit"] = hit["effective_status"] == "stale"
            scored.append((score, hit, str(e.get("updated") or "")))
    scored.sort(key=lambda x: (x[0], x[2]), reverse=True)
    return [h for _, h, _ in scored[:max(1, limit)]]


def _is_decision(entry: dict | None) -> bool:
    """Реестр обслуживает только записи решений (kind=decision/rejected);
    свободные знания/легаси через фасад не отдаются."""
    return bool(entry) and str(entry.get("kind") or "") in ("decision", "rejected")


def get(decision_id: str, actor: str = "owner") -> dict | None:
    entry = knowledge_engine.get(decision_id)
    if entry is None or not _is_decision(entry):
        return None
    return view(entry, actor)


def propose_revisit(decision_id: str, payload: dict,
                    actor: str = "owner") -> dict:
    """«Предложение пересмотра»: новая proposed-запись, связанная со старым
    решением (revisits). Старое решение не отменяется и не меняется —
    решение о пересмотре принимает владелец (промпт п.3.6)."""
    old = knowledge_engine.get(decision_id)
    if old is None or not _is_decision(old) or old.get("legacy"):
        raise ValueError("решение не найдено: %s" % decision_id)
    if not isinstance(payload, dict):
        raise ValueError("payload должен быть объектом")
    conditions = str(payload.get("conditions") or "").strip()
    if not conditions:
        raise ValueError("conditions (что изменилось) обязательны")
    revisit_if = str(payload.get("revisit_if") or "").strip() \
        or str(old.get("revisit_if") or "")
    proposal = dict(
        scope=str(payload.get("scope") or old.get("scope") or "global"),
        decision_type="proposed",
        topic=str(payload.get("topic") or old.get("topic") or old.get("title") or ""),
        problem=("Предложение пересмотра решения %s: %s" % (decision_id, conditions)),
        choice=str(payload.get("choice") or ""),
        reason=str(payload.get("reason") or conditions),
        revisit_if=revisit_if or "пересмотр предложен %s" % actor,
        revisits=decision_id,
        alternatives=payload.get("alternatives"),
        related_tasks=payload.get("related_tasks"),
        service=payload.get("service") or old.get("service"),
        code_ref=payload.get("code_ref") or old.get("code_ref"),
        refs=payload.get("refs") or old.get("refs"),
        actor=str(actor),
        title="Пересмотр: %s" % str(payload.get("topic") or old.get("title") or decision_id),
        body="Условия изменились: %s" % conditions,
    )
    proposal = {k: v for k, v in proposal.items() if v is not None}
    created = create(proposal, actor=actor)
    knowledge_engine.annotate(decision_id, "revisit-proposed", by=str(actor),
                              comment="предложение пересмотра: %s (новая запись %s)"
                                      % (conditions, created["id"]))
    return created


def history(decision_id: str, actor: str = "owner") -> dict:
    entry = knowledge_engine.get(decision_id)
    if entry is None or not _is_decision(entry):
        raise ValueError("решение не найдено: %s" % decision_id)
    if not can_view(entry, actor):
        raise PermissionError("нет доступа к решению %s" % decision_id)
    revisions = []
    for e in knowledge_engine.list_entries(include_legacy=False):
        if str(e.get("revisits") or "") == decision_id and can_view(e, actor):
            revisions.append(view(e, actor))
    return dict(entry=view(entry, actor), history=entry.get("history") or [],
                revisions=revisions)
