"""Умная экономия моделей (фича 26/30, T1500, волна P2).

RouteDecision — формализованное решение о маршруте задачи:
выбор модели по требуемому качеству, возможностям, стоимости,
задержке, доступности и политике передачи данных.

Расширяет существующие подсистемы (не создавая второй источник истины):
- server/model_router.py — классификация и скоринг (Этап 05, T517; T704);
- server/model_registry.py — паспортные и проверенные свойства моделей;
- server/llm.py — readiness, circuit breaker, fallback.

Ключевые свойства контракта:
- hard filters ДО ранжирования: политика данных, capabilities, health,
  достаточность контекста, бюджет — запрещённый провайдер не выбирается
  никогда, ради экономии в том числе;
- reason у каждого решения — проверяемое объяснение выбора;
- shadow mode по умолчанию: алгоритм советует, боевой путь не меняется;
- canary: малая доля задач (лимит 20%) на перестановку роутером,
  с автоматическим rollback при регрессии ok-rate против shadow-базы.

Хранение: state/meta/routing-decisions/<task_id>.json (последнее решение
по задаче) и state/meta/routing-config.json (canary-конфиг владельца).
Секреты и текст задачи не хранятся — только классификация и пары.
"""
from __future__ import annotations

import json
import re
import threading
import time
import zlib
from pathlib import Path

from server import config, model_registry, model_router

_LOCK = threading.RLock()

SCHEMA_VERSION = 1
POLICY_VERSION = "routing-policy-1"

# Требуемые классы задач (фича 26, п.3): с проверяемым route reason.
TASK_CLASS_BY_CATEGORY = {
    "coding": "code",
    "research": "research",
    "extraction": "simple_extract",
    "ops": "external_action",
    "communication": "external_action",
}
# Класс review: критичные/чувствительные задачи проходят отдельного
# проверяющего; класс multimodal: работа с изображениями.
MULTIMODAL_KEYWORDS = ("картинк", "скриншот", "изображен", "фото", "скан ")
VISION_NEEDS = ("vision",)

# Hard-фильтр бюджета: явное ограничение задачи (max_cost_tier), по умолчанию
# стоимость — мягкий фактор ранжирования (model_router), а не запрет.
# Подтверждённая статистика кандидата (verified.observed) вместо выдуманных
# баллов: при нехватке данных — conservative routing (score без бонусов).

_TIMEZONE = None  # хранилище в UTC (RFC 3339), отображение — МСК (правило T674)


def _now() -> str:
    return time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())


def task_class(task: dict) -> str:
    """Класс задачи по контракту фичи 26 (детерминированно, с reason)."""
    cls = model_router.classify(task)
    text = str(task.get("text") or task.get("body") or "").lower()
    needs = {str(n).lower() for n in (task.get("needs") or [])}
    if cls.get("sensitive") or str(task.get("importance") or "").lower() in (
            "high", "critical"):
        return "review"
    if any(k in text for k in MULTIMODAL_KEYWORDS) or needs & set(VISION_NEEDS):
        return "multimodal"
    mapped = TASK_CLASS_BY_CATEGORY.get(cls.get("category") or "")
    if mapped:
        return mapped
    if cls.get("multi_step"):
        return "reasoning"
    return "general"


# --- Hard-фильтры -----------------------------------------------------------

_CTX_RE = re.compile(r"(\d+)\s*k", re.IGNORECASE)


def _context_tokens_limit(passport: dict) -> int | None:
    """Аппроксимация лимита контекста из паспорта ('200k' → 200000).

    Неизвестный контекст ('зависит от модели') — проверка не применяется."""
    ctx = str(passport.get("context") or "")
    m = _CTX_RE.search(ctx)
    return int(m.group(1)) * 1000 if m else None


def hard_filters(cand: dict, cls: dict, task: dict) -> list[str]:
    """Непройденные hard-фильтры кандидата (пусто — кандидат допустим).

    Порядок — как в контракте фичи 26: политика данных, capabilities,
    health, достаточность контекста, бюджет."""
    blocked: list[str] = []
    passport = cand.get("passport") or {}
    data_classes = set(passport.get("data_classes") or ())
    # 1. Политика данных: чувствительные данные — только локальным моделям.
    if cls.get("sensitive") and "local" not in data_classes:
        blocked.append("data_policy: чувствительные данные недопустимо "
                       "передавать внешнему провайдеру")
    # 2. Capabilities: задача требует tool-calling — модель без поддержки
    #    исключается.
    if cls.get("needs_tools") and not passport.get("tools", False):
        blocked.append("capabilities: нет поддержки tool-calling, "
                       "а задача требует")
    # 3. Health: UNAVAILABLE не кандидат; DEGRADED допускается с флагом
    #    (иначе первый вызов каждой модели всегда фильтровался бы).
    state = (cand.get("readiness") or {}).get("state")
    if state == "UNAVAILABLE":
        blocked.append("health: " + str(
            (cand.get("readiness") or {}).get("reason") or "UNAVAILABLE"))
    # 4. Достаточность контекста: объём задачи против лимита паспорта
    #    (эвристика ~3 символа на токен для смешанного рус/англ текста).
    limit = _context_tokens_limit(passport)
    text = str(task.get("text") or task.get("body") or "")
    if limit and text and len(text) // 3 > limit:
        blocked.append(f"context: объём задачи ~{len(text) // 3} токенов "
                       f"выше лимита {limit}")
    # 5. Бюджет: явное ограничение задачи по ценовому тиру.
    max_tier = task.get("max_cost_tier")
    if max_tier is not None:
        try:
            if int(passport.get("cost_tier") or 0) > int(max_tier):
                blocked.append(f"budget: тир {passport.get('cost_tier')} "
                               f"выше лимита задачи {max_tier}")
        except (TypeError, ValueError):
            pass
    return blocked


# --- RouteDecision ----------------------------------------------------------

def decide(task: dict, role: str = "exec", persist: bool = True) -> dict:
    """RouteDecision: hard-фильтры → ранжирование → selected + reason.

    Не выполняет вызовов моделей; mode отражает фактическое влияние на
    боевой путь: router (перестановка включена владельцем), canary
    (перестановка для доли задач), shadow (только совет), off."""
    from server import learning  # локальный импорт: learning не импортирует routing

    cls = model_router.classify(task)
    tclass = task_class(task)
    task_id = str(task.get("id") or "")
    mode = "off"
    if model_router.enabled():
        mode = "router"
    elif task_id and canary_active(task_id):
        mode = "canary"
    elif model_router.shadow_enabled():
        mode = "shadow"

    candidates: list[dict] = []
    for key, cand in (model_registry.read_all() or {}).items():
        blocked = hard_filters(cand, cls, task)
        item = dict(provider=cand["provider"], model=cand["model"],
                    readiness=(cand.get("readiness") or {}).get("state"),
                    blocked=blocked)
        if blocked:
            item["score"] = None
            item["reason"] = "; ".join(blocked)
            candidates.append(item)
            continue
        score, reason = model_router._candidate_score(cand, cls)
        if score <= -100.0:
            item["score"] = None
            item["reason"] = reason
            item["blocked"] = [reason]
            candidates.append(item)
            continue
        # проверенная успешность провайдера на таких задачах — мягкий бонус
        try:
            score += learning.predict_success(task, cand["provider"])
        except Exception:
            pass
        item["score"] = round(score, 3)
        item["reason"] = reason
        candidates.append(item)
    candidates.sort(key=lambda c: (c["score"] is None, -(c["score"] or 0)))
    passing = [c for c in candidates if c["score"] is not None]
    selected = dict(passing[0]) if passing else None
    if selected:
        selected.pop("blocked", None)
    if not passing:
        reason = "нет допустимых кандидатов после hard-фильтров"
    else:
        reason = (f"класс {tclass}; выбран {selected['provider']}/"
                  f"{selected['model']} — {selected['reason']}")
    # Итоговый набор сработавших hard-фильтров (контракт фичи 26):
    # префиксы причин отсеянных кандидатов (data_policy, capabilities, ...).
    filters = sorted({b.split(":", 1)[0]
                      for c in candidates for b in (c.get("blocked") or [])})
    decision = dict(
        schema_version=SCHEMA_VERSION,
        task_id=task_id,
        role=role,
        mode=mode,
        policy_version=POLICY_VERSION,
        task_class=tclass,
        classification=cls,
        filters=filters,
        created_at=_now(),
        selected=selected,
        reason=reason,
        candidates=candidates,
    )
    if persist and task_id:
        try:
            save_decision(task_id, decision)
        except Exception:
            pass  # журнал не должен ломать вызов модели
    return decision


def _decisions_dir() -> Path:
    return config.META / "routing-decisions"


def _decision_path(task_id: str) -> Path:
    safe = re.sub(r"[^A-Za-z0-9_.-]", "_", task_id)[:120]
    return _decisions_dir() / f"{safe}.json"


def save_decision(task_id: str, decision: dict) -> None:
    """Последнее RouteDecision по задаче (атомарная запись)."""
    with _LOCK:
        path = _decision_path(task_id)
        path.parent.mkdir(parents=True, exist_ok=True)
        tmp = path.with_suffix(".tmp")
        tmp.write_text(json.dumps(decision, ensure_ascii=False, indent=2,
                                  sort_keys=True), encoding="utf-8")
        tmp.replace(path)


def load_decision(task_id: str) -> dict | None:
    try:
        return json.loads(_decision_path(task_id).read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return None


# --- Canary-конфиг владельца ------------------------------------------------

DEFAULT_CONFIG = {"schema_version": SCHEMA_VERSION, "enabled": False,
                  "canary_percent": 0}
# Малая доля задач: контракт фичи 26 (п.8) — canary с rollback при росте
# ошибок; больше 20% задач на канарейку не отдаём.
CANARY_MAX_PERCENT = 20


def _config_path() -> Path:
    return config.META / "routing-config.json"


def get_config() -> dict:
    try:
        data = json.loads(_config_path().read_text(encoding="utf-8"))
        if isinstance(data, dict):
            merged = dict(DEFAULT_CONFIG)
            merged.update(data)
            return merged
    except (OSError, ValueError):
        pass
    return dict(DEFAULT_CONFIG)


def save_config(*, enabled: bool | None = None,
                canary_percent: int | None = None,
                actor: str = "owner") -> dict:
    """Обновить canary-конфиг (только владелец — проверка на уровне API).

    canary_percent вне 0..CANARY_MAX_PERCENT — осознанный отказ (ValueError):
    расширение доли — решение владельца, а не молчаливое поведение."""
    with _LOCK:
        cfg = get_config()
        if enabled is not None:
            cfg["enabled"] = bool(enabled)
        if canary_percent is not None:
            pct = int(canary_percent)
            if not 0 <= pct <= CANARY_MAX_PERCENT:
                raise ValueError(
                    f"canary_percent должен быть в 0..{CANARY_MAX_PERCENT}, "
                    f"получено {pct}")
            cfg["canary_percent"] = pct
        if cfg["canary_percent"] == 0:
            cfg["enabled"] = False
        cfg["updated_at"] = _now()
        cfg["updated_by"] = str(actor)[:80]
        cfg["schema_version"] = SCHEMA_VERSION
        _config_path().parent.mkdir(parents=True, exist_ok=True)
        tmp = _config_path().with_suffix(".tmp")
        tmp.write_text(json.dumps(cfg, ensure_ascii=False, indent=2,
                                  sort_keys=True), encoding="utf-8")
        tmp.replace(_config_path())
        return cfg


def canary_active(task_id: str) -> bool:
    """Попадает ли задача в canary-долю (детерминированно по task_id)."""
    if not task_id:
        return False
    cfg = get_config()
    if not cfg.get("enabled") or int(cfg.get("canary_percent") or 0) <= 0:
        return False
    bucket = zlib.crc32(str(task_id).encode("utf-8")) % 100
    return bucket < int(cfg["canary_percent"])


# --- Rollback при регрессии canary ------------------------------------------

def _shadow_rows(path: Path | None = None) -> list[dict]:
    shadow = path or model_router._shadow_path()
    try:
        lines = shadow.read_text(encoding="utf-8").splitlines()
    except OSError:
        return []
    rows = []
    for line in lines:
        try:
            rows.append(json.loads(line))
        except ValueError:
            continue
    return rows


def canary_stats(path: Path | None = None) -> dict:
    """Сравнение ok-rate canary-вызовов с базой (shadow/боевой путь)."""
    canary = [r for r in _shadow_rows(path) if r.get("mode") == "canary"]
    base = [r for r in _shadow_rows(path) if r.get("mode") != "canary"]
    def _rate(rows: list[dict]) -> dict:
        calls = len(rows)
        oks = sum(1 for r in rows if r.get("ok"))
        return dict(calls=calls,
                    ok_rate=round(oks / calls, 2) if calls else None)
    return dict(canary=_rate(canary), baseline=_rate(base))


def maybe_rollback(min_calls: int = 10, margin: float = 0.15,
                   path: Path | None = None) -> dict:
    """Rollback canary при регрессии: ok-rate canary ниже базы на margin
    и более при min_calls вызовах — canary выключается автоматически,
    решение фиксируется в конфиге (actor=auto-rollback)."""
    stats = canary_stats(path)
    canary, baseline = stats["canary"], stats["baseline"]
    if (canary["calls"] >= min_calls and canary["ok_rate"] is not None
            and baseline["ok_rate"] is not None
            and canary["ok_rate"] < baseline["ok_rate"] - margin):
        save_config(enabled=False, canary_percent=0, actor="auto-rollback")
        return dict(rolled_back=True, reason="ok-rate canary ниже базы",
                    stats=stats)
    return dict(rolled_back=False, stats=stats)
