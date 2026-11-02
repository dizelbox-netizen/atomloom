"""Простая онлайн-модель успешности решения задач.

Это не внешний ML-сервис, а детерминированный логистический классификатор
 SGD. Он учится на размеченных исходах (done=1, failed=0) и используется
 оркестратором для приоритезации и маршрутизации. Никаких секретов не хранит.
"""
from __future__ import annotations

import json
import math
import re
import threading
from pathlib import Path

from server import config, store

_LOCK = threading.RLock()
_LR = 0.08
_L2 = 0.0001
_MODEL_VERSION = 2


def _weights_path() -> Path:
    return config.LEARNING_DB


def _load() -> dict:
    p = _weights_path()
    try:
        data = json.loads(p.read_text(encoding="utf-8"))
        if int(data.get("version") or 1) != _MODEL_VERSION:
            # Previous versions treated blocked/dropped tasks as model failures.
            # Their weights cannot be safely reused under the corrected labels.
            return {"version": _MODEL_VERSION, "weights": {}, "events": 0}
        return {"version": _MODEL_VERSION, "weights": data.get("weights") or {},
                "events": int(data.get("events") or 0)}
    except (OSError, json.JSONDecodeError, TypeError):
        return {"version": _MODEL_VERSION, "weights": {}, "events": 0}


def _save(data: dict) -> None:
    p = _weights_path()
    p.parent.mkdir(parents=True, exist_ok=True)
    tmp = p.with_suffix(".tmp")
    data["version"] = _MODEL_VERSION
    tmp.write_text(json.dumps(data, ensure_ascii=False, indent=2), encoding="utf-8")
    tmp.replace(p)


def _tokens(text: str) -> set[str]:
    return {t.lower() for t in re.findall(r"[\wа-яё]{3,}", text or "")} - {
        "нужно", "необходимо", "пожалуйста", "сделать",
    }


def features(task: dict, agent: str | None = None) -> dict[str, float]:
    text = str(task.get("text") or task.get("body") or "")
    result: dict[str, float] = {"bias": 1.0}
    n = len(text)
    result["len_short"] = 1.0 if n < 300 else 0.0
    result["len_medium"] = 1.0 if 300 <= n < 1200 else 0.0
    result["len_long"] = 1.0 if n >= 1200 else 0.0
    imp = str(task.get("importance") or "normal").lower()
    result[f"importance_{imp}"] = 1.0
    if task.get("skill"):
        result["has_skill"] = 1.0
        result[f"skill_{task['skill'][:40]}"] = 1.0
    for tag in (task.get("tags") or [])[:12]:
        result[f"tag_{str(tag)[:40].lower()}"] = 1.0
    for tok in sorted(_tokens(text))[:20]:
        result[f"tok_{tok[:40]}"] = 1.0
    if agent:
        result[f"agent_{agent[:40]}"] = 1.0
    return result


def _dot(weights: dict[str, float], feats: dict[str, float]) -> float:
    return sum(weights.get(k, 0.0) * v for k, v in feats.items())


def predict_success(task: dict, agent: str | None = None) -> float:
    with _LOCK:
        data = _load()
    z = _dot(data["weights"], features(task, agent))
    return 1.0 / (1.0 + math.exp(-max(-20.0, min(20.0, z))))


def record_outcome(task: dict, agent: str, status: str) -> dict:
    """Обновляет модель по явному исходу: done=успех, failed=неуспех.

    blocked/dropped нейтральны: они часто означают отсутствие доступа,
    ожидание владельца или отмену, а не качество исполнителя.
    """
    if status not in ("done", "failed"):
        return _load()
    y = 1.0 if status == "done" else 0.0
    feats = features(task, agent)
    with _LOCK:
        data = _load()
        weights = data["weights"]
        z = _dot(weights, feats)
        p = 1.0 / (1.0 + math.exp(-max(-20.0, min(20.0, z))))
        err = y - p
        for key, value in feats.items():
            weights[key] = weights.get(key, 0.0) + _LR * err * value - _L2 * weights.get(key, 0.0)
        # ограничения не дают весам «взорваться» на длинных задачах
        weights = {k: max(-5.0, min(5.0, v)) for k, v in weights.items() if abs(v) > 0.0005}
        data["weights"] = weights
        data["events"] = data.get("events", 0) + 1
        data["last"] = {"at": store.now_iso(), "agent": agent,
                        "task_id": task.get("id"), "status": status}
        _save(data)
    return data


def stats() -> dict:
    with _LOCK:
        data = _load()
    weights = data["weights"]
    return {
        "events": data.get("events", 0),
        "features": len(weights),
        "strongest": sorted(weights.items(), key=lambda kv: abs(kv[1]), reverse=True)[:10],
        "last": data.get("last"),
    }


def reset() -> None:
    with _LOCK:
        _save({"version": _MODEL_VERSION, "weights": {}, "events": 0})
