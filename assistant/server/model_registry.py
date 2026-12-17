"""Model Capability Registry (Этап 05, T517).

Для каждой конфигурации модели (provider/model) хранит ДВА слоя свойств:

- passport — паспортные (объявленные) возможности: поддержка инструментов,
  структурированных ответов, классы данных, ценовой/скоростной тир. Это
  декларации, в правильность которых система не обязана верить.
- verified — результаты реальных проверок в системе: пробы (llm.probe),
  статистика вызовов (ok-rate, средняя скорость) из llm-метрик.

Хранение: state/models/model-registry.json — только verified-оверрайды и
ручные пометки; паспортные свойства — встроенные дефолты PASSPORT.

Потребитель — model_router: выбор модели учитывает и паспорт, и проверенное.
"""
from __future__ import annotations

import json
import threading
from pathlib import Path

from server import config, llm

_LOCK = threading.RLock()

# Паспортные свойства по провайдеру (наследуются моделями).
# cost_tier: 0 (бесплатно/локально) .. 3 (самый дорогой); speed_tier: 0 быстро..3 медленно.
PASSPORT: dict[str, dict] = {
    "anthropic": dict(tools=True, structured=True, vision=True,
                      context="200k", cost_tier=3, speed_tier=1,
                      data_classes=("public", "internal", "personal"),
                      notes="нативные tools + длинный контекст"),
    "openai": dict(tools=True, structured=True, vision=True,
                   context="128k", cost_tier=3, speed_tier=1,
                   data_classes=("public", "internal", "personal")),
    "ollama": dict(tools=True, structured=False, vision=False,
                   context="8k..32k (зависит от модели)", cost_tier=0,
                   speed_tier=2, data_classes=("local", "internal"),
                   notes="локальные модели: данные не покидают машину"),
    "groq": dict(tools=True, structured=True, vision=False,
                 context="32k", cost_tier=1, speed_tier=0,
                 data_classes=("public",)),
    "cerebras": dict(tools=True, structured=False, vision=False,
                     context="32k", cost_tier=1, speed_tier=0,
                     data_classes=("public",)),
    "gemini": dict(tools=True, structured=True, vision=True,
                   context="128k", cost_tier=2, speed_tier=1,
                   data_classes=("public",)),
    "openrouter": dict(tools=True, structured=False, vision=False,
                       context="зависит от модели", cost_tier=2, speed_tier=2,
                       data_classes=("public",)),
}


def _path() -> Path:
    return config.MODELS / "model-registry.json"


def _read_file() -> dict:
    try:
        data = json.loads(_path().read_text(encoding="utf-8"))
        return data if isinstance(data, dict) else {}
    except (OSError, ValueError):
        return {}


def _save_file(data: dict) -> None:
    _path().parent.mkdir(parents=True, exist_ok=True)
    tmp = _path().with_suffix(".tmp")
    tmp.write_text(json.dumps(data, ensure_ascii=False, indent=2, sort_keys=True),
                   encoding="utf-8")
    tmp.replace(_path())


def _observed_stats(provider: str, model: str, window: int = 200) -> dict:
    """Проверенная статистика из llm-метрик: ok-rate и средняя скорость."""
    rows = llm._recent_metrics(provider, model, limit=window)
    if not rows:
        return dict(calls=0, ok_rate=None, avg_ms=None)
    oks = sum(1 for r in rows if r.get("ok"))
    durs = [int(r.get("duration_ms") or 0) for r in rows if r.get("ok")]
    return dict(calls=len(rows),
                ok_rate=round(oks / len(rows), 2),
                avg_ms=round(sum(durs) / len(durs)) if durs else None)


def entry(provider: str, model: str) -> dict:
    """Полный паспорт пары: паспорт + verified (пробы, статистика, readiness)."""
    prov = (provider or "").strip().lower()
    model_key = model or getattr(config, config.llm_attr(prov, "model"), "")
    passport = dict(PASSPORT.get(prov) or {})
    passport["source"] = "declarations" if passport else "unknown"
    with _LOCK:
        over = (_read_file().get("models") or {}).get(f"{prov}/{model_key}") or {}
    verified = dict(over.get("verified") or {})
    stats = _observed_stats(prov, model_key)
    if stats["calls"]:
        verified["observed"] = stats
    rd = llm._pair_readiness(prov, model_key)
    return dict(provider=prov, model=model_key,
                passport=passport, verified=verified,
                readiness=dict(state=rd["state"], reason=rd["reason"]),
                checks=over.get("checks") or [])


def read_all() -> dict:
    """Все настроенные пары (роли exec/adviser) + их паспорта."""
    out = {}
    seen = set()
    for role in ("exec", "adviser"):
        for r in config.llm_roles(role):
            prov = str(r.get("provider") or "")
            model = str(r.get("model") or "")
            key = f"{prov}/{model}"
            if key in seen:
                continue
            seen.add(key)
            out[key] = entry(prov, model)
    return out


def record_check(provider: str, model: str, check: str, passed: bool,
                 details: str = "") -> dict:
    """Записать результат реальной проверки (проба, бенчмарк) в registry."""
    prov = (provider or "").strip().lower()
    model_key = model or getattr(config, config.llm_attr(prov, "model"), "")
    with _LOCK:
        data = _read_file()
        models = data.setdefault("models", {})
        item = models.setdefault(f"{prov}/{model_key}", {})
        checks = item.setdefault("checks", [])
        checks.append(dict(check=str(check)[:80], passed=bool(passed),
                           details=str(details)[:300],
                           at=llm._time.time()))
        item["verified"] = item.get("verified") or {}
        if passed:
            item["verified"][str(check)[:40]] = True
        else:
            item["verified"][str(check)[:40]] = False
        # храним не более 50 последних проверок на модель
        models[f"{prov}/{model_key}"]["checks"] = checks[-50:]
        _save_file(data)
    return entry(prov, model_key)


def probe_and_record(provider: str, model: str) -> dict:
    """Проба работоспособности + запись результата в registry."""
    res = llm.probe(provider, model)
    rec = record_check(provider, model, "liveness_probe", bool(res.get("ok")),
                       res.get("error") or "pong")
    rec["probe"] = res
    return rec
