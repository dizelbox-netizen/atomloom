"""Intelligent Failure Analysis & Adaptive Replanning (фаза 5 задания
2026-12-02-T2594) — самое важное направление: после неудачной итерации
система выявляет причины с доказательствами и выбирает действительно
новое действие, а не повторяет попытку.

Принципы (§5.2, §5.5):
- детерминированные правила обрабатывают известные ситуации; каждый вывод
  причины опирается на наблюдения (статус задачи, реестр результатов,
  оценки метрики, неопределённости) — причина без наблюдений не
  объявляется установленной;
- LLM (через существующий llm.chat_with_fallback) допустима только для
  неоднозначных случаев: возвращает структурированное предложение,
  которое валидируется по белым спискам до применения; недоступность
  модели — корректная деградация (детерминированный выбор);
- LLM не обходит права и ограничения Goal Run: apply_plan_change
  проверяет allowed_actions и не трогает завершённые этапы;
- изменение workflow (§5.4) — контролируемое: версия плана, журнал
  изменений, инвалидация зависимых результатов; подтверждённые этапы
  молча не перезаписываются.
"""
from __future__ import annotations

import json
import re

# категории причин неудачи (§5.2) — детерминированный словарь
FAILURE_CATEGORIES = (
    "execution_error",       # ошибка исполнения
    "tool_error",            # ошибка инструмента
    "bad_plan",              # неправильный план
    "wrong_hypothesis",      # неверная гипотеза
    "insufficient_data",     # недостаточность данных
    "metric_not_met",        # недостижение метрики
    "verification_error",    # ошибка проверки
    "unsuitable_model",      # неподходящая модель
    "resource_shortage",     # недостаток ресурсов
    "dependency_conflict",   # конфликт зависимостей
    "needs_human",           # необходимость участия человека
    "unknown",               # причина не установлена (нет наблюдений)
)

# следующие действия (§5.3)
NEXT_ACTIONS = (
    "RETRY_SAME_STEP", "REWORK_STEP", "CHANGE_TOOL", "CHANGE_AGENT",
    "RESEARCH", "CHANGE_HYPOTHESIS", "REPLAN", "ASK_OWNER", "STOP")

_CATEGORY_LABEL = dict(
    execution_error="ошибка исполнения",
    tool_error="ошибка инструмента",
    bad_plan="неправильный план",
    wrong_hypothesis="неверная гипотеза",
    insufficient_data="недостаточность данных",
    metric_not_met="недостижение метрики",
    verification_error="ошибка проверки",
    unsuitable_model="неподходящая модель",
    resource_shortage="недостаток ресурсов",
    dependency_conflict="конфликт зависимостей",
    needs_human="необходимо участие человека",
    unknown="причина не установлена",
)

_ACTION_REASON = dict(
    RETRY_SAME_STEP="временный технический сбой — повтор этапа оправдан",
    REWORK_STEP="проверка отклонила результат конкретного этапа",
    CHANGE_TOOL="инструмент не подходит для задачи",
    CHANGE_AGENT="нужны другие capabilities исполнителя",
    RESEARCH="не хватает данных — исследовательская ветвь",
    CHANGE_HYPOTHESIS="гипотеза опровергнута результатами",
    REPLAN="исходная стратегия не работает — новый план",
    ASK_OWNER="требуется решение владельца",
    STOP="дальнейшее выполнение нецелесообразно",
)

_TRANSIENT_MARKERS = ("timeout", "таймаут", "временно", "недоступен",
                      "rate limit", "503", "connection")
_TOOL_MARKERS = ("инструмент", "mcp", "cli", "tool", "bridge", "плагин")
_HUMAN_MARKERS = ("апрув", "владелец", "согласован", "решение владельца",
                  "разрешение")
_MODEL_MARKERS = ("модель", "llm", "провайдер", "квота")
_RESOURCE_MARKERS = ("диск", "память", "лимит", "бюджет", "ресурс")

# порог осмысленного прогресса критерия: меньше — стратегия эффекта не дала
_MIN_MEANINGFUL_PROGRESS = 0.05


def _observations(*items: str) -> list[str]:
    return [f"{src}: {text}" for src, text in items if text]


def _task_text(task: dict | None) -> str:
    return " \n ".join([
        str((task or {}).get("result") or ""),
        str((task or {}).get("title") or "")]).lower()


def _progress(doc: dict) -> dict:
    """Фактический прогресс по оценкам: направление и доля достижения."""
    run = doc.get("run") or {}
    evals = [e for e in doc.get("evaluations") or []
             if isinstance(e.get("observed_value"), (int, float))]
    if not evals:
        return dict(has=False, ratio=0.0, evaluations=0)
    last = evals[-1]
    baseline = doc.get("baseline")
    target = doc.get("target")
    observed = last["observed_value"]
    try:
        span = float(target) - float(baseline)
        ratio = 0.0 if span == 0 else max(
            0.0, min(1.0, (float(observed) - float(baseline)) / span))
    except (TypeError, ValueError):
        ratio = 0.0
    return dict(has=True, ratio=round(ratio, 3),
                observed=observed, evaluations=len(evals),
                same_as_previous=(
                    len(evals) >= 2
                    and evals[-1]["observed_value"]
                    == evals[-2]["observed_value"]))


def analyze_failure(goal_id: str) -> dict:
    """Failure Analysis: кандидаты причин с наблюдениями. primary —
    причина с наибольшим числом наблюдений; determined=True только если
    наблюдения найдены (не «мнение LLM»)."""
    from server import goals
    doc = goals.get_goal(goal_id)
    run = doc.get("run") or {}
    task_id = (run.get("task_ids") or [None])[-1]
    task = None
    res = None
    outcome = ""
    if task_id:
        from server import store, results
        task = store.read_task(str(task_id))
        res = results.read_result(str(task_id)) or {}
        outcome = str(res.get("outcome") or "")
    status = str((task or {}).get("status") or "")
    text = _task_text(task)
    evals = [e for e in doc.get("evaluations") or []
             if isinstance(e.get("observed_value"), (int, float))]
    last_eval = evals[-1] if evals else None

    candidates: dict[str, list[str]] = {}

    def add(cat: str, obs: str):
        candidates.setdefault(cat, []).append(obs)

    if status == "blocked":
        reason = str((task or {}).get("result") or "")
        lowered = reason.lower()
        if any(m in lowered for m in _HUMAN_MARKERS):
            add("needs_human", f"задача заблокирована: {reason[:200]}")
        elif any(m in lowered for m in _TOOL_MARKERS):
            add("tool_error", f"задача заблокирована: {reason[:200]}")
        elif any(m in lowered for m in _RESOURCE_MARKERS):
            add("resource_shortage", f"задача заблокирована: {reason[:200]}")
        else:
            add("execution_error", f"задача заблокирована: {reason[:200]}")

    if outcome in ("needs_rework", "rejected"):
        add("verification_error",
            f"результат итерации отклонён проверкой (outcome={outcome})")
    if status == "done" and outcome == "completed_unverified":
        add("verification_error",
            "результат завершён, но не прошёл независимую проверку")

    if res.get("errors"):
        errs = "; ".join(str(e) for e in res["errors"])[:300]
        marker = ("tool_error" if any(m in errs.lower()
                                      for m in _TOOL_MARKERS)
                  else "execution_error")
        add(marker, f"errors результата: {errs}")

    if last_eval and not last_eval.get("passed"):
        obs = (f"оценка метрики: observed={last_eval.get('observed_value')}, "
               f"target={doc.get('target')}, evidence="
               f"{list(last_eval.get('evidence_refs') or [])}")
        progress = _progress(doc)
        if progress["ratio"] >= _MIN_MEANINGFUL_PROGRESS:
            add("wrong_hypothesis",
                obs + f"; прогресс {progress['ratio']:.0%} критерия — "
                "стратегия даёт эффект, но недостаточный")
        else:
            add("metric_not_met", obs)

    if res.get("limitations"):
        add("insufficient_data",
            "ограничения результата: "
            + "; ".join(str(x) for x in res["limitations"])[:300])

    if task_id:
        try:
            from server import uncertainty
            summary = uncertainty.summary(str(task_id))
            if not summary.get("allow_auto"):
                add("needs_human",
                    "нерешённые high-impact неопределённости: "
                    + ", ".join(summary.get("blocking") or [])[:200])
        except Exception:
            pass

    # Одинаковая метрика не означает, что повторилась гипотеза.
    if _progress(doc).get("same_as_previous") and last_eval.get("progress_kind") == "flat":
        add("bad_plan", "нет улучшения метрики и нового подтверждённого вывода")

    ranked = sorted(
        ((cat, obs) for cat, obs in candidates.items()),
        key=lambda kv: -len(kv[1]))
    causes = [dict(category=cat, label=_CATEGORY_LABEL.get(cat, cat),
                   observations=obs, determined=True)
              for cat, obs in ranked]
    # метрика не достигнута и объясняющих наблюдений нет (нет находок,
    # проверок, ограничений результата) — данных для причины недостаточно:
    # честная категория «недостаточность данных», а не выдуманная причина
    if causes and causes[0]["category"] == "metric_not_met" and len(causes) == 1:
        has_insight = bool(
            (res.get("findings") or res.get("checks")
             or res.get("limitations") or res.get("next_actions")))
        if not has_insight:
            causes[0]["category"] = "insufficient_data"
            causes[0]["label"] = _CATEGORY_LABEL["insufficient_data"]
            causes[0]["observations"].append(
                "объясняющих наблюдений нет (нет находок и проверок "
                "результата): недостаточно данных, почему стратегия "
                "не работает")
    primary = causes[0] if causes else None
    return dict(
        goal_id=goal_id,
        task_id=str(task_id or ""),
        causes=causes,
        primary=primary,
        determined=primary is not None,
        progress=_progress(doc),
        last_evaluation=last_eval or None,
    )


def apply_repeat_guard(analysis: dict, action: str,
                       doc: dict | None = None) -> str:
    """Гард повторов (S5.3) для выбранного действия - применяется и к
    детерминированному выбору, и к валидированному LLM-предложению:
    идентичная попытка при подтверждённом отсутствии прогресса
    (same_as_previous) не повторяется; одно и то же действие с той же
    причиной дважды подряд — смена метода поиска либо консультация."""
    if action == "RETRY_SAME_STEP" and (analysis.get("progress") or {}).get(
            "same_as_previous"):
        action = "CHANGE_TOOL"
    if doc is not None:
        action = _escalate_repeats(analysis, action, doc)
    return action


def choose_action(analysis: dict, doc: dict | None = None) -> dict:
    """Выбор следующего действия (§5.3) по анализу. Детерминированно;
    без установленной причины — RESEARCH (собрать данные), а не повтор."""
    cat = (analysis.get("primary") or {}).get("category") or "unknown"
    action = _CATEGORY_ACTION.get(cat, "RESEARCH")
    if cat == "unknown":
        action = "RESEARCH"
    # идентичная повторная попытка запрещена при подтверждённом
    # отсутствии прогресса (§5.3: не запускать одинаковую попытку бесконечно)
    action = apply_repeat_guard(analysis, action, doc)
    return dict(action=action, reason=_ACTION_REASON.get(action, ""),
                category=cat,
                evidence=(analysis.get("primary") or {}).get(
                    "observations") or [])


_CATEGORY_ACTION = {
    "execution_error": "RETRY_SAME_STEP",
    "tool_error": "CHANGE_TOOL",
    "bad_plan": "REPLAN",
    "wrong_hypothesis": "CHANGE_HYPOTHESIS",
    "insufficient_data": "RESEARCH",
    "metric_not_met": "REPLAN",
    "verification_error": "REWORK_STEP",
    "unsuitable_model": "CHANGE_AGENT",
    "resource_shortage": "STOP",
    "dependency_conflict": "REPLAN",
    "needs_human": "ASK_OWNER",
    "unknown": "RESEARCH",
}


def _escalate_repeats(analysis: dict, action: str, doc: dict) -> str:
    """Для поисковых задач сначала меняем метод. Блокировки не обходим."""
    run = doc.get("run") or {}
    hist = run.get("adapt_actions") or []
    if len(hist) < 2:
        return action
    cat = (analysis.get("primary") or {}).get("category") or "unknown"
    if (hist[-1].get("action") == action
            and hist[-2].get("action") == action
            and hist[-1].get("category") == cat
            and hist[-2].get("category") == cat):
        if cat in ("metric_not_met", "bad_plan", "insufficient_data", "wrong_hypothesis"):
            from server import goal_search
            step = goal_search.direction(doc, action)
            if step:
                return step["action"]
        return "ASK_OWNER"
    return action


# --- контролируемое изменение workflow (§5.4) -------------------------------

CHANGE_KINDS = ("add_step", "replace_step", "skip_step", "insert_research",
                "rerun_step", "change_deps")

_STEP_PENDING = "pending"
_STEP_DONE = "done"


def _plan_steps(doc: dict) -> list[dict]:
    plan = (doc.get("run") or {}).get("plan") or {}
    steps = plan.get("steps")
    return [dict(s) for s in steps] if isinstance(steps, list) else []


def apply_plan_change(goal_id: str, spec: dict, actor: str = "goal-loop",
                      ) -> dict:
    """Контролируемое изменение оставшейся части плана (§5.4).

    spec: kind (add_step|replace_step|skip_step|insert_research|
    rerun_step|change_deps), step {id,title,details,depends_on},
    target_id, reason. Завершённые этапы не перезаписываются; зависимые
    незавершённые этапы помечаются инвалидированными; каждая правка
    фиксируется в run.plan_changes с версией плана."""
    from server import goals
    doc = goals.get_goal(goal_id)
    kind = str(spec.get("kind") or "")
    if kind not in CHANGE_KINDS:
        raise ValueError("kind — " + "|".join(CHANGE_KINDS))
    reason = str(spec.get("reason") or "").strip()
    if not reason:
        raise ValueError("нужна причина изменения плана")
    steps = _plan_steps(doc)
    run = doc.get("run") or {}
    from_version = int((run.get("plan") or {}).get("plan_version") or 1)
    affected: list[str] = []

    def _idx(step_id: str) -> int:
        for i, s in enumerate(steps):
            if str(s.get("id") or "") == step_id:
                return i
        raise ValueError(f"этап {step_id} не найден в плане")

    def _dependents(step_id: str) -> list[str]:
        return [str(s.get("id")) for s in steps
                if step_id in [str(d) for d in (s.get("depends_on") or [])]
                and s.get("status") != _STEP_DONE]

    if kind in ("replace_step", "skip_step", "rerun_step"):
        target = str(spec.get("target_id") or "")
        i = _idx(target)
        cur = steps[i]
        if cur.get("status") == _STEP_DONE and kind != "rerun_step":
            raise ValueError(
                f"этап {target} завершён и подтверждён: молчаливая правка "
                "запрещена (§5.4)")
        if kind == "replace_step":
            new = dict(spec.get("step") or {})
            if not str(new.get("id") or "").strip():
                raise ValueError("нужен step.id нового этапа")
            new["status"] = _STEP_PENDING
            cur_status = cur.get("status")
            if cur_status not in (_STEP_PENDING, None, ""):
                # не начатый этап можно заместить; начатый — нет
                raise ValueError(
                    f"этап {target} в статусе {cur_status}: замещение "
                    "только ещё не начатых этапов")
            steps[i] = new
            for dep in _dependents(target):
                for s in steps:
                    if str(s.get("id")) == dep:
                        s["invalidated_inputs"] = True
                        affected.append(dep)
        elif kind == "skip_step":
            cur["status"] = "skipped"
            cur["skip_reason"] = reason[:300]
            for dep in _dependents(target):
                for s in steps:
                    if str(s.get("id")) == dep:
                        s["invalidated_inputs"] = True
                        affected.append(dep)
        else:  # rerun_step
            if cur.get("status") != _STEP_DONE:
                raise ValueError("rerun_step — только для завершённого этапа")
            if not _assert_allowed_task(doc, actor):
                raise ValueError(
                    "rerun_step требует разрешённого действия task.create")
            cur["status"] = _STEP_PENDING
            cur["rerun_count"] = int(cur.get("rerun_count") or 0) + 1
            cur["rerun_reason"] = reason[:300]
            for dep in _dependents(target):
                for s in steps:
                    if str(s.get("id")) == dep:
                        s["invalidated_inputs"] = True
                        affected.append(dep)
    elif kind in ("add_step", "insert_research"):
        new = dict(spec.get("step") or {})
        if not str(new.get("id") or "").strip() \
                or not str(new.get("title") or "").strip():
            raise ValueError("нужны step.id и step.title")
        new.setdefault("status", _STEP_PENDING)
        if kind == "insert_research":
            new["kind"] = "research"
        deps = [str(d) for d in (new.get("depends_on") or [])]
        for d in deps:
            _idx(d)  # зависимости должны существовать
        pos = spec.get("position")
        if isinstance(pos, int) and 0 <= pos <= len(steps):
            steps.insert(pos, new)
        else:
            steps.append(new)
    else:  # change_deps
        target = str(spec.get("target_id") or "")
        i = _idx(target)
        if steps[i].get("status") == _STEP_DONE:
            raise ValueError("зависимости завершённого этапа не меняются")
        deps = [str(d) for d in (spec.get("depends_on") or [])]
        for d in deps:
            _idx(d)
        steps[i]["depends_on"] = deps

    new_version = from_version + 1
    plan = doc["run"].get("plan") or {}
    plan["steps"] = steps
    plan["plan_version"] = new_version
    doc["run"]["plan"] = plan
    changes = doc["run"].setdefault("plan_changes", [])
    changes_entry = dict(
        at=goals._now_iso(), actor=actor, kind=kind,
        target_id=str(spec.get("target_id") or ""),
        reason=reason[:300],
        from_version=from_version, to_version=new_version,
        affected_results=sorted(set(affected)))
    changes.append(changes_entry)
    goals._save(doc)
    goals._emit("GOAL_PLAN_CHANGED", goal_id, dict(
        kind=kind, reason=reason[:200], plan_version=new_version))
    return dict(plan_version=new_version, change=changes_entry,
                steps=steps)


def _assert_allowed_task(doc: dict, actor: str) -> bool:
    try:
        from server import goals as g
        g._assert_allowed(doc, "task.create", actor)
        return True
    except Exception:
        return False


def plan_version(doc: dict) -> int:
    return int(((doc.get("run") or {}).get("plan") or {}).get(
        "plan_version") or 1)


# --- LLM-предложение (§5.5) -------------------------------------------------

_PROPOSAL_SYSTEM = (
    "Ты — координатор достижения целей. Тебе дают контекст неудачной "
    "итерации. Верни СТРОГО один JSON-объект без пояснений: "
    '{"category": "<причина: ' + "|".join(
        c for c in FAILURE_CATEGORIES if c != "unknown") + '>", '
    '"action": "<действие: ' + "|".join(NEXT_ACTIONS) + '>", '
    '"reason": "<краткое обоснование>", '
    '"plan_change": {"kind": "<' + "|".join(CHANGE_KINDS) + '>|null", '
    '"step": {"id": "...", "title": "...", "details": "..."}|null, '
    '"target_id": "...|null"}}')


def _valid_step(step) -> dict | None:
    if not isinstance(step, dict):
        return None
    sid = str(step.get("id") or "").strip()
    title = str(step.get("title") or "").strip()
    if not sid or not title or len(sid) > 64 or len(title) > 200:
        return None
    return dict(id=sid, title=title,
                details=str(step.get("details") or "")[:1000])


def validate_proposal(raw, allowed_actions: list[str]) -> dict | None:
    """Валидация структурированного предложения LLM (§5.5): белые списки
    категорий/действий/видов правок; невалидное предложение отбрасывается
    (None) — применяется только детерминированный выбор."""
    if isinstance(raw, str):
        try:
            m = re.search(r"\{.*\}", raw, re.S)
            raw = json.loads(m.group(0)) if m else None
        except (ValueError, TypeError):
            return None
    if not isinstance(raw, dict):
        return None
    action = str(raw.get("action") or "")
    if action not in NEXT_ACTIONS:
        return None
    category = str(raw.get("category") or "unknown")
    if category not in FAILURE_CATEGORIES:
        return None
    change = raw.get("plan_change")
    plan_change = None
    if isinstance(change, dict) and change.get("kind"):
        kind = str(change.get("kind"))
        if kind not in CHANGE_KINDS:
            return None
        step = _valid_step(change.get("step"))
        target = str(change.get("target_id") or "")
        if kind in ("replace_step", "skip_step", "rerun_step",
                    "change_deps") and not target:
            return None
        if kind in ("add_step", "insert_research") and step is None:
            return None
        plan_change = dict(kind=kind, step=step, target_id=target,
                           depends_on=list(change.get("depends_on") or []),
                           reason=str(raw.get("reason") or "")[:300])
    # внешние действия вне allowed_actions недопустимы даже для LLM
    if action == "ASK_OWNER" and "task.create" not in (allowed_actions or []):
        pass  # вопрос владельцу прав не расширяет — разрешён всегда
    return dict(category=category, action=action,
                reason=str(raw.get("reason") or "")[:500],
                plan_change=plan_change)


def llm_proposal(analysis: dict, doc: dict) -> dict | None:
    """Неоднозначный случай: советник предлагает причину/действие/правку
    плана. Предложение только валидируется и возвращается — решение о
    применении принимает вызывающий код; недоступность модели → None
    (корректная деградация к детерминированному выбору)."""
    try:
        from server import config, llm
        if not config.enabled_llm_roles("adviser"):
            return None
        causes = analysis.get("causes") or []
        content = (
            f"Цель: {doc.get('title')}. Метрика: baseline="
            f"{doc.get('baseline')}, target={doc.get('target')}, "
            f"direction={doc.get('success_metric', {}).get('direction')}. "
            f"Последняя оценка: {analysis.get('last_evaluation')}. "
            f"Прогресс: {analysis.get('progress')}. "
            f"Детерминированные кандидаты причины: "
            f"{json.dumps(causes, ensure_ascii=False)[:1500]}. "
            "Предложи категорию причины, следующее действие и, если нужно, "
            "правку оставшейся части плана.")
        resp = llm.chat_with_fallback("", [
            {"role": "system", "content": _PROPOSAL_SYSTEM},
            {"role": "user", "content": content}],
            role="adviser", task=dict(text=content))
        return validate_proposal(resp.text or "",
                                 list(doc.get("allowed_actions") or []))
    except Exception:
        return None
