"""Наблюдаемость фоновых циклов и системных событий.

Фоновые циклы не должны ронять сервер, но их сбои нельзя терять. Здесь
хранится последнее состояние цикла (ok/error/at/age) и пишется JSONL-журнал
в state/logs/loops.jsonl. Секреты сюда не логируются.
"""
from __future__ import annotations

import json
import threading
import time
import uuid
from contextvars import ContextVar
from pathlib import Path
from typing import Any

from server import config

_LOCK = threading.Lock()
_STATE: dict[str, dict[str, Any]] = {}


def _log_path() -> Path:
    return config.LOGS / "loops.jsonl"


def _now() -> float:
    return time.time()


def _iso(ts: float) -> str:
    from datetime import datetime, timezone
    return datetime.fromtimestamp(ts, timezone.utc).isoformat()


def _append(event: dict[str, Any]) -> None:
    try:
        config.LOGS.mkdir(parents=True, exist_ok=True)
        with _log_path().open("a", encoding="utf-8") as f:
            f.write(json.dumps(event, ensure_ascii=False, separators=(",", ":")) + "\n")
    except OSError:
        # observability не должна ломать основной цикл
        pass


def record_ok(name: str, detail: Any | None = None) -> None:
    ts = _now()
    entry = {"name": name, "ok": True, "at": _iso(ts), "age_s": 0.0}
    if detail is not None:
        entry["detail"] = detail
    with _LOCK:
        _STATE[name] = entry
    _append({"kind": "loop", **entry})


def record_fail(name: str, error: str | Exception) -> None:
    ts = _now()
    entry = {
        "name": name,
        "ok": False,
        "at": _iso(ts),
        "age_s": 0.0,
        "error": str(error)[:1000],
    }
    with _LOCK:
        _STATE[name] = entry
    _append({"kind": "loop", **entry})


def event(kind: str, **fields: Any) -> None:
    """Системное событие (audit/metrics). Значения секретными быть не должны."""
    payload = {"kind": kind, "at": _iso(_now()), **fields}
    _append(payload)


def status() -> dict[str, dict[str, Any]]:
    out: dict[str, dict[str, Any]] = {}
    with _LOCK:
        for name, value in _STATE.items():
            item = dict(value)
            item["age_s"] = max(0.0, _now() - parse_ts(item.get("at")))
            out[name] = item
    return out


def parse_ts(value: Any) -> float:
    try:
        from datetime import datetime
        return datetime.fromisoformat(str(value)).timestamp()
    except (ValueError, TypeError, OSError):
        return 0.0


def read_events(kind: str | None = None, limit: int = 200) -> list[dict[str, Any]]:
    log_path = _log_path()
    if not log_path.exists():
        return []
    rows: list[dict[str, Any]] = []
    try:
        with log_path.open("r", encoding="utf-8") as f:
            for line in f:
                try:
                    item = json.loads(line)
                except json.JSONDecodeError:
                    continue
                if kind and item.get("kind") != kind:
                    continue
                rows.append(item)
    except OSError:
        return []
    return rows[-limit:]


# --- Сквозная трассировка цепочки (T520) ---------------------------------
# Цепочка Task -> Workflow -> Stage -> AgentRun -> ModelCall -> ToolCall ->
# Artifact -> QualityCheck покрывается спанами: trace_id = корень цепочки
# задач, span_id/parent_span_id (вложенность через contextvars), статус,
# длительность, атрибуты. Файл: state/logs/audit/traces.jsonl. Тексты промптов и
# чувствительные результаты НЕ пишутся — только идентификаторы, статусы,
# длительности и счётчики (tokens — только количества).

_current_span: ContextVar = ContextVar("obs_current_span", default=None)
_TRACES_LOCK = threading.Lock()
TRACES_MAX_LINES = 5000
TRACES_MAX_BYTES = 2_000_000


def _traces_path() -> Path:
    return config.AUDIT / "traces.jsonl"


def start_span(name: str, *, level: str = "step", trace_id: str | None = None,
               task_id: str | None = None, attrs: dict | None = None) -> dict:
    """Начать спан. Родитель берётся из контекста — вложенные вызовы одного
    потока/контекста связываются автоматически (parent_span_id)."""
    parent = _current_span.get() or dict()
    return dict(
        span_id=uuid.uuid4().hex[:16],
        name=str(name or "span")[:120],
        level=str(level or "step"),
        trace_id=trace_id or parent.get("trace_id"),
        parent_span_id=parent.get("span_id"),
        task_id=task_id or parent.get("task_id"),
        started=time.time(),
        status="running",
        attrs=dict(attrs or dict()),
    )


def finish_span(span: dict | None, *, status: str = "ok",
                error: Any = None, result: str | None = None) -> dict | None:
    """Завершить спан и дописать его в JSONL-журнал трасс."""
    if not span:
        return None
    finished = time.time()
    span["started_iso"] = _iso(span["started"])
    span["finished"] = _iso(finished)
    span["duration_ms"] = max(0, int(round((finished - span["started"]) * 1000)))
    span["status"] = "error" if error else str(status or "ok")
    if error:
        span["error"] = str(error)[:500]
    if result:
        span["result"] = str(result)[:200]
    _write_span(span)
    return span


def _write_span(span: dict) -> None:
    row = dict(
        kind="span",
        span_id=span.get("span_id"),
        parent_span_id=span.get("parent_span_id"),
        trace_id=span.get("trace_id"),
        name=span.get("name"),
        level=span.get("level"),
        task_id=span.get("task_id"),
        started=span.get("started_iso"),
        finished=span.get("finished"),
        duration_ms=span.get("duration_ms"),
        status=span.get("status"),
    )
    if span.get("error"):
        row["error"] = span["error"]
    if span.get("result"):
        row["result"] = span["result"]
    attrs = span.get("attrs")
    if attrs:
        row["attrs"] = attrs
    try:
        config.AUDIT.mkdir(parents=True, exist_ok=True)
        _rotate_traces_if_needed()
        with _TRACES_LOCK, _traces_path().open("a", encoding="utf-8") as f:
            f.write(json.dumps(row, ensure_ascii=False,
                               separators=(",", ":")) + "\n")
    except OSError:
        pass  # телеметрия не должна ломать основной поток


def _rotate_traces_if_needed() -> None:
    """Ротация traces.jsonl по размеру (T3598, 11.12): append был O(1), но
    ротации не было вовсе — файл рос безгранично (322 МБ за сутки, спан на
    каждый HTTP-запрос). Паттерн — events.outbox_append: оставляем вторую
    половину окна TRACES_MAX_LINES."""
    p = _traces_path()
    try:
        if p.exists() and p.stat().st_size >= TRACES_MAX_BYTES:
            keep = tail_lines(p, TRACES_MAX_LINES // 2)
            tmp = p.with_name(p.name + ".tmp")
            tmp.write_text("".join(l + "\n" for l in keep), encoding="utf-8")
            tmp.replace(p)
    except OSError:
        pass  # неудавшаяся ротация не теряет текущий спан


class _SpanCtx:
    """Context manager: вложенность через contextvars, исключение -> error."""

    def __init__(self, span: dict):
        self.span = span
        self._token = None

    def __enter__(self) -> dict:
        self._token = _current_span.set(self.span)
        return self.span

    def __exit__(self, exc_type, exc, tb) -> bool:
        if self._token is not None:
            _current_span.reset(self._token)
            self._token = None
        if exc is not None:
            finish_span(self.span, error=exc)
        else:
            finish_span(self.span)
        return False


def span(name: str, *, level: str = "step", trace_id: str | None = None,
         task_id: str | None = None, attrs: dict | None = None) -> _SpanCtx:
    """with observability.span(name, level=...) as s: ..."""
    return _SpanCtx(start_span(name, level=level, trace_id=trace_id,
                               task_id=task_id, attrs=attrs))


def tail_lines(path: Path, max_lines: int, *, keep_empty: bool = False) -> list:
    """Последние max_lines строк файла, чтение с конца блоками — время и
    память не растут от всей истории (assistant-014, аудит 12.11: trace_tail
    читал весь trace-файл ~57.8 MB вопреки TRACES_MAX_LINES). Общий хелпер
    для трейсов и event-outbox (server/events.py)."""
    import os
    lines: list = []
    buf = b""
    try:
        with path.open("rb") as f:
            f.seek(0, os.SEEK_END)
            pos = f.tell()
            while pos > 0 and len(lines) <= max_lines:
                step = min(65536, pos)
                pos -= step
                f.seek(pos)
                parts = (f.read(step) + buf).split(b"\n")
                buf = parts[0]
                lines[:0] = parts[1:]
    except OSError:
        return []
    # файл, завершённый \n, даёт фантомный пустой элемент в хвосте —
    # он не должен съедать слот в окне (у splitlines его не было)
    if lines and lines[-1] == b"":
        lines.pop()
    while not keep_empty and lines and lines[-1] == b"":
        lines.pop()
    if pos == 0 and (buf or (keep_empty and lines)):
        lines.insert(0, buf)  # первая строка файла — без завершающего \n
    return [l.decode("utf-8", "replace") for l in lines[-max(max_lines, 0):]]


def trace_tail(limit: int = 200, trace_id: str | None = None,
               task_id: str | None = None,
               level: str | None = None) -> list:
    """Хвост трасс (для GET /api/traces/recent), опционально с фильтрами.
    Сканируется не более TRACES_MAX_LINES последних строк — время/память
    не растут от всей истории файла."""
    path = _traces_path()
    if not path.exists():
        return []
    rows: list = []
    for line in tail_lines(path, TRACES_MAX_LINES):
        try:
            item = json.loads(line)
        except json.JSONDecodeError:
            continue
        if trace_id and item.get("trace_id") != trace_id:
            continue
        if task_id and item.get("task_id") != task_id:
            continue
        if level and item.get("level") != level:
            continue
        rows.append(item)
    return rows[-max(1, min(int(limit or 200), 1000)):]
