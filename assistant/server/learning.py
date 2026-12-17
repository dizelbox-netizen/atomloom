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

# Этап 05 (T517): события хранятся в jsonl-журнале для holdout-оценки
# и калибровки; shadow-модель копит веса параллельно и в маршрутизацию
# не попадает до явного promote владельцем.


def _weights_path() -> Path:
    return config.LEARNING_DB


def _events_path() -> Path:
    return config.LEARNING_DB.with_name("learning-events.jsonl")


def _load() -> dict:
    p = _weights_path()
    try:
        data = json.loads(p.read_text(encoding="utf-8"))
        if int(data.get("version") or 1) != _MODEL_VERSION:
            # Previous versions treated blocked/dropped tasks as model failures.
            # Their weights cannot be safely reused under the corrected labels.
            return {"version": _MODEL_VERSION, "weights": {}, "events": 0}
        return {"version": _MODEL_VERSION, "weights": data.get("weights") or {},
                "events": int(data.get("events") or 0),
                "shadow": data.get("shadow") or {"weights": {}, "events": 0},
                "promoted_at": data.get("promoted_at")}
    except (OSError, json.JSONDecodeError, TypeError):
        return {"version": _MODEL_VERSION, "weights": {}, "events": 0,
                "shadow": {"weights": {}, "events": 0}}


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
    # категория (этап 05, T517): явное поле задачи, если роутер/планировщик
    # её проставил; иначе категорию покрывают tag_/skill_-признаки
    cat = str(task.get("category") or "").strip().lower()
    if cat:
        result[f"cat_{cat[:40]}"] = 1.0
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


def predict_success_shadow(task: dict, agent: str | None = None) -> float:
    """Предсказание shadow-модели (фактический успех, мягкие метки).

    В маршрутизацию не подставляется до promote_shadow — только сравнение
    и диагностика (shadow mode, этап 05 T517)."""
    with _LOCK:
        data = _load()
    w = (data.get("shadow") or {}).get("weights") or {}
    z = _dot(w, features(task, agent))
    return 1.0 / (1.0 + math.exp(-max(-20.0, min(20.0, z))))


def record_outcome(task: dict, agent: str, status: str,
                   quality: float | None = None) -> dict:
    """Обновляет модель по явному исходу: done=успех, failed=неуспех.

    blocked/dropped нейтральны: они часто означают отсутствие доступа,
    ожидание владельца или отмену, а не качество исполнителя.

    quality (0..1, опционально) — фактическое качество результата, если оно
    известно (например, из Quality Engine): техническое завершение (done) и
    фактический успех — разные вещи, поэтому
    - основная модель учится на техническом исходе (как раньше);
    - событие с quality пишется в журнал для shadow-модели и holdout-оценки.
    """
    if status not in ("done", "failed"):
        return _load()
    y = 1.0 if status == "done" else 0.0
    feats = features(task, agent)
    q = None
    if quality is not None:
        try:
            q = max(0.0, min(1.0, float(quality)))
        except (TypeError, ValueError):
            q = None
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
        # shadow-модель: та же механика, отдельные веса; целевая переменная
        # смягчается качеством (мягкая метка) — предсказывает ФАКТИЧЕСКИЙ
        # успех, а не только техническое завершение
        shadow = data.setdefault(
            "shadow", {"weights": {}, "events": 0})
        s_weights = shadow.setdefault("weights", {})
        s_z = _dot(s_weights, feats)
        s_p = 1.0 / (1.0 + math.exp(-max(-20.0, min(20.0, s_z))))
        s_y = y if q is None else (y * q if y else 0.0)
        s_err = s_y - s_p
        for key, value in feats.items():
            s_weights[key] = s_weights.get(key, 0.0) + _LR * s_err * value \
                - _L2 * s_weights.get(key, 0.0)
        shadow["weights"] = {k: max(-5.0, min(5.0, v))
                             for k, v in s_weights.items() if abs(v) > 0.0005}
        shadow["events"] = int(shadow.get("events") or 0) + 1
        _save(data)
    _log_event(task, agent, status, feats, y, q)
    return data


def _log_event(task: dict, agent: str, status: str, feats: dict[str, float],
               y: float, quality: float | None) -> None:
    """Журнал исходов для holdout-оценки и калибровки (state/models/)."""
    row = {"at": store.now_iso(), "task_id": task.get("id"),
           "agent": agent, "status": status, "y": y}
    if quality is not None:
        row["quality"] = round(float(quality), 3)
    row["features"] = {k: v for k, v in sorted(feats.items())
                       if not k.startswith("tok_")}
    try:
        _events_path().parent.mkdir(parents=True, exist_ok=True)
        with _events_path().open("a", encoding="utf-8") as f:
            f.write(json.dumps(row, ensure_ascii=False, separators=(",", ":")) + "\n")
    except OSError:
        pass


def _auc(pairs: list[tuple[float, int]]) -> float | None:
    """AUC по паре (предсказание, метка); None при одном классе."""
    pos = [p for p, y in pairs if y == 1]
    neg = [p for p, y in pairs if y == 0]
    if not pos or not neg:
        return None
    wins = ties = 0
    for p1 in pos:
        for p2 in neg:
            if p1 > p2:
                wins += 1
            elif p1 == p2:
                ties += 1
    return (wins + 0.5 * ties) / (len(pos) * len(neg))


def evaluate(holdout_frac: float = 0.3) -> dict:
    """Holdout-оценка и калибровка модели на журнале событий.

    Журнал делится по времени: старшие (1-frac) — имитация обучения
    (переобучение весов с нуля), младшие (frac) — отложенная проверка.
    Для новой модели данных мало, поэтому метрики честно помечены sample-размером.
    """
    events: list[dict] = []
    try:
        with _events_path().open("r", encoding="utf-8") as f:
            for line in f:
                try:
                    events.append(json.loads(line))
                except json.JSONDecodeError:
                    continue
    except OSError:
        pass
    n = len(events)
    if n < 20:
        return dict(events=n, sufficient=False,
                    note="событий мало (<20) — оценка отложена до накопления")
    split = int(n * (1.0 - max(0.1, min(0.5, holdout_frac))))
    train, hold = events[:split], events[split:]

    def _train(rows: list[dict]) -> dict[str, float]:
        w: dict[str, float] = {}
        for ev in rows:
            feats = dict(ev.get("features") or {})
            feats.setdefault("bias", 1.0)
            z = _dot(w, feats)
            p = 1.0 / (1.0 + math.exp(-max(-20.0, min(20.0, z))))
            err = float(ev.get("y") or 0.0) - p
            for k, v in feats.items():
                w[k] = w.get(k, 0.0) + _LR * err * v - _L2 * w.get(k, 0.0)
        return {k: max(-5.0, min(5.0, v)) for k, v in w.items()}

    w = _train(train)
    pairs: list[tuple[float, int]] = []
    brier = 0.0
    correct = 0
    for ev in hold:
        feats = dict(ev.get("features") or {})
        feats.setdefault("bias", 1.0)
        z = _dot(w, feats)
        p = 1.0 / (1.0 + math.exp(-max(-20.0, min(20.0, z))))
        y = 1 if float(ev.get("y") or 0.0) >= 0.5 else 0
        pairs.append((p, y))
        brier += (p - y) ** 2
        correct += 1 if (p >= 0.5) == bool(y) else 0
    auc = _auc(pairs)
    mean_p = sum(p for p, _ in pairs) / len(pairs)
    rate = sum(y for _, y in pairs) / len(pairs)
    return dict(events=n, sufficient=True, holdout=len(pairs),
                accuracy=round(correct / len(pairs), 3),
                brier=round(brier / len(pairs), 3),
                auc=round(auc, 3) if auc is not None else None,
                calibration=dict(mean_predicted=round(mean_p, 3),
                                 actual_rate=round(rate, 3),
                                 gap=round(abs(mean_p - rate), 3)))


def promote_shadow() -> dict:
    """Явное решение владельца: shadow-модель становится основной.

    Shadow предсказывает фактический успех (мягкие метки по quality),
    основная — техническое завершение. Промоут только осознанный."""
    with _LOCK:
        data = _load()
        shadow = data.get("shadow") or {}
        if not shadow.get("weights"):
            raise ValueError("shadow-модель пуста — промотировать нечего")
        data["weights"] = dict(shadow["weights"])
        data["events"] = int(shadow.get("events") or 0)
        data["shadow"] = {"weights": {}, "events": 0}
        data["promoted_at"] = store.now_iso()
        _save(data)
    return stats()


def stats() -> dict:
    with _LOCK:
        data = _load()
    weights = data["weights"]
    shadow = data.get("shadow") or {}
    return {
        "events": data.get("events", 0),
        "features": len(weights),
        "strongest": sorted(weights.items(), key=lambda kv: abs(kv[1]), reverse=True)[:10],
        "last": data.get("last"),
        "shadow": {"events": int(shadow.get("events") or 0),
                   "features": len(shadow.get("weights") or {})},
        "promoted_at": data.get("promoted_at"),
    }


def reset() -> None:
    with _LOCK:
        _save({"version": _MODEL_VERSION, "weights": {}, "events": 0})
