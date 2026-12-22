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

from datetime import datetime, timezone

from server import events, goal_program, goal_search, goals, results, store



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
        return quality.blocking(store.read_task(task_id) or {})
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
        iteration["result"] = str(task.get("result") or "")[:2000]
        iteration["status"] = str(task.get("status") or "")
        iteration["assignee"] = str(task.get("assignee") or "")
        iteration["current_step"] = view["search"]["current_step"]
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
        [view["search"]["reason"], view["search"]["question"]]
        if run.get("stage") == goals.RUN_NEEDS_OWNER else [])
    return view


def _adapt_needs_owner(doc: dict, next_action: str, detail: str,
                       payload: dict) -> None:
    changed = goals.observe_run(
        doc["goal_id"], stage=goals.RUN_NEEDS_OWNER,
        next_action=next_action, event="adapt_needs_owner", detail=detail)
    if changed:
        _emit("GOAL_NEEDS_OWNER", doc["goal_id"], {
            **payload, "title": doc["title"],
            "reason": f"{next_action[:155]} {goal_search.question(doc)[:140]}"})


def _adapt_goal(doc: dict, *, measure: bool = False) -> None:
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
                blocking = ", ".join(
                    item["statement"] for item in
                    uncertainty.list_uncertainties(task_id, unresolved=True)["items"]
                    if item.get("impact") == "high")[:250]
                _adapt_needs_owner(
                    doc,
                    f"Осталась существенная неопределённость. {blocking}",
                    f"task={task_id}",
                    {"reason": "uncertainty blocking", "task_id": task_id,
                     "blocking": summary.get("blocking") or []})
                return
        except Exception as exc:
            _adapt_needs_owner(doc, "Не удалось проверить ограничения задачи.",
                               str(exc)[:200], {})
            return

    if measure:
        if (not doc.get("program") and len(run["task_ids"]) >= doc["max_iterations"]) or goals._limit_stop(doc, run):
            _adapt_needs_owner(doc, "Нет измерения. Исчерпан лимит на дополнительную проверку.",
                               f"task={task_id}", {})
            return
        focus = "Восстановить измерение по артефактам завершённой задачи и независимо проверить его"
        goals.observe_run(goal_id, stage=goals.RUN_PLANNED, next_action=focus,
                          event="measurement_missing", detail=f"task={task_id}")
        try:
            goals.next_iteration(goal_id, actor="goal-loop", note=f"Нет оценки задачи {task_id}",
                                 choice=dict(action="MEASURE", focus=focus))
        except Exception as exc:
            _adapt_needs_owner(doc, "Не удалось поставить задачу проверки измерения.",
                               str(exc)[:200], {})
        return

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

    last = run.get("last_evaluation") or {}
    action = action or dict(action="RESEARCH", category="unknown")
    cat = action.get("category") or "unknown"
    primary = analysis.get("primary") or {}
    note = (f"observed={last.get('observed_value')}. {str(last.get('note') or '')[:300]} "
            f"причина: {primary.get('label') or 'не установлена'}")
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
            hypothesis=(last.get("report") or {}).get("hypothesis") or
                       (doc.get("spec") or {}).get("expected_result") or "",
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
    # Исполнитель может предложить несколько опытов. Проверяем один за раз,
    # сохраняя неиспользованные варианты на случай опровержения гипотезы.
    checks = doc["evaluations"]
    empty = last.get("progress_kind") == "flat"
    twice = empty and len(checks) >= 2 and checks[-2].get("progress_kind") == "flat"
    owner_input = (run.get("adapt_actions") or [{}])[-1].get("action") == "OWNER_INPUT"
    reason = ""
    if goal_program.decision_required(doc):
        reason = "Для следующего шага исполнителю нужен ваш ответ."
    elif action["action"] == "STOP" or (action["action"] == "ASK_OWNER" and (
            not doc.get("program") or cat == "needs_human")):
        reason = str(action.get("reason") or "Дальше нужен ваш выбор.")
    elif twice and not doc.get("program") and not owner_input and not goal_search.alternatives(doc):
        reason = "Две проверки подряд не улучшили показатель и не дали нового вывода с доказательствами."
    method = action["action"]
    if empty and cat in ("metric_not_met", "insufficient_data", "bad_plan", "unknown"):
        method = "RESEARCH"
    step = (goal_program.choose(doc) if doc.get("program")
            else goal_search.direction(doc, method))
    if reason or not step:
        _adapt_needs_owner(doc, reason or "Все предложенные подходы уже проверены.",
                           note[:200], {"reason": cat})
        return
    step["category"] = cat
    note += f". действие: {step['focus']}"
    try:
        goals.next_iteration(goal_id, actor="goal-loop", note=note, choice=step)
        _emit("GOAL_ADAPTED", goal_id,
              {"iteration": run.get("iteration"), "note": note[:200],
               "action": step["action"]})
    except goals.GoalError as exc:
        if exc.code not in ("bad_status", "bad_stage", "stale_iteration", "task_unavailable"):
            _adapt_needs_owner(doc, exc.message, exc.code, {})
    except Exception as exc:
        _adapt_needs_owner(doc, "Не удалось запустить следующий шаг.",
                           str(exc)[:200], {})


def _watch_progress(doc: dict, task: dict) -> None:
    """Heartbeat говорит о живом процессе, но не доказывает сделанную работу."""
    run = doc["run"]
    done = sum(1 for step in goal_search.plan_steps(task.get("plan")) if step.get("done"))
    checkpoint = run.get("checkpoint") or {}
    if done > checkpoint.get("done", 0):
        run["checkpoint"] = dict(done=done, at=goals._now_iso())
        run.pop("warning", None)
        goals._save(doc)
        return
    start = checkpoint.get("at") or run.get("step_started_at") or doc["updated_at"]
    if run.get("warning") or goals._run_elapsed_s(dict(started_at=start)) < 1800:
        return
    warning = "За последние 30 минут исполнитель не передал новый замер и не отметил ни одного пункта плана."
    run["warning"] = warning
    doc["revision"] += 1
    goals._append(doc, "progress_delayed", "goal-loop", warning)
    _emit("GOAL_PROGRESS_DELAYED", doc["goal_id"],
          {"title": doc["title"], "reason": warning, "task_id": task["id"]})


@goals._locked
def _observe_current(goal_id: str) -> None:
    doc = goals.get_goal(goal_id)
    if doc["status"] == goals.GOAL_ACTIVE:
        try:
            if doc.get("program"):
                goal_program.checkpoint(doc)
            _observe_goal(doc)
        except goals.GoalError as exc:
            if exc.code == "task_unavailable":
                return  # A second read just before dispatch failed. Retry on the next tick.
            _adapt_needs_owner(doc, exc.message, exc.code, {})


_REVIEW_STOP = "Отчёт не прошёл независимую проверку."


def _review_recovery(doc: dict, task: dict) -> dict | None:
    """A routing error permits a recheck. Exhausted reviews permit only new research."""
    from server import review
    run = doc["run"]
    if run["stage"] == goals.RUN_NEEDS_OWNER and run.get("next_action") not in (
            _REVIEW_STOP, goal_program.REVIEW_REQUIRED, goal_program.STALE_MEASUREMENT):
        return None
    tid = task["id"]
    pending = run.get("pending") or {}
    ev = pending.get("evaluation") or {}
    if ev.get("task_id") != tid or (ev.get("report") or {}).get("question_kind") == "owner":
        return None
    full = results.read_result_full(tid) or {}
    meta = full.get("meta") or {}
    outcome = (full.get("result") or {}).get("outcome")
    reason = meta.get("finalized_reason")
    if not meta.get("saved_by") or meta.get("evidence_problems"):
        return None
    if outcome == "verified":
        if task.get("auto_review_count", 0) <= pending.get("review_count", 0) + 1:
            return None
        try:
            goal_program._verified_report(doc, task, full)
        except goals.GoalError as exc:
            if exc.code != "stale_measurement":
                return None
            reason = exc.message
        else:
            return None
    elif outcome != "completed_unverified":
        return None
    elif reason == "ревью выполнено автором задачи":
        if not review.pick_reviewer(meta["saved_by"]):
            return None
        return dict(action="RECHECK", method="validation", recovery_reason=reason,
                    focus=(f"Перепроверить измерения задачи {tid} по исходным данным. "
                           "Её проверил сам автор, поэтому отчёт не засчитан. Сверь исправления, "
                           "испытай следующий доступный вариант без изменения критериев и передай "
                           "новый отчёт на независимую проверку."))
    # A review consumes a slot even if it did not request rework. Only the
    # review service's final decision and its own slot counter establish this.
    elif (reason != f"лимит итераций ревью ({review.MAX_REVIEWS_PER_TASK}) исчерпан"
          or task.get("auto_review_count", 0) < review.MAX_REVIEWS_PER_TASK):
        return None
    if not review.pick_reviewer(meta["saved_by"]):
        return None
    # Never reopen the exhausted task or select a proposal from its pending report.
    choice = goal_program.choose(doc, recovery=True)
    choice.update(action="NEW_RESEARCH", recovery_reason=reason)
    return choice


def _recover_research(doc: dict, task: dict) -> bool:
    """Try independent routes after a documented blocker. Never accept the lost measurement."""
    run = doc["run"]
    if not doc.get("program") or run.get("deferred_answer"):
        return False
    recovering = (run.get("adapt_actions") or [{}])[-1].get("action") in (
        "RECHECK", "NEW_SOURCE", "NEW_RESEARCH")
    tid = task["id"]
    if (task.get("status") not in ("done", "blocked")
            or (run.get("plan") or {}).get("mode") == "human_guided"
            or "task.create" not in doc.get("allowed_actions", [])):
        return False
    from server import checkpoints, quality, review, uncertainty
    if task["status"] == "blocked":
        handoff = task.get("handoff") or {}
        if (run["stage"] == goals.RUN_NEEDS_OWNER or run.get("pending")
                or handoff.get("research_blocker") not in ("missing_tool", "missing_data")
                or not handoff.get("run_id") or handoff["run_id"] != task.get("run_id")
                or not handoff.get("next_step") or store.has_pending_clarify(tid)):
            return False
        try:
            checkpoints.assert_complete(tid)
        except checkpoints.CheckpointConflict:
            return False
        choice = goal_program.choose(doc, recovery=True)
        if not (choice.get("candidate") or choice.get("from_report")):
            focus = ("Найти и проверить другой источник данных" if handoff["research_blocker"] == "missing_data"
                     else "Подобрать другой инструмент или собрать и проверить локальный прототип")
            choice = dict(method="validation", focus=focus)
        choice.update(action="NEW_SOURCE", rationale="Предыдущий подход не дал измерения. " +
                      ("Не хватило данных." if handoff["research_blocker"] == "missing_data"
                       else "Не хватило инструмента."))
    else:
        choice = _review_recovery(doc, task)
        if not choice:
            return False
    # A second automatic recovery must have a distinct, previously reviewed
    # option. Repeated self-review is a routing fault, not a new experiment.
    if recovering and (choice["action"] == "RECHECK" or
                       not (choice.get("candidate") or choice.get("from_report"))):
        return False
    focus = choice["focus"]
    choice["source_task"] = tid
    if (quality.blocking(task) or not uncertainty.summary(tid).get("allow_auto")
            or not review.enabled()):
        return False
    if stop := goals._limit_stop(doc, run):
        _adapt_needs_owner(doc, stop, tid, {})
        return True
    # The same task and its original report stay available for inspection.
    # Use normal budget, schedule and idempotency checks for the new task.
    when = goal_program.due(doc, datetime.now(timezone.utc))
    if run["stage"] != goals.RUN_PLANNED or run.get("waiting_until") != (when or None):
        run.update(stage=goals.RUN_PLANNED, next_action=focus, stage_since=goals._now_iso())
        run.pop("warning", None)
        run.pop("waiting_until", None)
        if when:
            run["waiting_until"] = when
        doc["revision"] += 1
        goals._append(doc, "review_recovery" if choice["action"] == "RECHECK" else "research_recovery",
                      "goal-loop", focus)
    if not when:
        goals.next_iteration(doc["goal_id"], actor="goal-loop", revision=doc["revision"], choice=choice)
    return True


def _observe_availability(doc: dict, tid: str, task: dict | None) -> bool:
    """Retry a missing read without replacing the task or losing the previous stage."""
    run = doc["run"]
    gap = run.get("task_read_gap") or {}
    if run["stage"] == goals.RUN_NEEDS_OWNER:
        # Earlier releases made even one failed read an irreversible owner
        # question. Recover only a matching, system-recorded loss of this task.
        last = (doc.get("timeline") or [{}])[-1]
        if not (task and task.get("id") == tid and last.get("actor") == "goal-loop"
                and last.get("event") == "iteration_lost" and last.get("detail") == f"task={tid}"
                and run.get("next_action") == f"задача итерации {tid} недоступна: решение владельца"):
            return True
        run.update(stage=goals.RUN_VERIFYING if run.get("pending") else goals.RUN_EXECUTING,
                   stage_since=goals._now_iso(), next_action="Задача снова доступна. Проверяю результат.")
    elif task is None or task.get("id") != tid:
        if gap.get("task_id") != tid:
            run["task_read_gap"] = dict(task_id=tid, since=goals._now_iso())
            doc["revision"] += 1
            goals._append(doc, "iteration_read_delayed", "goal-loop", f"task={tid}")
        return False
    elif not gap:
        return True
    run.pop("task_read_gap", None)
    doc["revision"] += 1
    goals._append(doc, "iteration_restored", "goal-loop", f"task={tid}")
    return True


def _observe_goal(doc: dict) -> None:
    goal_id = doc["goal_id"]
    run = doc.get("run") or {}
    task_id, task = _current_task(doc)
    if run.get("stage") in (goals.RUN_ACHIEVED, goals.RUN_NOT_ACHIEVED):
        return
    if task_id and not _observe_availability(doc, task_id, task):
        return
    if (run.get("stage") in (goals.RUN_NEEDS_OWNER, goals.RUN_PLANNED, goals.RUN_VERIFYING, goals.RUN_EXECUTING)
            and task and (run.get("pending") or task.get("status") == "blocked")
            and _recover_research(doc, task)):
        return
    if run.get("stage") == goals.RUN_NEEDS_OWNER:
        return  # терминальные стадии цикла не трогаем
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

    if run.get("deferred_answer") and doc.get("program"):
        if stop := goals._limit_stop(doc, run):
            _adapt_needs_owner(doc, stop, task_id, {})
        elif not goal_program.due(doc, datetime.now(timezone.utc)):
            goals.next_iteration(goal_id, actor="owner", note=run["deferred_answer"])
        return

    # ADAPT: итерация заблокирована — цель не продолжает молча
    if status in ("blocked", "failed", "dropped", "archived"):
        reason = str(task.get("result") or "Исполнитель не смог завершить проверку.")[:250]
        _adapt_needs_owner(doc, reason, f"task={task_id}", {"task_id": task_id})
        return

    if status == "waits_owner":
        return  # вопрос уже задан в задаче, не создавать конкурирующую итерацию
    if status != "done":
        _watch_progress(doc, task)
        if run.get("pending") and status in ("review", "in_progress"):
            return
        if run.get("stage") == goals.RUN_PLANNED:
            return  # evaluate до release: дождаться завершения и ревью
    elif doc.get("program") and run.get("pending"):
        if _quality_blocking(task_id):
            _adapt_needs_owner(doc, "Остались замечания к качеству отчёта.", task_id, {})
        elif outcome == "verified":
            try:
                goal_program.accept(doc, task)
            except goals.GoalError as exc:
                _adapt_needs_owner(doc, exc.message, exc.code, {})
        elif outcome in ("rejected", "needs_rework", "completed_unverified"):
            _adapt_needs_owner(doc, _REVIEW_STOP, task_id, {})
        elif goals._run_elapsed_s(dict(started_at=run.get("stage_since"))) >= 1800:
            _adapt_needs_owner(doc, "Задача завершена, но за 30 минут независимая проверка отчёта не началась.",
                               task_id, {})
        else:
            _watch_progress(doc, task)
        return
    elif run.get("stage") == goals.RUN_PLANNED:
        if doc.get("program") and (stop := goals._limit_stop(doc, run)):
            _adapt_needs_owner(doc, stop, task_id, {})
            return
        if doc.get("program") and not goal_program.decision_required(doc):
            when = goal_program.due(doc, datetime.now(timezone.utc))
            if when:
                if run.get("waiting_until") != when:
                    run["waiting_until"] = when
                    run["next_action"] = "Жду новых данных или следующего периода работы"
                    doc["revision"] += 1
                    goals._append(doc, "waiting_until", "goal-loop", when)
                return
        if outcome in ("needs_rework", "rejected") or _quality_blocking(task_id):
            _adapt_needs_owner(doc, "Проверка качества отклонила результат шага.",
                               f"task={task_id}", {})
        else:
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
        else:
            if (run.get("stage") == goals.RUN_VERIFYING and
                    goals._run_elapsed_s(dict(started_at=run.get("stage_since")
                                              or doc["updated_at"])) >= 600):
                # Одна независимая проверка вместо бесконечного ожидания evaluate.
                prior = run.get("adapt_actions") or []
                if (prior and prior[-1]["action"] == "MEASURE") or _quality_blocking(task_id):
                    _adapt_needs_owner(doc, "Не удалось получить проверяемое измерение.",
                                       f"task={task_id}", {})
                else:
                    _adapt_goal(doc, measure=True)
                return
            changed = goals.observe_run(
                goal_id, stage=goals.RUN_VERIFYING,
                next_action="Жду измерение метрики. Через 10 минут проверю, поступил ли отчёт.",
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
    # Если осталось мало общих слотов, сначала оцениваем варианты с большей отдачей.
    # Наблюдение и ревью ни одной цели при этом не пропускаем.
    for doc in sorted(goals.goals_list(), key=goal_program.priority, reverse=True):
        goal_id = str(doc.get("goal_id") or "")
        if doc.get("status") != goals.GOAL_ACTIVE:
            continue
        try:
            before = (doc.get("run") or {}).get("stage")
            _observe_current(goal_id)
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
