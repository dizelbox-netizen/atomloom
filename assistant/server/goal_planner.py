"""Intelligent Planner (PLAN, фаза 2 задания 2026-12-02-T2397) — выбор
режима выполнения, Skills, агентов и инструментов поверх существующих
реестров (plan.classify_task, store.list_skills, compute.hint_for_plan),
без дублирования flow/workflow.

Контракт ExecutionPlan (задание §4.2):
- режим — plan.classify_task: критерии в коде, не длина текста; выбирается
  наиболее простой достаточный режим;
- Skills — Skill Discovery + Applicability Evaluation + Parameter
  Mapping: совпадение ключевых слов цели с тегами/названием/телом
  навыка, порог применимости (не запускать Skill из-за одного
  совпадения названия), бонус за накопленный опыт запусков;
- capabilities и агенты — детерминированный маппинг признаков сложности
  на caps очереди (mcp только у claude — CLAUDE.md «Возможности»);
- verification — критерии из GoalSpecification; измерение метрики
  остаётся привилегированным evaluate (тип goal_loop не выдумывает числа);
- approval points — human_guided-режим и внешние действия вне
  allowed_actions (assistant-013: контролируемые действия — по апруву).

Планировщик НЕ запускает этапы сам: исполнение остаётся у очереди задач
и flow (задание §19: не создавать дублирующие движки). План хранится в
run.plan цели и обогащает текст задачи-итерации.
"""
from __future__ import annotations

import re

from server import plan

# Порог применимости навыка: одиночное совпадение слова (вес 2) не
# выбирает навык — нужны 2+ ключевых слова или совпадение + опыт запусков.
SKILL_MATCH_THRESHOLD = 3
SKILL_MAX = 3

# Признак сложности -> capability; capability -> caps агентов очереди.
_CAPABILITY_MAP: tuple[tuple[str, str], ...] = (
    ("tools", "bash"),
    ("verification", "bash"),
    ("knowledge", "mcp"),
    ("uncertainty", "mcp"),
    ("data_volume", "compute"),
    ("parallel", "compute"),
)
_CAP_TO_AGENTS: dict[str, tuple[str, ...]] = dict(
    bash=("claude", "opencode", "codex"),
    mcp=("claude", "codex"),
    compute=("claude", "opencode", "codex"),
    web=("claude", "opencode", "codex"))


def _goal_tokens(text: str) -> list[str]:
    return [t for t in re.findall(r"[а-яёa-z0-9]{3,}", (text or "").lower())][:40]


def _skill_tokens(skill: dict) -> tuple[set, set]:
    """Токены названия/заголовка/тегов (вес x2) и тела навыка (вес x1)."""
    head = " ".join([
        str(skill.get("name") or "").replace("-", " ").replace("_", " "),
        str(skill.get("title") or ""),
        " ".join(str(t) for t in (skill.get("tags") or []))])
    return set(_goal_tokens(head)), set(_goal_tokens(str(skill.get("text") or "")))


def discover_skills(goal_text: str, limit: int = SKILL_MAX) -> list[dict]:
    """Skill Discovery + Applicability Evaluation: применимые включённые
    навыки с оценкой совпадения. Выключенные и deprecated/archived не
    участвуют; порог отсекает одиночное совпадение названия (§6)."""
    try:
        from server import store
        candidates = store.list_skills()
    except Exception:
        return []
    q = set(_goal_tokens(goal_text))
    scored: list[dict] = []
    for sk in candidates:
        if sk.get("enabled") is False:
            continue
        if str(sk.get("lifecycle") or "") in ("deprecated", "archived"):
            continue
        head, body = _skill_tokens(sk)
        score = 2.0 * len(q & head) + 1.0 * len(q & body)
        runs = sk.get("runs") or 0
        if isinstance(runs, int) and runs > 0:
            score += min(runs, 10) * 0.1  # историческое качество (§5.4)
        if score < SKILL_MATCH_THRESHOLD:
            continue
        params = {}
        for inp in (sk.get("inputs") or []):
            if isinstance(inp, dict) and inp.get("name"):
                params[str(inp["name"])] = inp.get("default")
        scored.append(dict(
            name=sk["name"], title=sk.get("title") or sk["name"],
            score=round(score, 2), runs=runs, params=params,
            verify_level=sk.get("verify_level")))
    scored.sort(key=lambda s: (-s["score"], s["name"]))
    return scored[:limit]


def select_capabilities(features: dict) -> tuple[list[str], list[str]]:
    """Capabilities по признакам classify_task и агенты, у которых такой
    cap есть. Детерминированно, без вызовов моделей."""
    caps: list[str] = []
    for feature, cap in _CAPABILITY_MAP:
        if feature in features and cap not in caps:
            caps.append(cap)
    agents: list[str] = []
    for cap in caps:
        for a in _CAP_TO_AGENTS.get(cap, ()):
            if a not in agents:
                agents.append(a)
    return caps, agents


def build_plan(doc: dict) -> dict:
    """ExecutionPlan для цели: режим, навыки, capabilities, агенты,
    проверка и точки согласования. Только чтение состояния — мутаций нет."""
    spec = doc.get("spec") or {}
    title = str(doc.get("title") or "")
    scope = str(doc.get("scope") or "")
    text = f"{title}\n{scope}".strip()

    cls = plan.classify_task(text)
    mode = cls["mode"]
    features = cls.get("features") or {}
    caps, agents = select_capabilities(features)

    skills = discover_skills(text)
    warnings: list[str] = []
    if not skills:
        warnings.append("подходящий Skill не найден — обычный воркфлоу задач")

    # Фаза 6 (Knowledge Integration): память неудач и отвергнутых решений
    # до выбора стратегии — навык/подход из памятки-неудачи не предлагается
    # без новых обстоятельств (§6.4)
    lessons: list[dict] = []
    try:
        from server import goal_knowledge
        lessons = goal_knowledge.lessons_for(text)
        skills, lesson_warnings = goal_knowledge.filter_skills(skills, lessons)
        warnings.extend(lesson_warnings)
        warnings.extend(lesson["title"][:150] for lesson in lessons
                        if lesson.get("kind") == "rejected")
    except Exception:
        lessons = []

    # ADAPT (фазы 3/5): после неудачной оценки ре-план получает контекст
    # неудачи — следующая итерация не повторяет идентичные действия (§4.6)
    last_eval = (doc.get("run") or {}).get("last_evaluation") or {}
    if isinstance(last_eval, dict) and last_eval.get("passed") is False:
        warnings.append(
            f"предыдущая итерация не достигла метрики "
            f"(observed={last_eval.get('observed_value')}, "
            f"note={str(last_eval.get('note') or '')[:240] or '—'}): "
            "скорректируйте подход — не повторяйте идентичные действия "
            "без новой информации")

    approval_points: list[str] = []
    if mode == "human_guided":
        approval_points.append(
            "режим human_guided: согласования по ходу итерации — вопрос "
            "владельцу перед каждым внешним действием")
    if "task.create" in (doc.get("allowed_actions") or []) and len(
            doc.get("allowed_actions") or []) == 1:
        approval_points.append(
            "в allowed_actions заявлено только task.create: любые внешние "
            "действия (коммиты, публикации, чужие системы) — по решению "
            "владельца (assistant-013)")
    if not doc.get("program") and doc.get("max_iterations") and doc["max_iterations"] <= 2:
        approval_points.append(
            f"лимит итераций {doc['max_iterations']}: исчерпание — решение "
            "владельца (needs_owner)")

    verification: list[str] = []
    for c in (spec.get("success_criteria") or []):
        if isinstance(c, dict) and c.get("statement"):
            verification.append(str(c["statement"]))
    verification.append(
        "результат итерации проходит автоперевалидацию results.verify_result "
        "(goal_loop), блокеры качества — quality.blocking")
    try:
        from server import compute as _compute
        hint = _compute.hint_for_plan(mode, features)
        if hint:
            warnings.append(f"compute-стратегия: {hint}")
    except Exception:
        pass

    # многоэтапное исполнение остаётся у flow (parallelize_task при
    # постановке задачи) — планировщик цели только помечает режим
    execution_note = ("этапы и параллелизм строит существующий flow "
                      "при постановке задачи-итерации") \
        if mode in ("plan_execute", "multi_agent", "parallel_compute") \
        else ""

    return dict(
        mode=mode,
        mode_label=cls.get("label") or mode,
        mode_reasons=list(cls.get("reasons") or []),
        execution=execution_note,
        skills=skills,
        capabilities=caps,
        agents=agents,
        knowledge=lessons,
        verification=verification,
        approval_points=approval_points,
        warnings=warnings,
        resources=dict(
            max_iterations=doc.get("max_iterations"),
            resource_budget=doc.get("resource_budget") or {},
            allowed_actions=list(doc.get("allowed_actions") or [])),
        complexity=dict(spec.get("complexity") or cls.get("score") and
                        dict(score=cls["score"]) or {}))


def iteration_hint(plan_doc: dict) -> str:
    """Человекопонятная врезка плана для текста задачи-итерации."""
    lines: list[str] = []
    lines.append(f"Режим: {plan_doc.get('mode_label') or plan_doc.get('mode')}")
    if plan_doc.get("skills"):
        lines.append(f"Применимые навыки: {names_safe(plan_doc)}")
    for w in (plan_doc.get("warnings") or [])[:2]:
        lines.append(f"Предупреждение: {w}")
    return "\n".join(lines)


def names_safe(plan_doc: dict) -> str:
    return ", ".join(s["name"] for s in (plan_doc.get("skills") or [])[:3])
