"""Проактивный радар событий (промпт 03/30, задача T1502).

Rule- и event-driven механизм: собирает события из разрешённых источников,
дедуплицирует, коррелирует с задачами и маршрутизирует реакции. Параллельного
источника истины нет — хранилище радара живёт в state/radar/ (signals.json,
watermarks.json, metrics.json, detectors.json), задачи остаются в store.

Схема (schema_version "1"):
- EventSignal: signal_id, schema_version, source, source_event_id, event_type,
  category, subject_ref, severity, observed_at, detected_at, evidence_refs,
  confidence, permission_scope, dedupe_key, fingerprint, status, task_id,
  snooze_until, count, group_key, decisions (SignalDecision[]),
  created_at, updated_at, actor.
- SignalDecision: decision_id, signal_id, action, policy, task_id, actor,
  reason, at.
- DetectorConfig: source, scope, threshold, cooldown_s, enabled.

Детекторы (детерминированные, пороги из измеримого baseline, не LLM):
- overdue_wait — задача в waits_owner дольше порога (default 24 ч);
- task_status_change — статус наблюдаемой задачи изменился между прогонами
  detect (watermark статусов);
- metric_anomaly — точка метрики выше mean + 2*std накопленного окна.

Идемпотентность ingestion: (source, source_event_id); без стабильного ID —
fingerprint sha256(source|event_type|subject_ref|нормализованный текст).
Шторм однотипных событий группируется в одну карточку (group_key), dismiss
подавляет сигнал до изменения содержимого (fingerprint).

Маршрутизация severity — метка route в выдаче API: urgent → немедленное
WS-уведомление (фронт обрабатывает radar:signal, useRadarAttention),
needs_investigation → предложение задачи (create-task), informational →
метка route=digest для будущей дайджест-интеграции (пока не реализована).
Внешних отправок радар не делает — только владелец.
Backfill: после простоя источника события за пропущенное окно подаются
повторно (backfill()), дедуп делает прогон идемпотентным.
"""
from __future__ import annotations

import hashlib
import json
import math
import re
import threading
import uuid
from datetime import datetime, timezone

from server import config, store

SCHEMA_VERSION = "1"

SEVERITIES = ("informational", "needs_investigation", "urgent")
STATUSES = ("open", "snoozed", "dismissed", "resolved")
ROUTES = {"informational": "digest", "needs_investigation": "suggest_task",
          "urgent": "notify"}

DEFAULT_OVERDUE_H = 24.0
DEFAULT_COOLDOWN_S = 3600
GROUP_WINDOW_S = 600          # окно шторма: однотипные события → одна карточка
GROUP_MAX = 50                # максимум событий в одной групповой карточке
MAX_EVIDENCE = 5              # хранить не более N образцов evidence
STALE_AFTER_S = 6 * 3600      # источник старше — degraded в статусе детекторов
METRIC_WINDOW = 120           # окно точек метрики
METRIC_MIN_POINTS = 8         # минимум точек до оценки аномалии
METRIC_Z = 2.0                # порог: value > mean + z*std

_LOCK = threading.RLock()


def _check_id(value):
    if not re.fullmatch(r"[A-Za-z0-9_.\-]+", str(value or "")):
        raise ValueError("некорректный идентификатор: %r" % (value,))
    return str(value)


def _now_iso() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def _parse_iso(value) -> float:
    try:
        s = str(value or "").replace("Z", "+00:00")
        return datetime.fromisoformat(s).timestamp()
    except ValueError:
        return 0.0


# --- хранилище ---------------------------------------------------------------

def _path(name: str):
    config.RADAR.mkdir(parents=True, exist_ok=True)
    return config.RADAR / name


def _read_json(name: str, default):
    p = _path(name)
    if not p.exists():
        return default
    try:
        data = json.loads(p.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return default
    return data if data is not None else default


def _write_json(name: str, data) -> None:
    store.atomic_write_text(
        _path(name), json.dumps(data, ensure_ascii=False, indent=1) + "\n")


def _signals() -> list:
    data = _read_json("signals.json", {"schema_version": SCHEMA_VERSION, "items": []})
    if not isinstance(data, dict) or not isinstance(data.get("items"), list):
        return []
    return data["items"]


def _save_signals(items: list) -> None:
    _write_json("signals.json", {"schema_version": SCHEMA_VERSION, "items": items})


def _next_signal_id(items) -> str:
    n = 0
    for it in items:
        if str(it.get("signal_id") or "").startswith("S"):
            try:
                n = max(n, int(str(it["signal_id"])[1:]))
            except ValueError:
                pass
    return "S%04d" % (n + 1)


def _norm(text: str) -> str:
    return re.sub(r"\s+", " ", str(text or "").strip().lower())


def _fingerprint(source, event_type, subject_ref, evidence) -> str:
    h = hashlib.sha256()
    h.update(f"{source}|{event_type}|{subject_ref}|".encode())
    h.update(_norm(" ".join(str(e) for e in (evidence or []))).encode())
    return h.hexdigest()


# --- конфигурация детекторов -------------------------------------------------

def _default_detectors() -> list:
    return [
        {"source": "tasks", "scope": "waits_owner", "threshold": DEFAULT_OVERDUE_H,
         "cooldown_s": DEFAULT_COOLDOWN_S, "enabled": True},
        {"source": "tasks", "scope": "status_change", "threshold": 0,
         "cooldown_s": DEFAULT_COOLDOWN_S, "enabled": True},
        {"source": "metrics", "scope": "anomaly", "threshold": METRIC_Z,
         "cooldown_s": DEFAULT_COOLDOWN_S, "enabled": True},
    ]


def detectors() -> list:
    data = _read_json("detectors.json", None)
    if not isinstance(data, dict) or not isinstance(data.get("items"), list):
        return _default_detectors()
    return data["items"]


def _detector_for(source: str, scope: str = ""):
    for d in detectors():
        if d.get("source") == source and (not scope or d.get("scope") == scope):
            return d
    return None


def update_detector(source: str, scope: str, *, threshold=None, cooldown_s=None,
                    enabled=None) -> list:
    """Правка чувствительности/включённости детектора (владелец, UI)."""
    source = _check_id(source)
    with _LOCK:
        items = detectors()
        det = None
        for d in items:
            if d.get("source") == source and d.get("scope") == scope:
                det = d
        if det is None:
            det = {"source": source, "scope": scope, "threshold": 0,
                   "cooldown_s": DEFAULT_COOLDOWN_S, "enabled": True}
            items.append(det)
        if threshold is not None:
            det["threshold"] = max(0.0, float(threshold))
        if cooldown_s is not None:
            det["cooldown_s"] = max(0, int(cooldown_s))
        if enabled is not None:
            det["enabled"] = bool(enabled)
        _write_json("detectors.json", {"schema_version": SCHEMA_VERSION,
                                       "items": items})
        return items


# --- ingestion ---------------------------------------------------------------

def ingest(source: str, event_type: str, *, source_event_id: str = "",
           subject_ref: str = "", severity: str = "informational",
           evidence=None, observed_at: str = "", permission_scope: str = "read",
           confidence: float = 0.6, category: str = "", actor: str = "system",
           allow_external: bool = False) -> dict:
    """Идемпотентный прием события. Тот же (source, source_event_id) или
    fingerprint не создаёт вторую карточку. Шторм однотипных событий
    группируется. permission_scope="external" требует явного разрешения
    (allow_external) — внешние источники без гранта не обходят права."""
    source = str(source or "").strip()
    event_type = str(event_type or "").strip()
    if not source or not event_type:
        raise ValueError("нужны source и event_type")
    if severity not in SEVERITIES:
        raise ValueError("неизвестная важность: %r" % (severity,))
    if permission_scope not in ("read", "write", "external"):
        raise ValueError("неизвестный scope: %r" % (permission_scope,))
    if permission_scope == "external" and not allow_external:
        raise PermissionError(
            "внешний источник %r требует разрешения владельца" % (source,))
    evidence = [str(e) for e in (evidence or []) if str(e).strip()]
    fingerprint = _fingerprint(source, event_type, subject_ref, evidence)
    now = _now_iso()
    with _LOCK:
        items = _signals()
        # watermark источника
        wm = _read_json("watermarks.json", {})
        wm[source] = {"last_event_at": now, "last_seen_at": now}
        _write_json("watermarks.json", wm)
        # 1) точный дедуп по (source, source_event_id)
        if source_event_id:
            for it in items:
                if (it.get("source") == source
                        and it.get("source_event_id") == source_event_id):
                    return _bump(it, items, fingerprint, now, evidence)
        # 2) дедуп по fingerprint
        for it in items:
            if it.get("fingerprint") == fingerprint:
                return _bump(it, items, fingerprint, now, evidence)
        # 3) группировка шторма: свежая открытая карточка той же группы
        group_key = f"{source}|{event_type}|{subject_ref}"
        now_ts = _parse_iso(now)
        for it in items:
            if (it.get("group_key") == group_key and it.get("status") == "open"
                    and now_ts - _parse_iso(it.get("created_at")) <= GROUP_WINDOW_S):
                # dismissed-карточка сюда не попадает: dismissed_fingerprint
                # выставляется только вместе со status="dismissed" (R003б)
                if int(it.get("count") or 1) < GROUP_MAX:
                    it["count"] = int(it.get("count") or 1) + 1
                    ev = it.setdefault("evidence_refs", [])
                    for e in evidence[:MAX_EVIDENCE]:
                        if e not in ev:
                            ev.append(e)
                    it["updated_at"] = now
                    _save_signals(items)
                    return it
        sig = {
            "schema_version": SCHEMA_VERSION,
            "signal_id": _next_signal_id(items),
            "source": source,
            "source_event_id": str(source_event_id),
            "event_type": event_type,
            "category": str(category),
            "subject_ref": str(subject_ref),
            "severity": severity,
            "observed_at": str(observed_at or now),
            "detected_at": now,
            "evidence_refs": evidence[:MAX_EVIDENCE],
            "confidence": max(0.0, min(1.0, float(confidence))),
            "permission_scope": permission_scope,
            "dedupe_key": f"{source}:{source_event_id or fingerprint[:12]}",
            "fingerprint": fingerprint,
            "group_key": group_key,
            "status": "open",
            "task_id": "",
            "snooze_until": "",
            "dismissed_fingerprint": "",
            "count": 1,
            "decisions": [],
            "created_at": now,
            "updated_at": now,
            "actor": actor,
        }
        items.append(sig)
        _save_signals(items)
        return sig


def _bump(sig: dict, items: list, fingerprint: str, now: str,
          evidence: list) -> dict:
    """Повторное событие существующего сигнала: у открытой карточки count++,
    образцы evidence — без дублирования карточки. Dismissed-сигнал не
    возрождается, пока контент (fingerprint) не изменится; счётчик закрытых
    (resolved/dismissed) не растёт — он про незакрытые повторы
    (ревью T1932 R003в)."""
    with _LOCK:
        if sig.get("status") == "open":
            sig["count"] = int(sig.get("count") or 1) + 1
        ev = sig.setdefault("evidence_refs", [])
        for e in evidence[:MAX_EVIDENCE]:
            if e not in ev:
                ev.append(e)
        sig["updated_at"] = now
        _save_signals(items)
        return sig


# --- backfill пропущенного окна (п.4 постановки) ------------------------------

def backfill(source: str, events: list, *, actor: str = "system",
             allow_external: bool = False) -> dict:
    """Повторный приём пропущенного окна: после простоя источника события
    за окно подаются повторно. Прогон идемпотентен — дедуп по
    (source, source_event_id) и fingerprint. Все события валидируются ДО
    приёма: битая партия не принимается частично. Возвращает счётчики."""
    source = str(source or "").strip()
    if not source:
        raise ValueError("нужен source")
    if not isinstance(events, list) or not events:
        raise ValueError("нужен непустой список events")
    for ev in events:
        if not isinstance(ev, dict):
            raise ValueError("событие backfill должно быть объектом")
        if not str(ev.get("event_type") or "").strip():
            raise ValueError("у события backfill нет event_type")
        if str(ev.get("severity") or "informational") not in SEVERITIES:
            raise ValueError("неизвестная важность: %r" % (ev.get("severity"),))
        if (str(ev.get("permission_scope") or "read") == "external"
                and not allow_external):
            raise PermissionError(
                "внешний источник %r требует разрешения владельца" % (source,))
    before = {it.get("signal_id") for it in _signals()}
    for ev in events:
        ingest(source, str(ev.get("event_type")),
               source_event_id=str(ev.get("source_event_id") or ""),
               subject_ref=str(ev.get("subject_ref") or ""),
               severity=str(ev.get("severity") or "informational"),
               evidence=ev.get("evidence"),
               observed_at=str(ev.get("observed_at") or ""),
               permission_scope=str(ev.get("permission_scope") or "read"),
               confidence=float(ev.get("confidence") or 0.6),
               category=str(ev.get("category") or ""),
               actor=actor, allow_external=allow_external)
    after = {it.get("signal_id") for it in _signals()}
    new_cards = sorted(after - before)
    return dict(source=source, processed=len(events), new_cards=new_cards,
                merged=len(events) - len(new_cards))


# --- метрики и аномалии ------------------------------------------------------

def _metric_key(source: str, name: str) -> str:
    return f"{_check_id(source)}:{_check_id(name)}"


def record_metric(source: str, name: str, value: float, ts: str = "") -> dict:
    """Точка метрики + детектор аномалии против накопленного baseline."""
    value = float(value)
    key = _metric_key(source, name)
    now = ts or _now_iso()
    with _LOCK:
        data = _read_json("metrics.json", {})
        points = data.setdefault(key, [])
        history = [(p[0], float(p[1])) for p in points[-METRIC_WINDOW:]]
        points.append([now, value])
        del points[:-METRIC_WINDOW]
        _write_json("metrics.json", data)
        result = {"metric": key, "value": value, "anomaly": False}
        if len(history) >= METRIC_MIN_POINTS:
            vals = [v for _, v in history]
            mean = sum(vals) / len(vals)
            var = sum((v - mean) ** 2 for v in vals) / len(vals)
            std = math.sqrt(var)
            det = _detector_for("metrics", "anomaly") or {}
            z = float(det.get("threshold") or METRIC_Z)
            if std > 0 and value > mean + z * std:
                result["anomaly"] = True
                result["baseline_mean"] = round(mean, 4)
                result["baseline_std"] = round(std, 4)
                sig = ingest(
                    "metrics", "metric_anomaly", subject_ref=key,
                    severity="needs_investigation", category="anomaly",
                    evidence=[f"{name}={value} при baseline mean={mean:.2f} "
                              f"std={std:.2f} (окно {len(vals)} точек)"],
                    actor="detector")
                result["signal"] = sig["signal_id"]
        return result


# --- детекторы ---------------------------------------------------------------

def run_detectors(by: str = "system") -> dict:
    """Прогон детекторов (идемпотентный). overdue_wait: waits_owner дольше
    порога. status_change: статус наблюдаемой задачи изменился с прошлого
    прогона (watermark статусов). Исчезнувшее условие закрывает сигнал."""
    created = []
    with _LOCK:
        now = _now_iso()
        now_ts = _parse_iso(now)
        # --- overdue_wait: возраст ожидания считаем от первого прогона,
        # когда задача была замечена в waits_owner (waits_since.json);
        # поле updated задачи течёт от любой правки и для этого не годится.
        det = _detector_for("tasks", "waits_owner") or {}
        waits_path = "waits_since.json"
        waits = _read_json(waits_path, {})
        waits_changed = False
        if det.get("enabled", True):
            threshold_h = float(det.get("threshold") or DEFAULT_OVERDUE_H)
            for t in store.list_tasks():
                tid = t["id"]
                if t.get("status") != "waits_owner":
                    if tid in waits:
                        waits.pop(tid, None)
                        waits_changed = True
                    _auto_resolve("tasks", "overdue_wait", tid)
                    continue
                if tid not in waits:
                    waits[tid] = now
                    waits_changed = True
                age_h = (now_ts - _parse_iso(waits[tid])) / 3600.0
                if age_h >= threshold_h:
                    sig = ingest(
                        "tasks", "overdue_wait", subject_ref=tid,
                        severity="needs_investigation", category="overdue",
                        source_event_id=f"overdue:{tid}",
                        evidence=[f"Задача {tid} ждёт владельца {age_h:.1f} ч "
                                  f"(порог {threshold_h:g} ч)"],
                        actor=by)
                    created.append(sig["signal_id"])
        _write_json(waits_path, waits) if waits_changed else None
        # --- status_change
        cache_path = "status_cache.json"
        cache = _read_json(cache_path, {})
        new_cache = {}
        for t in store.list_tasks():
            tid = t["id"]
            st = t.get("status") or ""
            new_cache[tid] = st
            if tid in cache and cache[tid] != st:
                d = _detector_for("tasks", "status_change") or {}
                if d.get("enabled", True):
                    sig = ingest(
                        "tasks", "status_change", subject_ref=tid,
                        severity="informational", category="status",
                        source_event_id=f"status:{tid}:{st}",
                        evidence=[f"Статус {tid}: {cache[tid]} → {st}"],
                        actor=by)
                    created.append(sig["signal_id"])
        _write_json(cache_path, new_cache)
        # --- метрики: аномалии ловятся на record_metric; здесь только stale
        return {"created": created, "ran_at": now}


def _auto_resolve(source: str, event_type: str, subject_ref: str) -> None:
    with _LOCK:
        items = _signals()
        changed = False
        for it in items:
            if (it.get("source") == source and it.get("event_type") == event_type
                    and it.get("subject_ref") == subject_ref
                    and it.get("status") == "open"):
                it["status"] = "resolved"
                it["decisions"].append({
                    "decision_id": uuid.uuid4().hex[:12],
                    "signal_id": it["signal_id"], "action": "auto_resolve",
                    "policy": "condition_cleared", "task_id": "", "actor": "detector",
                    "reason": "условие детектора исчезло", "at": _now_iso()})
                it["updated_at"] = _now_iso()
                changed = True
        if changed:
            _save_signals(items)


# --- действия над сигналами --------------------------------------------------

def _decision(sig: dict, action: str, by: str, reason: str = "",
              task_id: str = "", policy: str = "owner_action") -> None:
    sig.setdefault("decisions", []).append({
        "decision_id": uuid.uuid4().hex[:12], "signal_id": sig["signal_id"],
        "action": action, "policy": policy, "task_id": task_id,
        "actor": by, "reason": reason, "at": _now_iso()})
    sig["updated_at"] = _now_iso()


def _find(items, signal_id: str) -> dict:
    for it in items:
        if it.get("signal_id") == signal_id:
            return it
    raise KeyError(signal_id)


def dismiss(signal_id: str, by: str = "owner", reason: str = "") -> dict:
    """Ложная тревога: сигнал скрыт, повтор того же контента (fingerprint)
    не создаёт новую карточку, пока содержимое не изменится."""
    with _LOCK:
        items = _signals()
        sig = _find(items, signal_id)
        sig["status"] = "dismissed"
        sig["dismissed_fingerprint"] = sig.get("fingerprint") or ""
        _decision(sig, "dismiss", by, reason)
        _save_signals(items)
        return sig


def snooze(signal_id: str, minutes: int, by: str = "owner",
           reason: str = "") -> dict:
    if minutes <= 0:
        raise ValueError("minutes должен быть положительным")
    with _LOCK:
        items = _signals()
        sig = _find(items, signal_id)
        until_ts = _parse_iso(_now_iso()) + minutes * 60
        sig["status"] = "snoozed"
        sig["snooze_until"] = datetime.fromtimestamp(
            until_ts, tz=timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
        _decision(sig, "snooze", by, reason)
        _save_signals(items)
        return sig


def create_task_from_signal(signal_id: str, by: str = "owner",
                            task_text: str = "") -> dict:
    """Предложение сигнала → задача. Одно и то же событие не создаёт
    бесконечно новые задачи: повторный вызов по сигналу с задачей — 409."""
    with _LOCK:
        items = _signals()
        sig = _find(items, signal_id)
        if sig.get("task_id") or any(
                d.get("action") == "create_task" for d in sig.get("decisions", [])):
            raise FileExistsError(sig.get("task_id") or "задача уже создана")
        text = (task_text or "").strip()
        if not text:
            text = f"[Радар] {sig['event_type']}: {sig['subject_ref'] or sig['source']}"
        task = store.create_task(text=text, source="radar",
                                 tags=["radar"])
        sig["task_id"] = task["id"]
        sig["status"] = "resolved"
        _decision(sig, "create_task", by,
                  reason="предложение принято", task_id=task["id"])
        _save_signals(items)
        return {"signal": sig, "task": task}


def correlate_reply(task_id: str, text: str, source: str = "chatzone",
                    by: str = "owner") -> dict:
    """Ответ из рабочего чата: связать с задачей в waits_owner, обновить
    дело (лог задачи) и закрыть связанный сигнал ожидания."""
    task = store.read_task(task_id)
    if not task:
        raise KeyError(task_id)
    ev = ingest(source, "reply", subject_ref=task_id, severity="informational",
                evidence=[str(text or "").strip()[:500]], actor=by)
    if task.get("status") != "waits_owner":
        return {"signal": ev["signal_id"], "task_updated": False}
    store.append_log(task_id, f"[Радар] ответ ({source}): {str(text)[:200]}")
    with _LOCK:
        items = _signals()
        for it in items:
            if (it.get("subject_ref") == task_id
                    and it.get("event_type") == "overdue_wait"
                    and it.get("status") == "open"):
                it["status"] = "resolved"
                _decision(it, "correlate", by,
                          reason=f"ответ в {source} связан с WaitingFor",
                          task_id=task_id)
        _save_signals(items)
        return {"signal": ev["signal_id"], "task_updated": True}


# --- чтение и статусы --------------------------------------------------------

def _waken(sig: dict) -> None:
    """Истёкший snooze возвращает сигнал в open при чтении."""
    if sig.get("status") == "snoozed" and sig.get("snooze_until"):
        if _parse_iso(sig["snooze_until"]) <= _parse_iso(_now_iso()):
            sig["status"] = "open"
            sig["snooze_until"] = ""


def list_signals(status: str = "", severity: str = "", source: str = "",
                 include_hidden: bool = False, limit: int = 100,
                 offset: int = 0, include_dismissed: bool = False) -> dict:
    """include_hidden — показать также скрытые: dismissed и активный snooze.
    Устаревший include_dismissed читается для совместимости (ревью T1932
    R003а: прежнее имя уже было шире своего смысла)."""
    if include_dismissed and not include_hidden:
        include_hidden = True
    with _LOCK:
        items = _signals()
        changed = False
        for it in items:
            before = it.get("status")
            _waken(it)
            if it.get("status") != before:
                changed = True
        if changed:
            _save_signals(items)
        out = []
        for it in items:
            if not include_hidden and status != "dismissed" \
                    and it.get("status") == "dismissed":
                continue
            # snoozed скрыт из общего списка, пока не истёк snooze_until
            if not include_hidden and status != "snoozed" \
                    and it.get("status") == "snoozed":
                continue
            if status and it.get("status") != status:
                continue
            if severity and it.get("severity") != severity:
                continue
            if source and it.get("source") != source:
                continue
            out.append(dict(it, route=ROUTES.get(it.get("severity", ""), "digest")))
        out.sort(key=lambda x: x.get("detected_at") or "", reverse=True)
        total = len(out)
        return {"schema_version": SCHEMA_VERSION, "total": total,
                "items": out[offset:offset + limit]}


def source_health() -> list:
    """Состояние источников: свежесть watermark. Истёкший источник —
    видимый degraded, а не «всё в порядке»."""
    wm = _read_json("watermarks.json", {})
    now_ts = _parse_iso(_now_iso())
    out = []
    for src, w in sorted(wm.items()):
        last = _parse_iso(w.get("last_event_at"))
        age_s = now_ts - last if last else None
        out.append({"source": src, "last_event_at": w.get("last_event_at"),
                    "age_s": age_s,
                    "degraded": age_s is None or age_s > STALE_AFTER_S})
    return out


def detectors_status() -> dict:
    return {"schema_version": SCHEMA_VERSION, "detectors": detectors(),
            "sources": source_health(), "checked_at": _now_iso()}
