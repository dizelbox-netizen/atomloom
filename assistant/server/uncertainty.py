"""Детектор неопределённости (промпт 18/30, задача T1495).

Фиксирует критические пробелы информации и противоречия ДО уверенного
ответа и выбирает действие: уточнение, целевая проверка или честное
оговорённое ограничение. Хранилище — state/uncertainty/<task_id>.json.

Опирается на существующие подсистемы (параллельного источника истины
нет): карта доказательств (evidence_map: статусы claims contradicted/
stale/unverified, gaps), структурированный результат (results: findings
без evidence_refs, limitations) и контрольные точки (checkpoints:
непроверенные действия). Детерминированный detect дёшев и идемпотентен:
сигнал→элемент сопоставляется по source_key, исчезнувший сигнал
автоматически закрывается.

Таксономия (UNCERTAINTY_TYPES):
- missing_source      — утверждение без источника;
- stale_source        — источник изменился/удалён/недоступен после проверки;
- conflict            — два противоречащих источника;
- ambiguous_intent    — неоднозначный запрос, ждёт решения владельца;
- weak_evidence       — источник есть, но ничего не доказывает (нет суждения);
- uncertain_tool_outcome — исход внешнего действия/инструмента не подтверждён.

Risk-policy по impact: low → disclose (оговорка в ответе), medium → verify
(целевая проверка), high → block (автоматическое действие блокируется до
фактов или решения владельца). Технический сбой инструмента — это
uncertain_tool_outcome, а НЕ отсутствие проблемы: исход inconclusive.
"""
from __future__ import annotations

import json
import re
import threading
from functools import wraps
from pathlib import Path

from server import config, store

SCHEMA_VERSION = "1.0"

UNCERTAINTY_TYPES = ("missing_source", "stale_source", "conflict",
                     "ambiguous_intent", "weak_evidence",
                     "uncertain_tool_outcome")
IMPACTS = ("low", "medium", "high")
# риск-политика: какое действие выбирает детектор при каждом impact
POLICY = {"low": "disclose", "medium": "verify", "high": "block"}
OUTCOMES = ("resolved", "inconclusive", "waived")

_MAX_TEXT = 4000

_UNCERTAINTY_LOCK = threading.RLock()

# impact по умолчанию для детерминированных сигналов
_SIGNAL_IMPACT = dict(conflict="high", stale_source="medium",
                      missing_source="medium", weak_evidence="low",
                      ambiguous_intent="high",
                      uncertain_tool_outcome="medium")


def _locked(func):
    @wraps(func)
    def wrapped(*args, **kwargs):
        with _UNCERTAINTY_LOCK:
            return func(*args, **kwargs)
    return wrapped


def _check_id(value):
    if not re.fullmatch(r"[A-Za-z0-9_.\-]+", str(value or "")):
        raise ValueError("некорректный идентификатор: %r" % (value,))
    return str(value)


# --- хранилище ---------------------------------------------------------------

def _path(task_id):
    config.UNCERTAINTY.mkdir(parents=True, exist_ok=True)
    return config.UNCERTAINTY / (_check_id(task_id) + ".json")


def _read(task_id):
    p = _path(task_id)
    if not p.exists():
        return None
    try:
        data = json.loads(p.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return None
    return data if isinstance(data, dict) and isinstance(data.get("items"), list) else None


def _write(task_id, data):
    store.atomic_write_text(
        _path(task_id),
        json.dumps(data, ensure_ascii=False, indent=1) + "\n")


def _next_id(items):
    n = 0
    for it in items:
        if str(it.get("uncertainty_id") or "").startswith("U"):
            try:
                n = max(n, int(str(it["uncertainty_id"])[1:]))
            except ValueError:
                pass
    return "U%03d" % (n + 1)


# --- создание / изменение ----------------------------------------------------

def add_uncertainty(task_id, statement, utype="weak_evidence", impact="medium",
                    claim_ref="", evidence_refs=None, verification_action="",
                    source="manual", source_key="", by="agent",
                    attempt_id=""):
    """Добавить элемент неопределённости. Новый элемент всегда unresolved;
    закрывает его только resolve_uncertainty (или детектор по исчезнувшему
    сигналу для source=detector)."""
    if not store.read_task(task_id):
        raise KeyError(task_id)
    statement = str(statement or "").strip()
    if not statement:
        raise ValueError("формулировка утверждения обязательна")
    if len(statement) > _MAX_TEXT:
        raise ValueError("формулировка длиннее %d символов" % _MAX_TEXT)
    if utype not in UNCERTAINTY_TYPES:
        raise ValueError("type — одно из %s" % "|".join(UNCERTAINTY_TYPES))
    if impact not in IMPACTS:
        raise ValueError("impact — одно из %s" % "|".join(IMPACTS))
    refs = [str(r) for r in (evidence_refs or []) if str(r).strip()][:20]
    return _add(task_id, dict(
        statement=statement, type=utype, impact=impact,
        claim_ref=str(claim_ref or "")[:100],
        evidence_refs=refs,
        verification_action=str(verification_action or "")[:1000],
        source=str(source or "manual"), source_key=str(source_key or ""),
        created_by=str(by or "agent"),
        attempt_id=str(attempt_id or "")[:100]))


@_locked
def _add(task_id, fields):
    data = _read(task_id) or dict(schema_version=SCHEMA_VERSION,
                                  task_id=task_id, items=[])
    items = data["items"]
    if fields.get("source_key"):
        # идемпотентность детектора: тот же сигнал не плодит дублей
        for it in items:
            if (it.get("source_key") == fields["source_key"]
                    and it.get("unresolved")):
                it["updated_at"] = store.now_iso()
                return it
    item = dict(
        uncertainty_id=_next_id(items), task_id=task_id,
        statement=str(fields["statement"])[:_MAX_TEXT],
        type=fields["type"], impact=fields["impact"],
        policy=POLICY[fields["impact"]],
        claim_ref=fields.get("claim_ref") or "",
        evidence_refs=fields.get("evidence_refs") or [],
        verification_action=fields.get("verification_action") or "",
        unresolved=True, resolution=None,
        source=fields.get("source") or "manual",
        source_key=fields.get("source_key") or "",
        attempt_id=fields.get("attempt_id") or "",
        created_by=fields.get("created_by") or "agent",
        created_at=store.now_iso(), updated_at=store.now_iso(),
    )
    items.append(item)
    data["updated_at"] = store.now_iso()
    _write(task_id, data)
    store.append_log(task_id, "Uncertainty %s (%s, impact=%s, by=%s)"
                     % (item["uncertainty_id"], item["type"],
                        item["impact"], item["created_by"]))
    return item


@_locked
def resolve_uncertainty(task_id, uncertainty_id, outcome="resolved",
                        note="", by="owner"):
    """Закрыть элемент: resolved | inconclusive | waived. Идемпотентно
    (повторный вызов с тем же исходом не меняет запись, только updatedAt).
    inconclusive — проверка не дала основания: не выдумываем, честно
    фиксируем, что подтвердить не удалось."""
    if outcome not in OUTCOMES:
        raise ValueError("outcome — одно из %s" % "|".join(OUTCOMES))
    data = _read(task_id)
    if not data:
        raise KeyError("элемент не найден: %s" % uncertainty_id)
    item = next((i for i in data["items"]
                 if i.get("uncertainty_id") == uncertainty_id), None)
    if item is None:
        raise KeyError("элемент не найден: %s" % uncertainty_id)
    item["unresolved"] = False
    item["resolution"] = dict(
        outcome=outcome, note=str(note or "")[:1000],
        by=str(by or "owner"), at=store.now_iso())
    item["updated_at"] = store.now_iso()
    data["updated_at"] = store.now_iso()
    _write(task_id, data)
    store.append_log(task_id, "Uncertainty %s resolve (%s, by=%s)"
                     % (uncertainty_id, outcome, by))
    return item


# --- детектор: дешёвый валидатор из существующих данных ----------------------

def _signal_from_claims(task_id, include_owner=True):
    """Сигналы из карты доказательств: conflict / stale_source /
    weak_evidence / missing_source (+ gaps находок без evidence_refs).
    Claims с contradict-источником и статусом unverified сначала проходят
    дешёвую детерминированную проверку verify_claim — противоречие должно
    фиксироваться валидатором, а не ждать ручного прогона."""
    from server import evidence_map
    data = evidence_map._read(task_id)
    for c in (data or dict()).get("claims") or []:
        if (c.get("status") == "unverified"
                and any(rec.get("relation") == "contradicts"
                        for rec in c.get("evidence_records") or [])):
            try:
                evidence_map.verify_claim(task_id, c["claim_id"],
                                          by="detector",
                                          method="deterministic",
                                          note="detect: проверка противоречия")
            except (KeyError, ValueError):
                pass
    signals = []
    try:
        cmap = evidence_map.claims_map(task_id, include_owner=include_owner)
    except Exception:
        return signals
    for c in cmap.get("claims") or []:
        st = str(c.get("effective_status") or c.get("status") or "unverified")
        cid = str(c.get("claim_id") or "")
        key = "claim:" + cid
        if st == "contradicted":
            signals.append(dict(
                type="conflict", impact="high", source_key=key,
                claim_ref=cid, evidence_refs=[], statement=str(c.get("text") or "")[:500],
                verification_action="сверить источники по факту и выбрать первоисточник"))
        elif st == "stale":
            signals.append(dict(
                type="stale_source", impact="medium", source_key=key,
                claim_ref=cid, evidence_refs=[],
                statement=str(c.get("text") or "")[:500],
                verification_action="перепроверить актуальный источник и перерегистрировать evidence"))
        elif st == "unverified" and c.get("evidence"):
            signals.append(dict(
                type="weak_evidence", impact="low", source_key=key,
                claim_ref=cid, evidence_refs=[],
                statement=str(c.get("text") or "")[:500],
                verification_action="прогнать проверку с суждением (human/llm) по claim"))
        elif st == "unverified" and not c.get("evidence"):
            signals.append(dict(
                type="missing_source", impact="medium", source_key=key,
                claim_ref=cid, evidence_refs=[],
                statement=str(c.get("text") or "")[:500],
                verification_action="найти источник или пометить утверждение как unverified"))
    for g in cmap.get("gaps") or []:
        signals.append(dict(
            type="missing_source", impact="medium",
            source_key="gap:" + str(g.get("claim_id") or ""),
            claim_ref=str(g.get("claim_id") or ""),
            evidence_refs=[],
            statement=str(g.get("text") or "")[:500],
            verification_action="приложить evidence_refs к находке результата"))
    return signals


def _signal_from_result(task_id):
    """Сигналы из структурированного результата: findings без evidence_refs
    и явные limitations («что не удалось подтвердить»)."""
    from server import results as results_engine
    signals = []
    try:
        res = results_engine.read_result(task_id) or dict()
    except Exception:
        return signals
    for f in res.get("findings") or []:
        if not (f.get("evidence_refs") or []):
            signals.append(dict(
                type="missing_source", impact="medium",
                source_key="finding:" + str(f.get("id") or ""),
                claim_ref="", evidence_refs=[],
                statement=str(f.get("title") or "")[:500],
                verification_action="зарегистрировать артефакт-подтверждение находки"))
    for i, lim in enumerate(res.get("limitations") or []):
        text = str(lim or "").strip()
        if not text:
            continue
        signals.append(dict(
            type="weak_evidence", impact="low",
            source_key="limitation:%d" % i, claim_ref="", evidence_refs=[],
            statement=text[:500],
            verification_action="",
            ))
    return signals


def _signal_from_checkpoints(task_id):
    """Сигналы из контрольных точек: применённые/неопределённые действия без
    подтверждённого постусловия — uncertain_tool_outcome. Сбой инструмента
    не приравнивается к отсутствию проблемы."""
    from server import checkpoints
    signals = []
    try:
        rows = checkpoints.list_records(task_id) or []
    except Exception:
        return signals
    for r in rows:
        if r.get("verified") is True:
            continue
        outcome = str(r.get("outcome") or "")
        if outcome == "not_applied":
            continue
        signals.append(dict(
            type="uncertain_tool_outcome", impact="medium",
            source_key="checkpoint:" + str(r.get("action") or "") + ":"
            + str(r.get("at") or ""),
            claim_ref="", evidence_refs=[],
            statement="действие %r без подтверждённого постусловия (outcome=%s)"
            % (r.get("action") or "?", outcome or "unknown"),
            verification_action="сверить фактическое состояние внешней системы"))
    return signals


def signals_empty():
    return []


def _signal_from_ambiguity(task_id):
    """Неоднозначный запрос: у задачи открыт уточняющий вопрос владельцу —
    ответ уверенными действиями до уточнения недопустим."""
    t = store.read_task(task_id) or dict()
    if not (t.get("pending_clarify") or t.get("waits_owner")):
        return []
    return [dict(
        type="ambiguous_intent", impact="high",
        source_key="clarify:pending", claim_ref="", evidence_refs=[],
        statement="запрос неоднозначен: ждёт уточнения владельца",
        verification_action="получить ответ владельца, не действовать по домыслам")]


@_locked
def detect(task_id, by="agent", include_owner=True):
    """Дешёвый детерминированный валидатор: собирает сигналы из claims,
    результата и контрольных точек, создаёт/обновляет элементы. Идемпотентен:
    существующий нерешённый элемент с тем же source_key не дублируется;
    исчезнувший сигнал детектора автоматически закрывается (resolved).
    Ручные элементы детектор не трогает."""
    if not store.read_task(task_id):
        raise KeyError(task_id)
    signals = (_signal_from_claims(task_id, include_owner=include_owner)
               + _signal_from_result(task_id)
               + _signal_from_checkpoints(task_id)
               + _signal_from_ambiguity(task_id))
    data = _read(task_id) or dict(schema_version=SCHEMA_VERSION,
                                  task_id=task_id, items=[])
    items = data["items"]
    live_keys = set()
    changed = False
    for sig in signals:
        key = sig["source_key"]
        live_keys.add(key)
        if any(i.get("source_key") == key and i.get("unresolved")
               for i in items):
            continue
        if any(i.get("source_key") == key and not i.get("unresolved")
               and (i.get("resolution") or {}).get("outcome")
               in ("resolved", "waived")
               and (i.get("resolution") or {}).get("by") != "detector"
               for i in items):
            # решение владельца/агента по этому сигналу уже принято:
            # не пересоздаём элемент при каждом detect — иначе задача
            # превращается в бесконечные запросы (п.10 промпта 18/30).
            # Авто-закрытие детектора (by=detector) при возврате сигнала
            # пересоздаётся.
            continue
        items.append(dict(
            uncertainty_id=_next_id(items), task_id=task_id,
            statement=str(sig["statement"])[:_MAX_TEXT],
            type=sig["type"],
            impact=sig.get("impact") or _SIGNAL_IMPACT.get(sig["type"], "medium"),
            policy=POLICY[sig.get("impact") or _SIGNAL_IMPACT.get(sig["type"], "medium")],
            claim_ref=sig.get("claim_ref") or "",
            evidence_refs=sig.get("evidence_refs") or [],
            verification_action=sig.get("verification_action") or "",
            unresolved=True, resolution=None,
            source="detector", source_key=key,
            attempt_id="",
            created_by=str(by or "agent"),
            created_at=store.now_iso(), updated_at=store.now_iso()))
        changed = True
        store.append_log(task_id, "Uncertainty %s (%s, impact=%s, by=%s)"
                         % (items[-1]["uncertainty_id"], items[-1]["type"],
                            items[-1]["impact"], by))
    # сигналы исчезли — нерешённые детекторные элементы закрываются
    for it in items:
        if (it.get("source") == "detector" and it.get("unresolved")
                and it.get("source_key") not in live_keys):
            it["unresolved"] = False
            it["resolution"] = dict(
                outcome="resolved", by="detector",
                note="сигнал больше не наблюдается", at=store.now_iso())
            it["updated_at"] = store.now_iso()
            changed = True
    if changed:
        data["updated_at"] = store.now_iso()
        _write(task_id, data)
    return list_uncertainties(task_id)


# --- чтение / сводка ---------------------------------------------------------

def list_uncertainties(task_id, unresolved=None):
    data = _read(task_id) or dict(schema_version=SCHEMA_VERSION,
                                  task_id=task_id, items=[])
    items = data.get("items") or []
    if unresolved is True:
        items = [i for i in items if i.get("unresolved")]
    elif unresolved is False:
        items = [i for i in items if not i.get("unresolved")]
    return dict(schema_version=data.get("schema_version") or SCHEMA_VERSION,
                task_id=task_id, items=items,
                summary=summary(task_id),
                updated_at=data.get("updated_at"))


def summary(task_id):
    """Компактная сводка для UI и outcome: счётчики по типам и влиянию,
    нерешённые элементы и risk-policy verdict: allow_auto=False, если есть
    нерешённый high-impact элемент (автоматическое действие блокируется
    до фактов или решения владельца)."""
    items = (_read(task_id) or dict(items=[])).get("items") or []
    open_items = [i for i in items if i.get("unresolved")]
    by_type = {}
    by_impact = {}
    for it in open_items:
        by_type[it["type"]] = by_type.get(it["type"], 0) + 1
        by_impact[it["impact"]] = by_impact.get(it["impact"], 0) + 1
    blocking = [i["uncertainty_id"] for i in open_items if i["impact"] == "high"]
    return dict(
        total=len(items), unresolved=len(open_items),
        resolved=len(items) - len(open_items),
        by_type=by_type, by_impact=by_impact,
        blocking=blocking,
        allow_auto=not blocking,
        policy_action=("block" if blocking
                       else ("verify" if by_impact.get("medium")
                             else "disclose")))
