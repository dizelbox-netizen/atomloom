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
    goals.evaluate_goal(goal_id, observed_value=280.0,
                        evidence_refs=["task:" + task_id], actor="owner")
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
