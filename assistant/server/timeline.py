"""Машина времени выполнения (промпт 16/30, задача T1498, волна P0).

Воспроизводимая история выполнения задачи: append-only timeline из уже
существующих источников (история переходов, events.outbox, контрольные
точки, реестр результатов, прогоны движка) без параллельного источника
истины. События нормализуются в ExecutionEvent, дедуплицируются по
event_id (повторное чтение/replay не создаёт дублей), отдаются по курсору
(длинные цепочки не грузятся в браузер целиком). Пропуски журнала видны
как маркеры GAP — отсутствующие события не выдумываются. Секреты
(token/secret/password/key) из payload вырезаются.
"""
from __future__ import annotations

import hashlib
import json
import re
from datetime import datetime, timezone
from pathlib import Path

from server import config, store

SCHEMA_VERSION = "1.0"

DEFAULT_LIMIT = 50
MAX_LIMIT = 200

TERMINAL_STATUSES = ("done", "blocked", "waits_owner", "dropped", "archived", "open")

_SECRET_KEY_RE = re.compile(r"token|secret|password|apikey|api_key|authorization|cookie",
                            re.IGNORECASE)


def _sanitize(value, depth: int = 0):
    """Рекурсивно убрать значения секретных ключей и обрезать длинные строки."""
    if depth > 6:
        return "…"
    if isinstance(value, dict):
        return {k: ("***" if _SECRET_KEY_RE.search(str(k)) else _sanitize(v, depth + 1))
                for k, v in value.items()}
    if isinstance(value, list):
        return [_sanitize(v, depth + 1) for v in value[:50]]
    if isinstance(value, str):
        return value[:500]
    return value


def _payload_hash(payload) -> str:
    return hashlib.sha256(json.dumps(payload, sort_keys=True, ensure_ascii=False,
                                     default=str).encode()).hexdigest()[:16]


def _iso(value) -> str:
    """Единый ISO-штамп: строка остаётся строкой, epoch-число конвертится."""
    if isinstance(value, (int, float)) and not isinstance(value, bool):
        try:
            return datetime.fromtimestamp(float(value), timezone.utc).isoformat(
                timespec="seconds")
        except (OSError, ValueError, OverflowError):
            return ""
    return str(value or "")


def _valid_task_id(task_id: str) -> str:
    if not task_id or Path(task_id).name != task_id or task_id in (".", ".."):
        raise ValueError("invalid task_id")
    return str(task_id)


def _runtime_log_path(task_id: str) -> Path:
    return config.RUNTIME / (task_id + ".log")


def _history_events(task_id: str, task: dict) -> list[dict]:
    out = []
    for idx, entry in enumerate(task.get("history") or []):
        if not isinstance(entry, dict):
            continue
        at = _iso(entry.get("at"))
        fr, to = entry.get("from"), entry.get("to")
        reason = str(entry.get("reason") or "").strip()
        summary = f"Статус: {fr or '—'} → {to or '—'}"
        if reason:
            summary += f" ({reason[:160]})"
        out.append({
            "event_id": "hist:%s:%d" % (task_id, idx),
            "parent_event_id": None,
            "type": "TASK_STATUS_CHANGED",
            "at": at,
            "actor": str(entry.get("actor") or "system"),
            "task_id": task_id,
            "attempt_id": str(entry.get("run_id") or "") or None,
            "summary": summary,
            "source": "history",
            "payload": _sanitize({"from": fr, "to": to, "reason": reason}),
        })
    return out


def _outbox_events(task_id: str) -> list[dict]:
    """События outbox задачи. Путь — динамически из config.META: в тестах
    META подменяется после импорта, а events.OUTBOX прибит на импорте."""
    out = []
    try:
        rows = (config.META / "events.outbox.jsonl").read_text(
            encoding="utf-8", errors="replace").splitlines()
    except OSError:
        rows = []
    for line in rows:
        try:
            ev = json.loads(line)
        except ValueError:
            continue
        if not isinstance(ev, dict) or ev.get("task_id") != task_id:
            continue
        payload = ev.get("payload") if isinstance(ev.get("payload"), dict) else {}
        parts = []
        for key in ("step", "action", "message", "error", "status", "result"):
            if payload.get(key):
                parts.append(str(payload[key])[:160])
        out.append({
            "event_id": "ev:" + str(ev.get("id") or _payload_hash([ev.get("ts"), ev.get("type"), payload])),
            "parent_event_id": None,
            "type": str(ev.get("type") or "EVENT"),
            "at": _iso(ev.get("ts")),
            "actor": str(payload.get("agent") or payload.get("actor") or "system"),
            "task_id": task_id,
            "attempt_id": str(payload.get("run_id") or "") or None,
            "summary": "; ".join(parts) if parts else str(ev.get("type") or "событие"),
            "source": "outbox",
            "payload": _sanitize(payload),
        })
    return out


def _checkpoint_events(task_id: str) -> list[dict]:
    from server import checkpoints
    out = []
    for idx, row in enumerate(checkpoints.list_records(task_id)):
        if not isinstance(row, dict):
            continue
        phase = str(row.get("phase") or "after")
        summary = str(row.get("action") or "действие")
        if row.get("verified") is True:
            summary += " — подтверждено"
        elif row.get("outcome") == "not_applied":
            summary += " — не применено"
        elif row.get("verified") is False:
            summary += " — требует сверки"
        out.append({
            "event_id": "cp:%s:%s" % (task_id, _payload_hash(
                [row.get("ts"), row.get("run_id"), row.get("action"), idx])),
            "parent_event_id": None,
            "type": "CHECKPOINT_" + phase.upper(),
            "at": _iso(row.get("ts")),
            "actor": str(row.get("agent") or "agent"),
            "task_id": task_id,
            "attempt_id": str(row.get("run_id") or "") or None,
            "summary": summary[:300],
            "source": "checkpoints",
            "payload": _sanitize({k: row.get(k) for k in (
                "phase", "action", "intention", "response", "postcondition",
                "verified", "outcome", "idempotency_key")}),
        })
    return out


def _result_event(task_id: str) -> list[dict]:
    from server import results
    try:
        data = results.read_result_full(task_id)
    except Exception:
        return []
    if not isinstance(data, dict):
        return []
    res = data.get("result") if isinstance(data.get("result"), dict) else {}
    meta = data.get("meta") if isinstance(data.get("meta"), dict) else {}
    if not res and not meta:
        return []
    summary = "Результат: %s / %s" % (res.get("status") or "?", res.get("outcome") or "?")
    text = str(res.get("summary") or "").strip()
    if text:
        summary += " — " + text[:200]
    return [{
        "event_id": "res:%s:%s" % (task_id, meta.get("version") or "0"),
        "parent_event_id": None,
        "type": "RESULT_SAVED",
        "at": _iso(meta.get("saved_at")),
        "actor": str(meta.get("saved_by") or "agent"),
        "task_id": task_id,
        "attempt_id": str(meta.get("attempt_id") or "") or None,
        "summary": summary,
        "source": "results",
        "payload": _sanitize({"status": res.get("status"), "outcome": res.get("outcome"),
                              "version": meta.get("version"),
                              "attempt_id": meta.get("attempt_id")}),
    }]


def _engine_run_events(task_id: str) -> list[dict]:
    base = config.META / "execution" / task_id
    if not base.is_dir():
        return []
    out = []
    for path in sorted(base.glob("*.json")):
        try:
            row = json.loads(path.read_text(encoding="utf-8"))
        except (OSError, ValueError):
            continue
        if not isinstance(row, dict):
            continue
        run_id = path.stem
        errors = int(row.get("model_errors") or 0) + int(row.get("tool_errors") or 0)
        summary = ("Движок: %s вызовов модели, %s инструментов" %
                   (row.get("model_calls"), row.get("tool_calls")))
        if errors:
            summary += ", ошибок %d" % errors
        out.append({
            "event_id": "run:%s:%s" % (task_id, run_id),
            "parent_event_id": None,
            "type": "ENGINE_RUN",
            "at": _iso(row.get("started")),
            "actor": "engine",
            "task_id": task_id,
            "attempt_id": run_id,
            "summary": summary,
            "source": "execution",
            "payload": _sanitize({k: row.get(k) for k in (
                "model_calls", "tool_calls", "model_errors", "tool_errors",
                "input", "output", "model_s", "tool_s", "blocked_repeats")}),
        })
    return out


def _gap_events(task_id: str, task: dict, collected: list[dict]) -> list[dict]:
    """Попытка с захватом, но без записи о завершении, — маркер пропуска
    журнала (GAP). Отсутствующие события не заполняются выдуманными."""
    out = []
    seen_terminal = set()
    seen_claims: dict[str, dict] = {}
    for ev in collected:
        if ev["source"] != "history":
            continue
        aid = ev["attempt_id"]
        if not aid:
            continue
        if "Захват попытки" in ev["payload"].get("reason", "") or ev["payload"].get("to") == "in_progress":
            seen_claims.setdefault(aid, ev)
        elif ev["payload"].get("to") in TERMINAL_STATUSES:
            seen_terminal.add(aid)
    for run_id, claim_ev in seen_claims.items():
        if run_id in seen_terminal:
            continue
        out.append({
            "event_id": "gap:%s:%s" % (task_id, run_id),
            "parent_event_id": None,
            "type": "GAP",
            "at": claim_ev["at"],
            "actor": "system",
            "task_id": task_id,
            "attempt_id": run_id,
            "summary": "Пропуск журнала: попытка %s не имеет записи о завершении" % run_id,
            "source": "gap",
            "payload": {},
        })
    return out


def _collect(task_id: str, task: dict) -> list[dict]:
    events = _history_events(task_id, task) + _outbox_events(task_id)
    events += _checkpoint_events(task_id) + _result_event(task_id)
    events += _engine_run_events(task_id)
    events += _gap_events(task_id, task, events)
    # дедуп по event_id: повторное чтение/двойной источник не создаёт дублей
    seen, out = set(), []
    for ev in events:
        eid = ev["event_id"]
        if eid in seen:
            continue
        seen.add(eid)
        out.append(ev)
    out.sort(key=lambda ev: (ev["at"] or "", ev["event_id"]))
    return out


def timeline(task_id: str, *, cursor: int = 0, limit: int = DEFAULT_LIMIT,
             kind: str = "") -> dict:
    """Append-only timeline задачи с курсорной пагинацией."""
    task_id = _valid_task_id(task_id)
    from server import store
    task = store.read_task(task_id)
    if not task:
        raise KeyError(task_id)
    try:
        cursor = max(0, int(cursor or 0))
    except (TypeError, ValueError):
        raise ValueError("cursor: целое число >= 0")
    try:
        limit = int(limit or DEFAULT_LIMIT)
    except (TypeError, ValueError):
        raise ValueError("limit: целое число")
    limit = max(1, min(limit, MAX_LIMIT))
    events = _collect(task_id, task)
    if kind:
        kind = kind.strip().lower()
        if kind == "errors":
            events = [ev for ev in events if _is_error(ev)]
        elif kind == "checkpoints":
            events = [ev for ev in events if ev["source"] == "checkpoints"]
        elif kind == "attempts":
            events = [ev for ev in events if ev["source"] == "history"]
        elif kind != "all":
            raise ValueError("kind: all|errors|checkpoints|attempts")
    total = len(events)
    page = events[cursor:cursor + limit]
    next_cursor = cursor + limit if cursor + limit < total else None
    return {"task_id": task_id, "schema_version": SCHEMA_VERSION,
            "events": page, "total": total, "cursor": cursor,
            "next_cursor": next_cursor}


_ERROR_RE = re.compile(r"FAIL|ERROR|BLOCK|GAP|RETRIED", re.IGNORECASE)


def _is_error(ev: dict) -> bool:
    return bool(_ERROR_RE.search(ev.get("type") or ""))


def attempts(task_id: str) -> dict:
    """Попытки задачи: захват/завершение из истории + прогоны движка + результат."""
    task_id = _valid_task_id(task_id)
    from server import store, execution
    task = store.read_task(task_id)
    if not task:
        raise KeyError(task_id)
    order: list[str] = []
    info: dict[str, dict] = {}
    for entry in task.get("history") or []:
        if not isinstance(entry, dict):
            continue
        run_id = str(entry.get("run_id") or "")
        if not run_id:
            continue
        to = entry.get("to")
        if to == "in_progress" and run_id not in info:
            info[run_id] = {"attempt_id": run_id,
                            "agent": str(entry.get("actor") or ""),
                            "started": _iso(entry.get("at")),
                            "finished": None, "status": None,
                            "result": str(entry.get("reason") or "")[:200]}
            order.append(run_id)
        elif run_id in info and to in TERMINAL_STATUSES and not info[run_id]["finished"]:
            info[run_id]["finished"] = _iso(entry.get("at"))
            info[run_id]["status"] = str(to or "")
    usage = {}
    try:
        for run in execution.status(task_id).get("runs") or []:
            rid = str(run.get("run_id") or "")
            if rid:
                usage[rid] = run
    except Exception:
        usage = {}
    result_by_attempt = _result_by_attempt(task_id)
    out = []
    for run_id in order:
        row = dict(info[run_id])
        row["usage"] = {k: usage.get(run_id, {}).get(k) for k in (
            "model_calls", "tool_calls", "model_errors", "tool_errors",
            "input", "output", "model_s", "tool_s")} if run_id in usage else None
        res = result_by_attempt.get(run_id)
        row["result_summary"] = (res or {}).get("summary", "")[:300] if res else None
        row["result_status"] = (res or {}).get("status") if res else None
        out.append(row)
    return {"task_id": task_id, "schema_version": SCHEMA_VERSION,
            "attempts": out, "count": len(out)}


def _result_by_attempt(task_id: str) -> dict[str, dict]:
    from server import results
    try:
        data = results.read_result_full(task_id)
    except Exception:
        return {}
    if not isinstance(data, dict):
        return {}
    res = data.get("result") if isinstance(data.get("result"), dict) else {}
    meta = data.get("meta") if isinstance(data.get("meta"), dict) else {}
    attempt_id = str(meta.get("attempt_id") or "")
    if not attempt_id or not res:
        return {}
    return {attempt_id: {"status": res.get("status"),
                         "summary": str(res.get("summary") or "")[:200]}}


def compare(task_id: str, left: str, right: str) -> dict:
    """Сравнить две попытки: агент, статусы, usage движка, контрольные точки,
    результат. Точный replay LLM не обещается."""
    data = attempts(task_id)
    index = {a["attempt_id"]: a for a in data["attempts"]}
    if left not in index:
        raise ValueError("left: неизвестная попытка %r" % (left,))
    if right not in index:
        raise ValueError("right: неизвестная попытка %r" % (right,))
    if left == right:
        raise ValueError("left и right должны различаться")
    a, b = index[left], index[right]
    from server import checkpoints
    cp_left = sum(1 for row in checkpoints.list_records(task_id)
                  if str(row.get("run_id") or "") == left)
    cp_right = sum(1 for row in checkpoints.list_records(task_id)
                   if str(row.get("run_id") or "") == right)
    fields: list[dict] = []
    for key, label in (("agent", "Агент"), ("status", "Итоговый статус"),
                       ("started", "Начало"), ("finished", "Завершение")):
        if a.get(key) != b.get(key):
            fields.append({"field": key, "label": label,
                           "left": a.get(key), "right": b.get(key)})
    usage_keys = ("model_calls", "tool_calls", "model_errors", "tool_errors",
                  "input", "output", "model_s", "tool_s")
    ua, ub = a.get("usage") or {}, b.get("usage") or {}
    for key in usage_keys:
        va, vb = ua.get(key), ub.get(key)
        if va != vb and (va is not None or vb is not None):
            fields.append({"field": "usage." + key, "label": key,
                           "left": va, "right": vb})
    if cp_left != cp_right:
        fields.append({"field": "checkpoints", "label": "Контрольные точки",
                       "left": cp_left, "right": cp_right})
    if a.get("result_summary") != b.get("result_summary"):
        fields.append({"field": "result_summary", "label": "Сводка результата",
                       "left": a.get("result_summary"), "right": b.get("result_summary")})
    return {"task_id": task_id, "schema_version": SCHEMA_VERSION,
            "left": a, "right": b, "differences": fields,
            "same": not fields}
