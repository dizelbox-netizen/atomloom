"""Управляющий тик целей (Autonomous Decision Loop, фаза 0 задания
2026-12-02-T2397) — первая вертикаль: OBSERVE → VERIFY → ADAPT поверх
существующих модулей, без новых платформ и дублирования.

Разрыв, закрытый модулем (аудит фазы 0): goals.py ждёт внешний evaluate,
никто не наблюдает за задачей-итерацией и не запускает проверку результата.
Тик переиспользует готовые механизмы:

- OBSERVE: статус задачи-итерации (store) и исход верификации результата
  (results.get_outcome);
- VERIFY: автоперевалидация результата с исходом verification_pending
  (results.verify_result — фикс фактов, не повышение до verified);
- ADAPT: заблокированная итерация или needs_rework → контролируемый
  переход прогона через goals.observe_run (needs_owner/событие timeline),
  без бесконечного порождения задач; после неудачной оценки (стадия
  planned, лимиты есть) тик сам запускает следующую ограниченную
  итерацию с контекстом неудачи — гейты: human_guided-план и нерешённые
  high-impact неопределённости (uncertainty.allow_auto) → needs_owner.

События — канонические GOAL_* через events.emit (outbox + WS). Вызов тика —
scheduler.tick (после maintenance_tick workflow), сбой не валит тик
планировщика (observability.record_fail). Измерение метрики по-прежнему
привилегированный вызов evaluate — тик не придумывает числа (правило
задания: не считать завершение задач доказательством достижения цели).
"""
from __future__ import annotations

from server import events, goals, results, store

_VERIFY_OUTCOMES = ("verified", "completed_unverified")


def _emit(etype: str, goal_id: str, payload: dict) -> None:
    try:
        events.emit(etype, task_id=None,
                    payload={"goal_id": goal_id, **payload})
    except Exception:
        pass  # наблюдение не должно падать на событии


def _current_task(doc: dict) -> tuple[str | None, dict | None]:
    run = doc.get("run") or {}
    ids = run.get("task_ids") or []
    if not ids:
        return None, None
    task_id = str(ids[-1])
    return task_id, store.read_task(task_id)


def _quality_blocking(task_id: str) -> list:
    """Незакрытые блокирующие проверки качества задачи-итерации."""
    try:
        from server import quality
        return quality.blocking(task_id)
    except Exception:
        return []


def goal_view(goal_id: str) -> dict:
    """Агрегированный вид цели для UI (фаза 7 задания T2594): карточка
    цели + текущая итерация + нормализованные результаты (подтверждённые
    и неудачные гипотезы) + причины перепланирования + бюджет + требуемые
    решения владельца. Чтение без мутаций; технические подробности не
    дублируются — главное, что происходит и почему (§7.1)."""
    doc = goals.get_goal(goal_id)
    view = goals._view(doc)
    task_id, task = _current_task(doc)
    iteration: dict = {"task_id": task_id, "status": "", "assignee": "",
                       "current_step": "", "result_outcome": "",
                       "verified": None, "blockers": []}
    if task:
        iteration["status"] = str(task.get("status") or "")
        iteration["assignee"] = str(task.get("assignee") or "")
        plan = task.get("plan") or []
        open_steps = [p for p in plan if isinstance(p, dict)
                      and not p.get("done")]
        if open_steps:
            iteration["current_step"] = str(open_steps[0].get("text") or "")
        res = results.read_result(task_id)
        if res:
            iteration["result_outcome"] = str(res.get("outcome") or "")
            iteration["verified"] = (iteration["result_outcome"] == "verified")
        iteration["blockers"] = [
            dict(id=c.get("id"), title=c.get("title"), status=c.get("status"))
            for c in _quality_blocking(task_id)]
    view["iteration"] = iteration

    run = doc.get("run") or {}
    plan_doc = run.get("plan") or {}

    # текущая стратегия и работающие агенты (§7.1)
    view["strategy"] = dict(
        mode=plan_doc.get("mode") or "",
        mode_label=plan_doc.get("mode_label") or plan_doc.get("mode") or "",
        skills=[s.get("name") for s in plan_doc.get("skills") or []
                if s.get("name")],
        agents=list(plan_doc.get("agents") or []),
        plan_version=plan_doc.get("plan_version") or 1)

    # подтверждённые результаты итераций (фаза 4: нормализованные сводки)
    confirmed: list[dict] = []
    try:
        from server import result_understanding
        for it in (result_understanding.build_goal_context(
                goal_id, limit_iterations=10).get("iterations") or []):
            if it.get("outcome") == "verified":
                confirmed.append(dict(task_id=it["task_id"],
                                      summary=it["summary"][:300]))
    except Exception:
        pass
    view["confirmed_results"] = confirmed

    # неудачные гипотезы: оценки с passed=False (факты, не мнения)
    view["failed_attempts"] = [
        dict(observed=e.get("observed_value"), target=doc.get("target"),
             note=str(e.get("note") or "")[:200], checked_at=e.get("checked_at"))
        for e in doc.get("evaluations") or []
        if isinstance(e, dict) and e.get("passed") is False]

    # причины перепланирования (§7.2: каждое событие ссылается на данные)
    view["replan_reasons"] = [
        dict(kind=c.get("kind"), reason=str(c.get("reason") or "")[:200],
             from_version=c.get("from_version"), to_version=c.get("to_version"))
        for c in run.get("plan_changes") or []]

    # оставшийся бюджет (§7.1)
    budget = doc.get("resource_budget") or {}
    view["budget"] = dict(
        iterations_used=len(run.get("task_ids") or []),
        max_iterations=doc.get("max_iterations"),
        max_tasks=budget.get("max_tasks"),
        elapsed_s=int(goals._run_elapsed_s(run)),
        wallclock_limit_s=budget.get("max_wallclock_s"))

    # решения владельца (§7.1): что именно нужно от владельца
    view["decisions_needed"] = (
        [str(run.get("next_action") or "")]
        if run.get("stage") == goals.RUN_NEEDS_OWNER else [])
    return view


def _adapt_needs_owner(doc: dict, next_action: str, detail: str,
                       payload: dict) -> None:
    changed = goals.observe_run(
        doc["goal_id"], stage=goals.RUN_NEEDS_OWNER,
        next_action=next_action, event="adapt_needs_owner", detail=detail)
    if changed:
        _emit("GOAL_NEEDS_OWNER", doc["goal_id"], payload)


def _adapt_goal(doc: dict) -> None:
    """ADAPT (фазы 3/5): цель не достигнута, лимиты итераций и бюджета
    ещё есть (evaluate уже проверил) — интеллектуальный анализ неудачи
    (goal_failure.analyze_failure: причины с наблюдениями) и выбор
    следующего действия из 9. Только подтверждённые наблюдениями причины
    считаются установленными; неоднозначный случай — LLM-предложение через
    Model Router с валидацией (недоступна — детерминированный выбор).
    ASK_OWNER/STOP → needs_owner; остальные действия — следующая
    ограниченная итерация с контекстом неудачи и правкой плана.
    Гейты автономности: human_guided-план и нерешённые high-impact
    неопределённости передаются владельцу."""
    goal_id = doc["goal_id"]
    run = doc.get("run") or {}
    if (run.get("plan") or {}).get("mode") == "human_guided":
        _adapt_needs_owner(
            doc,
            "план human_guided: адаптация и следующая итерация — по "
            "решению владельца",
            "mode=human_guided", {"reason": "human_guided plan"})
        return
    task_id, _task = _current_task(doc)
    if task_id:
        try:
            from server import uncertainty
            summary = uncertainty.summary(task_id)
            if not summary.get("allow_auto"):
                blocking = ", ".join(summary.get("blocking") or [])
                _adapt_needs_owner(
                    doc,
                    f"нерешённые high-impact неопределённости ({blocking}): "
                    "авто-адаптация заблокирована — нужны факты или решение "
                    "владельца",
                    f"task={task_id}",
                    {"reason": "uncertainty blocking", "task_id": task_id,
                     "blocking": summary.get("blocking") or []})
                return
        except Exception:
            pass  # реестр неопределённостей недоступен — не блокируем адаптацию

    # Фаза 5: анализ неудачи с наблюдениями + выбор действия
    action = None
    analysis = {}
    proposal = None
    try:
        from server import goal_failure
        analysis = goal_failure.analyze_failure(goal_id)
        action = goal_failure.choose_action(analysis, doc)
        proposal = goal_failure.llm_proposal(analysis, doc)
        if proposal and proposal.get("action"):
            # валидированное LLM-предложение уточняет детерминированный
            # выбор, но не расширяет права: гард повторов (§5.3)
            # применяется и к LLM-действию; правка плана применяется
            # только через apply_plan_change с проверками §5.4
            llm_action = goal_failure.apply_repeat_guard(
                analysis, str(proposal["action"]), doc)
            action = dict(action=llm_action,
                          reason=(proposal.get("reason")
                                  or action["reason"])[:300],
                          category=proposal.get("category")
                          or action.get("category"),
                          evidence=action.get("evidence") or [],
                          source="llm_proposal_validated")
            pc = proposal.get("plan_change")
            if pc and pc.get("kind"):
                try:
                    goal_failure.apply_plan_change(
                        goal_id, dict(kind=pc["kind"], step=pc.get("step"),
                                      target_id=pc.get("target_id"),
                                      depends_on=pc.get("depends_on") or [],
                                      reason=(pc.get("reason")
                                              or "LLM-предложение")[:300]),
                        actor="goal-loop")
                except Exception:
                    pass  # невалидная для текущего плана правка не применяется
    except Exception:
        pass  # анализ недоступен — прежнее поведение (контекст неудачи)

    note_parts: list[str] = []
    last = run.get("last_evaluation") or {}
    if last:
        note_parts.append(f"observed={last.get('observed_value')}"
                          + (f"; {str(last.get('note'))}"
                             if last.get("note") else ""))
    if action:
        primary = (analysis.get("primary") or {}) if analysis else {}
        ev = "; ".join((primary.get("observations")
                        or action.get("evidence") or [])[:2])
        note_parts.append(
            f"причина: {primary.get('label') or 'не установлена'}"
            + (f" ({ev[:200]})" if ev else "")
            + f"; действие: {action['action']} — {action['reason']}")
        try:
            run_doc = goals.get_goal(goal_id)
            run_doc["run"].setdefault("adapt_actions", []).append(dict(
                action=action["action"],
                category=action.get("category") or "",))
            goals._save(run_doc)
        except Exception:
            pass
    note = "; ".join(note_parts)
    # Фаза 6 (§6.2): опыт значимой итерации — в долговременную память
    # (pitfall, status=proposed: неподтверждённый вывод не становится
    # «проверенным знанием»)
    try:
        from server import goal_knowledge
        plan_doc = run.get("plan") or {}
        tools = [s.get("name") for s in plan_doc.get("skills") or []
                 if s.get("name")]
        goal_knowledge.record_lesson(
            goal_id,
            strategy=", ".join(tools) or str(plan_doc.get("mode") or
                                              "базовый воркфлоу"),
            outcome="failed",
            hypothesis=(doc.get("spec") or {}).get("expected_result") or "",
            observed=last.get("observed_value"),
            target=doc.get("target"),
            cause=(analysis.get("primary") or {}) if analysis else None,
            tools=tools,
            constraints=(doc.get("spec") or {}).get("constraints") or [],
            evidence_refs=list(last.get("evidence_refs") or []),
            task_class=str(doc.get("scope") or ""),
            actor="goal-loop")
    except Exception:
        pass  # запись опыта не блокирует адаптацию
    if action and action["action"] in ("ASK_OWNER", "STOP"):
        label = ("требуется решение владельца" if action["action"] == "ASK_OWNER"
                 else "выполнение остановлено как нецелесообразное")
        _adapt_needs_owner(
            doc, f"{note} → {label}", note[:200],
            {"reason": action["action"], "analysis": {
                k: analysis.get(k) for k in ("determined", "progress")
                if k in analysis}})
        return
    try:
        goals.next_iteration(goal_id, actor="goal-loop", note=note)
        _emit("GOAL_ADAPTED", goal_id,
              {"iteration": run.get("iteration"), "note": note[:200],
               "action": (action or {}).get("action", "")})
    except Exception as e:  # noqa: BLE001 — сбой адаптации не валит тик
        _adapt_needs_owner(
            doc, f"авто-адаптация не удалась: {e}. Решение владельца",
            str(e)[:200], {"reason": "adapt_failed", "error": str(e)[:200]})


def _observe_goal(doc: dict) -> None:
    goal_id = doc["goal_id"]
    run = doc.get("run") or {}
    if run.get("stage") in (goals.RUN_ACHIEVED, goals.RUN_NOT_ACHIEVED,
                            goals.RUN_NEEDS_OWNER):
        return  # терминальные стадии цикла не трогаем
    task_id, task = _current_task(doc)
    if not task_id or task is None:
        goals.observe_run(
            goal_id, stage=goals.RUN_NEEDS_OWNER,
            next_action=(f"задача итерации {task_id or '?'} недоступна: "
                         "решение владельца"),
            event="iteration_lost", detail=f"task={task_id or '?'}")
        _emit("GOAL_NEEDS_OWNER", goal_id,
              {"reason": "iteration task missing", "task_id": task_id})
        return

    status = str(task.get("status") or "")
    outcome = results.get_outcome(task_id)

    # ADAPT: итерация заблокирована — цель не продолжает молча
    if status == "blocked":
        reason = str(task.get("result") or "")[:300] or "причина не указана"
        goals.observe_run(
            goal_id, stage=goals.RUN_NEEDS_OWNER,
            next_action=(f"итерация заблокирована: {reason}. Решение "
                         "владельца — возобновить задачу, скорректировать "
                         "цель или закрыть как не достигнутую"),
            event="iteration_blocked", detail=f"task={task_id}")
        _emit("GOAL_ITERATION_BLOCKED", goal_id,
              {"task_id": task_id, "reason": reason})
        _emit("GOAL_NEEDS_OWNER", goal_id,
              {"reason": "iteration blocked", "task_id": task_id})
        return

    # ADAPT (фаза 3): после неудачной оценки (лимиты есть, задача не
    # заблокирована) — тик сам запускает следующую ограниченную итерацию
    if run.get("stage") == goals.RUN_PLANNED:
        _adapt_goal(doc)
        return

    if status == "done":
        # VERIFY: автоперевалидация один раз — фикс фактов доказательств
        lowered = False
        if outcome == "verification_pending":
            try:
                vr = results.verify_result(task_id, by="goal-loop")
                lowered = bool(vr.get("lowered"))
                outcome = results.get_outcome(task_id)
            except Exception:
                pass  # нет результата в реестре — не наша фаза
        if lowered or outcome in ("needs_rework", "rejected"):
            # доработку запускает results/quality — цикл только фиксирует
            changed = goals.observe_run(
                goal_id, stage=goals.RUN_EXECUTING,
                next_action=(f"результат итерации отклонён проверкой "
                             f"({outcome or 'проблемы доказательств'}): "
                             "задача вернулась в доработку"),
                event="iteration_rework", detail=f"task={task_id}")
            if changed:
                _emit("GOAL_ITERATION_REWORK", goal_id,
                      {"task_id": task_id, "outcome": outcome})
        elif outcome in _VERIFY_OUTCOMES or outcome == "verification_pending":
            changed = goals.observe_run(
                goal_id, stage=goals.RUN_VERIFYING,
                next_action=("итерация завершена и проверена: требуется "
                             f"измерение метрики — evaluate цели {goal_id} "
                             "с доказательствами"),
                event="awaiting_evaluation", detail=f"task={task_id}")
            if changed:
                _emit("GOAL_WAITING_EVALUATION", goal_id,
                      {"task_id": task_id, "outcome": outcome})
        return

    # open/in_progress/scheduled — исполняется; стадия executing и так стоит
    if run.get("stage") != goals.RUN_EXECUTING:
        goals.observe_run(
            goal_id, stage=goals.RUN_EXECUTING,
            next_action="выполнить этап итерации и измерить метрику",
            event="stage_changed", detail=f"task={task_id}, status={status}")


def tick_goals() -> list[str]:
    """Один проход наблюдателя по активным целям. Возвращает goal_id
    целей, по которым зафиксировано изменение. Сбой одной цели не
    останавливает остальные."""
    touched: list[str] = []
    for doc in goals.goals_list():
        goal_id = str(doc.get("goal_id") or "")
        if doc.get("status") != goals.GOAL_ACTIVE:
            continue
        try:
            before = (doc.get("run") or {}).get("stage")
            _observe_goal(goals.get_goal(goal_id))
            after = (goals.get_goal(goal_id).get("run") or {}).get("stage")
            if before != after:
                touched.append(goal_id)
                _emit("GOAL_STAGE_CHANGED", goal_id,
                      {"from": before, "to": after})
        except Exception as e:  # noqa: BLE001 — тик переживает сбой цели
            try:
                from server import observability
                observability.record_fail(
                    "goals", f"сбой тика цели {goal_id}: {e}")
            except Exception:
                pass
    return touched
