"""Knowledge Engine (Фаза 5, T384): структурированные знания с областями.

Мастер-промпт §9-10. Свободные md-файлы state/knowledge/ остаются источником
контекста (их индексирует context.py), но управляемые знания — записи с
frontmatter: id, scope (область действия), kind (тип), status (жизненный
цикл), service/code_ref (структурные поля для поиска), revisit_if и история
изменений. Хранятся в state/knowledge/entries/<id>.md — отдельный каталог,
чтобы read_knowledge() (корневой glob) и UI-список знаний не смешивали
свободные заметки со структурированными записями.

Совместимость (дизайн §2): существующие файлы без расширенного frontmatter
читаются как записи scope=global, status=validated, kind=reference.

Особый механизм — память отклонённых рекомендаций (§10): записи kind=rejected
хранят отклонённые оптимизации с причиной отказа и условиями пересмотра
(revisit_if). Перед новым аудитом агент обязан запросить
GET /api/knowledge/rejected — гибридный поиск по структурным полям (service,
code_ref) + текст. Совпадающее отклонённое предложение нельзя выдавать как
новое без выполненного revisit_if; отклонённое не удаляется.

Флаг: ASSISTANT_KNOWLEDGE_ENABLED (по умолчанию включён).
"""
from __future__ import annotations

import json
import re
import threading
from datetime import datetime, timezone
from pathlib import Path

from server import config, context
from server.store import _parse_frontmatter, atomic_write_text

# personal — память предпочтений владельца (T518/этап 06.4): записи пишет
# только владелец, агентам чтение без явного разрешения недоступно
# (server/memory.py). В knowledge.py — только как допустимый scope.
SCOPES = ("global", "skill", "project", "service", "func", "task", "personal")
KINDS = ("rule", "practice", "decision", "rejected", "pitfall", "reference")
STATUSES = ("proposed", "validated", "rejected", "superseded", "stale", "archived")
# assistant-003 (волна 1, 12.11): статусы, в которых запись выдаётся как
# справка/факт во ВСЕХ путях чтения (collect/recall/search_rejected/memory).
# rejected/superseded/archived — решения владельца, фактами не выдаются
# (отклонённое — отдельная сущность kind=rejected с причиной и revisit_if).
VISIBLE_STATUSES = ("validated", "proposed", "stale")
DECISIONS = ("validate", "reject", "supersede", "stale", "archive")
_DECISION_STATUS = dict(validate="validated", reject="rejected",
                        supersede="superseded", stale="stale",
                        archive="archived")

# Поля записи, доступные при создании/обновлении (body/history служебные).
# Реестр решений (промпт 20/30, T1496): decision_type/topic/problem/
# alternatives/choice/rejected_options/related_tasks/revisits/acl/topic_norm —
# заполняются через server/decisions.py поверх kind=decision/rejected.
# Свежесть (промпт 19/30, T1497): provenance_ref (путь к исходнику),
# observed_at/last_checked_at (когда видели/проверяли), source_hash (sha256
# исходника на момент проверки), valid_from/validity_conditions,
# dependency_refs, current_state, supersedes (связь с заменённой записью).
_FIELDS = ("scope", "kind", "status", "title", "service", "code_ref",
           "applies_to", "refs", "source", "source_task", "decided_by",
           "decided_at", "revisit_if", "superseded_by", "tags", "reviewed",
           "checked_at", "valid_until", "constraints",
           "decision_type", "topic", "topic_norm", "problem", "alternatives",
           "choice", "rejected_options", "related_tasks", "revisits",
           "acl", "normative",
           "provenance_ref", "observed_at", "last_checked_at", "source_hash",
           "valid_from", "validity_conditions", "dependency_refs",
           "current_state", "supersedes")

_ID_RE = re.compile(r"^[a-z0-9][a-z0-9._-]*$")
_LOCK = threading.RLock()


def enabled() -> bool:
    return bool(config.KNOWLEDGE_ENGINE_ENABLED)


def _dir() -> Path:
    return Path(config.KNOWLEDGE) / "entries"


def _now() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%S+00:00")


def _encode(value):
    """Строка — JSON-строкой в кавычках (парсер frontmatter понимает),
    список/кортеж — JSON-массивом, bool/int — литералом."""
    if isinstance(value, bool):
        return "true" if value else "false"
    if isinstance(value, (list, tuple)):
        return json.dumps(list(value), ensure_ascii=False)
    if isinstance(value, int):
        return str(value)
    return json.dumps(str(value), ensure_ascii=False)


def _write(entry: dict) -> None:
    order = ["id"] + list(_FIELDS) + ["created", "updated", "version", "history"]
    lines = ["---"]
    for key in order:
        if key in entry and entry[key] is not None:
            lines.append("%s: %s" % (key, _encode(entry[key])))
    lines.append("---")
    text = "\n".join(lines) + "\n\n" + str(entry.get("body") or "") + "\n"
    _dir().mkdir(parents=True, exist_ok=True)
    atomic_write_text(_dir() / (str(entry["id"]) + ".md"), text)


def _read_file(p: Path) -> dict | None:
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


def _legacy_entries() -> list:
    """Свободные файлы сохраняют свою область, статус и происхождение."""
    out: list = []
    root = Path(config.KNOWLEDGE)
    if not root.exists():
        return out
    for p in sorted(root.glob("*.md")):
        if p.name.startswith("."):
            continue
        try:
            raw = p.read_text(encoding="utf-8")
        except (OSError, UnicodeError):
            continue
        meta, body = _parse_frontmatter(raw)
        entry = dict(meta)
        entry.update(id=p.stem, file=p.name, legacy=True,
                     title=str(meta.get("title") or p.stem), body=body.strip())
        entry.setdefault("scope", "global")
        entry.setdefault("kind", "reference")
        entry.setdefault("status", "validated")
        entry.setdefault("created", str(meta.get("updated") or ""))
        out.append(entry)
    return out


def _date(value) -> datetime | None:
    try:
        dt = datetime.fromisoformat(str(value).replace("Z", "+00:00"))
    except (TypeError, ValueError):
        return None
    return dt if dt.tzinfo else dt.replace(tzinfo=timezone.utc)


def is_personal_scope(scope) -> bool:
    return str(scope or "").strip().lower().split(":", 1)[0] == "personal"


def _provenance_errors(payload: dict) -> list[str]:
    errors = []
    for field in ("source", "source_task", "code_ref"):
        if field in payload and not isinstance(payload[field], str):
            errors.append("%s: строка" % field)
    if "refs" in payload:
        refs = payload["refs"]
        if not isinstance(refs, (list, tuple)):
            errors.append("refs: список строк")
        elif any(not isinstance(ref, str) or not ref.strip() for ref in refs):
            errors.append("refs: непустые строки")
    return errors


def context_view(entry: dict) -> dict:
    """Достоверность справки не подменяет статус, назначенный владельцем."""
    item = dict(entry)
    status = str(item.get("status") or "validated")
    malformed = _provenance_errors(item)
    source = item.get("source") if isinstance(item.get("source"), str) else ""
    source = source.strip()
    refs = item.get("refs", [])
    refs = [r.strip() for r in refs if isinstance(r, str) and r.strip()] \
        if isinstance(refs, (list, tuple)) else []
    refs_total = len(refs)
    refs = refs[:5]
    source_task = item.get("source_task") if isinstance(item.get("source_task"), str) else ""
    code_ref = item.get("code_ref") if isinstance(item.get("code_ref"), str) else ""
    source_task, code_ref = source_task.strip(), code_ref.strip()
    dated = str(item.get("checked_at") or item.get("reviewed")
                or item.get("decided_at") or item.get("created") or "")
    sourced = bool((source and not source.casefold().startswith("memory:"))
                   or refs or source_task or code_ref
                   or str(item.get("provenance_ref") or "").strip())
    now = datetime.now(timezone.utc)
    dated_at = _date(dated)
    date_verified = dated_at is not None and dated_at <= now
    until = _date(item.get("valid_until"))
    invalid_until = bool(item.get("valid_until")) and until is None
    expired = until is not None and until <= now
    effective = "stale" if expired and status in VISIBLE_STATUSES else status
    confidence = effective
    warnings = []
    if effective == "validated" and not (
            sourced and date_verified and not invalid_until and not malformed):
        confidence = "unverified"
    if malformed:
        warnings.append("неверный формат сведений об источнике")
    if not sourced:
        warnings.append("нет первоисточника")
    if dated_at is None:
        warnings.append("нет даты проверки или записи")
    elif not date_verified:
        warnings.append("дата проверки или записи ещё не наступила")
    if invalid_until:
        warnings.append("неверный срок актуальности")
    if effective == "stale":
        warnings.append("истёк срок актуальности" if expired else "знание устарело")
    # свежесть (T1497): причина пометки видна читателю — устаревшее знание
    # нельзя принять за подтверждённый факт
    fresh = freshness(item)
    for reason in fresh["reasons"]:
        warnings.append(reason)
    stale_by_source = bool(fresh["reasons"])
    if fresh["last_checked_at"]:
        item["freshness"] = fresh
    if effective == "proposed":
        warnings.append("запись ещё не подтверждена")
    item.update(
        status=status, effective_status=effective, confidence=confidence,
        requires_verification=confidence != "validated" or stale_by_source,
        stale_by_source=stale_by_source,
        provenance={"source": source, "refs": refs, "refs_total": refs_total,
                    "source_task": source_task,
                    "code_ref": code_ref, "recorded_at": str(item.get("created") or ""),
                    "checked_at": str(item.get("checked_at") or item.get("reviewed") or ""),
                    "valid_until": str(item.get("valid_until") or "")},
        warning=("Непроверено: " + "; ".join(warnings)) if warnings else "",
    )
    if item.get("kind") == "rejected":
        decided_by = item.get("decided_by")
        revisit_if = item.get("revisit_if")
        decided_by = decided_by.strip() if isinstance(decided_by, str) else ""
        revisit_if = revisit_if.strip() if isinstance(revisit_if, str) else ""
        item["decision_summary"] = (
            "Отклонённая рекомендация. Решение: %s. Условие пересмотра: %s."
            % (decided_by or "автор не указан", revisit_if or "не указано"))
    return item


def annotate_snippet(view: dict, snippet: str) -> str:
    return "\n".join(str(part) for part in (
        view.get("decision_summary"), view.get("warning"), snippet) if part)


def validate(payload: dict) -> list:
    errors: list = []
    if not isinstance(payload, dict):
        return ["знание должно быть JSON-объектом"]
    scope = str(payload.get("scope") or "global").strip()
    if not scope:
        errors.append("scope не может быть пустым")
    else:
        base = scope.split(":")[0]
        if base not in SCOPES:
            errors.append("scope: неизвестная область %r (разрешены: %s)"
                          % (scope, ", ".join(SCOPES)))
        elif base != "global" and ":" not in scope:
            errors.append("scope %s требует уточнения (например, %s:<имя>)"
                          % (scope, base))
    kind = str(payload.get("kind") or "reference").strip()
    if kind not in KINDS:
        errors.append("kind: неизвестный тип %r (разрешены: %s)"
                      % (kind, ", ".join(KINDS)))
    status = str(payload.get("status") or "proposed").strip()
    if status not in STATUSES:
        errors.append("status: неизвестный статус %r (разрешены: %s)"
                      % (status, ", ".join(STATUSES)))
    if not str(payload.get("title") or "").strip():
        errors.append("title не может быть пустым")
    for f in ("applies_to", "tags", "constraints", "alternatives",
              "rejected_options", "related_tasks", "acl"):
        if f in payload and not isinstance(payload[f], (list, tuple)):
            errors.append("%s: список" % f)
    for f in ("topic", "problem", "choice", "revisits", "topic_norm"):
        if f in payload and not isinstance(payload[f], str):
            errors.append("%s: строка" % f)
    errors.extend(_provenance_errors(payload))
    for f in ("checked_at", "reviewed", "valid_until", "observed_at",
              "last_checked_at", "valid_from"):
        if payload.get(f) and _date(payload[f]) is None:
            errors.append("%s: дата ISO 8601" % f)
    for f in ("provenance_ref", "source_hash", "validity_conditions",
              "current_state", "supersedes"):
        if f in payload and payload[f] is not None and not isinstance(payload[f], str):
            errors.append("%s: строка" % f)
    if "dependency_refs" in payload and not isinstance(
            payload["dependency_refs"], (list, tuple)):
        errors.append("dependency_refs: список строк")
    # память отклонённой рекомендации без решения владельца бессмысленна (§10.2)
    if str(payload.get("kind") or "") == "rejected":
        if not str(payload.get("decided_by") or "").strip():
            errors.append("kind=rejected: кто принял решение (decided_by) обязателен")
        if not str(payload.get("revisit_if") or "").strip():
            errors.append("kind=rejected: условие пересмотра (revisit_if) обязательно")
    return errors


def _new_id() -> str:
    base = "k-" + datetime.now(timezone.utc).strftime("%Y%m%d-%H%M%S")
    cand, n = base, 1
    while (_dir() / (cand + ".md")).exists():
        n += 1
        cand = "%s-%d" % (base, n)
    return cand


def create(payload: dict) -> dict:
    errs = validate(payload)
    if errs:
        raise ValueError("; ".join(errs))
    with _LOCK:
        entry = dict(id=_new_id())
        for f in _FIELDS:
            v = payload.get(f)
            if v is None:
                continue
            entry[f] = list(v) if isinstance(v, tuple) else v
        entry["body"] = str(payload.get("body") or "")
        entry["scope"] = str(entry.get("scope") or "global")
        entry["kind"] = str(entry.get("kind") or "reference")
        # агентские знания по умолчанию proposed — ждут валидации владельцем (§4)
        entry.setdefault("status", "proposed")
        entry["created"] = _now()
        entry["updated"] = entry["created"]
        entry["version"] = 1
        entry["history"] = [dict(at=entry["created"], action="created",
                                 by=str(payload.get("actor") or "agent"))]
        _write(entry)
        return entry


def update(kid: str, patch: dict) -> dict:
    kid = str(kid or "").strip()
    if not isinstance(patch, dict):
        raise ValueError("обновление должно быть JSON-объектом")
    with _LOCK:
        entry = get(kid)
        if entry is None or entry.get("legacy"):
            raise ValueError("знание не найдено: %s" % kid)
        changed: list = []
        for f in _FIELDS:
            if f in patch and patch[f] is not None:
                entry[f] = list(patch[f]) if isinstance(patch[f], tuple) else patch[f]
                changed.append(f)
        if "body" in patch and patch["body"] is not None:
            entry["body"] = str(patch["body"])
            changed.append("body")
        if changed:
            errs = validate(entry)
            if errs:
                raise ValueError("; ".join(errs))
            entry["version"] = int(entry.get("version") or 1) + 1
            entry["updated"] = _now()
            entry.setdefault("history", []).append(dict(
                at=entry["updated"], action="updated",
                by=str(patch.get("actor") or "agent"),
                fields=", ".join(changed)))
            _write(entry)
        return entry


def decide(kid: str, decision: str, comment: str = "", by: str = "owner") -> dict:
    """Решение владельца по записи: validate|reject|supersede|stale|archive.
    Все изменения — в истории записи (аудируемо, §4)."""
    decision = str(decision or "").strip()
    if decision not in DECISIONS:
        raise ValueError("decision: разрешены %s" % ", ".join(DECISIONS))
    with _LOCK:
        entry = get(kid)
        if entry is None or entry.get("legacy"):
            raise ValueError("знание не найдено: %s" % kid)
        entry["status"] = _DECISION_STATUS[decision]
        if decision == "validate":
            entry["reviewed"] = _now()
        if entry.get("kind") != "rejected":
            entry["decided_by"] = str(by or "owner")
            entry["decided_at"] = _now()
        entry["updated"] = _now()
        entry["version"] = int(entry.get("version") or 1) + 1
        entry.setdefault("history", []).append(dict(
            at=entry["updated"], action=decision, by=str(by or "owner"),
            comment=str(comment or "")))
        _write(entry)
        return entry


def annotate(kid: str, action: str, by: str = "agent",
             comment: str = "") -> dict:
    """Аудиторская пометка в истории записи без смены статуса (реестр
    решений, T1496: «предложение пересмотра» связывается со старым решением,
    само решение не меняется). Версия растёт — история остаётся в файле."""
    action = str(action or "").strip()
    if not action:
        raise ValueError("action обязателен")
    with _LOCK:
        entry = get(kid)
        if entry is None or entry.get("legacy"):
            raise ValueError("знание не найдено: %s" % kid)
        entry["updated"] = _now()
        entry["version"] = int(entry.get("version") or 1) + 1
        entry.setdefault("history", []).append(dict(
            at=entry["updated"], action=action, by=str(by or "agent"),
            comment=str(comment or "")))
        _write(entry)
        return entry


def get(kid: str) -> dict | None:
    kid = str(kid or "").strip()
    if not kid or not _ID_RE.match(kid):
        return None
    p = _dir() / (kid + ".md")
    if p.exists():
        return _read_file(p)
    for e in _legacy_entries():
        if e["id"] == kid:
            return e
    return None


# --- Свежесть знаний (промпт 19/30, волна P0, T1497) -------------------------
# Правило stale — ТОЛЬКО по фактам изменения источника: хэш provenance_ref
# отличается от записанного source_hash, исходник недоступен, истёк
# valid_until. Возраст записи сам по себе знание НЕ устаревает.

_SCHEMA_VERSION = 1


def resolve_ref(ref: str) -> Path | None:
    """Путь к исходнику: абсолютный или относительно корня репозитория."""
    ref = str(ref or "").strip()
    if not ref:
        return None
    p = Path(ref)
    if not p.is_absolute():
        p = config.ROOT / ref
    return p


def _hash_file(p: Path) -> str | None:
    import hashlib
    try:
        return hashlib.sha256(p.read_bytes()).hexdigest()
    except (OSError, ValueError):
        return None


def freshness(entry: dict) -> dict:
    """Состояние свежести записи (чистая функция, без записи в файлы).
    source_state: tracked (исходник совпадает), changed (изменился),
    missing (недоступен), untracked (provenance_ref не задан).
    stale: True, если найдено основание пометки (не возраст!)."""
    ref = resolve_ref(entry.get("provenance_ref"))
    recorded = str(entry.get("source_hash") or "").strip()
    reasons: list = []
    if ref is None:
        source_state = "untracked"
    elif not ref.exists():
        source_state = "missing"
        if recorded:
            reasons.append("исходник недоступен: %s" % entry.get("provenance_ref"))
    else:
        current = _hash_file(ref)
        if current is None:
            source_state = "missing"
            if recorded:
                reasons.append("исходник не читается: %s" % ref)
        elif not recorded:
            source_state = "unverified"
        elif current != recorded:
            source_state = "changed"
            reasons.append("исходник изменился: %s" % entry.get("provenance_ref"))
        else:
            source_state = "tracked"
    now = datetime.now(timezone.utc)
    until = _date(entry.get("valid_until"))
    if until is not None and until <= now:
        reasons.append("истёк срок актуальности (valid_until)")
    observed = _date(entry.get("observed_at"))
    if observed is not None and observed > now:
        reasons.append("дата наблюдения ещё не наступила")
    is_stale = bool(reasons) and str(entry.get("status") or "") in VISIBLE_STATUSES
    return {"schema_version": _SCHEMA_VERSION,
            "source_state": source_state,
            "stale": is_stale,
            "reasons": reasons,
            "provenance_ref": str(entry.get("provenance_ref") or ""),
            "source_hash": recorded,
            "last_checked_at": str(entry.get("last_checked_at") or ""),
            "observed_at": str(entry.get("observed_at") or "")}


def mark_stale(entry: dict, reason: str, by: str = "freshness-scan") -> dict:
    """Пометить запись stale по конкретному основанию: статус + история."""
    with _LOCK:
        fresh = get(entry["id"])
        if fresh is None or fresh.get("legacy"):
            return entry
        if str(fresh.get("status") or "") not in VISIBLE_STATUSES:
            return fresh
        fresh["status"] = "stale"
        fresh["current_state"] = str(reason)[:200]
        fresh["updated"] = _now()
        fresh["version"] = int(fresh.get("version") or 1) + 1
        fresh.setdefault("history", []).append(dict(
            at=fresh["updated"], action="stale", by=str(by or "freshness-scan"),
            comment=reason))
        _write(fresh)
        return fresh


def scan_freshness() -> dict:
    """Проверка источников всех записей: изменившиеся/пропавшие исходники
    помечаются stale (kind=rejected — только пометка в истории: решение
    владельца не переворачивается автоматически). Возврат — сводка."""
    marked: list = []
    rejected_needs_revisit: list = []
    for e in list_entries(include_legacy=False):
        f = freshness(e)
        if not f["reasons"]:
            continue
        reason = "; ".join(f["reasons"])
        if str(e.get("kind") or "") == "rejected":
            # память отклонённых: статус решён владельцем, но пересмотр
            # открываем только по факту изменения условий (не по возрасту)
            if f["source_state"] in ("changed", "missing"):
                with _LOCK:
                    annotate(e["id"], "needs_revisit", by="freshness-scan",
                             comment=reason)
                rejected_needs_revisit.append(dict(id=e["id"], reason=reason))
            continue
        if f["stale"]:
            mark_stale(e, reason)
            marked.append(dict(id=e["id"], reason=reason))
    return {"schema_version": _SCHEMA_VERSION,
            "marked_stale": marked,
            "rejected_needs_revisit": rejected_needs_revisit}


def revalidate(kid: str, by: str = "owner") -> dict:
    """«Проверить актуальность»: сверить исходник, зафиксировать факт
    проверки (last_checked_at, source_hash, история). Статус не меняет —
    решение (validate/обновление) остаётся за владельцем; возврат —
    рекомендация по результату сверки. Повторный вызов идемпотентен:
    повторная сверка того же исходника даёт тот же результат."""
    kid = str(kid or "").strip()
    with _LOCK:
        entry = get(kid)
        if entry is None or entry.get("legacy"):
            raise ValueError("знание не найдено: %s" % kid)
        ref = resolve_ref(entry.get("provenance_ref"))
        if ref is None:
            raise ValueError("у записи нет provenance_ref — проверять нечего")
        if not ref.exists():
            state, recommendation = "missing", "исходник недоступен: проверьте вручную"
        else:
            current = _hash_file(ref)
            recorded = str(entry.get("source_hash") or "")
            if current is None:
                state, recommendation = "missing", "исходник не читается"
            elif not recorded:
                state = "unverified"
                recommendation = "исходник впервые зафиксирован"
            elif current == recorded:
                state = "tracked"
                recommendation = "исходник не менялся с последней проверки"
            else:
                state, recommendation = "changed", "исходник изменился — требуется обновление знания"
        now = _now()
        entry["last_checked_at"] = now
        if state in ("tracked", "changed", "unverified"):
            entry["source_hash"] = _hash_file(ref)
        if state == "changed" and not entry.get("observed_at"):
            entry["observed_at"] = now
        entry["current_state"] = state
        entry["updated"] = now
        entry["version"] = int(entry.get("version") or 1) + 1
        entry.setdefault("history", []).append(dict(
            at=now, action="revalidated", by=str(by or "owner"),
            comment="source_state=%s" % state))
        _write(entry)
        return {"schema_version": _SCHEMA_VERSION, "id": entry["id"],
                "source_state": state, "recommendation": recommendation,
                "last_checked_at": now,
                "status": str(entry.get("status") or "")}


def supersede(kid: str, payload: dict, by: str = "owner") -> dict:
    """Заменить знание новой версией: новая запись (supersedes=старая),
    старая — superseded + superseded_by=новая. История старой не стирается."""
    if not isinstance(payload, dict):
        raise ValueError("payload должен быть объектом")
    kid = str(kid or "").strip()
    with _LOCK:
        old = get(kid)
        if old is None or old.get("legacy"):
            raise ValueError("знание не найдено: %s" % kid)
        patch = dict(payload)
        patch.setdefault("scope", old.get("scope") or "global")
        patch.setdefault("kind", old.get("kind") or "reference")
        patch["supersedes"] = old["id"]
        patch["actor"] = str(by or "owner")
        new = create(patch)
        new_id = new["id"]
        old["status"] = "superseded"
        old["superseded_by"] = new_id
        old["updated"] = _now()
        old["version"] = int(old.get("version") or 1) + 1
        old.setdefault("history", []).append(dict(
            at=old["updated"], action="supersede", by=str(by or "owner"),
            comment="заменена записью %s" % new_id))
        _write(old)
        return get(new_id) or new


def stale_report() -> dict:
    """GET /api/knowledge/stale: записи, требующие проверки, с причинами
    и метриками (доля stale, время проверки). Статусы файлов не меняет."""
    entries: list = []
    scanned = 0
    stale_count = 0
    for e in list_entries(include_legacy=False):
        scanned += 1
        f = freshness(e)
        view = context_view(e)
        reasons = f["reasons"]
        effective_stale = (str(view.get("effective_status") or "") == "stale"
                           or bool(reasons))
        if effective_stale:
            stale_count += 1
            entries.append(dict(
                id=e["id"], title=str(e.get("title") or ""),
                scope=e.get("scope"), kind=e.get("kind"),
                status=view.get("status"),
                effective_status=view.get("effective_status"),
                reasons=reasons or ["истёк срок актуальности"],
                source_state=f["source_state"],
                provenance_ref=f["provenance_ref"],
                last_checked_at=f["last_checked_at"],
                observed_at=f["observed_at"],
                superseded_by=e.get("superseded_by") or "",
                revisit_if=e.get("revisit_if") or ""))
    checked = [e for e in list_entries(include_legacy=False)
               if e.get("last_checked_at") and e.get("observed_at")]
    ttr: list = []
    for e in checked:
        a, b = _date(e["observed_at"]), _date(e["last_checked_at"])
        if a and b and b >= a:
            ttr.append((b - a).total_seconds())
    return {"schema_version": _SCHEMA_VERSION,
            "entries": entries,
            "metrics": {"scanned": scanned, "stale": stale_count,
                        "stale_share": round(stale_count / scanned, 3) if scanned else 0.0,
                        "checked_total": len(checked),
                        "time_to_revalidate_s": round(sum(ttr) / len(ttr), 1) if ttr else None}}


def list_entries(scope: str = "", kind: str = "", status: str = "",
                 service: str = "", include_legacy: bool = True) -> list:
    out: list = []
    d = _dir()
    if d.exists():
        for p in sorted(d.glob("*.md")):
            if p.name.startswith("."):
                continue
            e = _read_file(p)
            if e:
                out.append(e)
    if include_legacy:
        out.extend(_legacy_entries())

    def ok(e: dict) -> bool:
        sc = str(e.get("scope") or "")
        if scope and sc != scope and not sc.startswith(scope + ":"):
            return False
        if kind and str(e.get("kind") or "") != kind:
            return False
        if status and str(e.get("status") or "") != status:
            return False
        if service and str(e.get("service") or "") != service:
            return False
        return True

    return [e for e in out if ok(e)]


def search_rejected(service: str = "", code_ref: str = "", query: str = "",
                    limit: int = 10) -> list:
    """Гибридный поиск памяти отклонённых рекомендаций (мастер-промпт §10.3):
    структурные поля (service, code_ref: путь:символ) + текстовое
    сопоставление. Не только текстовый поиск — совпадение должно быть
    проверяемым по области применимости."""
    service = str(service or "").strip().lower()
    code_ref = str(code_ref or "").strip()
    q_tokens = set(context._tokens(query))
    ref_path, _, ref_sym = code_ref.partition(":")
    ref_path = ref_path.strip().lower().strip("/")
    ref_sym = ref_sym.strip().lower()
    # вызов без фильтров ("выгрузи всю активную память") — валидный режим
    # §10.3: применимость проверяет агент, но сначала память должна быть видна
    no_filter = not (service or ref_path or ref_sym or q_tokens)
    scored: list = []
    for e in list_entries(kind="rejected", include_legacy=False):
        # сама запись отклонена/заменена/в архиве — активной памятью не считаем
        if str(e.get("status") or "") not in VISIBLE_STATUSES:
            continue
        score = 0.0
        why: list = []
        e_service = str(e.get("service") or "").strip().lower()
        if service and e_service and service == e_service:
            score += 3.0
            why.append("service=%s" % e_service)
        e_ref = str(e.get("code_ref") or "")
        e_path, _, e_sym = e_ref.partition(":")
        e_path = e_path.strip().lower().strip("/")
        if ref_path and e_path and (e_path == ref_path
                                    or e_path.endswith("/" + ref_path)):
            score += 2.0
            why.append("code_ref=%s" % e_path)
        if ref_sym and e_sym and ref_sym == e_sym.strip().lower():
            score += 2.0
            why.append("symbol=%s" % e_sym.strip())
        text = " ".join([str(e.get("title") or ""), str(e.get("body") or ""),
                         " ".join(e.get("applies_to") or [])])
        if q_tokens:
            overlap = q_tokens & set(context._tokens(text))
            score += 2.0 * len(overlap) / len(q_tokens)
            if overlap:
                why.append("text:%s" % ", ".join(sorted(overlap)[:5]))
        if score > 0 or no_filter:
            hit = context_view(e)
            hit["match_score"] = round(score, 3)
            hit["match_reason"] = why
            hit["needs_revisit"] = hit["effective_status"] == "stale"
            scored.append((score, hit, str(e.get("updated") or "")))
    scored.sort(key=lambda x: (x[0], x[2]), reverse=True)
    return [h for _, h, _ in scored[:max(1, limit)]]


def collect(scopes, query: str = "", limit: int = 12, *, actor: str = "agent") -> list:
    """Знания для контекста этапа (мастер-промпт §17): наследование от
    частного к общему — цепочка скоупов в порядке приоритета
    (task -> func -> service -> project -> skill -> global). Без цепочки
    отдаются только глобальные. Proposed помечаются как неподтверждённые
    (§7: не подменять достоверность субъективной оценкой)."""
    chain = [str(s).strip() for s in (scopes or []) if str(s or "").strip()]
    out: list = []
    for e in list_entries(include_legacy=True):
        st = str(e.get("status") or "")
        if st not in VISIBLE_STATUSES:
            continue
        sc = str(e.get("scope") or "global")
        if is_personal_scope(sc) and actor != "owner":
            continue
        if chain:
            if sc not in chain:
                continue
        elif sc != "global":
            continue
        item = context_view(e)
        item["scope_rank"] = chain.index(sc) if chain else 0
        # assistant-003: обязательные ограничения (kind=rule, validated) —
        # вне top-N и первыми: запрет push не исчезает из-за лимита справок
        item["mandatory"] = (st == "validated"
                             and str(e.get("kind") or "") == "rule")
        out.append(item)
    # assistant-003: обязательные ограничения отдельно от ранжируемых справок
    mandatory = [x for x in out if x.get("mandatory")]
    refs = [x for x in out if not x.get("mandatory")]
    mandatory.sort(key=lambda x: x["scope_rank"])
    # свежесть (T1497): stale-записи не выбрасываются (история важна),
    # но уходят в конец — читатель сначала видит актуальное
    refs.sort(key=lambda x: (x["scope_rank"],
                             1 if x.get("stale_by_source")
                             or x.get("effective_status") == "stale" else 0))
    if query:
        q = set(context._tokens(query))
        refs.sort(key=lambda x: -len(q & set(context._tokens(
            str(x.get("title") or "") + " " + str(x.get("body") or "")))))
    return mandatory + refs[:max(1, limit)]


def recall(text: str, limit: int = 5) -> list[dict]:
    """Авто-recall знаний при взятии задачи (T427/P2-11): top-N релевантных
    записей по тексту задачи — из структурированных знаний и из markdown-
    файлов state/knowledge/ (decisions.md, внешние решения). Без LLM:
    пересечение токенов. Пустой результат — обычное дело (нет знаний)."""
    q_tokens = set(context._tokens(str(text or "")))
    if not q_tokens:
        return []
    scored: list[tuple[float, dict]] = []
    for e in list_entries(include_legacy=True):
        # assistant-003: rejected/superseded/archived не выдаются как факты
        if str(e.get("status") or "") not in VISIBLE_STATUSES:
            continue
        # assistant-003: personal-память не подмешивается агентам
        if is_personal_scope(e.get("scope")):
            continue
        blob = " ".join([str(e.get("title") or ""), str(e.get("body") or ""),
                         " ".join(e.get("applies_to") or [])])
        ov = q_tokens & set(context._tokens(blob))
        if ov:
            view = context_view(e)
            snippet = context._snippet(str(e.get("body") or ""), list(q_tokens), limit=300)
            snippet = annotate_snippet(view, snippet)
            scored.append((len(ov) / len(q_tokens), {
                "source": "file" if e.get("legacy") else "entry",
                "id": e.get("id"), "title": str(e.get("title") or ""),
                "snippet": snippet, "scope": e.get("scope"),
                "status": view["status"], "confidence": view["confidence"],
                "kind": e.get("kind") or "reference",
                "decided_by": e.get("decided_by") or "",
                "decided_at": e.get("decided_at") or "",
                "revisit_if": e.get("revisit_if") or "",
                "decision_summary": view.get("decision_summary") or "",
                "requires_verification": view["requires_verification"],
                "provenance": view["provenance"], "warning": view["warning"],
                "constraints": e.get("constraints") or [],
                "score": round(len(ov) / len(q_tokens), 3)}))
    # свежесть (T1497): stale опускается ниже равных по релевантности
    scored.sort(key=lambda x: -(x[0] - (0.5 if x[1].get("requires_verification")
                                        and x[1].get("confidence") == "stale" else 0)))
    return [h for _, h in scored[:max(1, limit)]]
