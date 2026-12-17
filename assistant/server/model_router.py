"""Model Router (Этап 05, T517): выбор модели под задачу, а не round-robin.

Скоринг кандидатов по признакам задачи:
- сложность (длина/структура текста, признаки декомпозиции);
- категория (coding / research / extraction / ops — по тегам и ключевым словам);
- требования к инструментам (tool-calling) и структурированным ответам;
- безопасность (допустимые классы данных: локальные модели для чувствительных);
- доступность (readiness из model_registry: UNAVAILABLE исключаются);
- стоимость (простые задачи — дешёвые/локальные модели);
- историческая успешность (learning.predict_success как мягкий бонус);
- T704 (п.3.2): правило сложности — механические/шаблонные задачи →
  дешёвые локальные модели, многошаговые и reasoning → сильная модель;
  признаки сложности — из learning (len, importance, has_skill);
  пересмотр соответствия — раз в квартал (пункт 5.1).

Роутер по умолчанию НЕ меняет поведение системы: он отдаёт упорядоченный
список кандидатов (route/rank). Включение в боевой путь — осознанно
( ASSISTANT_MODEL_ROUTER=1 ), до того вызовы идут прежним порядком ролей.
"""
from __future__ import annotations

import json
import os
import re
import time

from server import config, learning, model_registry

# Категории задач: определяются по ключевым словам/тегам, признак грубый,
# но детерминированный и покрытый тестами.
CATEGORY_KEYWORDS = {
    "coding": ("код", "тест", "рефактор", "bug", "фикс", "python", "api",
               "реализу", "модул", "деплой", "сервис"),
    "research": ("найди", "исследу", "изучи", "проанализир", "сравни",
                 "поиск", "опрос", "мониторинг"),
    "extraction": ("извлек", "вытащи", "собери данные", "таблиц", "парс",
                   "выгрузк", "список"),
    "ops": ("перезапусти", "лог", "метрик", "алерт", "инцидент", "дежурств",
            "диагностик", "статус"),
    "communication": ("напиши", "отправь", "сообщ", "анонс", "письм",
                      "чатзон", "ответь"),
}

# Чувствительные данные: локальным моделям можно больше, чем внешним.
SENSITIVE_KEYWORDS = ("секрет", "токен", "пароль", "ключ", "персональн",
                      "зарплат", "паспорт", "медиц")

# Максимальный «ценовой тир», допустимый для простых задач.
SIMPLE_MAX_COST_TIER = 2

# T704 (п.3.2 плана доработок): правило роутинга по сложности —
# механические/шаблонные задачи → дешёвые локальные модели; многошаговые
# и reasoning → сильная модель. Признаки сложности — из learning.features
# (len_*, importance_*, has_skill).
# Пересмотр соответствия — раз в квартал (пункт 5.1, навык «квартальный
# обзор фронтира» T700): сверять пороги с динамикой фронтира и llm-метриками
# (ok_rate, стоимость результата); свод правила —
# state/knowledge/model-routing-rule.md.
MECHANICAL_MAX_COST_TIER = 1    # механические — только дешёвые тир 0–1
MECHANICAL_CATEGORIES = ("extraction", "ops", "communication")
MECHANICAL_LOCAL_BONUS = 1.0    # локальная модель на шаблонной задаче
MECHANICAL_EXPENSIVE_PENALTY = -1.5  # дорогая на шаблонной — штраф
REASONING_MIN_COST_TIER = 2     # «сильная модель» — тир 2+
REASONING_BONUS = 1.0           # сильной модели на reasoning-задаче
REASONING_CHEAP_PENALTY = -1.0  # дешёвой на reasoning — штраф
RETRY_COST_WEIGHT = 3.0         # ожидаемый ретрай ≈ 3 тира стоимости


def enabled() -> bool:
    """Роутер включён в боевой путь? По умолчанию — нет (shadow)."""
    return os.environ.get("ASSISTANT_MODEL_ROUTER", "0").strip().lower() in (
        "1", "true", "yes", "on")


def classify(task: dict) -> dict:
    """Категория/сложность/требования задачи (детерминированно)."""
    text = str(task.get("text") or task.get("body") or "")
    low = text.lower()
    tags = {str(t).lower() for t in (task.get("tags") or [])}
    category = "general"
    for cat, kws in CATEGORY_KEYWORDS.items():
        if any(k in low for k in kws) or cat in tags:
            category = cat
            break
    n = len(text)
    if n >= 1500 or task.get("subtask") and task.get("stage_deps"):
        complexity = "high"
    elif n >= 400:
        complexity = "medium"
    else:
        complexity = "low"
    needs_tools = bool(task.get("needs")) or any(
        c in tags for c in ("mcp", "bash", "web"))
    sensitive = any(k in low for k in SENSITIVE_KEYWORDS)
    # T704 (п.3.2): признаки сложности — из learning.features (len,
    # importance, has_skill): многошаговые/reasoning (подзадачи с
    # зависимостями, длинный текст, высокая важность) → сильная модель;
    # механические/шаблонные (экземпляр навыка без многошаговости,
    # короткие задачи механических категорий) → дешёвые локальные.
    feats = learning.features(task)
    importance = str(task.get("importance") or "normal").lower()
    multi_step = (
        bool(task.get("subtask") and task.get("stage_deps"))
        or feats.get("len_long", 0.0) > 0
        or importance in ("high", "critical"))
    mechanical = (
        (feats.get("has_skill", 0.0) > 0 and not multi_step)
        or (feats.get("len_short", 0.0) > 0 and not multi_step
            and category in MECHANICAL_CATEGORIES))
    return dict(category=category, complexity=complexity,
                needs_tools=needs_tools, sensitive=sensitive,
                mechanical=mechanical, multi_step=multi_step)


def _candidate_score(cand: dict, cls: dict) -> tuple[float, str]:
    """Скоринг одного кандидата. Возврат (score, причина).

    score — чем больше, тем лучше (0..~10)."""
    passport = cand.get("passport") or {}
    readiness = (cand.get("readiness") or {}).get("state")
    reasons = []
    score = 0.0
    if readiness == "READY":
        score += 3.0
        reasons.append("подтверждённая готовность")
    elif readiness == "DEGRADED":
        score += 0.5
        reasons.append("готовность не подтверждена/частичные сбои")
    else:
        return -100.0, "недоступен: " + str(
            (cand.get("readiness") or {}).get("reason") or "UNAVAILABLE")
    observed = (cand.get("verified") or {}).get("observed") or {}
    ok_rate = observed.get("ok_rate")
    if ok_rate is not None:
        score += 2.0 * float(ok_rate)
        if ok_rate < 0.7:
            reasons.append(f"надёжность {ok_rate:.0%} — низкая")
    # стоимость: простые задачи — не самый дорогой тир
    cost_tier = int(passport.get("cost_tier") or 0)
    if cls["complexity"] == "low" and cost_tier > SIMPLE_MAX_COST_TIER:
        score -= 1.5
        reasons.append(f"дорогой для простой задачи (тир {cost_tier})")
    if cls["complexity"] == "high" and cost_tier >= 2:
        score += 1.0
        reasons.append("сложная задача — сильная модель уместна")
    # инструменты
    if cls["needs_tools"] and not passport.get("tools", False):
        return -100.0, "нет поддержки tool-calling, а задача требует"
    # безопасность: чувствительные данные — локальным моделям бонус,
    # внешним с публичным классом данных — штраф
    data_classes = passport.get("data_classes") or ()
    if cls["sensitive"]:
        if "local" in data_classes:
            score += 2.0
            reasons.append("чувствительные данные — локальная модель")
        if "public" in data_classes and "local" not in data_classes:
            score -= 1.0
            reasons.append("чувствительные данные внешнему провайдеру — риск")
    # T704 (п.3.2): правило роутинга по сложности. Метрика выбора —
    # ожидаемая полная стоимость результата (тир стоимости + ожидаемые
    # ретраи), а не цена токена: механические/шаблонные задачи → дешёвые
    # локальные модели, многошаговые и reasoning → сильная модель.
    expected_cost = cost_tier
    if ok_rate is not None:
        expected_cost += (1.0 - float(ok_rate)) * RETRY_COST_WEIGHT
    if cls.get("mechanical"):
        if expected_cost > MECHANICAL_MAX_COST_TIER:
            score += MECHANICAL_EXPENSIVE_PENALTY
            reasons.append(f"механическая задача — ожидаемая стоимость "
                           f"~{expected_cost:.1f} тира выше лимита "
                           f"{MECHANICAL_MAX_COST_TIER}")
        if "local" in data_classes:
            score += MECHANICAL_LOCAL_BONUS
            reasons.append("механическая/шаблонная задача — локальная модель")
    if cls.get("multi_step"):
        if cost_tier >= REASONING_MIN_COST_TIER:
            score += REASONING_BONUS
            reasons.append("многошаговая/reasoning задача — сильная модель")
        else:
            score += REASONING_CHEAP_PENALTY
            reasons.append("многошаговая/reasoning задача — дешёвая модель "
                           "рискует качеством")
    # скорость: длинные простые задачи — быстрее дешевле
    if cls["complexity"] == "low":
        speed_tier = int(passport.get("speed_tier") or 0)
        score += max(0, (2 - speed_tier)) * 0.25
    return score, "; ".join(reasons) or "базовое соответствие"


def rank(task: dict, role: str = "exec") -> list[dict]:
    """Упорядоченный список кандидатов для задачи (без вызовов моделей).

    Каждый элемент: provider, model, score, reason, readiness."""
    cls = classify(task)
    registry = model_registry.read_all()
    out = []
    for key, cand in registry.items():
        score, reason = _candidate_score(cand, cls)
        if score <= -100.0:
            continue
        # историческая успешность агента/провайдера — мягкий бонус
        try:
            hist = learning.predict_success(task, cand["provider"])
            score += hist
        except Exception:
            pass
        out.append(dict(provider=cand["provider"], model=cand["model"],
                        role=role, score=round(score, 3), reason=reason,
                        readiness=(cand.get("readiness") or {}).get("state"),
                        classification=cls))
    out.sort(key=lambda c: c["score"], reverse=True)
    return out


def route(task: dict, role: str = "exec") -> dict | None:
    """Лучший доступный кандидат или None (никого пригодного)."""
    ranked = rank(task, role)
    return ranked[0] if ranked else None


# --- assistant-008 (13.11, задача 2026-11-12-T747): достаточный путь и shadow --
# Shadow-режим task-based routing: предложение router сравнивается с
# фактическим путём (категория, сложность, предложенная пара, фактическая
# пара, успех, задержка) БЕЗ изменения боевого пути. Включение роутера
# в боевой путь — отдельно, после контрольных прогонов (ASSISTANT_MODEL_ROUTER).
# Секретность задаётся политикой: в журнал пишется только классификация
# и пары provider/model, текст задачи не пишется никогда.

SHADOW_ENV = "ASSISTANT_ROUTER_SHADOW"


def _shadow_path():
    """Файл shadow-журнала (как llm-metrics.jsonl — рост хвостом)."""
    return config.AUDIT / "router-shadow.jsonl"


def shadow_enabled() -> bool:
    """Shadow-запись включена? По умолчанию да, выключается владельцем."""
    return os.environ.get(SHADOW_ENV, "1").strip().lower() not in (
        "0", "false", "no", "off")


def sufficient_path(task: dict) -> dict:
    """Достаточный путь решения задачи (assistant-008, шаг 1).

    «Сначала простой достаточный путь»: прямой ответ / проверенный рецепт
    навыка / один агент / этапы с зависимостями / отдельный проверяющий.
    Пока классификация только для shadow-журнала: управление выбором
    исполнителя включается отдельно, после контрольных прогонов. Каждый
    переход объясняется конкретным ограничением задачи (reason)."""
    cls = classify(task)
    if cls.get("multi_step") or (task.get("subtask") and task.get("stage_deps")):
        return dict(path="staged",
                    reason="многошаговая задача / есть этапы с зависимостями")
    if task.get("skill") and cls.get("mechanical"):
        return dict(path="recipe",
                    reason="механическая задача — есть проверенный рецепт навыка")
    if cls.get("needs_tools"):
        return dict(path="agent",
                    reason="задача требует инструментов — один агент")
    if cls.get("sensitive") or str(task.get("importance") or "").lower() in (
            "high", "critical"):
        return dict(path="reviewed",
                    reason="риск (чувствительные данные / высокая важность) — нужен отдельный проверяющий")
    return dict(path="direct",
                reason="короткий запрос — прямой ответ без многоагентного цикла")


def shadow_record(task, role, order, used, model, suggested, ok, duration_ms,
                  mode: str = "shadow", fallbacks: list[dict] | None = None):
    """Shadow-запись (assistant-008, шаг 3): предложение router против
    фактического пути. Best-effort: сбой записи не ломает вызов модели.

    mode (фича 26, T1500): shadow — совет без изменения поведения;
    canary — перестановка для канареечной доли задач (server/routing).
    fallbacks (фича 26, п.6): причины переключения на следующего
    кандидата — [(provider, error)], без текста задачи и секретов."""
    if not task or not shadow_enabled():
        return
    try:
        cls = classify(task)
        path = sufficient_path(task)
        row = dict(
            ts=time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
            task_id=str(task.get("id") or ""),
            role=role,
            category=cls.get("category"),
            complexity=cls.get("complexity"),
            multi_step=bool(cls.get("multi_step")),
            mechanical=bool(cls.get("mechanical")),
            sensitive=bool(cls.get("sensitive")),
            path=path.get("path"),
            path_reason=path.get("reason"),
            suggested=(suggested.get("provider") + "/" + str(suggested.get("model"))
                       if suggested else ""),
            order=[str(r.get("provider")) + "/" + str(r.get("model") or "")
                   for r in (order or [])],
            used=(used + "/" + str(model) if used else ""),
            ok=bool(ok),
            duration_ms=int(duration_ms),
            mode=str(mode or "shadow"),
        )
        if fallbacks:
            # причины fallback: провайдер + класс ошибки, без секретов
            row["fallbacks"] = [
                dict(provider=str(f.get("provider") or "")[:80],
                     error=str(f.get("error") or "")[:200])
                for f in (fallbacks or [])]
        config.AUDIT.mkdir(parents=True, exist_ok=True)
        with _shadow_path().open("a", encoding="utf-8") as f:
            f.write(json.dumps(row, ensure_ascii=False, separators=(",", ":")) + "\n")
    except Exception:
        pass  # журнал не должен ломать вызов модели
