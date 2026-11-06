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

SCOPES = ("global", "skill", "project", "service", "func", "task")
KINDS = ("rule", "practice", "decision", "rejected", "pitfall", "reference")
STATUSES = ("proposed", "validated", "rejected", "superseded", "stale", "archived")
DECISIONS = ("validate", "reject", "supersede", "stale", "archive")
_DECISION_STATUS = dict(validate="validated", reject="rejected",
                        supersede="superseded", stale="stale",
                        archive="archived")

# Поля записи, доступные при создании/обновлении (body/history служебные)
_FIELDS = ("scope", "kind", "status", "title", "service", "code_ref",
           "applies_to", "refs", "source", "source_task", "decided_by",
           "decided_at", "revisit_if", "superseded_by", "tags")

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
    except OSError:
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
    """Существующие свободные файлы state/knowledge/*.md как записи
    scope=global/status=validated/kind=reference (совместимость, §2)."""
    out: list = []
    root = Path(config.KNOWLEDGE)
    if not root.exists():
        return out
    for p in sorted(root.glob("*.md")):
        try:
            raw = p.read_text(encoding="utf-8")
        except OSError:
            continue
        meta, body = _parse_frontmatter(raw)
        out.append(dict(
            id=p.stem, file=p.name, legacy=True,
            scope="global", kind="reference", status="validated",
            title=str(meta.get("title") or p.stem),
            created=str(meta.get("updated") or meta.get("created") or ""),
            body=body.strip(),
        ))
    return out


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
    for f in ("applies_to", "refs", "tags"):
        if f in payload and not isinstance(payload[f], (list, tuple)):
            errors.append("%s: список" % f)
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
        entry["updated"] = _now()
        entry["version"] = int(entry.get("version") or 1) + 1
        entry.setdefault("history", []).append(dict(
            at=entry["updated"], action=decision, by=str(by or "owner"),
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


def list_entries(scope: str = "", kind: str = "", status: str = "",
                 service: str = "", include_legacy: bool = True) -> list:
    out: list = []
    d = _dir()
    if d.exists():
        for p in sorted(d.glob("*.md")):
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
        if str(e.get("status") or "") not in ("validated", "proposed", "stale"):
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
            hit = dict(e)
            hit["match_score"] = round(score, 3)
            hit["match_reason"] = why
            hit["needs_revisit"] = str(e.get("status") or "") == "stale"
            scored.append((score, hit, str(e.get("updated") or "")))
    scored.sort(key=lambda x: (x[0], x[2]), reverse=True)
    return [h for _, h, _ in scored[:max(1, limit)]]


def collect(scopes, query: str = "", limit: int = 12) -> list:
    """Знания для контекста этапа (мастер-промпт §17): наследование от
    частного к общему — цепочка скоупов в порядке приоритета
    (task -> func -> service -> project -> skill -> global). Без цепочки
    отдаются только глобальные. Proposed помечаются как неподтверждённые
    (§7: не подменять достоверность субъективной оценкой)."""
    chain = [str(s).strip() for s in (scopes or []) if str(s or "").strip()]
    out: list = []
    for e in list_entries(include_legacy=True):
        st = str(e.get("status") or "")
        if st not in ("validated", "proposed", "stale"):
            continue
        sc = str(e.get("scope") or "global")
        if chain:
            if sc not in chain:
                continue
        elif sc != "global":
            continue
        item = dict(e)
        item["confidence"] = "proposed" if st == "proposed" else (
            "stale" if st == "stale" else "validated")
        item["scope_rank"] = chain.index(sc) if chain else 0
        out.append(item)
    out.sort(key=lambda x: x["scope_rank"])
    if query:
        q = set(context._tokens(query))
        out.sort(key=lambda x: -len(q & set(context._tokens(
            str(x.get("title") or "") + " " + str(x.get("body") or "")))))
    return out[:max(1, limit)]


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
        if str(e.get("status") or "") == "rejected":
            continue
        blob = " ".join([str(e.get("title") or ""), str(e.get("body") or ""),
                         " ".join(e.get("applies_to") or [])])
        ov = q_tokens & set(context._tokens(blob))
        if ov:
            scored.append((len(ov) / len(q_tokens), {
                "source": "entry", "title": str(e.get("title") or ""),
                "snippet": " ".join(str(e.get("body") or "").split())[:300],
                "status": str(e.get("status") or ""),
                "score": round(len(ov) / len(q_tokens), 3)}))
    kd = config.KNOWLEDGE
    if kd.is_dir():
        for p in sorted(kd.glob("*.md")):
            try:
                raw = p.read_text(encoding="utf-8", errors="replace")
            except OSError:
                continue
            lines = raw.splitlines()
            best_line, best_hits = "", 0
            for ln in lines:
                hits = len(q_tokens & set(context._tokens(ln)))
                if hits > best_hits:
                    best_hits, best_line = hits, ln.strip()
            if best_hits >= 2 and best_line:
                scored.append((best_hits / max(1, len(q_tokens)), {
                    "source": "file", "title": p.name,
                    "snippet": best_line[:300],
                    "status": "", "score": round(best_hits / len(q_tokens), 3)}))
    scored.sort(key=lambda x: -x[0])
    return [h for _, h in scored[:max(1, limit)]]
