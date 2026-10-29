"""Координация общих ресурсов между агентами.

Примеры ресурсов: `cian-browser`, `avito-browser`, `deploy`, `podborka`.
Каталог-лок атомарен, owner.json содержит TTL; протухшие локи снимаются.
"""
from __future__ import annotations

import json
import re
import shutil
import threading
from datetime import datetime, timedelta, timezone
from pathlib import Path

from server import config, store

_LOCK = threading.RLock()


def _safe(name: str) -> str:
    out = re.sub(r"[^\w.-]+", "-", name.strip().lower())[:80]
    # точки → дефис: имя каталога без каверзных ".." (транверсала здесь и так
    # нет — слэши уже заменены — но имена вида ".." никому не нужны)
    return re.sub(r"\.{2,}", "-", out).strip(".-") or "res"


def _dir(name: str) -> Path:
    return config.RUNTIME / "resources" / _safe(name)


def _now() -> datetime:
    return datetime.now(timezone.utc)


def _stale(d: Path) -> bool:
    try:
        owner = json.loads((d / "owner.json").read_text(encoding="utf-8"))
        return _now() > store.parse_dt(owner["until"])
    except (OSError, KeyError, ValueError, TypeError, json.JSONDecodeError):
        return True


def acquire(name: str, owner: str, *, ttl_s: int = 600) -> dict:
    name = _safe(name)
    if not name:
        raise ValueError("resource required")
    with _LOCK:
        d = _dir(name)
        config.RUNTIME.mkdir(parents=True, exist_ok=True)
        d.parent.mkdir(parents=True, exist_ok=True)
        if d.exists():
            if not _stale(d):
                raise FileExistsError(f"resource {name} is held")
            shutil.rmtree(d, ignore_errors=True)
        try:
            d.mkdir()
        except FileExistsError as e:
            raise FileExistsError(f"resource {name} is held") from e
        owner_data = {
            "resource": name,
            "owner": owner,
            "until": store.fmt_dt(_now() + timedelta(seconds=max(10, int(ttl_s)))),
        }
        (d / "owner.json").write_text(
            json.dumps(owner_data, ensure_ascii=False), encoding="utf-8")
        return owner_data


def heartbeat(name: str, owner: str, *, ttl_s: int = 600) -> dict:
    name = _safe(name)
    with _LOCK:
        d = _dir(name)
        p = d / "owner.json"
        try:
            data = json.loads(p.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError):
            raise FileNotFoundError(name)
        if data.get("owner") != owner:
            raise PermissionError("owner mismatch")
        data["until"] = store.fmt_dt(_now() + timedelta(seconds=max(10, int(ttl_s))))
        p.write_text(json.dumps(data, ensure_ascii=False), encoding="utf-8")
        return data


def release(name: str, owner: str) -> bool:
    name = _safe(name)
    with _LOCK:
        d = _dir(name)
        p = d / "owner.json"
        if not d.exists():
            return False
        try:
            data = json.loads(p.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError):
            data = {}
        if data.get("owner") != owner:
            return False
        shutil.rmtree(d, ignore_errors=True)
        return True


def sweep() -> list[str]:
    root = config.RUNTIME / "resources"
    if not root.exists():
        return []
    touched = []
    with _LOCK:
        for d in root.iterdir():
            if not d.is_dir() or not _stale(d):
                continue
            shutil.rmtree(d, ignore_errors=True)
            touched.append(d.name)
    return touched


def active() -> dict[str, dict]:
    root = config.RUNTIME / "resources"
    if not root.exists():
        return {}
    out = {}
    for d in root.iterdir():
        if not d.is_dir():
            continue
        try:
            data = json.loads((d / "owner.json").read_text(encoding="utf-8"))
            data["stale"] = _stale(d)
            out[d.name] = data
        except (OSError, json.JSONDecodeError):
            continue
    return out
