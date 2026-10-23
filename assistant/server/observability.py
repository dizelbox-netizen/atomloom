"""Наблюдаемость фоновых циклов и системных событий.

Фоновые циклы не должны ронять сервер, но их сбои нельзя терять. Здесь
хранится последнее состояние цикла (ok/error/at/age) и пишется JSONL-журнал
в state/runtime/loops.jsonl. Секреты сюда не логируются.
"""
from __future__ import annotations

import json
import threading
import time
from pathlib import Path
from typing import Any

from server import config

_LOCK = threading.Lock()
_STATE: dict[str, dict[str, Any]] = {}


def _log_path() -> Path:
    return config.RUNTIME / "loops.jsonl"


def _now() -> float:
    return time.time()


def _iso(ts: float) -> str:
    from datetime import datetime, timezone
    return datetime.fromtimestamp(ts, timezone.utc).isoformat()


def _append(event: dict[str, Any]) -> None:
    try:
        config.RUNTIME.mkdir(parents=True, exist_ok=True)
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
