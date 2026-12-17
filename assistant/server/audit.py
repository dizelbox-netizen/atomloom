"""Центральный audit-журнал действий ассистента (без секретов и тел задач)."""
from __future__ import annotations

import json
import threading
from pathlib import Path

from server import config, store

_LOCK = threading.RLock()


def _path() -> Path:
    return config.AUDIT / "actions-audit.jsonl"


def record(action: str, *, actor: str = "system", resource: str = "",
           result: str = "", **metadata) -> None:
    row = {
        "at": store.now_iso(), "action": action, "actor": actor,
        "resource": resource, "result": result,
    }
    if metadata:
        row["metadata"] = metadata
    try:
        config.AUDIT.mkdir(parents=True, exist_ok=True)
        with _LOCK, _path().open("a", encoding="utf-8") as f:
            f.write(json.dumps(row, ensure_ascii=False, separators=(",", ":")) + "\n")
    except OSError:
        pass


def rows(limit: int = 200) -> list[dict]:
    p = _path()
    if not p.exists():
        return []
    try:
        lines = p.read_text(encoding="utf-8").splitlines()[-limit:]
        out = []
        for line in lines:
            try:
                out.append(json.loads(line))
            except json.JSONDecodeError:
                continue
        return out
    except OSError:
        return []
