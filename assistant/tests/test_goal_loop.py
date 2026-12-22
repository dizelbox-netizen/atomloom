"""Управляющий тик целей (goal_loop, задание 2026-12-02-T2397, фаза 0).

Сценарии первой вертикали OBSERVE → VERIFY → ADAPT:
- итерация завершена, результат verification_pending → тик запускает
  автоперевалидацию (verify_result), после чего цель ждёт измерения
  метрики (awaiting_evaluation);
- повторный тик ничего не меняет (идемпотентность наблюдения);
- заблокированная итерация → needs_owner с причиной, без новой задачи;
- результат needs_rework → событие iteration_rework без дублей;
- evaluate по-прежнему единственный путь к achieved (тик не выдумывает
  метрику); рестарт состояния (чтение с диска) не теряет наблюдений.
"""
import json

import pytest

from server import config, events, goals, goal_loop, results, store


@pytest.fixture()
def env(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    # OUTBOX — модульная константа events.py: без патча события тестов
    # попали бы в живой outbox сервера
    monkeypatch.setattr(events, "OUTBOX", tmp_path / "meta" / "events.outbox.jsonl")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "RESULTS", tmp_path / "results")
    monkeypatch.setattr(config, "ARTIFACTS", tmp_path / "artifacts")
    monkeypatch.setattr(config, "CLAIMS", tmp_path / "claims")
    monkeypatch.setattr(config, "UNCERTAINTY", tmp_path / "uncertainty")
    monkeypatch.setattr(config, "ATTENTION", tmp_path / "attention")
    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    monkeypatch.setattr(config, "ROOT", tmp_path)
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS, config.LEASES, config.RESULTS,
              config.ARTIFACTS, config.CLAIMS, config.UNCERTAINTY,
              config.ATTENTION):
        d.mkdir(parents=True, exist_ok=True)
    return tmp_path


def _goal(**over):
    payload = dict(
        title="Уменьшить p95 latency на 25%",
        direction="decrease", baseline=400.0, target=300.0, unit="ms",
        max_iterations=3, allowed_actions=["task.create"],
        risk_class="low", scope="stg", owner="owner")
    payload.update(over)
    return goals.create_goal(payload)


def _active_goal(env, **over):
    doc = _goal(**over)
    started = goals.start_goal(doc["goal_id"])
    task_id = started["run"]["task_ids"][0]
    return doc["goal_id"], task_id


def _done_with_result(task_id, outcome="verification_pending"):
    # текст с 2+ цифрами: задача попадает под критерий ревью (review.py),
    # поэтому save_result сохраняет verification_pending до проверки
    store.update_task(task_id, status="done",
                      result="итерация выполнена: p95 = 350 мс")
    results.save_result(task_id, dict(
        summary="Метрика измерена, результат " + str(outcome),
        outcome=outcome), by="opencode")
    return results.get_outcome(task_id)


def test_done_iteration_goes_to_awaiting_evaluation(env):
    goal_id, task_id = _active_goal(env)
    _done_with_result(task_id, outcome="completed_unverified")

    touched = goal_loop.tick_goals()

    view = goal_loop.goal_view(goal_id)
    assert goal_id in touched
    assert view["run"]["stage"] == goals.RUN_VERIFYING
    assert "измерение метрики" in view["run"]["next_action"]
    assert view["iteration"]["task_id"] == task_id
    assert view["iteration"]["result_outcome"] in (
        "verification_pending", "completed_unverified", "verified")
    assert view["iteration"]["status"] == "done"
    assert view["status"] == goals.GOAL_ACTIVE


def test_tick_is_idempotent(env):
    goal_id, task_id = _active_goal(env)
    _done_with_result(task_id, outcome="completed_unverified")
    goal_loop.tick_goals()
    timeline_before = goals.timeline(goal_id)

    touched = goal_loop.tick_goals()

    assert touched == []
    assert goals.timeline(goal_id) == timeline_before


def test_verify_pending_runs_auto_verification(env):
    goal_id, task_id = _active_goal(env)
    _done_with_result(task_id, outcome="verification_pending")

    goal_loop.tick_goals()

    meta = results.read_result_full(task_id)["meta"]
    assert meta["last_verify"]["by"] == "goal-loop"
    assert meta["last_verify"]["accepted"] is True
    assert goal_loop.goal_view(goal_id)["run"]["stage"] == \
        goals.RUN_VERIFYING


def test_blocked_iteration_sets_needs_owner(env):
    goal_id, task_id = _active_goal(env)
    store.update_task(task_id, status="blocked",
                      result="нет доступа к стенду метрик")

    touched = goal_loop.tick_goals()

    view = goal_loop.goal_view(goal_id)
    assert goal_id in touched
    assert view["run"]["stage"] == goals.RUN_NEEDS_OWNER
    assert "нет доступа к стенду метрик" in view["run"]["next_action"]
    assert view["status"] == goals.GOAL_ACTIVE  # цель жива, ждёт владельца


def test_rework_outcome_recorded_once(env):
    goal_id, task_id = _active_goal(env)
    _done_with_result(task_id, outcome="needs_rework")

    goal_loop.tick_goals()
    goal_loop.tick_goals()

    events = [e["event"] for e in goals.timeline(goal_id)]
    assert events.count("iteration_rework") == 1
    view = goal_loop.goal_view(goal_id)
    assert view["run"]["stage"] == goals.RUN_EXECUTING


def test_tick_does_not_evaluate_metric(env):
    """Тик не выдумывает метрику: achieved ставит только evaluate."""
    goal_id, task_id = _active_goal(env)
    _done_with_result(task_id, outcome="verified")

    goal_loop.tick_goals()

    assert goal_loop.goal_view(goal_id)["status"] == goals.GOAL_ACTIVE
    with pytest.raises(goals.GoalError, match="источник измерения"):
        goals.evaluate_goal(goal_id, 280.0, ["task:" + task_id])
    goals.evaluate_goal(goal_id, observed_value=280.0,
                        evidence_refs=["task:" + task_id, "metrics:p95"], actor="owner")
    assert goals._view(goals.get_goal(goal_id))["status"] == \
        goals.GOAL_ACHIEVED


def test_paused_goal_ignored_and_terminal_stages_untouched(env):
    goal_id, task_id = _active_goal(env)
    goals.pause_goal(goal_id, actor="owner")
    _done_with_result(task_id, outcome="completed_unverified")

    assert goal_loop.tick_goals() == []

    goals.resume_goal(goal_id, actor="owner")
    goal_loop.tick_goals()
    goals.evaluate_goal(goal_id, observed_value=350.0,
                        evidence_refs=["task:" + task_id], actor="owner")
    goals.observe_run(goal_id, stage=goals.RUN_PLANNED,
                      next_action="тестовый переход", event="stage_changed")
    # needs_owner-стадия не перезаписывается тиком
    store.update_task(task_id, status="blocked")
    # после evaluate стадия planned; блокировка задачи должна переводить
    goal_loop.tick_goals()
    assert goal_loop.goal_view(goal_id)["run"]["stage"] == \
        goals.RUN_NEEDS_OWNER


def test_state_survives_reload(env):
    """Состояние цели на диске: тик после «перезапуска» (новое чтение)
    продолжает с того же места, дублей событий нет."""
    goal_id, task_id = _active_goal(env)
    _done_with_result(task_id, outcome="completed_unverified")
    goal_loop.tick_goals()
    doc = json.loads((config.META / "goals" / (goal_id + ".json"))
                     .read_text(encoding="utf-8"))
    assert doc["run"]["stage"] == goals.RUN_VERIFYING
    timeline_before = goals.timeline(goal_id)

    goal_loop.tick_goals()

    assert goals.timeline(goal_id) == timeline_before


# --- ADAPT (фаза 3): автономный ре-план между итерациями ---------------------

def _fail_evaluation(goal_id: str, task_id: str, note: str = "") -> None:
    goals.evaluate_goal(goal_id, observed_value=350.0,
                        evidence_refs=["task:" + task_id], actor="owner",
                        note=note)


def test_adapt_starts_next_iteration(env):
    """После неудачной оценки тик сам запускает следующую ограниченную
    итерацию (actor=goal-loop) с контекстом неудачи в тексте задачи."""
    goal_id, task_id = _active_goal(env)
    _done_with_result(task_id, outcome="verified")
    goal_loop.tick_goals()  # awaiting_evaluation
    _fail_evaluation(goal_id, task_id, note="первая гипотеза не сработала")
    assert goal_loop.goal_view(goal_id)["run"]["stage"] == goals.RUN_PLANNED

    touched = goal_loop.tick_goals()

    view = goal_loop.goal_view(goal_id)
    assert goal_id in touched
    assert view["run"]["stage"] == goals.RUN_EXECUTING
    assert len(view["run"]["task_ids"]) == 2
    new_task = store.read_task(view["run"]["task_ids"][-1])
    assert "Контекст адаптации" in new_task["text"]
    assert "350.0" in new_task["text"]
    assert "первая гипотеза не сработала" in new_task["text"]
    adapt = [e for e in goals.timeline(goal_id)
             if e["event"] == "iteration_started" and e["actor"] == "goal-loop"]
    assert len(adapt) == 1


def test_adapt_is_idempotent(env):
    """Повторный тик после адаптации не порождает лишних итераций."""
    goal_id, task_id = _active_goal(env)
    _done_with_result(task_id, outcome="verified")
    goal_loop.tick_goals()
    _fail_evaluation(goal_id, task_id)
    goal_loop.tick_goals()
    timeline_before = goals.timeline(goal_id)

    assert goal_loop.tick_goals() == []
    assert goals.timeline(goal_id) == timeline_before
    assert len(goal_loop.goal_view(goal_id)["run"]["task_ids"]) == 2


def test_adapt_blocked_by_uncertainty(env):
    """Нерешённая high-impact неопределённость блокирует авто-адаптацию:
    решение владельца, новую итерацию тик не создаёт."""
    from server import uncertainty

    goal_id, task_id = _active_goal(env)
    _done_with_result(task_id, outcome="verified")
    goal_loop.tick_goals()
    _fail_evaluation(goal_id, task_id)
    uncertainty.add_uncertainty(task_id, "источник метрики недоступен",
                                impact="high")

    goal_loop.tick_goals()

    view = goal_loop.goal_view(goal_id)
    assert view["run"]["stage"] == goals.RUN_NEEDS_OWNER
    assert "неопределённост" in view["run"]["next_action"]
    assert len(view["run"]["task_ids"]) == 1


def test_adapt_human_guided_waits_owner(env, monkeypatch):
    """План human_guided не адаптируется автономно — вопрос владельцу."""
    monkeypatch.setattr(goals, "_refresh_plan",
                        lambda doc: {"mode": "human_guided"})
    goal_id, task_id = _active_goal(env)
    _done_with_result(task_id, outcome="verified")
    goal_loop.tick_goals()
    _fail_evaluation(goal_id, task_id)

    goal_loop.tick_goals()

    view = goal_loop.goal_view(goal_id)
    assert view["run"]["stage"] == goals.RUN_NEEDS_OWNER
    assert "human_guided" in view["run"]["next_action"]
    assert len(view["run"]["task_ids"]) == 1


def test_adapt_respects_iteration_limit(env):
    """Авто-адаптация не превышает max_iterations: исчерпание лимита —
    needs_owner, тик задач не добавляет."""
    goal_id, task_id = _active_goal(env, max_iterations=2)
    _done_with_result(task_id, outcome="verified")
    goal_loop.tick_goals()
    _fail_evaluation(goal_id, task_id)
    goal_loop.tick_goals()  # адаптация: итерация 2 из 2
    assert len(goal_loop.goal_view(goal_id)["run"]["task_ids"]) == 2

    task2 = goal_loop.goal_view(goal_id)["run"]["task_ids"][-1]
    _done_with_result(task2, outcome="verified")
    goal_loop.tick_goals()
    _fail_evaluation(goal_id, task2)  # iteration=3 > max_iterations=2

    assert goal_loop.tick_goals() == []
    view = goal_loop.goal_view(goal_id)
    assert view["run"]["stage"] == goals.RUN_NEEDS_OWNER
    assert len(view["run"]["task_ids"]) == 2


def test_adapt_failure_context_in_replan(env):
    """Ре-план после неудачи содержит контекст: предупреждение планировщика
    в новой задаче-итерации (фазы 3/5, §4.6)."""
    goal_id, task_id = _active_goal(env)
    _done_with_result(task_id, outcome="verified")
    goal_loop.tick_goals()
    _fail_evaluation(goal_id, task_id, note="подход A не подтвердился")
    goal_loop.tick_goals()

    new_task = store.read_task(
        goal_loop.goal_view(goal_id)["run"]["task_ids"][-1])
    assert "не достигла метрики" in new_task["text"]
    assert "подход A не подтвердился" in new_task["text"]


def test_search_continues_on_evidence_and_never_repeats_a_candidate(env):
    gid, first = _active_goal(env, max_iterations=8)
    _done_with_result(first, "verified")
    goals.evaluate_goal(gid, 400, ["metrics:cache"], task_id=first, report=dict(
        hypothesis="Кэш", finding="При прогреве экономия 0 мс",
        alternatives=["Кэш!", "Сжатие", "Пакетная загрузка"]))
    goal_loop.tick_goals()
    run = goals.get_goal(gid)["run"]
    assert run["focus"] == "Сжатие"
    second = run["task_ids"][-1]
    _done_with_result(second, "verified")
    goals.evaluate_goal(gid, 400, ["metrics:zip"], task_id=second, report=dict(
        hypothesis="Сжатие", finding="CPU вырос на 12%", alternatives=["сжатие."]))
    goal_loop.tick_goals()
    view = goal_loop.goal_view(gid)
    assert view["run"]["focus"] == "Пакетная загрузка"
    assert view["progress"] == 0
    assert [e["progress_kind"] for e in view["search"]["history"]] == ["finding", "finding"]
    task = store.read_task(view["run"]["task_ids"][-1])
    assert "При прогреве экономия" in task["text"] and "CPU вырос" in task["text"]
    assert "публичные источники" in task["text"]


def test_two_empty_checks_prompt_consultation_before_budget_runs_out(env):
    gid, first = _active_goal(env, max_iterations=9)
    _done_with_result(first, "verified")
    goals.evaluate_goal(gid, 400, ["task:" + first])
    goal_loop.tick_goals()
    run = goals.get_goal(gid)["run"]
    assert run["adapt_actions"][-1]["action"] == "RESEARCH"
    second = run["task_ids"][-1]
    _done_with_result(second, "verified")
    goals.evaluate_goal(gid, 400, ["task:" + second], note="повтор")
    goal_loop.tick_goals()
    goal_loop.tick_goals()
    view = goal_loop.goal_view(gid)
    assert view["search"]["used"] == 2
    assert view["run"]["stage"] == goals.RUN_NEEDS_OWNER
    assert "Две проверки" in view["search"]["reason"]
    assert "?" in view["search"]["question"]


def test_live_task_is_not_duplicated_after_evaluate_or_silent_heartbeat(env):
    gid, first = _active_goal(env)
    store.update_task(first, status="in_progress")
    doc = goals.get_goal(gid)
    doc["run"]["step_started_at"] = "2001-01-01T00:00:00+00:00"
    goals._save(doc)
    goal_loop.tick_goals()
    goal_loop.tick_goals()
    assert [e["event"] for e in goals.timeline(gid)].count("progress_delayed") == 1
    goals.evaluate_goal(gid, 400, ["metrics:first"], task_id=first)
    goal_loop.tick_goals()
    assert goals.get_goal(gid)["run"]["task_ids"] == [first]
    _done_with_result(first, "verified")
    goal_loop.tick_goals()
    assert len(goals.get_goal(gid)["run"]["task_ids"]) == 2


def test_nested_plan_progress_advances_the_checkpoint(env):
    gid, tid = _active_goal(env, program={})
    assert "/api/tasks/<id>/plan" in store.read_task(tid)["text"]
    store.update_task(tid, status="in_progress")
    store.set_plan(tid, [dict(text="Исследование", children=["Собрать данные", "Проверить выборку"])])
    store.toggle_plan(tid, [0, 0], True)
    goal_loop.tick_goals()
    view = goal_loop.goal_view(gid)
    assert view["search"]["plan"][0]["children"][0]["done"]
    assert view["iteration"]["current_step"] == view["search"]["current_step"] == "Проверить выборку"
    assert view["search"]["completed_steps"] == view["run"]["checkpoint"]["done"] == 1
    assert not view["last_evaluation"]


def test_missing_measurement_gets_one_independent_check(env):
    gid, first = _active_goal(env, max_iterations=6)
    _done_with_result(first, "verified")
    goal_loop.tick_goals()

    def delay():
        doc = goals.get_goal(gid)
        doc["run"]["stage_since"] = "2001-01-01T00:00:00+00:00"
        goals._save(doc)
        goal_loop.tick_goals()
        return goals.get_goal(gid)["run"]

    run = delay()
    assert run["adapt_actions"][-1]["action"] == "MEASURE"
    _done_with_result(run["task_ids"][-1], "verified")
    goal_loop.tick_goals()
    stopped = delay()
    assert stopped["stage"] == goals.RUN_NEEDS_OWNER
    assert len(stopped["task_ids"]) == 2 and not stopped["last_evaluation"]


def _submit_research(gid, tid, *, value=380, refs=None, **details):
    store.update_task(tid, status="in_progress")
    report = dict(hypothesis="Гипотеза " + tid, finding="Наблюдение " + tid, verdict="supported")
    report.update(details)
    return goals.evaluate_goal(gid, value, refs or ["metrics:" + tid], task_id=tid,
                               actor="codex", report=report)


def _review_research(tid, monkeypatch, *, approve=True):
    from server import review
    monkeypatch.setattr(review, "pick_reviewer", lambda author: "claude")
    monkeypatch.setattr(config, "REVIEW_ENABLED", True)
    store.update_task(tid, status="done", result="Измерение 380")
    results.save_result(tid, {"summary": "Измерение 380"}, by="codex")
    rt = review.maybe_auto_review(store.read_task(tid), "codex")
    assert rt and rt.get("goal_report_hash")
    if approve:
        store.update_task(rt["id"], status="done")
        review.on_review_done(store.read_task(rt["id"]), "claude")
        assert results.get_outcome(tid) == "verified"
    return rt


def test_program_reviews_before_progress_then_builds_and_reuses_tool(env, monkeypatch):
    from server import goal_program
    gid, tid = _active_goal(env, program={"daily_tasks": 3})
    idea = dict(kind="tool", title="Парсер закупок", ref="metrics:" + tid, reason="Сравнить цены")
    submitted = _submit_research(gid, tid, opportunities=[idea])
    assert submitted["progress"] is None and not submitted["last_evaluation"]
    with pytest.raises(goals.GoalError, match="ожидает"):
        _submit_research(gid, tid)
    _review_research(tid, monkeypatch)
    goal_loop.tick_goals()
    doc = goals.get_goal(gid)
    assert doc["run"]["stage"] == goals.RUN_PLANNED
    assert doc["evaluations"][0]["observed_value"] == 380
    assert goal_program.history(doc)[0]["verified_by"] == "claude"
    goal_loop.tick_goals()
    second = goals.get_goal(gid)["run"]["task_ids"][-1]
    assert second != tid and store.read_task(second)["runner"] == "codex"
    assert "Парсер закупок" in store.read_task(second)["text"]
    with pytest.raises(goals.GoalError, match="файл с кодом"):
        _submit_research(gid, second)
    tool = env / "tool.py"
    tool.write_text("print(123)")
    ref = "file:" + str(tool)
    _submit_research(gid, second, refs=[ref], artifact=ref)
    _review_research(second, monkeypatch)
    goal_loop.tick_goals()
    goal_loop.tick_goals()
    doc = goals.get_goal(gid)
    assert doc["run"]["program"]["stats"]["tools"] == 1
    assert len(doc["run"]["task_ids"]) == 3
    assert ref in store.read_task(doc["run"]["task_ids"][-1])["text"]
    assert not doc["run"]["program"]["queue"]


def test_program_rejects_modified_report_and_late_evaluate(env, monkeypatch):
    gid, tid = _active_goal(env, program={})
    _submit_research(gid, tid, value=299)
    _review_research(tid, monkeypatch)
    doc = goals.get_goal(gid)
    doc["run"]["pending"]["evaluation"]["observed_value"] = 5
    goals._save(doc)
    with pytest.raises(goals.GoalError, match="до завершения"):
        goals.evaluate_goal(gid, 301, ["metrics:late"], task_id=tid,
                            report=dict(hypothesis="x", finding="y", verdict="rejected"))
    goal_loop.tick_goals()
    doc = goals.get_goal(gid)
    assert doc["run"]["stage"] == goals.RUN_NEEDS_OWNER and not doc["evaluations"]


def test_program_rework_supersedes_first_report(env, monkeypatch):
    gid, tid = _active_goal(env, program={})
    _submit_research(gid, tid, value=290)
    first = _review_research(tid, monkeypatch, approve=False)
    goal_loop.tick_goals()
    assert goals.get_goal(gid)["run"]["stage"] == goals.RUN_VERIFYING
    store.update_task(tid, status="in_progress", attempts=2)
    _submit_research(gid, tid, value=380, verdict="rejected")
    second = _review_research(tid, monkeypatch)
    assert second["goal_report_hash"] != first["goal_report_hash"]
    goal_loop.tick_goals()
    doc = goals.get_goal(gid)
    assert doc["status"] == "active" and doc["run"]["program"]["stats"]["rejected"] == 1
    assert [e["observed_value"] for e in doc["evaluations"]] == [380]


def test_rework_resubmission_allowed_in_needs_owner(env, monkeypatch):
    """Повторная сдача после отклонённого ревью: стадия needs_owner с
    pending-отчётом принимает исправленный evaluate (инвариант попыток
    держит prepare); терминальный needs_owner без pending остаётся закрыт."""
    gid, tid = _active_goal(env, program={})
    _submit_research(gid, tid, value=290)
    _review_research(tid, monkeypatch, approve=False)
    doc = goals.get_goal(gid)
    # сценарий инцидента: ревью отклонено — цикл остановился в needs_owner
    doc["run"]["stage"] = goals.RUN_NEEDS_OWNER
    doc["run"]["next_action"] = "Отчёт не прошёл независимую проверку."
    goals._save(doc)
    # доработка: попытка сменилась — исправленная оценка принимается
    store.update_task(tid, status="in_progress", attempts=2)
    resubmitted = _submit_research(gid, tid, value=380)
    assert goals.get_goal(gid)["run"]["stage"] == goals.RUN_VERIFYING
    assert resubmitted["run"]["pending"]["attempt"] == 2
    # без pending (лимиты, owner-стоп) сдача по-прежнему отклоняется
    doc = goals.get_goal(gid)
    doc["run"]["pending"] = None
    doc["run"]["stage"] = goals.RUN_NEEDS_OWNER
    goals._save(doc)
    store.update_task(tid, status="in_progress", attempts=3)
    with pytest.raises(goals.GoalError, match="уже учли"):
        goals.evaluate_goal(gid, 292, ["metrics:" + tid], task_id=tid,
                            report=dict(hypothesis="x", finding="y", verdict="rejected"))


def test_rework_resubmission_blocked_by_terminal_stop_over_pending(env, monkeypatch):
    """Находка ревью (T4190): терминальный стоп (бюджет времени) поверх
    живого pending-отчёта не открывается rework-гейтом — досдача
    по-прежнему требует решения владельца."""
    from datetime import datetime, timedelta, timezone
    gid, tid = _active_goal(env, program={})
    _submit_research(gid, tid, value=290)
    _review_research(tid, monkeypatch, approve=False)
    doc = goals.get_goal(gid)
    # сценарий находки: терминальный стоп поставлен поверх неотозванного
    # pending (goal_loop через observe_run pending не снимает)
    doc["run"]["stage"] = goals.RUN_NEEDS_OWNER
    doc["run"]["next_action"] = (
        "бюджет времени цели исчерпан (max_wallclock_s=1): решение владельца")
    doc["run"]["started_at"] = (datetime.now(timezone.utc) -
                                timedelta(seconds=60)).isoformat()
    doc["resource_budget"] = dict(max_wallclock_s=1)
    goals._save(doc)
    store.update_task(tid, status="in_progress", attempts=2)
    with pytest.raises(goals.GoalError, match="уже учли"):
        goals.evaluate_goal(gid, 380, ["metrics:" + tid], task_id=tid,
                            report=dict(hypothesis="x", finding="y",
                                        verdict="rejected"))


@pytest.mark.parametrize("basis,achieved", [("sandbox", False), ("backtest", False), ("actual", True)])
def test_program_profit_requires_real_measurement(env, monkeypatch, basis, achieved):
    from server import economic_evaluator
    gid, tid = _active_goal(env, program=dict(monthly_profit=100))
    _submit_research(gid, tid, value=300, economics=dict(
        basis=basis, month=economic_evaluator.closed_month(), revenue="101.15", costs="1.15", ref="metrics:" + tid))
    _review_research(tid, monkeypatch)
    goal_loop.tick_goals()
    view = goal_loop.goal_view(gid)
    assert (view["status"] == "achieved") is achieved
    assert (view["progress"] == 1) is achieved
    assert view["portfolio"]["economics"][basis]["net"] == 100


def test_program_wait_and_consultation_preserve_daily_and_weekly_limits(env, monkeypatch):
    from datetime import datetime, timedelta, timezone
    gid, tid = _active_goal(env, program={"daily_tasks": 1}, max_iterations=1)
    _submit_research(gid, tid, question="За какой период владелец может предоставить закрытый архив?",
                     question_kind="owner")
    _review_research(tid, monkeypatch)
    goal_loop.tick_goals()
    goal_loop.tick_goals()
    doc = goals.get_goal(gid)
    assert doc["run"]["stage"] == goals.RUN_NEEDS_OWNER
    goals.next_iteration(gid, note="Проверить 2024 год", revision=doc["revision"])
    goal_loop.tick_goals()
    doc = goals.get_goal(gid)
    state = doc["run"]["program"]
    assert len(doc["run"]["task_ids"]) == 1
    assert (datetime.fromisoformat(doc["run"]["waiting_until"]) -
            datetime.fromisoformat(state["window_start"])).days == 7
    before = datetime.now(timezone.utc) - timedelta(days=8)
    state.update(day_start=before.isoformat(), window_start=before.isoformat())
    goals._save(doc)
    goal_loop.tick_goals()
    goal_loop.tick_goals()
    run = goals.get_goal(gid)["run"]
    assert len(run["task_ids"]) == 2 and "waiting_until" not in run
    assert run["program"]["window_used"] == run["program"]["day_used"] == 1
    assert "Проверить 2024 год" in store.read_task(run["task_ids"][-1])["text"]


def test_program_monthly_checkpoint_once_during_cooldown(env, monkeypatch):
    from datetime import datetime, timedelta, timezone
    gid, tid = _active_goal(env, program={"months": 1})
    future = (datetime.now(timezone.utc) + timedelta(days=2)).isoformat()
    _submit_research(gid, tid, not_before=future)
    _review_research(tid, monkeypatch)
    goal_loop.tick_goals()
    doc = goals.get_goal(gid)
    doc["run"]["program"]["roadmap"][0]["at"] = goals._now_iso()
    goals._save(doc)
    goal_loop.tick_goals()
    goal_loop.tick_goals()
    run = goals.get_goal(gid)["run"]
    assert run["waiting_until"] == future
    assert [m["reviewed"] for m in run["program"]["summaries"]] == [1]
    assert len(run["task_ids"]) == 1


def test_program_and_reviewer_cannot_mutate_external_systems(env, monkeypatch):
    from server import policy
    gid, tid = _active_goal(env, program={})
    _submit_research(gid, tid)
    rt = _review_research(tid, monkeypatch, approve=False)
    for task_id in (tid, rt["id"]):
        ctx = policy.Context(kind="agent", task_id=task_id, agent="codex")
        policy.check_http_method(ctx, "GET")
        with pytest.raises(policy.PolicyDenied, match="Долгосрочная программа"):
            policy.check_http_method(ctx, "POST")
        with pytest.raises(policy.PolicyDenied):
            policy.check_mcp(ctx, "remote", "create_order", confirm=True)
        with pytest.raises(policy.PolicyDenied):
            policy.check(ctx, policy.CLASS_HIGH_RISK)


@pytest.mark.parametrize("question", ["", "Какой период взять?"])
def test_program_changes_method_after_inconclusive_reviews_without_inventing_questions(env, monkeypatch, question):
    gid, tid = _active_goal(env, program={"daily_tasks": 4}, max_iterations=8)
    methods = set()
    for i in range(3):
        _submit_research(gid, tid, verdict="inconclusive", question=question,
                         hypothesis="Один подход", finding="Данных по-прежнему недостаточно")
        _review_research(tid, monkeypatch)
        goal_loop.tick_goals()
        preview = goal_loop.goal_view(gid)["search"]
        goal_loop.tick_goals()
        run = goals.get_goal(gid)["run"]
        tid = run["task_ids"][-1]
        assert run["stage"] == "executing" and run["focus"] == preview["next_research"]
        assert run["last_evaluation"]["report"]["question"] == question
        methods.add(run["focus"])
    assert len(methods) == 3 and len(run["task_ids"]) == 4
    assert "Три проверки" in goal_loop.goal_view(gid)["search"]["research_reason"]
    assert not goal_loop.goal_view(gid)["decisions_needed"]
    _submit_research(gid, tid, verdict="inconclusive")
    _review_research(tid, monkeypatch)
    goal_loop.tick_goals()
    goal_loop.tick_goals()
    waiting = goal_loop.goal_view(gid)
    assert waiting["run"]["waiting_until"] and not waiting["decisions_needed"]
    assert waiting["search"]["used"] == 4 and not waiting["search"]["research_reason"]


def test_program_keeps_legacy_permissions_separate_from_handoff(env, monkeypatch):
    gid, tid = _active_goal(env, program={})
    request = "Разрешить доступ к закрытому источнику?"
    _submit_research(gid, tid, question=request)
    _review_research(tid, monkeypatch)
    store.update_task(tid, handoff=dict(next_step="Инструмент либо решение владельца по норме S1"))
    goal_loop.tick_goals()
    goal_loop.tick_goals()
    view = goal_loop.goal_view(gid)
    assert view["search"]["question"] == request and not view["search"]["suggestion"]
    assert view["run"]["stage"] == "needs_owner" and view["run"]["task_ids"] == [tid]


def test_legacy_mixed_question_does_not_block_a_separate_experiment(env, monkeypatch):
    gid, tid = _active_goal(env, program={"daily_tasks": 4})
    question = "Инструмент проверки по стакану либо решение владельца по норме S1?"
    _submit_research(gid, tid, question=question,
                     alternatives=["Согласовать снижение порога", "Проверить сигналы M15"])
    _review_research(tid, monkeypatch)
    goal_loop.tick_goals()
    goal_loop.tick_goals()
    run = goals.get_goal(gid)["run"]
    assert run["stage"] == "executing" and run["focus"] == "Проверить сигналы M15"
    assert not run["adapt_actions"][-1]["research_question"]
    assert "Не меняй критерии и лимиты" in store.read_task(run["task_ids"][-1])["text"]


def test_program_tests_the_local_tool_without_a_separate_list_of_options(env, monkeypatch):
    gid, tid = _active_goal(env, program={"daily_tasks": 4}, max_iterations=4)
    question = (f"Следующая итерация цели {gid}: инструмент проверки по стакану "
                "либо решение владельца по норме S1/закрытию минутного направления")
    _submit_research(gid, tid, question=question)
    _review_research(tid, monkeypatch)
    goal_loop.tick_goals()
    preview = goal_loop.goal_view(gid)["search"]
    assert preview["next_research"] == "инструмент проверки по стакану"
    assert not preview["question"]
    goal_loop.tick_goals()
    run = goals.get_goal(gid)["run"]
    second = run["task_ids"][-1]
    assert run["stage"] == "executing" and run["program"]["method"] == "tool"
    assert run["focus"] == preview["next_research"]
    assert "Создай локальный инструмент с тестами" in store.read_task(second)["text"]
    _submit_research(gid, second, question=question, verdict="inconclusive")
    _review_research(second, monkeypatch)
    goal_loop.tick_goals()
    goal_loop.tick_goals()
    run = goals.get_goal(gid)["run"]
    assert len(run["task_ids"]) == 3 and run["stage"] == "executing"
    assert run["focus"] != preview["next_research"] and "S1" not in run["focus"]


def test_program_review_failure_does_not_wait_forever(env):
    gid, tid = _active_goal(env, program={})
    _submit_research(gid, tid)
    store.update_task(tid, status="done")
    doc = goals.get_goal(gid)
    doc["run"]["stage_since"] = "2001-01-01T00:00:00+00:00"
    goals._save(doc)
    goal_loop.tick_goals()
    assert goals.get_goal(gid)["run"]["stage"] == "needs_owner"
    assert not goals.get_goal(gid)["evaluations"]


def test_program_deferred_answer_can_resume_after_a_blocked_task(env):
    gid, tid = _active_goal(env, program={"daily_tasks": 1})
    store.update_task(tid, status="blocked", result="Нужен доступ к данным")
    goal_loop.tick_goals()
    goals.next_iteration(gid, note="Взять открытые данные")
    goal_loop.tick_goals()
    doc = goals.get_goal(gid)
    assert doc["run"]["stage"] == "planned"
    assert doc["run"]["waiting_until"]
    doc["run"]["program"]["day_start"] = "2001-01-01T00:00:00+00:00"
    goals._save(doc)
    goal_loop.tick_goals()
    run = goals.get_goal(gid)["run"]
    assert run["stage"] == "executing" and len(run["task_ids"]) == 2
    assert "Взять открытые данные" in store.read_task(run["task_ids"][-1])["text"]


def test_verified_program_labels_feed_models_without_changing_goal_profit(env, monkeypatch):
    from server import goal_learning, goal_program, research_models
    gid, tid = _active_goal(env, program={"daily_tasks": 3})
    idea = dict(kind="algorithm", title="A", ref="metrics:" + tid, reason="Сравнить")
    with pytest.raises(goals.GoalError, match="выберите"):
        _submit_research(gid, tid, advance=True)
    _submit_research(gid, tid, opportunities=[idea])
    _review_research(tid, monkeypatch)
    goal_loop.tick_goals()
    goal_loop.tick_goals()
    doc = goals.get_goal(gid)
    second = doc["run"]["task_ids"][-1]
    source = "metrics:statement"
    ref = "metrics:bank"
    money = dict(basis="actual", month="2025-04", revenue=1000, costs=1100, ref=ref)
    with pytest.raises(goals.GoalError, match="два разных"):
        _submit_research(gid, second, refs=[ref],
                         source_checks=[dict(source=ref, ref=ref, confirmed=True)])
    with pytest.raises(goals.GoalError, match="фактическая"):
        _submit_research(gid, second, refs=[ref], candidate_economics=dict(money, basis="sandbox"))
    _submit_research(gid, second, refs=[source, ref], advance=False, candidate_economics=money,
                     source_checks=[dict(source=source, ref=ref, confirmed=True)])
    goal_learning.refresh()
    assert research_models.load(gid)["models"]["profit"]["samples"] == 0
    _review_research(second, monkeypatch)
    goal_loop.tick_goals()
    goal_learning.refresh()
    doc = goals.get_goal(gid)
    summary = goal_learning.snapshot(doc)
    labels = {m["key"]: m["samples"] for m in summary["models"]}
    assert labels["profit"] == labels["loss"] == labels["opportunity"] == labels["source"] == 1
    assert labels["stall"] == 2 and labels["sequence"] == 1
    assert not doc["run"]["program"]["economics"]
    assert goal_program.history(doc)[-1]["candidate_economics"]["net"] == -100
    revision = research_models.load(gid)["revision"]
    goal_learning.refresh()
    assert revision == research_models.load(gid)["revision"]


def test_program_tries_report_options_before_consulting(env, monkeypatch):
    gid, first = _active_goal(env, program={"daily_tasks": 5}, max_iterations=6)
    _submit_research(gid, first, verdict="rejected", question="Каким методом продолжить?",
                     alternatives=["Испытать другой источник", "Сравнить на контроле"])
    _review_research(first, monkeypatch)
    goal_loop.tick_goals()
    assert goal_loop.goal_view(gid)["search"]["next_research"] == "Испытать другой источник"
    goal_loop.tick_goals()
    run = goals.get_goal(gid)["run"]
    assert run["focus"] == "Испытать другой источник"
    second = run["task_ids"][-1]
    assert "Каким методом продолжить?" in store.read_task(second)["text"]
    _submit_research(gid, second, verdict="rejected", alternatives=["Испытать другой источник!"])
    _review_research(second, monkeypatch)
    goal_loop.tick_goals()
    goal_loop.tick_goals()
    run = goals.get_goal(gid)["run"]
    assert len(run["task_ids"]) == 3 and run["focus"] == "Сравнить на контроле"
    assert not any(t["event"] == "adapt_needs_owner" for t in goals.timeline(gid))


@pytest.mark.parametrize("kind", ["owner", "research"])
def test_program_respects_explicit_decisions_and_chooses_research(env, monkeypatch, kind):
    gid, tid = _active_goal(env, program={"daily_tasks": 3})
    _submit_research(gid, tid, question="Нужны другие данные?", question_kind=kind,
                     alternatives=["Отдельная выборка"] if kind == "owner" else [])
    _review_research(tid, monkeypatch)
    goal_loop.tick_goals()
    preview = goal_loop.goal_view(gid)["search"]["next_research"]
    assert bool(preview) == (kind == "research")
    goal_loop.tick_goals()
    run = goals.get_goal(gid)["run"]
    if kind == "owner":
        assert run["stage"] == goals.RUN_NEEDS_OWNER and run["task_ids"] == [tid]
    else:
        assert run["stage"] == goals.RUN_EXECUTING and len(run["task_ids"]) == 2
        assert "Нужны другие данные?" in store.read_task(run["task_ids"][-1])["text"]


def test_program_does_not_route_rejected_sales_or_criteria_as_free_text(env, monkeypatch):
    gid, tid = _active_goal(env, program={"daily_tasks": 4})
    options = ["Обратиться к клиентам", "Проверить прошлый проект", "Снизить норму S1",
               "Согласование с владельцем снижения нормы S1", "Проверить новую выборку"]
    rows = [dict(title=title, kind="sales" if i == 0 else "research", rejected=i == 1,
                 reason="Проверка", ref="metrics:" + tid) for i, title in enumerate(options[:3])]
    _submit_research(gid, tid, alternatives=options, opportunities=rows)
    _review_research(tid, monkeypatch)
    goal_loop.tick_goals()
    view = goal_loop.goal_view(gid)
    assert view["portfolio"]["queue"] == []
    assert view["search"]["options"] == [options[-1]]
    goal_loop.tick_goals()
    run = goals.get_goal(gid)["run"]
    assert run["focus"] == options[-1]
    assert run["stage"] == "executing"


def test_program_rechecks_self_review_once_without_accepting_result(env, monkeypatch):
    from server import leases, review
    gid, tid = _active_goal(env, program={"daily_tasks": 4}, max_iterations=4)
    _submit_research(gid, tid, value=280)
    rt = _review_research(tid, monkeypatch, approve=False)
    assert rt["review_author"] == "codex"
    assert goal_loop.goal_view(gid)["search"]["review"] == dict(id=rt["id"], status="open", assignee="")
    rt = store.update_task(rt["id"], runner="")
    assert not leases.eligible(rt, "codex#2", set())
    assert leases.eligible(rt, "claude#1", set())
    with pytest.raises(leases.LeaseHeld):
        leases.claim(rt["id"], "codex")
    with pytest.raises(leases.LeaseHeld):
        leases.claim(rt["id"], "codex#1", caps=set())
    # The previous server let an author through after unpinning.
    store.update_task(rt["id"], status="done")
    review.on_review_done(rt, "codex#1")
    goals.observe_run(gid, stage=goals.RUN_NEEDS_OWNER, next_action=goal_loop._REVIEW_STOP,
                      event="adapt_needs_owner")
    view = goal_loop.goal_view(gid)
    assert view["search"]["review_reason"] == "ревью выполнено автором задачи"
    assert not view["search"]["warning"]
    goal_loop.tick_goals()
    goal_loop.tick_goals()
    doc = goals.get_goal(gid)
    run = doc["run"]
    assert len(run["task_ids"]) == 2 and run["stage"] == "executing"
    assert run["unconfirmed"][0]["task_id"] == tid
    assert not doc["evaluations"] and not run.get("pending")
    assert run["program"]["window_used"] == 2
    second = run["task_ids"][-1]
    _submit_research(gid, second)
    rt = _review_research(second, monkeypatch, approve=False)
    review.on_review_done(rt, "codex")
    goal_loop.tick_goals()
    goal_loop.tick_goals()
    doc = goals.get_goal(gid)
    assert len(doc["run"]["task_ids"]) == 2 and doc["run"]["stage"] == "needs_owner"
    assert not doc["evaluations"]


def test_program_self_review_respects_limits_and_pauses(env, monkeypatch):
    from server import review
    gid, tid = _active_goal(env, program={"daily_tasks": 1}, max_iterations=4)
    _submit_research(gid, tid)
    rt = _review_research(tid, monkeypatch, approve=False)
    review.on_review_done(rt, "codex")
    goals.pause_goal(gid)
    goal_loop.tick_goals()
    assert goals.get_goal(gid)["run"]["task_ids"] == [tid]
    goals.resume_goal(gid)
    goal_loop.tick_goals()
    goal_loop.tick_goals()
    doc = goals.get_goal(gid)
    assert doc["run"]["waiting_until"] and doc["run"]["task_ids"] == [tid]
    assert sum(t["event"] == "review_recovery" for t in doc["timeline"]) == 1
    doc["run"]["program"]["day_start"] = "2001-01-01T00:00:00+00:00"
    goals._save(doc)
    goal_loop.tick_goals()
    assert len(goals.get_goal(gid)["run"]["task_ids"]) == 2


@pytest.mark.parametrize("cause", ["missing_data", "missing_tool"])
def test_program_tries_one_independent_route_for_documented_blocker(env, monkeypatch, cause):
    from server import checkpoints
    monkeypatch.setattr(config, "REVIEW_ENABLED", True)
    gid, tid = _active_goal(env, program={"daily_tasks": 4}, max_iterations=4)
    for _ in range(2):
        handoff = checkpoints.clean_handoff(dict(research_blocker=cause, next_step="Проверить архив"),
                                            store.read_task(tid))
        store.update_task(tid, status="blocked", result="Нет локальных файлов",
                          run_id="trial", handoff=dict(handoff, run_id="trial"))
        goal_loop.tick_goals()
        goal_loop.tick_goals()
        doc = goals.get_goal(gid)
        run = doc["run"]
        assert not doc["evaluations"] and len(run["task_ids"]) == 2
        assert run["program"]["day_used"] == 2
        if tid == run["task_ids"][0]:
            assert run["stage"] == "executing" and run["unconfirmed"][0]["task_id"] == tid
            tid = run["task_ids"][-1]
            assert "Проверить архив" in store.read_task(tid)["text"]
        else:
            assert run["stage"] == "needs_owner"


@pytest.mark.parametrize("cause,attempt", [("permission", "trial"), ("missing_data", "old")])
def test_program_cannot_use_unrelated_or_stale_handoff(env, monkeypatch, cause, attempt):
    monkeypatch.setattr(config, "REVIEW_ENABLED", True)
    gid, tid = _active_goal(env, program={})
    store.update_task(tid, status="blocked", run_id="trial",
                      handoff=dict(research_blocker=cause, run_id=attempt, next_step="Проверить архив"))
    goal_loop.tick_goals()
    run = goals.get_goal(gid)["run"]
    assert run["stage"] == "needs_owner" and run["task_ids"] == [tid]


def test_program_uses_distinct_reviewed_candidates_after_missing_data(env, monkeypatch):
    gid, tid = _active_goal(env, program={"daily_tasks": 7}, max_iterations=8)
    ideas = ["Проверить архив", "Сравнить контроль", "Испытать новую модель"]
    rows = [dict(kind="validation", title=title, reason="Доступны исходные данные", ref="metrics:" + tid)
            for title in ideas]
    _submit_research(gid, tid, opportunities=rows)
    _review_research(tid, monkeypatch)
    goal_loop.tick_goals()
    for title in ideas:
        goal_loop.tick_goals()
        run = goals.get_goal(gid)["run"]
        tid = run["task_ids"][-1]
        assert run["stage"] == "executing" and run["focus"] == title
        store.update_task(tid, status="blocked", run_id="trial",
                          handoff=dict(research_blocker="missing_data", run_id="trial",
                                       next_step="Нужен другой источник"))
    goal_loop.tick_goals()
    goal_loop.tick_goals()
    view = goal_loop.goal_view(gid)
    assert view["run"]["stage"] == "needs_owner" and view["search"]["used"] == 4
    assert view["search"]["recorded_count"] == 1


@pytest.mark.parametrize("exhausted", [False, True])
def test_program_moves_to_fresh_experiment_after_rework_without_new_measurement(env, monkeypatch, exhausted):
    from server import review
    gid, tid = _active_goal(env, program={"daily_tasks": 4}, max_iterations=4)
    _submit_research(gid, tid, value=270, alternatives=["Непроверенное предложение"])
    for _ in range(2 if exhausted else 1):
        rt = _review_research(tid, monkeypatch, approve=False)
        results.add_review_findings(tid, [dict(title="Исправить округление")])
        results.request_rework(tid, ["F001"])
        assert "повторно передай оценку цели" in store.read_task(tid)["notes"][-1]
        store.update_task(rt["id"], status="done")
        review.on_review_done(rt, "claude")
        store.update_task(tid, status="in_progress")
    if exhausted:
        store.update_task(tid, status="done", result="Исправлено значение 381")
        results.save_result(tid, {"summary": "Исправлено значение 381"}, by="codex")
        assert review.maybe_auto_review(store.read_task(tid), "codex") is None
        assert results.get_outcome(tid) == "completed_unverified"
        goals.observe_run(gid, stage=goals.RUN_NEEDS_OWNER, next_action=goal_loop._REVIEW_STOP,
                          event="adapt_needs_owner")
    else:
        _review_research(tid, monkeypatch)
    goal_loop.tick_goals()
    goal_loop.tick_goals()
    doc = goals.get_goal(gid)
    run = doc["run"]
    assert not doc["evaluations"] and not run["program"]["reports"]
    assert run["stage"] == "executing" and len(run["task_ids"]) == 2
    assert run["adapt_actions"][-1]["action"] == "NEW_RESEARCH"
    assert run["unconfirmed"][0]["task_id"] == tid
    assert "Непроверенное предложение" not in run["focus"]
    assert store.read_task(tid)["status"] == "done"
    assert "новый независимый эксперимент" in store.read_task(run["task_ids"][-1])["text"]


def test_missing_read_keeps_current_iteration_and_retries_across_ticks(env, monkeypatch):
    gid, tid = _active_goal(env, program={"daily_tasks": 4})
    _submit_research(gid, tid)
    _review_research(tid, monkeypatch)
    with monkeypatch.context() as patch:
        patch.setattr(store, "read_task", lambda *a, **kw: None)
        goal_loop.tick_goals()
        doc = goals.get_goal(gid)
        assert doc["run"]["stage"] != "needs_owner" and doc["run"]["pending"]
        assert "автоматически" in goals._view(doc)["search"]["warning"]
        goal_loop.tick_goals()
        assert goals.get_goal(gid) == doc
    goal_loop.tick_goals()
    restored = goals.get_goal(gid)
    assert "task_read_gap" not in restored["run"]
    assert restored["run"]["task_ids"] == [tid] and len(restored["evaluations"]) == 1
    assert sum(e["event"] == "iteration_restored" for e in restored["timeline"]) == 1


@pytest.mark.parametrize("reason", ["lost", "unrelated", "owner", "paused"])
def test_recover_only_matching_lost_iteration_after_two_reviews_one_rework(env, monkeypatch, reason):
    from server import review
    gid, tid = _active_goal(env, program={"daily_tasks": 4})
    _submit_research(gid, tid, alternatives=["Не использовать предложение без проверки"])
    store.update_task(tid, auto_review_count=1)
    rt = _review_research(tid, monkeypatch, approve=False)
    results.add_review_findings(tid, [dict(title="Проверить источник")])
    results.request_rework(tid, ["F001"])
    store.update_task(rt["id"], status="done")
    review.on_review_done(rt, "claude")
    goals.observe_run(gid, stage=goals.RUN_NEEDS_OWNER,
                      next_action=f"задача итерации {tid} недоступна: решение владельца",
                      event="iteration_lost", actor="owner" if reason == "owner" else "goal-loop",
                      detail="task=other" if reason == "unrelated" else f"task={tid}")
    store.update_task(tid, status="done", result="Уточнено 381")
    results.save_result(tid, {"summary": "Уточнено 381"}, by="codex")
    assert review.maybe_auto_review(store.read_task(tid), "codex") is None
    assert len(results.read_result_full(tid)["rework_log"]) == 1
    if reason == "paused":
        goals.pause_goal(gid)
    goal_loop.tick_goals()
    goal_loop.tick_goals()
    doc = goals.get_goal(gid)
    run = doc["run"]
    assert not doc["evaluations"] and not run["program"]["reports"]
    if reason != "lost":
        assert run["task_ids"] == [tid] and run["stage"] == "needs_owner"
        return
    assert len(run["task_ids"]) == 2 and run["stage"] == "executing"
    assert run["unconfirmed"][-1]["task_id"] == tid and "pending" not in run
    assert run["adapt_actions"][-1]["action"] == "NEW_RESEARCH"
    assert "Не использовать" not in run["focus"]
