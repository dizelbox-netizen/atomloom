"""Карта доказательств (промпт 17/30, задача T1494).

Связывает важные выводы ассистента (claims) с конкретными подтверждениями
(evidence) и их актуальностью. Хранилище — state/claims/<task_id>.json;
подтверждения опираются на существующий Artifact Registry (server/store:
sha256, origin, access) — параллельного источника истины не создаётся и
Proof of Work (results.py) не дублируется.

Статусы claim: unverified | supported | contradicted | stale.
- Наличие ссылки на источник само по себе НЕ делает утверждение
  поддержанным: supported присваивается только по факту прогона verify
  с суждением (human/llm). Детерминированная проверка фиксирует факты
  (существование, целостность sha256, свежесть) и противоречия.
- LLM-оценка маркируется отдельно (verification.method="llm") и не
  приравнивается к детерминированному тесту.
- Источник изменён/удалён после проверки (sha256 не сходится) или права
  на него потеряны → stale.
- Два противоречащих источника (relation="contradicts", целостный) →
  contradicted.
"""
from __future__ import annotations

import hashlib
import json
import re
import threading
from functools import wraps
from pathlib import Path

from server import config, store

SCHEMA_VERSION = "1.0"

CLAIM_KINDS = ("assertion", "causal_link", "metric_claim", "inference",
               "finding")
CLAIM_STATUSES = ("unverified", "supported", "contradicted", "stale")
EVIDENCE_TYPES = ("test_result", "code_diff", "log_excerpt", "metric",
                  "source_document", "calculation", "human_decision")
RELATIONS = ("supports", "contradicts")
VERIFY_METHODS = ("deterministic", "llm", "human")

_MAX_TEXT = 4000
_PREVIEW_CHARS = 2000

_CLAIMS_LOCK = threading.RLock()


def _locked(func):
    @wraps(func)
    def wrapped(*args, **kwargs):
        with _CLAIMS_LOCK:
            return func(*args, **kwargs)
    return wrapped


def _check_id(value):
    if not re.fullmatch(r"[A-Za-z0-9_.\-]+", str(value or "")):
        raise ValueError("некорректный идентификатор: %r" % (value,))
    return str(value)


# --- хранилище ---------------------------------------------------------------

def _claims_path(task_id):
    config.CLAIMS.mkdir(parents=True, exist_ok=True)
    return config.CLAIMS / (_check_id(task_id) + ".json")


def _read(task_id):
    p = _claims_path(task_id)
    if not p.exists():
        return None
    try:
        data = json.loads(p.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return None
    return data if isinstance(data, dict) and isinstance(data.get("claims"), list) else None


def _write(task_id, data):
    store.atomic_write_text(
        _claims_path(task_id),
        json.dumps(data, ensure_ascii=False, indent=1) + "\n")


def _next_ids(claims):
    n_c = 0
    n_e = 0
    for c in claims:
        if str(c.get("claim_id") or "").startswith("C"):
            try:
                n_c = max(n_c, int(str(c["claim_id"])[1:]))
            except ValueError:
                pass
        for e in c.get("evidence_records") or []:
            if str(e.get("evidence_id") or "").startswith("E"):
                try:
                    n_e = max(n_e, int(str(e["evidence_id"])[1:]))
                except ValueError:
                    pass
    return "C%03d" % (n_c + 1), "E%03d" % (n_e + 1)


# --- артефакты: существование, целостность, права ----------------------------

def _artifact_state(task_id, artifact_id):
    """(артефакт|None, целостность: intact|changed|missing)."""
    art = store.read_artifact(task_id, artifact_id)
    if not art:
        return None, "missing"
    p = art.get("path")
    if not p:
        return art, "intact" if art.get("text") is not None else "missing"
    digest = hashlib.sha256()
    try:
        with Path(p).open("rb") as fh:
            for chunk in iter(lambda: fh.read(256 * 1024), b""):
                digest.update(chunk)
    except OSError:
        return art, "missing"
    return art, ("intact" if digest.hexdigest() == art.get("sha256") else "changed")


# --- создание ----------------------------------------------------------------

def _make_evidence(task_id, evidence_id, spec, by):
    """Evidence-запись по спецификации: проверяет существование и права
    доступа к артефакту, фиксирует sha256 на момент регистрации."""
    if not isinstance(spec, dict):
        raise ValueError("evidence: ожидался объект")
    stype = str(spec.get("source_type") or "")
    if stype not in EVIDENCE_TYPES:
        raise ValueError("source_type — одно из %s" % "|".join(EVIDENCE_TYPES))
    artifact_id = str(spec.get("artifact_id") or "").strip()
    if not artifact_id:
        raise ValueError("evidence.artifact_id обязателен")
    art = store.read_artifact(task_id, artifact_id)
    if not art:
        raise ValueError("артефакт не найден: %s" % artifact_id)
    if art.get("access") == "owner" and str(by or "") != "owner":
        raise PermissionError("артефакт %s доступен только владельцу" % artifact_id)
    relation = str(spec.get("relation") or "supports")
    if relation not in RELATIONS:
        raise ValueError("relation — одно из %s" % "|".join(RELATIONS))
    return dict(
        evidence_id=evidence_id,
        task_id=task_id,
        source_type=stype,
        artifact_id=artifact_id,
        relation=relation,
        hash=str(art.get("sha256") or ""),
        created_at=store.now_iso(),
        verified_at=None,
        visibility=str(art.get("access") or "agents"),
        origin=str(spec.get("origin") or art.get("origin") or "")[:500],
        note=str(spec.get("note") or "")[:1000],
        created_by=str(by or "agent"),
    )


@_locked
def add_claim(task_id, text, kind="assertion", attempt_id="", by="agent",
              evidence=None):
    """Добавить утверждение (claim) с опциональными ссылками на evidence.
    Новый claim всегда unverified — статус меняет только verify_claim."""
    if not store.read_task(task_id):
        raise KeyError(task_id)
    text = str(text or "").strip()
    if not text:
        raise ValueError("текст утверждения обязателен")
    if len(text) > _MAX_TEXT:
        raise ValueError("текст длиннее %d символов" % _MAX_TEXT)
    if kind not in CLAIM_KINDS:
        raise ValueError("kind — одно из %s" % "|".join(CLAIM_KINDS))
    data = _read(task_id) or dict(schema_version=SCHEMA_VERSION,
                                  task_id=task_id, claims=[])
    claims = data["claims"]
    claim_id, evidence_id = _next_ids(claims)
    specs = [s for s in (evidence or []) if s is not None]
    records, links = [], []
    for i, spec in enumerate(specs):
        eid = evidence_id if len(specs) == 1 else "%s.%d" % (evidence_id, i + 1)
        records.append(_make_evidence(task_id, eid, spec, by))
        links.append(dict(evidence_id=eid,
                          relation=records[-1]["relation"],
                          added_by=str(by or "agent"),
                          added_at=store.now_iso()))
    claim = dict(
        claim_id=claim_id, task_id=task_id,
        attempt_id=str(attempt_id or "").strip()[:100],
        text=text, kind=kind, status="unverified",
        evidence=links, evidence_records=records,
        checked_at=None, verification=None,
        created_by=str(by or "agent"),
        created_at=store.now_iso(), updated_at=store.now_iso(),
    )
    data["claims"].append(claim)
    data["updated_at"] = store.now_iso()
    _write(task_id, data)
    store.append_log(task_id, "Claim %s добавлен (%s, by=%s, evidence: %d)"
                     % (claim_id, kind, by, len(records)))
    return claim


@_locked
def add_evidence(task_id, claim_id, spec, by="agent"):
    """Добавить подтверждение к существующему утверждению."""
    data = _read(task_id)
    if not data:
        raise KeyError("утверждение не найдено: %s" % claim_id)
    claim = next((c for c in data["claims"]
                  if c.get("claim_id") == claim_id), None)
    if claim is None:
        raise KeyError("утверждение не найдено: %s" % claim_id)
    _, evidence_id = _next_ids(data["claims"])
    rec = _make_evidence(task_id, evidence_id, spec, by)
    claim["evidence_records"] = (claim.get("evidence_records") or []) + [rec]
    claim["evidence"] = (claim.get("evidence") or []) + [dict(
        evidence_id=evidence_id, relation=rec["relation"],
        added_by=str(by or "agent"), added_at=store.now_iso())]
    claim["updated_at"] = store.now_iso()
    # новый источник требует новой проверки
    claim["status"] = "unverified"
    claim["checked_at"] = None
    claim["verification"] = None
    data["updated_at"] = store.now_iso()
    _write(task_id, data)
    store.append_log(task_id, "Evidence %s добавлен к claim %s (%s, by=%s)"
                     % (evidence_id, claim_id, rec["source_type"], by))
    return claim


# --- верификация -------------------------------------------------------------

@_locked
def verify_claim(task_id, claim_id, by="owner", method="deterministic",
                 note=""):
    """Перевалидация связки claim→evidence (идемпотентна: повторный вызов
    с теми же данными даёт тот же статус, не завышает его).

    Правила:
    - целостный contradict-источник → contradicted (перекрывает всё);
    - поддержка изменилась/исчезла после проверки или права потеряны
      (был supported) → stale;
    - поддержка целая и есть суждение (method=human|llm) → supported;
    - иначе → unverified (ссылка без прогона ничего не доказывает).
    Движок не считает llm-суждение детерминированным тестом: method
    сохраняется в claim.verification."""
    if method not in VERIFY_METHODS:
        raise ValueError("method — одно из %s" % "|".join(VERIFY_METHODS))
    data = _read(task_id)
    if not data:
        raise KeyError("утверждение не найдено: %s" % claim_id)
    claim = next((c for c in data["claims"]
                  if c.get("claim_id") == claim_id), None)
    if claim is None:
        raise KeyError("утверждение не найдено: %s" % claim_id)
    was_supported = claim.get("status") == "supported"
    facts, problems, contradicted, broken, judged = [], [], False, False, False
    for rec in claim.get("evidence_records") or []:
        art, integrity = _artifact_state(task_id, rec.get("artifact_id"))
        if art is None:
            broken = True
            problems.append("артефакт %s не найден" % rec.get("artifact_id"))
            continue
        if art.get("access") == "owner" and str(by or "") != "owner":
            # потеря прав: свидетель недоступен проверяющему
            broken = True
            problems.append("нет доступа к артефакту %s" % rec.get("artifact_id"))
            continue
        if integrity == "changed":
            broken = True
            problems.append("артефакт %s изменён после регистрации (sha256)"
                            % rec.get("artifact_id"))
            continue
        if integrity == "missing":
            broken = True
            problems.append("файл артефакта %s отсутствует" % rec.get("artifact_id"))
            continue
        facts.append(dict(evidence_id=rec.get("evidence_id"),
                          artifact_id=rec.get("artifact_id"),
                          integrity="intact", relation=rec.get("relation")))
        if rec.get("relation") == "contradicts":
            contradicted = True
        elif method in ("human", "llm"):
            judged = True
    if contradicted:
        status = "contradicted"
    elif broken and was_supported:
        status = "stale"
    elif broken:
        status = "unverified"
    elif judged:
        status = "supported"
    else:
        status = "unverified"
    claim["status"] = status
    claim["checked_at"] = store.now_iso()
    claim["updated_at"] = store.now_iso()
    claim["verification"] = dict(
        method=str(method), by=str(by or "owner"), at=store.now_iso(),
        llm=bool(method == "llm"),
        note=str(note or "")[:500],
        problems=problems[:10], facts=facts[:20])
    for rec in claim.get("evidence_records") or []:
        if status == "supported" and rec.get("relation") == "supports":
            rec["verified_at"] = claim["checked_at"]
    data["updated_at"] = store.now_iso()
    _write(task_id, data)
    store.append_log(task_id, "Claim %s verify (%s, by=%s): %s%s"
                     % (claim_id, method, by, status,
                        "; " + "; ".join(problems[:3]) if problems else ""))
    return claim


# --- карта доказательств -----------------------------------------------------

_FINDING_STATUS_MAP = dict(confirmed="supported", refuted="contradicted",
                           evidence_failed="stale", evidence_ok="unverified",
                           unverified="unverified")


def claims_map(task_id, include_owner=True):
    """Карта доказательств задачи: ручные claims + автоматически
    сгенерированные из находок структурированного результата. Отсутствие
    доказательств — явный пробел в gaps, не пустота. Актуальность
    пересчитывается на чтении (effective_status файлы не переписывает)."""
    from server import results as results_engine
    data = _read(task_id)
    manual = [_claim_view(task_id, c, include_owner)
              for c in (data or dict()).get("claims") or []]
    generated, gaps = [], []
    res = results_engine.read_result(task_id) or dict()
    for f in res.get("findings") or []:
        refs = list(f.get("evidence_refs") or [])
        st = _FINDING_STATUS_MAP.get(
            str(f.get("verification_status") or "unverified"), "unverified")
        if not refs:
            gaps.append(dict(claim_id="F:" + str(f.get("id") or ""),
                             text=str(f.get("title") or "")[:500],
                             reason="находка без evidence_refs — доказательства не приложены"))
            continue
        states = []
        for ref in dict.fromkeys(refs):
            art, integrity = _artifact_state(task_id, str(ref))
            if art is not None and art.get("access") == "owner" and not include_owner:
                states.append("restricted")
            else:
                states.append(integrity)
        if "missing" in states or "changed" in states:
            st = "stale" if st == "supported" else st
        generated.append(dict(
            claim_id="F:" + str(f.get("id") or ""), task_id=task_id,
            text=str(f.get("title") or ""), kind="finding",
            status=st, effective_status=st,
            evidence=[dict(evidence_id=str(r), artifact_id=str(r),
                           relation="supports") for r in refs],
            severity=str(f.get("severity") or "info"),
            source="finding", checked_at=None, verification=None))
    return dict(task_id=task_id, claims=manual + generated, gaps=gaps,
                updated_at=(data or dict()).get("updated_at"))


def _claim_view(task_id, claim, include_owner):
    """Представление claim с пересчитанной актуальностью: supported, у
    которого источник изменился/удалён/недоступен, показывается как stale
    (файл не переписывается — статус меняет только verify)."""
    view = dict(claim)
    records = view.pop("evidence_records", None) or []
    eff = []
    for rec in records:
        art, integrity = _artifact_state(task_id, rec.get("artifact_id"))
        if art is not None and art.get("access") == "owner" and not include_owner:
            eff.append("restricted")
        else:
            eff.append(integrity)
    if claim.get("status") == "supported" and (
            "changed" in eff or "missing" in eff or "restricted" in eff):
        view["effective_status"] = "stale"
        view["staleness"] = [rec.get("evidence_id") for rec, st in
                             zip(records, eff) if st != "intact"]
    else:
        view["effective_status"] = claim.get("status") or "unverified"
    by_id = dict((r.get("evidence_id"), r) for r in records)
    view["evidence"] = [
        dict(e,
             artifact_id=(by_id.get(e.get("evidence_id")) or dict()).get("artifact_id")
             or e.get("evidence_id"),
             source_type=(by_id.get(e.get("evidence_id")) or dict()).get("source_type", ""))
        for e in view.get("evidence") or []]
    return view


# --- превью evidence ---------------------------------------------------------

def find_evidence(evidence_id):
    """Найти evidence-запись по id: возвращает (task_id, claim, evidence)."""
    if not config.CLAIMS.exists():
        return None, None, None
    for p in sorted(config.CLAIMS.glob("*.json")):
        try:
            data = json.loads(p.read_text(encoding="utf-8"))
        except (OSError, ValueError):
            continue
        for c in (data or dict()).get("claims") or []:
            for rec in c.get("evidence_records") or []:
                if rec.get("evidence_id") == evidence_id:
                    return data.get("task_id") or p.stem, c, rec
    return None, None, None


def evidence_preview(evidence_id, viewer="owner"):
    """Компактное превью подтверждения: источник, hash, excerpt содержимого
    артефакта. Отказ без утечки: owner-only артефакт для не-владельца даёт
    PermissionError без содержимого."""
    task_id, claim, rec = find_evidence(evidence_id)
    if rec is None:
        raise KeyError("evidence не найден: %s" % evidence_id)
    art, integrity = _artifact_state(task_id, rec.get("artifact_id"))
    if art is None:
        raise KeyError("артефакт не найден: %s" % rec.get("artifact_id"))
    if art.get("access") == "owner" and str(viewer or "") != "owner":
        raise PermissionError("артефакт доступен только владельцу")
    excerpt, truncated = "", False
    p = art.get("path")
    try:
        if p and Path(p).is_file():
            text = Path(p).read_text(encoding="utf-8", errors="replace")
        elif art.get("text") is not None:
            text = str(art["text"])
        else:
            text = ""
    except OSError:
        text = ""
    if text:
        excerpt = text[:_PREVIEW_CHARS]
        truncated = len(text) > _PREVIEW_CHARS
    return dict(
        evidence_id=evidence_id,
        task_id=task_id,
        claim_id=(claim or dict()).get("claim_id"),
        source_type=rec.get("source_type"),
        relation=rec.get("relation"),
        artifact=dict(id=art.get("id"), name=art.get("name"),
                      type=art.get("type"), sha256=art.get("sha256"),
                      origin=art.get("origin"), access=art.get("access")),
        integrity=integrity,
        excerpt=excerpt, truncated=truncated,
    )
