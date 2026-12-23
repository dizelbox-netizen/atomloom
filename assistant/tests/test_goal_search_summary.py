"""Сводка поиска по цели (goal_search.summary) на живом документе цели:
legacy-отчёт, лимиты, критерии, история и подсказка кандидата.
"""
import pytest

from server import config, goals, goal_search, store


@pytest.fixture()
def env(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "RESULTS", tmp_path / "results")
    monkeypatch.setattr(config, "ARTIFACTS", tmp_path / "artifacts")
    monkeypatch.setattr(config, "CLAIMS", tmp_path / "claims")
    for d in (config.TASKS, config.META, config.RUNTIME, config.LEASES,
              config.RESULTS, config.ARTIFACTS, config.CLAIMS):
        d.mkdir(parents=True)
    return tmp_path


def _goal_doc(env):
    doc = goals.create_goal(dict(
        title="Уменьшить p95 latency на 25%",
        direction="decrease", baseline=400.0, target=300.0, unit="ms",
        max_iterations=3, allowed_actions=["task.create"],
        risk_class="low", scope="stg", owner="owner"))
    goals.start_goal(doc["goal_id"])
    return goals.get_goal(doc["goal_id"])


def test_summary_of_needs_owner_goal(env):
    doc = _goal_doc(env)
    doc["run"]["stage"] = goals.RUN_NEEDS_OWNER
    doc["run"]["next_action"] = "observed=flat"
    doc["run"]["task_ids"] = []
    view = goal_search.summary(doc)
    assert view["used"] == 0
    assert view["max_iterations"] == goals.MAX_ITERATIONS_LIMIT
    assert view["reason"]  # legacy-причина «план повторялся»
    assert view["question"]
    assert view["window_hours"] > 0


def test_summary_with_history_trail(env):
    doc = _goal_doc(env)
    doc["run"]["stage"] = goals.RUN_EXECUTING
    doc["evaluations"] = [dict(
        observed_value=350.0, focus="контрольная выборка",
        report=dict(hypothesis="гипотеза кэша", finding="среднее 350 мс",
                    alternatives=[]),
        evidence_refs=["ref-1"], task_id="t1", progress_kind="finding",
        checked_at="2026-12-22T10:00:00+00:00")]
    view = goal_search.summary(doc)
    assert view["recorded_count"] == 1
    assert view["history"][0]["hypothesis"] == "гипотеза кэша"
    assert view["history"][0]["observed"] == 350.0
    assert view["options"] == []


def test_summary_counts_plan_steps(env):
    doc = _goal_doc(env)
    task = store.create_task(text="итерация цели")
    store.set_plan(task["id"], [dict(text="шаг один", done=True),
                                 dict(text="шаг два", done=False)])
    doc["run"]["task_ids"] = [task["id"]]
    doc["run"]["stage"] = goals.RUN_EXECUTING
    view = goal_search.summary(doc)
    assert view["completed_steps"] == 1
    assert view["current_step"] == "Шаг два"  # сервер нормализует регистр
