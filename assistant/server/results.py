"""Структурированные результаты задачи (этап 03, T515).

Разделяет результат на два представления:
- человекочитаемый Markdown-отчёт в чате задачи (как раньше, совместимость);
- структурированный JSON-контракт (server/schemas/task_result.schema.json)
  в state/results/<task_id>.json — машиночитаемое представление для
  следующего агента в цепочке и автоматических проверок.

Компоненты:
- Result Registry: типизированные результаты по категориям
  (development, audit, research, oms_answer, calculation, general);
- Artifact Registry (state/artifacts/<task_id>/): файлы, диффы, коммиты,
  отчёты, прогоны тестов — с происхождением и sha256;
- Evidence Validator: ссылки evidence_refs находок обязаны резолвиться в
  зарегистрированные артефакты (с целостностью по sha256);
- Acceptance Engine: сопоставление результата с success_criteria задачи;
- Independent Reviewer: agent-проверка независимым агентом (не автором
  результата); Rework Controller: адресный возврат на исправление по
  finding_id без повторного выполнения всей задачи;
- уровни проверки L1-L5 (см. verification()).

Важно (ТЗ этапа 03): прохождение автоматической проверки НЕ равно общей
правильности результата. verification().verified означает только «пройдены
требуемые гейты требуемого уровня»; правильность подтверждают L4
(независимое ревью) и L5 (человек). Движок никогда не выставляет
correctness=confirmed сам — см. quality.py.
"""
from __future__ import annotations

import hashlib
import json
import re
import threading
from functools import wraps
from pathlib import Path

from server import config, store
from server import events as events_mod

SCHEMA_VERSION = "1.0"
SCHEMA_PATH = Path(__file__).resolve().parent / "schemas" / "task_result.schema.json"

# Result Registry: категории типизированных результатов
CATEGORIES = ("development", "audit", "research", "oms_answer", "calculation",
              "general")
RESULT_STATUSES = ("completed", "partial", "failed", "blocked")
OUTCOMES = ("verification_pending", "verified", "completed_unverified",
            "needs_rework", "rejected")
SEVERITIES = ("low", "medium", "high", "critical", "info")
FINDING_VERIFICATIONS = ("unverified", "evidence_ok", "evidence_failed",
                         "confirmed", "refuted")
CHECK_STATUSES = ("passed", "failed", "pending", "skipped")
LEVELS = ("L1", "L2", "L3", "L4", "L5")

# Artifact Registry
ARTIFACT_KINDS = ("file", "diff", "commit", "report", "test_run", "doc",
                  "log", "screenshot")

# уровни проверки по умолчанию: риск задачи (frontmatter risk) и категория
# результата; явный verify_level в frontmatter приоритетнее
RISK_LEVELS = dict(low="L1", normal="L2", high="L4", critical="L5")
CATEGORY_LEVELS = dict(development="L2", audit="L3", research="L3",
                       oms_answer="L3", calculation="L2", general="L1")

_ID_RE = re.compile(r"[A-Za-z0-9_.\-]+")
_RESULT_LOCK = threading.RLock()


def _locked(func):
    @wraps(func)
    def wrapped(*args, **kwargs):
        with _RESULT_LOCK:
            return func(*args, **kwargs)
    return wrapped


class ResultVersionConflict(ValueError):
    """Ревью относится к версии результата, которую уже заменили."""


def _check_version(data, expected_version=None, expected_attempt_id=None):
    meta = data.get("meta") or {}
    if ((expected_version is not None and meta.get("version") != expected_version)
            or (expected_attempt_id is not None
                and meta.get("attempt_id") != expected_attempt_id)):
        raise ResultVersionConflict("результат изменился: перечитайте текущую версию перед ревью")


def _check_id(task_id):
    if not _ID_RE.fullmatch(str(task_id or "")):
        raise ValueError("некорректный task_id: %r" % (task_id,))
    return str(task_id)


# --- L1: валидация по JSON Schema (встроенный валидатор нужного подмножества:
# jsonschema в окружении нет, внешние зависимости не добавляем) --------------

def _validate(inst, sch, path, errs):
    t = sch.get("type")
    if t == "object":
        if not isinstance(inst, dict):
            errs.append("%s: ожидался объект" % path)
            return
        for k in sch.get("required") or []:
            if k not in inst:
                errs.append("%s: отсутствует обязательное поле %s" % (path, k))
        props = sch.get("properties") or dict()
        if sch.get("additionalProperties") is False:
            for k in inst:
                if k not in props:
                    errs.append("%s: недопустимое поле %s" % (path, k))
        for k, v in inst.items():
            if k in props:
                _validate(v, props[k], "%s.%s" % (path, k), errs)
    elif t == "array":
        if not isinstance(inst, list):
            errs.append("%s: ожидался массив" % path)
            return
        if "items" in sch:
            for i, v in enumerate(inst):
                _validate(v, sch["items"], "%s[%d]" % (path, i), errs)
    elif t == "string":
        if not isinstance(inst, str):
            errs.append("%s: ожидалась строка" % path)
            return
        if "const" in sch and inst != sch["const"]:
            errs.append("%s: должно быть %r" % (path, sch["const"]))
        if "enum" in sch and inst not in sch["enum"]:
            errs.append("%s: одно из %s" % (path, "|".join(sch["enum"])))
        if "minLength" in sch and len(inst) < sch["minLength"]:
            errs.append("%s: короче %d символов" % (path, sch["minLength"]))
        if "maxLength" in sch and len(inst) > sch["maxLength"]:
            errs.append("%s: длиннее %d символов" % (path, sch["maxLength"]))


def validate_result(data):
    """Ошибки L1 (формальная проверка по JSON Schema); пустой список = ок."""
    if not isinstance(data, dict):
        return ["результат — объект"]
    schema = json.loads(SCHEMA_PATH.read_text(encoding="utf-8"))
    errs = []
    _validate(data, schema, "$", errs)
    return errs


# --- Result Registry ---------------------------------------------------------

def _result_path(task_id):
    config.RESULTS.mkdir(parents=True, exist_ok=True)
    return config.RESULTS / (_check_id(task_id) + ".json")


def _read_file(task_id, *, include_pending=False):
    p = _result_path(task_id)
    if not p.exists():
        return None
    try:
        return _normalise_record(json.loads(p.read_text(encoding="utf-8")), include_pending=include_pending)
    except (OSError, ValueError):
        return None


def _normalise_record(data, *, include_pending=False):
    """Read-only совместимость: старое system-verified не доказывает ревью.

    Исходная запись остаётся на диске. API и реестр показывают одинаковое
    состояние, а первоначальная метка сохранена в meta.stored_outcome.
    """
    if not isinstance(data, dict) or not isinstance(data.get("result"), dict):
        return None
    data = dict(data)
    res = dict(data["result"])
    meta = dict(data["meta"]) if isinstance(data.get("meta"), dict) else {}
    # The queue's single task write publishes the receipt and the typed run
    # together. Until then neither the registry nor the result API shows success.
    if not include_pending and meta.get("formula_run") and res.get("status") == "completed":
        tid = data.get("task_id")
        task = store.read_task(tid) if isinstance(tid, str) and _ID_RE.fullmatch(tid) else None
        if (not task or task.get("status") != "done" or not task.get("loom_commit")
                or task.get("loom_run") != meta["formula_run"]
                or task.get("run_id") != meta.get("attempt_id")
                or task.get("loom_result") != _record_digest(data)):
            return None
    proof = (meta.get("verification_method") == "independent_review"
             and bool(meta.get("version")) and bool(meta.get("attempt_id"))
             and meta.get("reviewed_version") == meta.get("version")
             and meta.get("reviewed_attempt_id") == meta.get("attempt_id"))
    if res.get("outcome") == "verified" and not proof:
        legacy = _legacy_review_proof(dict(data, meta=meta))
        if legacy:
            meta.update(legacy)
            proof = True
    if res.get("outcome") == "verified" and not proof:
        res["outcome"] = "completed_unverified"
        meta["stored_outcome"] = "verified"
        meta["verification_warning"] = (
            "В старой записи нет подтверждения независимого ревью текущей версии")
    data.update(result=res, meta=meta)
    return data


def _legacy_review_proof(data):
    """Восстановить фактическое старое ревью по задаче, попытке и датам."""
    meta = data.get("meta") or {}
    match = re.fullmatch(r"ревью ([A-Za-z0-9_.-]+) без замечаний",
                         str(meta.get("verified_note") or ""))
    if meta.get("verified_by") != "review" or not match:
        return None
    rt = store.read_task(match.group(1)) or {}
    from server import review
    if (rt.get("status") != "done" or rt.get("review_of") != data.get("task_id")
            or not review._review_matches(rt, data)):
        return None
    reviewer = review._agent_base(rt.get("runner"))
    if not reviewer or reviewer == review._agent_base(meta.get("saved_by")):
        return None
    try:
        if not (store.parse_dt(str(meta.get("saved_at")))
                <= store.parse_dt(str(rt.get("created")))
                <= store.parse_dt(str(rt.get("updated")))
                <= store.parse_dt(str(meta.get("verified_at")))):
            return None
    except (ValueError, TypeError):
        return None
    return dict(verification_method="independent_review",
                review_task_id=rt["id"], reviewed_version=meta.get("version"),
                reviewed_attempt_id=meta.get("attempt_id"),
                legacy_review_evidence=True)


def _write_file(task_id, data):
    store.atomic_write_text(
        _result_path(task_id),
        json.dumps(data, ensure_ascii=False, indent=2) + "\n")


def read_result(task_id):
    """Структурированный результат задачи (контракт) или None."""
    data = _read_file(task_id)
    return dict(data["result"]) if data else None


def read_result_full(task_id):
    """Полная запись: result + meta + rework_log, или None."""
    data = _read_file(task_id)
    return dict(data) if data else None


def _record_digest(data):
    raw = json.dumps(data, sort_keys=True, separators=(",", ":"), allow_nan=False).encode()
    return hashlib.sha256(raw).hexdigest()


def formula_digest(task_id, attempt_id, run_id):
    """Identify the exact durable receipt, including its version and writer."""
    data = _read_file(task_id, include_pending=True)
    if not data or not attempt_id or not run_id:
        return None
    meta, record = data["meta"], data["result"]
    if (data.get("task_id") != task_id or record.get("task_id") != task_id
            or meta.get("formula_run") != run_id or meta.get("saved_by") != "fastpath"
            or meta.get("attempt_id") != attempt_id or record.get("attempt_id") != attempt_id
            or record.get("status") != "completed" or record.get("outcome") != "completed_unverified"):
        return None
    return _record_digest(data)


@_locked
def reject_interrupted_attempt(task_id, attempt_id, reason, *, expected_digest=None):
    """Keep evidence but never show an incomplete queue commit as a completed result."""
    data = _read_file(task_id, include_pending=True)
    if (not data or not attempt_id or data.get("task_id") != task_id
            or data["meta"].get("attempt_id") != attempt_id or data["result"].get("attempt_id") != attempt_id
            or data["meta"].get("saved_by") != "fastpath" or data["result"].get("status") != "completed"
            or expected_digest and _record_digest(data) != expected_digest):
        return False
    data["result"].update(status="blocked", outcome="needs_rework", summary=reason)
    _write_file(task_id, data)
    return True


def get_outcome(task_id):
    """Исход верификации результата ("" — результата нет в реестре)."""
    data = _read_file(task_id)
    if not data:
        return ""
    return str((data.get("result") or {}).get("outcome") or "")


def task_verification_view(task):
    """Старый флаг карточки не должен противоречить проверенному реестру."""
    if task.get("verification") != "verified":
        return task
    tid = str(task.get("id") or "")
    outcome = get_outcome(tid) if _ID_RE.fullmatch(tid) else ""
    state = ("verified" if outcome == "verified" else "pending"
             if outcome in ("verification_pending", "needs_rework")
             else "completed_unverified")
    return dict(task, verification=state)


@_locked
def mark_completed_unverified(task_id, reason=""):
    """Финальный результат доступен владельцу; независимость не подтверждена."""
    data = _read_file(task_id)
    if data:
        data["result"]["outcome"] = "completed_unverified"
        data["meta"].update(finalized_at=store.now_iso(), finalized_reason=str(reason)[:500])
        _write_file(task_id, data)
    store.update_task(task_id, verification="completed_unverified")
    return data["result"] if data else None


@_locked
def mark_verified(task_id, by="review", note="", review_task_id="",
                  expected_version=None, expected_attempt_id=None):
    """Подтверждение независимого ревью конкретной версии результата.

    Системное завершение без ревью сохраняет итог, но не выставляет verified.
    Следующий save_result сбрасывает подтверждение даже при том же attempt_id.
    """
    if by == "system":
        return mark_completed_unverified(task_id, note)
    data = _read_file(task_id)
    if not data:
        return None
    current_meta = data.get("meta") or {}
    if (str(by or "").strip().lower().split("#", 1)[0]
            == str(current_meta.get("saved_by") or "").strip().lower().split("#", 1)[0]):
        raise ValueError("независимое ревью: проверяющий совпадает с автором результата")
    if expected_version is not None and current_meta.get("version") != expected_version:
        return None
    if expected_attempt_id is not None and current_meta.get("attempt_id") != expected_attempt_id:
        return None
    res = dict(data.get("result") or {})
    if res.get("outcome") == "verified":
        return res
    res["outcome"] = "verified"
    data["result"] = res
    meta = dict(data.get("meta") or {})
    meta["verified_at"] = store.now_iso()
    meta["verified_by"] = str(by or "review")
    meta["verification_method"] = "independent_review"
    meta["review_task_id"] = str(review_task_id or "")
    meta["reviewed_version"] = meta.get("version")
    meta["reviewed_attempt_id"] = meta.get("attempt_id")
    meta.pop("stored_outcome", None)
    meta.pop("verification_warning", None)
    if str(note or "").strip():
        meta["verified_note"] = str(note)[:500]
    data["meta"] = meta
    _write_file(task_id, data)
    store.update_task(task_id, verification="verified")
    store.append_log(task_id, "Результат верифицирован (%s)%s" % (
        str(by or "review"), ": " + str(note) if str(note or "").strip() else ""))
    try:
        events_mod.emit("RESULT_VERIFIED", task_id=task_id,
                        payload=dict(by=str(by or "review")))
    except Exception:
        pass
    return res


def registry(category=None, outcome=None):
    """Result Registry: сводка сохранённых результатов (опционально по
    категории)."""
    out = []
    if not config.RESULTS.exists():
        return out
    for p in sorted(config.RESULTS.glob("*.json")):
        try:
            data = json.loads(p.read_text(encoding="utf-8"))
        except (OSError, ValueError):
            continue
        data = _normalise_record(data)
        if data is None:
            continue
        r = data.get("result") or dict()
        if category and r.get("category") != category:
            continue
        if outcome and r.get("outcome") != outcome:
            continue
        meta = data.get("meta") or dict()
        out.append(dict(
            task_id=data.get("task_id") or p.stem,
            category=r.get("category"),
            status=r.get("status"),
            outcome=r.get("outcome"),
            summary=str(r.get("summary") or "")[:200],
            findings=len(r.get("findings") or []),
            attempt_id=r.get("attempt_id"),
            saved_at=meta.get("saved_at"),
            saved_by=meta.get("saved_by"),
        ))
    return out


@_locked
def save_result(task_id, data, by="agent", attempt_id=None, *, formula_run=None):
    """Сохранить структурированный результат (L1-валидация обязательна).
    Возвращает нормализованный контракт. Для отложенной публикации формулы
    возвращает контрольную сумму всей подготовленной записи."""
    t = store.read_task(task_id)
    if not t:
        raise KeyError(task_id)
    if not isinstance(data, dict):
        raise ValueError("результат — объект")
    r = dict(data)
    r.setdefault("schema_version", SCHEMA_VERSION)
    r["task_id"] = task_id
    if not str(r.get("attempt_id") or "").strip():
        try:
            n = int(t.get("attempts") or 1)
        except (TypeError, ValueError):
            n = 1
        r["attempt_id"] = attempt_id or ("run-%03d" % max(1, n))
    r.setdefault("category", "general")
    r.setdefault("status", "completed")
    # Автор не подтверждает собственную независимую проверку. Любая новая
    # версия заново проходит цикл, даже если прислан прежний verified.
    from server import review as review_mod
    review_required = review_mod.requires_review(t)
    if r.get("outcome") in (None, "verification_pending", "verified", "completed_unverified"):
        r["outcome"] = "verification_pending" if review_required else "completed_unverified"
    if not str(r.get("summary") or "").strip():
        r["summary"] = str(t.get("result") or "").strip()[:4000] or "без описания"
    fs = []
    for i, f in enumerate(list(r.get("findings") or []), start=1):
        if not isinstance(f, dict):
            raise ValueError("findings[%d]: ожидался объект" % (i - 1))
        f = dict(f)
        f.setdefault("id", "F%03d" % i)
        f.setdefault("severity", "info")
        f.setdefault("verification_status", "unverified")
        f.setdefault("evidence_refs", [])
        fs.append(f)
    r["findings"] = fs
    r.setdefault("artifacts", [])
    r.setdefault("checks", [])
    r.setdefault("limitations", [])
    r.setdefault("next_actions", [])
    errs = validate_result(r)
    if errs:
        raise ValueError("L1 schema: %s" % "; ".join(errs))
    ev = validate_evidence(task_id, r)
    old = _read_file(task_id) or dict()
    old_meta = old.get("meta") or dict()
    # версия результата (assistant-012, шаг 3): каждое сохранение обновляет
    # СВЯЗАННУЮ версию (исправление после rework), а не создаёт россыпь
    # одинаковых отчётов; supersedes — попытка, чей результат заменили
    try:
        version = int(old_meta.get("version") or 0) + 1
    except (TypeError, ValueError):
        version = 1
    meta = dict(saved_at=store.now_iso(), saved_by=str(by or "agent"),
                attempt_id=r["attempt_id"], version=version,
                supersedes=(old_meta.get("attempt_id") or None) if version > 1 else None,
                evidence_problems=ev["problems"])
    history = list(old.get("versions") or [])
    if old.get("result"):
        previous = old["result"]
        history.append(dict(text=str(previous.get("summary") or "")[:8000],
                            at=old_meta.get("saved_at"), version=old_meta.get("version"),
                            evidence=_evidence_key(previous),
                            feedback=((old.get("rework_log") or [{}])[-1].get("comment") or "")[:2000]))
    out = dict(task_id=task_id, result=r, meta=meta, versions=history[-6:],
               rework_log=old.get("rework_log") or [])
    if formula_run:
        if (by != "fastpath" or not attempt_id or t.get("run_id") != attempt_id
                or t.get("loom_run") != formula_run or t.get("status") != "in_progress"):
            raise ResultVersionConflict("Попытка выполнения формулы изменилась")
        meta["formula_run"] = formula_run
        _write_file(task_id, out)
        digest = _record_digest(out)
        if formula_digest(task_id, attempt_id, formula_run) != digest:
            raise ResultVersionConflict("Не удалось сверить сохранённый результат формулы")
        # No task revision, verification flag or public event before commit.
        return digest
    _write_file(task_id, out)
    store.append_log(task_id, "Структурированный результат сохранён "
                     "(категория %s, находок %d)" % (r["category"], len(fs)))
    # Финальность и независимая проверка — разные факты (T960).
    try:
        if review_required:
            store.update_task(task_id, verification="pending")
        else:
            store.update_task(task_id, verification="completed_unverified")
    except Exception:  # noqa: BLE001 — сохранение результата не блокируем
        pass
    announce_saved(task_id, r)
    return r


def announce_saved(task_id, record):
    try:
        events_mod.emit("RESULT_SAVED", task_id=task_id,
                        payload=dict(category=record["category"],
                                     findings=len(record["findings"]), outcome=record["outcome"]))
    except Exception:
        pass


# --- Artifact Registry (интеграция с §28, T409: state/artifacts/<task_id>) --

# маппинг доменных видов этапа 03 на типы Artifact Registry
_ARTIFACT_TYPE_MAP = dict(file="file", log="log", screenshot="image",
                          diff="text", commit="text", report="text",
                          test_run="text", doc="text")

def artifacts(task_id):
    """Зарегистрированные артефакты задачи (Artifact Registry, store)."""
    return store.list_artifacts(task_id)


def register_artifact(task_id, kind, path=None, content=None,
                      origin="", note="", by="agent", attempt_id="",
                      scope=""):
    """Зарегистрировать артефакт результата: ровно одно из path (файл
    внутри рабочего каталога) или content (строка/байты). Запись содержит
    происхождение (origin) и sha256 (считает store.add_artifact)."""
    if kind not in ARTIFACT_KINDS:
        raise ValueError("kind — %s" % "|".join(ARTIFACT_KINDS))
    if (path is None) == (content is None):
        raise ValueError("ровно одно: path или content")
    atype = _ARTIFACT_TYPE_MAP[kind]
    file_path = None
    text = None
    if content is not None:
        text = (content.decode("utf-8", "replace")
                if isinstance(content, bytes) else str(content))
    else:
        src = Path(str(path))
        if not src.exists():
            raise ValueError("файл не найден: %s" % path)
        try:
            rp = src.resolve()
            inside = rp.is_relative_to(Path(config.ROOT).resolve())
        except OSError:
            inside = False
        if not inside:
            raise ValueError("артефакт вне рабочего каталога: %s" % path)
        file_path = str(rp)
    return store.add_artifact(
        task_id, atype=atype, text=text, file_path=file_path,
        name="artifact-%s" % kind, created_by=str(by or "agent"),
        origin=str(origin or "")[:500], note=str(note or "")[:1000],
        attempt_id=str(attempt_id or "").strip() or None,
        scope=str(scope or "").strip() or None)


def verify_artifact(task_id, artifact_id):
    """Целостность артефакта: sha256 файла совпадает с записью реестра."""
    rec = next((a for a in artifacts(task_id) if a.get("id") == artifact_id), None)
    return _artifact_intact(rec)


def _artifact_intact(rec):
    if not rec or not rec.get("path"):
        return False
    digest = hashlib.sha256()
    try:
        with Path(rec["path"]).open("rb") as stream:
            for chunk in iter(lambda: stream.read(256 * 1024), b""):
                digest.update(chunk)
    except OSError:
        return False
    return digest.hexdigest() == rec.get("sha256")


# --- Evidence Validator ------------------------------------------------------

def validate_evidence(task_id, result=None):
    """Сверяет материалы проверок и находок по одному разу за чтение результата."""
    res = result if result is not None else read_result(task_id)
    evidence = dict(problems=[], findings={}, checks=[], artifacts={})
    if not res:
        return evidence
    registry = {a["id"]: a for a in artifacts(task_id)}
    files = evidence["artifacts"]

    def check_refs(item, label):
        refs = item.get("evidence_refs") or []
        if not refs:
            return "unverified"
        for ref in dict.fromkeys(refs):
            if ref not in files:
                if ref not in registry:
                    files[ref] = "missing"
                else:
                    files[ref] = "intact" if _artifact_intact(registry[ref]) else "invalid"
            if files[ref] == "missing":
                evidence["problems"].append(f"{label}: артефакт {ref} не зарегистрирован")
            elif files[ref] == "invalid":
                evidence["problems"].append(f"{label}: целостность артефакта {ref} не подтверждена")
        return "evidence_ok" if all(files[ref] == "intact" for ref in refs) else "evidence_failed"

    for finding in res.get("findings") or []:
        fid = str(finding.get("id") or "")
        evidence["findings"][fid] = check_refs(finding, f"finding {fid}")
    for check in res.get("checks") or []:
        evidence["checks"].append(check_refs(check, check.get("name") or "Проверка"))
    return evidence


# --- Acceptance Engine -------------------------------------------------------

def success_criteria(task_id):
    """Критерии приёмки: frontmatter success_criteria задачи, иначе —
    шаблона навыка (skill.md), иначе пусто."""
    t = store.read_task(task_id) or dict()
    crit = t.get("success_criteria")
    if isinstance(crit, str):
        crit = [c.strip() for c in crit.split(";") if c.strip()]
    if not crit and t.get("skill"):
        try:
            sk = store.read_skill(str(t["skill"])) or dict()
        except (OSError, ValueError):
            sk = dict()
        crit = sk.get("success_criteria")
        if isinstance(crit, str):
            crit = [c.strip() for c in crit.split(";") if c.strip()]
    if isinstance(crit, list):
        return [str(c).strip() for c in crit if str(c).strip()]
    return []


def acceptance(task_id, result=None):
    """Сопоставление результата с критериями из Task/Skill. Критерий
    считается отражённым, если его текст встречается в summary, находках,
    проверках или ограничениях результата (детерминированное сопоставление;
    смысловую полноту закрывают L4/L5)."""
    crits = success_criteria(task_id)
    res = result if result is not None else read_result(task_id)
    if not crits:
        return dict(criteria=[], unmet=[], covered=True,
                    note="критерии приёмки не заданы")
    if not res:
        return dict(criteria=crits, unmet=list(crits), covered=False,
                    note="структурированный результат не сохранён")
    hay = " \n ".join(
        [str(res.get("summary") or "")]
        + [str(c.get("name") or "") for c in res.get("checks") or []]
        + [str(f.get("title") or "") for f in res.get("findings") or []]
        + [str(x) for x in res.get("limitations") or []]
        + [str(x) for x in res.get("next_actions") or []]).lower()
    unmet = [c for c in crits if c.lower() not in hay]
    return dict(criteria=crits, unmet=unmet, covered=not unmet,
                note="отражение критериев в результате")


# --- уровни проверки L1-L5 ---------------------------------------------------

def required_level(task_id, result=None):
    """Требуемый уровень проверки: verify_level из frontmatter, иначе max
    (уровень риска, уровень категории результата). Определяется риском,
    типом задачи и Skill — не все задачи требуют всех уровней."""
    t = store.read_task(task_id) or dict()
    lvl = str(t.get("verify_level") or "").strip().upper()
    if not lvl and t.get("skill"):
        try:
            lvl = str((store.read_skill(str(t["skill"])) or dict())
                      .get("verify_level") or "").strip().upper()
        except (OSError, ValueError):
            lvl = ""
    if lvl in LEVELS:
        return lvl
    risk = str(t.get("risk") or "normal").strip().lower()
    res = result if result is not None else read_result(task_id) or {}
    cat = str(res.get("category") or "general")
    base = RISK_LEVELS.get(risk, "L2")
    cat_lvl = CATEGORY_LEVELS.get(cat, "L1")
    return max((base, cat_lvl), key=LEVELS.index)


def achieved_level(task_id):
    """Достигнутый уровень по фактическим данным, или None без результата."""
    return verification(task_id)["achieved"]


def _achieved_level(res, meta, qchecks, evidence):
    if not res:
        return None
    level = "L1"
    script_bad = [c for c in qchecks
                  if c.get("type") == "script" and c.get("status") != "passed"]
    if not script_bad:
        level = "L2"
    findings = res.get("findings") or []
    checks = res.get("checks") or []
    # Пустой результат и отчёт о непройденной проверке не подтверждают L3.
    if (level == "L2" and (findings or checks) and not evidence["problems"]
            and all(f.get("evidence_refs") for f in findings)
            and all(c.get("status") == "passed" and c.get("evidence_refs") for c in checks)):
        level = "L3"
    author = str(meta.get("saved_by") or "")
    author_base = author.strip().lower().split("#", 1)[0]
    l4 = any(c.get("type") == "agent" and c.get("status") == "passed"
             and str(c.get("by") or "").strip().lower().split("#", 1)[0]
             not in ("", author_base) for c in qchecks)
    l4 = l4 or (meta.get("verification_method") == "independent_review"
                and meta.get("reviewed_version") == meta.get("version")
                and meta.get("reviewed_attempt_id") == meta.get("attempt_id"))
    if level == "L3" and l4:
        level = "L4"
    if level == "L4" and any(c.get("type") == "human"
                             and c.get("status") == "passed"
                             for c in qchecks):
        level = "L5"
    return level


def verification(task_id, *, record=None, evidence=None):
    """Сводка Quality Gate по уровням. verified=True значит только «пройдены
    требуемые гейты требуемого уровня» — НЕ «результат правильный»
    (правильность подтверждают L4/L5; см. докстринг модуля)."""
    data = record if record is not None else read_result_full(task_id) or {}
    res = data.get("result") or {}
    req = required_level(task_id, res)
    if evidence is None:
        evidence = validate_evidence(task_id, res)
    from server import quality
    qchecks = quality.checks(store.read_task(task_id) or dict())
    ach = _achieved_level(res, data.get("meta") or {}, qchecks, evidence)
    gates_pending = [dict(id=c.get("id"), title=c.get("title"),
                          status=c.get("status"), type=c.get("type"))
                     for c in qchecks if c.get("status") != "passed"]
    verified = (bool(res) and ach is not None
                and LEVELS.index(ach) >= LEVELS.index(req))
    return dict(
        required=req,
        achieved=ach,
        verified=verified,
        outcome=(res or {}).get("outcome"),
        independent_review=(res or {}).get("outcome") == "verified",
        correctness="not_claimed_by_engine",
        note="verified — это прохождение гейтов требуемого уровня, не "
             "утверждение о правильности; правильность подтверждают L4/L5",
        gates_pending=gates_pending,
        evidence_problems=evidence["problems"],
    )


# --- CLI-путь: авто-сохранение результата на release done (assistant-004) ----

def _intent_constraints(task):
    """Ограничения intent-карточки (assistant-001) списком строк."""
    it = task.get("intent")
    if not isinstance(it, dict):
        return []
    return [str(c).strip() for c in (it.get("constraints") or [])
            if str(c).strip()]


def _register_attempt_artifacts(task_id):
    """Артефакты попытки CLI-пути: runtime-лог и отчёт агента
    (state/logs/<id>.log, <id>-report.md — конвенция LOOP_PROMPT).
    Регистрируется СНАПШОТ содержимого, а не ссылка на файл: runtime-лог
    живой — дописывается после регистрации (save_result и release сами
    пишут в него), ссылка на файл дала бы ложный sha256 при первой же
    записи. Отсутствие/пустота файлов — норма, не каждый прогон их пишет.
    Возвращает id зарегистрированных артефактов."""
    ids = []
    for kind, note, suffix in (("log", "runtime-лог попытки", ".log"),
                               ("report", "отчёт попытки", "-report.md")):
        p = (config.LOGS if kind == "log" else config.RUNTIME) / (task_id + suffix)
        try:
            if not p.is_file() or p.stat().st_size == 0:
                continue
            art = register_artifact(task_id, kind, content=p.read_bytes(),
                                    origin=str(p), note=note)
            ids.append(str(art.get("id")))
        except (KeyError, OSError, ValueError):
            continue
    return ids


def save_cli_result(task_id, payload, agent="agent", run_id=""):
    """Подключение штатного CLI-пути к Result Registry (assistant-004).
    Вызывается на release done. Агент может передать полный контракт в
    payload["structured_result"]; иначе сервер собирает минимальный ЧЕСТНЫЙ
    контракт из фактических данных release: текст результата — в summary,
    требования intent — в checks (pending), ограничения intent — в
    limitations. Правдоподобный JSON вместо отсутствующих доказательств
    не подставляется: непроходимая L1-валидация переданного контракта
    сохраняется как неполный результат (status=partial, ошибка в
    limitations) и показывается владельцу в чате задачи. Артефакты попытки
    (runtime-лог, отчёт) регистрируются автоматически; attempt_id = run_id
    попытки (assistant-006) — связывает результат с конкретной попыткой."""
    t = store.read_task(task_id)
    if not t:
        return None
    payload = payload or dict()
    run_id = str(run_id or payload.get("run_id") or "").strip()
    if run_id:
        # идемпотентность: повторный release той же попытки (409 по плану и
        # повтор) не плодит артефакты и не перезаписывает версию заново
        old = _read_file(task_id)
        if old and str((old.get("meta") or dict()).get("attempt_id") or "") == run_id:
            return dict(old["result"])
    artifact_ids = _register_attempt_artifacts(task_id)
    raw = payload.get("structured_result")
    if isinstance(raw, dict) and raw:
        try:
            raw = dict(raw)
            raw["artifacts"] = list(raw.get("artifacts") or []) + artifact_ids
            if run_id:
                # попытка-источник контракта — run_id (fencing, assistant-006)
                raw["attempt_id"] = run_id
            return save_result(task_id, raw, by=str(agent or "agent"),
                               attempt_id=run_id or None)
        except ValueError:
            pass  # непроходимый контракт — честный фолбэк ниже
    result = str(payload.get("result") or "").strip()
    it = t.get("intent") if isinstance(t.get("intent"), dict) else dict()
    reqs = [str(r).strip() for r in (it.get("requirements") or [])
            if str(r).strip()]
    limitations = ["структурированный контракт не передан агентом — "
                   "минимальный контракт собран сервером; доказательства "
                   "не зарегистрированы"]
    status = "completed"
    if isinstance(raw, dict) and raw:
        # raw не прошёл L1 в save_result — ошибка контракта видна владельцу
        limitations.insert(0, "L1-валидация переданного структурированного "
                           "контракта не пройдена: результат сохранён как "
                           "неполный (partial)")
        status = "partial"
        store.append_note(task_id, "[агент] [result] Структурированный "
                          "контракт не прошёл L1-валидацию — результат "
                          "сохранён как неполный (partial), см. "
                          "GET /api/tasks/%s/result" % task_id)
    elif reqs:
        limitations.append("требования intent отражены в checks как pending "
                           "— подтверждение за исполнителем/владельцем")
    limitations += _intent_constraints(t)
    contract = dict(status=status, outcome="verification_pending",
                    summary=result[:4000] or "без описания",
                    limitations=limitations, artifacts=artifact_ids)
    if reqs:
        contract["checks"] = [dict(name="Требование intent: " + r,
                                   status="pending") for r in reqs]
    return save_result(task_id, contract, by=str(agent or "agent"),
                       attempt_id=run_id or None)


@_locked
def add_review_findings(task_id, findings, by="reviewer", expected_version=None,
                        expected_attempt_id=None):
    """assistant-004 (шаг 3): замечания независимого ревью добавляются в
    структурированный результат отдельными находками — адресный rework по
    finding_id исправляет конкретное замечание без повторного исследования
    всей задачи. Идентификаторы продолжают нумерацию F00N автора; коллизии
    id отклоняются. Схема гарантирует форму результата; проверку содержания
    замечаний обеспечивают ревьюер и приёмка — различие сохраняется."""
    data = _read_file(task_id)
    if not data:
        raise ValueError("структурированный результат не сохранён")
    _check_version(data, expected_version, expected_attempt_id)
    res = dict(data["result"])
    existing = list(res.get("findings") or [])
    known = set(str(f.get("id") or "") for f in existing)
    n = len(existing)
    src = list(findings or [])
    added = []
    for i, f in enumerate(src):
        if not isinstance(f, dict) or not str(f.get("title") or "").strip():
            raise ValueError("findings[%d]: нужен непустой title" % i)
        n += 1
        item = dict(f)
        item["title"] = str(item["title"]).strip()[:500]
        item.setdefault("id", "F%03d" % n)
        if str(item["id"]) in known:
            raise ValueError("finding id %s уже есть в результате "
                             "(коллизия)" % item["id"])
        known.add(str(item["id"]))
        item.setdefault("severity", "info")
        item.setdefault("verification_status", "unverified")
        item.setdefault("evidence_refs", [])
        item.setdefault("details", "")
        added.append(item)
    if not added:
        raise ValueError("findings пуст — замечания не переданы")
    res["findings"] = existing + added
    data["result"] = res
    _write_file(task_id, data)
    store.append_log(task_id, "Ревью: добавлены находки %s (by=%s)" % (
        ", ".join(str(f["id"]) for f in added), str(by or "reviewer")))
    return res


# --- Verify Flow (промпт 02/30, Proof of Work) -------------------------------

@_locked
def verify_result(task_id, by="system"):
    """Серверная перевалидация результата (POST /api/tasks/<id>/verify):
    L1-схема, целостность evidence-артефактов, приёмка (Acceptance Engine).
    Движок никогда не поднимает outcome до verified (это только независимое
    ревью / L5) — verify лишь фиксирует факты: при проблемах с доказательствами
    outcome понижается до needs_rework, даже если ранее был verified
    («источник изменился после проверки — evidence stale»). Проход фиксируется
    в meta.last_verify с временем и исполнителем."""
    data = _read_file(task_id)
    if not data:
        raise ValueError("структурированный результат не сохранён")
    res = dict(data["result"])
    errs = validate_result(res)
    evidence = validate_evidence(task_id, res)
    problems = list(errs) + list(evidence["problems"])
    acc = acceptance(task_id, res)
    outcome = str(res.get("outcome") or "")
    lowered = False
    if problems and outcome not in ("needs_rework", "rejected"):
        res["outcome"] = "needs_rework"
        lowered = True
        store.append_log(task_id,
                         "Verify: проблема доказательств — outcome понижен "
                         "до needs_rework: %s" % "; ".join(problems)[:300])
        try:
            events_mod.emit("RESULT_VERIFY_FAILED", task_id=task_id,
                            payload=dict(problems=problems[:5],
                                         by=str(by or "system")))
        except Exception:
            pass
        # карточка задачи не должна противоречить пониженному outcome
        try:
            store.update_task(task_id, verification="pending")
        except Exception:  # noqa: BLE001 — verify не блокируем
            pass
    meta = dict(data.get("meta") or {})
    meta["last_verify"] = dict(at=store.now_iso(), by=str(by or "system"),
                               problems=list(problems)[:20],
                               accepted=bool(acc.get("covered")),
                               lowered=lowered)
    data["result"] = res
    data["meta"] = meta
    _write_file(task_id, data)
    store.append_log(task_id, "Verify: перевалидация результата "
                     "(проблем: %d, outcome=%s)" % (len(problems),
                                                    res.get("outcome")))
    return dict(task_id=task_id, outcome=res.get("outcome"),
                problems=problems, evidence=evidence,
                acceptance=acc, lowered=lowered)


# --- Independent Reviewer / Rework Controller -------------------------------

def request_independent_review(task_id, reviewer="", by="owner"):
    """Запросить независимое ревью результата другим агентом: создаёт
    agent-проверку (quality). Independence guard: reviewer не может совпадать
    с автором результата."""
    t = store.read_task(task_id)
    if not t:
        raise KeyError(task_id)
    from server import quality
    data = _read_file(task_id) or dict()
    author = str((data.get("meta") or dict()).get("saved_by") or "")
    reviewer = str(reviewer or "").strip()
    if (reviewer and author and reviewer.lower().split("#", 1)[0]
            == author.lower().split("#", 1)[0]):
        raise ValueError("независимое ревью: reviewer не может совпадать "
                         "с автором результата (%s)" % reviewer)
    title = "Независимое ревью" + (" (%s)" % reviewer if reviewer else "")
    spec = dict(type="agent", title=title)
    if reviewer:
        spec["reviewer"] = reviewer
    cs = quality.add_check(task_id, spec, actor=str(by or "owner"))
    store.append_log(task_id, "Запрошено независимое ревью%s"
                     % (" (%s)" % reviewer if reviewer else ""))
    return dict(checks=cs)


@_locked
def request_rework(task_id, finding_ids, comment="", by="reviewer",
                   expected_version=None, expected_attempt_id=None):
    """Rework Controller: адресный возврат на исправление по конкретным
    находкам, без повторного выполнения всей задачи. Для этапа workflow —
    штатный trigger_rework; для обычной задачи — возврат в очередь, если она
    завершена и не в работе."""
    data = _read_file(task_id)
    if not data:
        raise ValueError("структурированный результат не сохранён")
    _check_version(data, expected_version, expected_attempt_id)
    res = dict(data["result"])
    ids = [str(x).strip() for x in (finding_ids or []) if str(x).strip()]
    if not ids:
        raise ValueError("finding_ids обязателен (адресный возврат)")
    known = set(str(f.get("id") or "") for f in res.get("findings") or [])
    unknown = [i for i in ids if i not in known]
    if unknown:
        raise ValueError("неизвестные finding id: %s" % ", ".join(unknown))
    res["outcome"] = "needs_rework"
    data["result"] = res
    log = data.get("rework_log") or []
    log.append(dict(at=store.now_iso(), by=str(by or "reviewer"),
                    finding_ids=ids, comment=str(comment or "")[:2000]))
    data["rework_log"] = log
    _write_file(task_id, data)
    note = "[rework] Адресная доработка: %s — %s" % (
        ", ".join(ids), comment or "замечания не указаны")
    original = store.read_task(task_id) or {}
    if "goal-program" in (original.get("tags") or []) and original.get("source") == "goal":
        note += ("\nДля этой версии отчёта повторно передай оценку цели через evaluate до release, "
                 "даже если итоговый показатель тот же. Приложи исправленные выводы и источники.")
    store.append_note(task_id, note)
    store.append_log(task_id, "Rework Controller: возврат на доработку (%s)"
                     % ", ".join(ids))
    try:
        events_mod.emit("RESULT_REWORK", task_id=task_id,
                        payload=dict(finding_ids=ids,
                                     by=str(by or "reviewer")))
    except Exception:
        pass
    t = store.read_task(task_id) or dict()
    if t.get("stage_name"):
        from server import quality
        quality.trigger_rework(
            task_id,
            dict(id="__rework__",
                 title="адресная доработка: %s" % ", ".join(ids),
                 result=str(comment or "")[:500]),
            by=str(by or "reviewer"))
    elif t.get("status") in ("done", "review") and not t.get("assignee"):
        from server import quality as quality_mod
        limit = quality_mod.max_rework(t)
        if len(log) > limit:
            # промпт 02/30, п.7: ограничить число rework-циклов — после
            # предела автопереоткрытие прекращается, решает владелец
            store.append_note(
                task_id, "[rework] Предел доработок (%d) исчерпан — задача "
                "не переоткрывается автоматически, требуется решение "
                "владельца" % limit)
            store.append_log(task_id,
                             "Rework Controller: предел доработок (%d) — "
                             "автопереоткрытие отключено" % limit)
        else:
            store.update_task(task_id, status="open",
                              released_open_at=store.now_iso())
    return dict(task=store.read_task(task_id), result=res, rework_log=log)


def _evidence_key(result):
    fields = {k: result.get(k) or [] for k in ("checks", "findings", "artifacts", "limitations", "next_actions")}
    return hashlib.sha256(json.dumps(fields, sort_keys=True, ensure_ascii=False).encode()).hexdigest()


def assessment(task, data, evidence):
    """Deterministic checks, separate from the reviewer's verdict."""
    result = data.get("result") or {}
    text = str(result.get("summary") or "")
    warnings = list(evidence.get("problems") or [])
    checks = {}
    for check in result.get("checks") or []:
        name = str(check.get("name") or "").strip().casefold()
        if name:
            checks.setdefault(name, set()).add(check.get("status"))
    for name, states in checks.items():
        if {"passed", "failed"} <= states:
            warnings.append("Противоречивые результаты проверки «%s»" % name)
    if any("failed" in states for states in checks.values()) and result.get("outcome") == "verified":
        warnings.append("Есть неуспешная проверка при подтверждённом результате")
    prior = (data.get("versions") or [None])[-1]
    if prior and prior["text"].strip() == text.strip() and prior["evidence"] == _evidence_key(result):
        warnings.append("Последняя доработка повторяет вывод и набор доказательств")
    references = []
    for tid in list(dict.fromkeys(re.findall(r"\b\d{4}-\d{2}-\d{2}-T\d+\b", text)))[:20]:
        references.append(dict(id=tid, found=bool(store.read_task(tid))))
    return dict(question=str(task.get("text") or task.get("title") or "")[:1200],
                warnings=warnings, refs=references,
                external=len(set(re.findall(r"https?://[^\s<>]+", text))),
                proof_count=sum(v == "intact" for v in evidence.get("artifacts", {}).values()))
