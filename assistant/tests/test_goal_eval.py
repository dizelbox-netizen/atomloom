"""Evaluation Engine (фаза 8 задания 2026-12-02-T2594): эталонные
сценарии, метрики §8.2 и главный эксперимент сравнения старого и нового
контура (§8.3). Прогоны детерминированные, в изолированном состоянии."""
import pytest

from server import config, events, goal_eval


@pytest.fixture()
def env(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(events, "OUTBOX",
                        tmp_path / "meta" / "events.outbox.jsonl")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "KNOWLEDGE", tmp_path / "knowledge")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "RESULTS", tmp_path / "results")
    monkeypatch.setattr(config, "ARTIFACTS", tmp_path / "artifacts")
    monkeypatch.setattr(config, "CLAIMS", tmp_path / "claims")
    monkeypatch.setattr(config, "UNCERTAINTY", tmp_path / "uncertainty")
    monkeypatch.setattr(config, "ATTENTION", tmp_path / "attention")
    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    monkeypatch.setattr(config, "ROOT", tmp_path)
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS, config.KNOWLEDGE, config.LEASES,
              config.RESULTS, config.ARTIFACTS, config.CLAIMS,
              config.UNCERTAINTY, config.ATTENTION):
        d.mkdir(parents=True, exist_ok=True)
    return tmp_path


def test_at_least_20_scenarios_of_all_required_types():
    assert len(goal_eval.SCENARIOS) >= 20
    types = {s["type"] for s in goal_eval.SCENARIOS}
    required = {"simple", "multi_step", "multi_agent", "research",
                "calculation", "development", "data_analysis", "bugfix",
                "missing_info", "contradictory_sources",
                "failed_hypothesis", "wrong_result", "unavailable_agent",
                "budget_exhaustion", "needs_approval", "recovery"}
    assert required <= types


def test_compare_new_loop_beats_old_on_repeated_failures(env):
    """§8.3: особое внимание — случаи, когда первая стратегия не сработала.
    Новый контур переходит к новой стратегии и не повторяет идентичные
    попытки; старый повторяет одну и ту же стратегию."""
    # сценарии с более чем одной стратегией и неудачным началом
    cases = [s for s in goal_eval.SCENARIOS
             if len(s["strategies"]) > 1]
    assert cases
    result = goal_eval.compare(cases)
    assert result["new"]["repeated_failed_attempts"] \
        <= result["old"]["repeated_failed_attempts"]
    assert result["new"]["verified_completion_rate"] \
        >= result["old"]["verified_completion_rate"]


def test_false_completion_is_not_counted_as_success(env):
    """Не считаем успешным прогон с achieved при неверно измеренной
    метрике (§8.2): сценарий wrong_result учитывается как False Completion."""
    wrong = [s for s in goal_eval.SCENARIOS if s["type"] == "wrong_result"]
    runs = [goal_eval._run_goal(s, use_analysis=True) for s in wrong]
    m = goal_eval.metrics(runs)
    assert m["false_completion_rate"] > 0
    assert m["verified_completion_rate"] == 0


def test_metrics_counts_replans_and_recovery(env):
    runs = [
        dict(achieved=True, false_completion=False, iterations=3,
             replans=2, repeated=0, interventions=0),
        dict(achieved=False, false_completion=False, iterations=2,
             replans=0, repeated=1, interventions=1),
    ]
    m = goal_eval.metrics(runs)
    assert m["runs"] == 2
    assert m["verified_completion_rate"] == 0.5
    assert m["false_completion_rate"] == 0.0
    assert m["autonomous_completion_rate"] == 0.5
    assert m["human_interventions"] == 1
    assert m["replans"] == 2
    assert m["repeated_failed_attempts"] == 1
    assert m["avg_time_to_goal_iterations"] == 3.0
    assert m["recovery_success"] == 0.5


def test_scenario_run_is_deterministic(env):
    sc = [s for s in goal_eval.SCENARIOS if s["type"] == "multi_step"][0]
    first = goal_eval._run_goal(sc, use_analysis=True)
    second = goal_eval._run_goal(sc, use_analysis=True)
    assert first == second


def test_compare_does_not_leak_into_surrounding_state(env):
    """Изоляция встроена в _run_goal (инцидент 02.12): даже запуск без
    внешней обёртки не создаёт файлов в состоянии вокруг (config до
    прогона) и восстанавливает конфигурацию после."""
    marker = config.TASKS / "sentinel.txt"
    marker.write_text("x", encoding="utf-8")
    before = sorted(p.name for p in config.TASKS.rglob("*"))
    goal_eval.compare()
    after = sorted(p.name for p in config.TASKS.rglob("*"))
    assert before == after
    assert marker.exists()
