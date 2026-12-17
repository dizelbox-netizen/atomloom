"""GoalSpecification (UNDERSTAND, фаза 1 задания 2026-12-02-T2397) —
единый структурированный контракт цели и критериев успеха поверх
существующих модулей (goals/plan/decisions), без новых платформ.

Что делает UNDERSTAND (задание §4.1): ожидаемый результат, проверяемые
критерии успеха, ограничения, неизвестные факты, оценка сложности и
релевантные подтверждённые решения. Всё детерминированно:

- ожидаемый результат и критерий — из валидированных полей цели
  (goals._validate гарантирует baseline/target/direction);
- сложность — plan.assess_complexity по заголовку и области;
- ограничения — allowed_actions, бюджет, срок, класс риска;
- неизвестные — отсутствующие некритичные поля (область, единица,
  срок); критические пробелы невозможны: валидация отклоняет цель без
  метрики. Лишних вопросов владельцу не задаём (§4.1);
- знания — decisions.search по ключевым словам: подтверждённые решения
  и отвергнутые подходы видны планировщику до первой итерации.

Хранение — опциональное поле spec в документе цели (schema_version не
меняется: старые цели без spec читаются как раньше, миграция не нужна).
"""
from __future__ import annotations

import re

from server import plan

_DIRECTION_WORD = dict(decrease="снизить", increase="повысить")

_STOP_TOKENS = frozenset((
    "цель", "цели", "задач", "метрик", "уменьшить", "увеличить",
    "снизить", "повысить", "нужно", "сделать", "достичь", "показатель"))


def _tokens(text: str) -> list[str]:
    """Ключевые слова запроса для поиска по реестру решений."""
    return [
        t for t in re.findall(r"[а-яёa-z0-9]{4,}", (text or "").lower())
        if t not in _STOP_TOKENS][:12]


def _knowledge_refs(text: str) -> list[dict]:
    """Релевантные решения/отвергнутые подходы (decisions.search) —
    чтение; сбой реестра не мешает созданию цели."""
    try:
        from server import decisions
        rows = decisions.search(query=" ".join(_tokens(text)), limit=3)
        return [
            dict(id=r.get("id"), topic=r.get("topic"),
                 status=r.get("status"),
                 already_decided=bool(r.get("already_decided")))
            for r in rows if r.get("id")]
    except Exception:
        return []


def build_spec(payload: dict, validated: dict) -> dict:
    """GoalSpecification: сборка контракта цели UNDERSTAND. payload —
    исходный запрос владельца (опциональные expected_result и
    success_criteria), validated — результат goals._validate."""
    title = validated["title"]
    scope = validated.get("scope") or ""
    text = f"{title}\n{scope}".strip()
    direction = validated["success_metric"]["direction"]
    unit = validated["success_metric"].get("unit") or ""
    unit_s = f" {unit}" if unit else ""
    baseline, target = validated["baseline"], validated["target"]
    word = _DIRECTION_WORD.get(direction, direction)

    expected = str(payload.get("expected_result") or "").strip() or (
        f"{title}: {word} метрики{unit_s} с {baseline} до {target}"
        + (f" (область: {scope})" if scope else ""))

    criteria = [dict(
        criterion_id=validated["success_metric"]["criterion_id"],
        kind="metric",
        statement=(f"{word.capitalize()} до {target}{unit_s} "
                   f"(baseline {baseline}) — подтверждается только "
                   "evaluate с внешними доказательствами"))]
    for raw in (payload.get("success_criteria") or []):
        s = str(raw or "").strip()
        if s:
            criteria.append(dict(criterion_id="", kind="check", statement=s))

    constraints = [
        f"разрешённые действия: {', '.join(validated['allowed_actions'])}"]
    budget = validated.get("resource_budget") or {}
    for key, label in (("max_tasks", "задач"),
                       ("max_wallclock_s", "секунд работы"),
                       ("max_model_calls", "вызовов моделей")):
        if isinstance(budget.get(key), int):
            constraints.append(f"бюджет: не более {budget[key]} {label}")
    if validated.get("deadline"):
        constraints.append(f"срок: {validated['deadline']}")
    if validated.get("risk_class") and validated["risk_class"] != "low":
        constraints.append(f"класс риска: {validated['risk_class']}")

    unknowns: list[str] = []
    if not scope:
        unknowns.append("область работы (scope) не указана — планировщик "
                        "работает по формулировке цели")
    if not unit:
        unknowns.append("единица метрики не указана — критерий проверяется "
                        "по числу без размерности")
    if not validated.get("deadline") and not validated.get("program"):
        unknowns.append("срок достижения не указан — лимит итераций "
                        "остаётся единственной временной границей")

    return dict(
        expected_result=expected,
        success_criteria=criteria,
        constraints=constraints,
        unknowns=unknowns,
        complexity=dict(plan.assess_complexity(text)),
        knowledge_refs=_knowledge_refs(text))
