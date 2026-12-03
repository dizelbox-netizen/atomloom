"""Knowledge Integration (фаза 6 задания 2026-12-02-T2594).

§6.4: стратегия, обоснованно признанная неэффективной в первой задаче,
во второй похожей задаче не предлагается Planner'ом без новых
обстоятельств. Плюс: опыт итераций фиксируется (§6.2) со ссылками на
доказательства и в статусе proposed (не «проверенное знание»), удачный
подход копится для класса задач с пометкой о единичности (§6.3).
"""
import pytest

from server import config, events, goals, goal_loop, goal_knowledge as gk, \
    goal_planner, knowledge, results, store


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


def _goal(title="Снизить p95 latency на 30%", scope="stg"):
    return goals.create_goal(dict(
        title=title, direction="decrease", baseline=400.0, target=280.0,
        unit="ms", max_iterations=3, allowed_actions=["task.create"],
        risk_class="low", scope=scope, owner="owner"))


def test_failed_lesson_recorded_as_proposed_pitfall(env):
    goal_id = _goal()["goal_id"]
    entry = gk.record_lesson(
        goal_id, strategy="cache-optimizer", outcome="failed",
        hypothesis="кэш снизит p95", observed=380.0, target=280.0,
        cause=dict(category="wrong_hypothesis",
                   label="неверная гипотеза",
                   observations=["кэш не основной вкладчик"]),
        tools=["cache-optimizer"],
        constraints=["разрешённые действия: task.create"],
        evidence_refs=["grafana:p95"], task_class="stg")
    assert entry is not None
    assert entry["kind"] == "pitfall"
    # §6.2: неподтверждённый вывод — не проверенное знание
    assert entry["status"] == "proposed"
    assert "cache-optimizer" in entry["title"]
    assert "grafana:p95" in entry["refs"]
    blob = entry["body"]
    assert "observed=380.0" in blob
    assert "grafana:p95" in blob
    assert "новых обстоятельств" in blob


def test_success_lesson_marks_single_observation(env):
    goal_id = _goal()["goal_id"]
    entry = gk.record_lesson(
        goal_id, strategy="profile-and-fix", outcome="success",
        observed=275.0, target=280.0, task_class="stg",
        evidence_refs=["grafana:p95"])
    assert entry["kind"] == "practice"
    assert "одна успешная попытка" in entry["body"]
    assert entry["status"] == "proposed"


def test_lessons_for_matches_similar_goal_text(env):
    gk.record_lesson("g-1", strategy="cache-optimizer", outcome="failed",
                     cause=dict(label="неверная гипотеза",
                                observations=["кэш latency"]),
                     evidence_refs=[])
    hits = gk.lessons_for("Снизить p95 latency сервиса stg")
    assert hits, "памятка должна быть найдена по похожей цели"
    assert any("cache-optimizer" in h["title"] for h in hits)


def test_filter_skills_excludes_failed_strategy(env):
    gk.record_lesson("g-1", strategy="cache-optimizer", outcome="failed",
                     cause=dict(label="неверная гипотеза",
                                observations=["кэш latency"]),
                     evidence_refs=[])
    lessons = gk.lessons_for("latency cache-optimizer")
    assert lessons, f"памятка не найдена; запись: None"
    kept, warnings = gk.filter_skills(
        [dict(name="cache-optimizer"), dict(name="profiler")], lessons)
    assert [s["name"] for s in kept] == ["profiler"]
    assert len(warnings) == 1
    assert "cache-optimizer" in warnings[0]
    assert "§6.4" in warnings[0]


def test_planner_does_not_propose_failed_strategy(env, monkeypatch):
    """§6.4: первая задача признала cache-optimizer неэффективным —
    во второй похожей задаче Planner не предлагает тот же навык."""
    gk.record_lesson("g-prev", strategy="cache-optimizer", outcome="failed",
                     cause=dict(label="неверная гипотеза",
                                observations=["кэш latency p95"]),
                     evidence_refs=[])
    monkeypatch.setattr(
        goal_planner, "discover_skills",
        lambda text, limit=3: [
            dict(name="cache-optimizer", title="Кэш", score=5.0, runs=2,
                 params={}, verify_level=""),
            dict(name="profiler", title="Профилирование", score=4.0, runs=0,
                 params={}, verify_level="")])

    doc = _goal()
    plan = goal_planner.build_plan(doc)

    names = [s["name"] for s in plan["skills"]]
    assert "cache-optimizer" not in names
    assert "profiler" in names
    assert any("cache-optimizer" in w for w in plan["warnings"])
    assert plan["knowledge"], "план несёт подобранные знания"


def test_goal_run_records_lessons_on_failure_and_success(env):
    """Сквозной: неудачная итерация -> pitfall в памяти; достигнутая
    цель -> practice."""
    doc = _goal()
    goal_id = doc["goal_id"]
    started = goals.start_goal(goal_id)
    task_id = started["run"]["task_ids"][0]
    store.update_task(task_id, status="done", result="оптимизация кэша")
    results.save_result(task_id, dict(
        summary="Кэш дал 5%", outcome="completed_unverified",
        limitations=["стратегия не дала ожидаемого эффекта"]),
        by="opencode")
    goals.evaluate_goal(goal_id, 380.0, evidence_refs=["grafana:p95"])
    goal_loop.tick_goals()

    pitfalls = knowledge.list_entries(kind="pitfall")
    assert any(goal_id in str(p.get("source_task") or "")
               for p in pitfalls)

    # вторая итерация достигает цели -> practice-запись
    run = goals.get_goal(goal_id)["run"]
    task2 = run["task_ids"][-1]
    store.update_task(task2, status="done", result="профилирование и фикс")
    results.save_result(task2, dict(
        summary="профилирование: hot path исправлен",
        outcome="verified"), by="opencode")
    goals.evaluate_goal(goal_id, 270.0, evidence_refs=["grafana:p95"])
    practices = knowledge.list_entries(kind="practice")
    assert any("единичное наблюдение" in p["body"].lower() for p in practices)

