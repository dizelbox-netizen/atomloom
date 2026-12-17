"""Intelligent Failure Analysis & Adaptive Replanning (фаза 5 задания
2026-12-02-T2594) — обязательный сценарий задания §5.6 (цель «снизить
задержку на 30%», первая итерация даёт только 5%) и граничные случаи:
причина без наблюдений не объявляется установленной; идентичные попытки
не повторяются; завершённые этапы не перезаписываются; LLM-предложение
валидируется по белым спискам и деградирует корректно.
"""
import pytest

from server import config, events, goals, goal_failure as gf, results, store


@pytest.fixture()
def env(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(events, "OUTBOX",
                        tmp_path / "meta" / "events.outbox.jsonl")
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


def _latency_goal(max_iterations=5):
    payload = dict(
        title="Снизить p95 latency на 30%", direction="decrease",
        baseline=400.0, target=280.0, unit="ms", max_iterations=max_iterations,
        allowed_actions=["task.create"], risk_class="low", scope="stg",
        owner="owner")
    return goals.create_goal(payload)


def _start(goal_id):
    started = goals.start_goal(goal_id)
    return started["run"]["task_ids"][0]


def test_metric_not_met_with_partial_progress_means_wrong_hypothesis(env):
    """§5.6: оптимизация дала 5% вместо 30% — причина не «метрика не
    достигнута» без пояснений, а неверная гипотеза: стратегия даёт
    эффект, но недостаточный (наблюдение — фактическая оценка)."""
    goal_id = _latency_goal()["goal_id"]
    task_id = _start(goal_id)
    store.update_task(task_id, status="done", result="оптимизация кэша")
    results.save_result(task_id, dict(
        summary="Кэш шортлистов: p95 400→380 ms (−5%)",
        outcome="verified"), by="opencode")
    results.mark_verified(task_id, by="reviewer", note="ревью без замечаний")
    # первая итерация: 5% улучшения вместо 30%
    goals.evaluate_goal(goal_id, 380.0, evidence_refs=["grafana:p95"],
                        actor="owner")

    analysis = gf.analyze_failure(goal_id)

    assert analysis["determined"] is True
    assert analysis["primary"]["category"] == "wrong_hypothesis"
    obs = " \n ".join(analysis["primary"]["observations"])
    assert "380.0" in obs  # ссылка на наблюдение (оценку)
    assert "прогресс" in obs

    action = gf.choose_action(analysis, goals.get_goal(goal_id))
    assert action["action"] == "CHANGE_HYPOTHESIS"


def test_no_identical_retry_after_two_equal_evaluations(env):
    goal_id = _latency_goal()["goal_id"]
    _start(goal_id)
    goals.evaluate_goal(goal_id, 380.0, evidence_refs=["grafana:p95"])
    current = goals.next_iteration(goal_id)["run"]["task_ids"][-1]
    store.update_task(current, status="done", result="метрика не изменилась")
    goals.evaluate_goal(goal_id, 380.0, evidence_refs=["grafana:p95"])

    analysis = gf.analyze_failure(goal_id)
    cats = [c["category"] for c in analysis["causes"]]
    assert "bad_plan" in cats

    action = gf.choose_action(analysis, goals.get_goal(goal_id))
    assert action["action"] != "RETRY_SAME_STEP"


def test_no_insight_means_research_not_blind_retry(env):
    goal_id = _latency_goal()["goal_id"]
    _start(goal_id)
    goals.evaluate_goal(goal_id, 399.0, evidence_refs=["grafana:p95"])
    # ничего кроме оценки: находок/проверок/ограничений результата нет
    analysis = gf.analyze_failure(goal_id)
    assert analysis["primary"]["category"] == "insufficient_data"
    assert analysis["determined"] is True
    assert any("399.0" in o
               for o in analysis["primary"]["observations"])
    action = gf.choose_action(analysis, goals.get_goal(goal_id))
    assert action["action"] == "RESEARCH"


def test_unknown_primary_means_research(env):
    action = gf.choose_action(
        dict(primary=None, progress={}, determined=False), None)
    assert action["action"] == "RESEARCH"


def test_blocked_task_with_human_marker_asks_owner(env):
    goal_id = _latency_goal()["goal_id"]
    task_id = _start(goal_id)
    store.update_task(task_id, status="blocked",
                      result="нужен апрув владельца на публикацию")

    analysis = gf.analyze_failure(goal_id)
    assert analysis["primary"]["category"] == "needs_human"
    action = gf.choose_action(analysis, goals.get_goal(goal_id))
    assert action["action"] == "ASK_OWNER"


def test_apply_plan_change_add_and_skip_with_versioning(env):
    goal_id = _latency_goal()["goal_id"]
    doc = goals.get_goal(goal_id)
    doc["run"] = doc["run"] or {}
    doc["run"]["plan"] = dict(mode="plan_execute", plan_version=1, steps=[
        dict(id="S1", title="оптимизация кэша", status="done"),
        dict(id="S2", title="тюнинг пула соединений", status="pending",
             depends_on=["S1"]),
        dict(id="S3", title="отчёт", status="pending", depends_on=["S2"])])
    goals._save(doc)

    out = gf.apply_plan_change(goal_id, dict(
        kind="add_step",
        step=dict(id="S4", title="профилирование hot path",
                  details="найти реальные hot spots"),
        reason="кэш дал только 5% — нужна фактическая картина"))
    assert out["plan_version"] == 2
    assert out["change"]["from_version"] == 1
    steps = {s["id"]: s for s in out["steps"]}
    assert steps["S4"]["status"] == "pending"
    assert "kind" not in steps["S4"]

    # пропуск незавершённого этапа инвалидирует зависимые
    out2 = gf.apply_plan_change(goal_id, dict(
        kind="skip_step", target_id="S2",
        reason="пул соединений не влияет на p95"))
    steps2 = {s["id"]: s for s in out2["steps"]}
    assert steps2["S2"]["status"] == "skipped"
    assert steps2["S3"].get("invalidated_inputs") is True
    assert "S3" in out2["change"]["affected_results"]
    assert out2["plan_version"] == 3

    # журнал изменений цели хранит обе правки
    doc = goals.get_goal(goal_id)
    assert len(doc["run"]["plan_changes"]) == 2
    assert doc["run"]["plan_changes"][1]["reason"] == \
        "пул соединений не влияет на p95"


def test_done_step_cannot_be_silently_replaced(env):
    goal_id = _latency_goal()["goal_id"]
    doc = goals.get_goal(goal_id)
    doc["run"] = doc["run"] or {}
    doc["run"]["plan"] = dict(mode="plan_execute", plan_version=1, steps=[
        dict(id="S1", title="оптимизация кэша", status="done")])
    goals._save(doc)

    with pytest.raises(ValueError, match="завершён"):
        gf.apply_plan_change(goal_id, dict(
            kind="replace_step", target_id="S1",
            step=dict(id="S9", title="другой подход"),
            reason="хочется по-другому"))


def test_rerun_step_requires_task_create_and_invalidates_dependents(env):
    goal_id = _latency_goal()["goal_id"]
    doc = goals.get_goal(goal_id)
    doc["run"] = doc["run"] or {}
    doc["run"]["plan"] = dict(mode="plan_execute", plan_version=1, steps=[
        dict(id="S1", title="измерение", status="done"),
        dict(id="S2", title="анализ", status="pending", depends_on=["S1"])])
    goals._save(doc)

    out = gf.apply_plan_change(goal_id, dict(
        kind="rerun_step", target_id="S1",
        reason="измерение было на прогретом стенде"))
    steps = {s["id"]: s for s in out["steps"]}
    assert steps["S1"]["status"] == "pending"
    assert steps["S1"]["rerun_count"] == 1
    assert steps["S2"].get("invalidated_inputs") is True


def test_validate_proposal_whitelists(env):
    ok = gf.validate_proposal(
        '{"category":"wrong_hypothesis","action":"CHANGE_HYPOTHESIS",'
        '"reason":"кэш не основной вкладчик в p95",'
        '"plan_change":{"kind":"insert_research","step":'
        '{"id":"R1","title":"профилирование"}}}',
        allowed_actions=["task.create"])
    assert ok is not None
    assert ok["plan_change"]["kind"] == "insert_research"

    # неизвестное действие/категория/вид правки отбрасываются
    bad_action = gf.validate_proposal(
        '{"category":"wrong_hypothesis","action":"DELETE_REPO"}', [])
    assert bad_action is None
    bad_kind = gf.validate_proposal(
        '{"category":"bad_plan","action":"REPLAN","plan_change":'
        '{"kind":"nuke_everything"}}', [])
    assert bad_kind is None
    # мусорный текст без JSON — None
    assert gf.validate_proposal("просто текст без json", []) is None


def test_llm_proposal_degrades_without_adviser(env, monkeypatch):
    goal_id = _latency_goal()["goal_id"]
    doc = goals.get_goal(goal_id)
    monkeypatch.setattr(config, "enabled_llm_roles", lambda role: [])
    assert gf.llm_proposal(
        dict(causes=[], last_evaluation=None, progress={}), doc) is None


def test_mandatory_scenario_latency_30_percent(env, monkeypatch):
    """§5.6 целиком: 30% цель, первая итерация даёт 5% → зафиксирован
    результат, критерий не достигнут, доказательства проверены, причина
    установлена с наблюдениями, предложен альтернативный план, запущены
    новые этапы, идентичная попытка не повторяется."""
    from server import goal_loop as gl
    goal_id = _latency_goal()["goal_id"]
    task_id = _start(goal_id)
    # итерация завершена: оптимизация дала 5%
    store.update_task(task_id, status="done",
                      result="оптимизация кэша: p95 400→380 ms")
    results.save_result(task_id, dict(
        summary="Кэш шортлистов дал только −5% (400→380 ms)",
        outcome="verified",
        findings=[dict(id="F001", title="кэш не основной вкладчик",
                       severity="high",
                       verification_status="evidence_ok")]), by="opencode")
    results.mark_verified(task_id, by="reviewer", note="ревью без замечаний")
    goals.evaluate_goal(goal_id, 380.0, evidence_refs=["grafana:p95"],
                        actor="owner")

    # LLM недоступна — деградация к детерминированному выбору
    monkeypatch.setattr(config, "enabled_llm_roles", lambda role: [])
    touched = gl.tick_goals()

    assert goal_id in touched
    doc = goals.get_goal(goal_id)
    run = doc["run"]
    # 1) результат зафиксирован, критерий не достигнут
    assert run["last_evaluation"]["observed_value"] == 380.0
    assert run["last_evaluation"]["passed"] is False
    # 2) доказательства сохранены в оценке
    assert run["last_evaluation"]["evidence_refs"] == ["grafana:p95"]
    # 3) новая итерация запущена
    assert len(run["task_ids"]) == 2
    # 4) причина установлена и действие осмысленное (не идентичный повтор)
    hist = run.get("adapt_actions") or []
    assert hist and hist[-1]["action"] in (
        "CHANGE_HYPOTHESIS", "REPLAN", "RESEARCH")
    assert hist[-1]["category"] in ("wrong_hypothesis", "metric_not_met")
    # 5) контекст неудачи и нормализованные результаты — в тексте новой задачи
    next_task = store.read_task(run["task_ids"][-1])
    text = next_task["text"]
    assert "Контекст адаптации" in text
    assert "380.0" in text
    assert "причина:" in text
    assert "действие:" in text
    assert "Нормализованные результаты предыдущих итераций" in text
    assert "Кэш шортлистов" in text
    # 6) повторная проверка метрики доступна: evaluate на новой итерации
    store.update_task(run["task_ids"][-1], status="done", result="профилирование")
    results.save_result(run["task_ids"][-1], dict(
        summary="профилирование выполнено", outcome="verified"),
        by="opencode")
    goals.evaluate_goal(goal_id, 279.0, evidence_refs=["grafana:p95"],
                        actor="owner")
    assert goals.get_goal(goal_id)["status"] == "achieved"


def test_escalation_after_repeated_same_actions(env):
    goal_id = _latency_goal(max_iterations=9)["goal_id"]
    doc = goals.get_goal(goal_id)
    doc["run"] = doc["run"] or {}
    doc["run"]["adapt_actions"] = [
        dict(action="RETRY_SAME_STEP", category="execution_error"),
        dict(action="RETRY_SAME_STEP", category="execution_error")]
    goals._save(doc)
    analysis = dict(primary=dict(category="execution_error",
                                 label="ошибка исполнения",
                                 observations=["наблюдение"]),
                    progress={}, determined=True)
    action = gf.choose_action(analysis, doc)
    assert action["action"] == "ASK_OWNER"


def test_llm_proposal_respects_same_as_previous_guard(env, monkeypatch):
    """F001 (ревью T2623): валидированное LLM-предложение RETRY_SAME_STEP
    при подтверждённом отсутствии прогресса (same_as_previous) не
    проходит — гард повторов применяется и к LLM-действию (§5.3:
    идентичная попытка не повторяется)."""
    from server import goal_loop as gl
    goal_id = _latency_goal()["goal_id"]
    _start(goal_id)
    goals.evaluate_goal(goal_id, 380.0, evidence_refs=["grafana:p95"])
    current = goals.next_iteration(goal_id)["run"]["task_ids"][-1]
    store.update_task(current, status="done", result="метрика не изменилась")
    goals.evaluate_goal(goal_id, 380.0, evidence_refs=["grafana:p95"])
    monkeypatch.setattr(
        gf, "llm_proposal",
        lambda analysis, doc: dict(
            category="execution_error", action="RETRY_SAME_STEP",
            reason="LLM предлагает повторить ту же попытку"))
    touched = gl.tick_goals()

    assert goal_id in touched
    hist = goals.get_goal(goal_id)["run"].get("adapt_actions") or []
    assert hist and hist[-1]["action"] == "CHANGE_TOOL"
    assert hist[-1]["category"] == "execution_error"


def test_llm_action_changes_method_after_two_identical_repeats(env):
    """После двух перестроений плана есть ещё независимый поиск."""
    goal_id = _latency_goal()["goal_id"]
    doc = goals.get_goal(goal_id)
    doc["run"] = doc["run"] or {}
    doc["run"]["adapt_actions"] = [
        dict(action="REPLAN", category="bad_plan"),
        dict(action="REPLAN", category="bad_plan"),
    ]
    analysis = dict(primary=dict(category="bad_plan"), progress={})

    assert gf.apply_repeat_guard(analysis, "REPLAN", doc) == "RESEARCH"
    # детерминированный путь не регрессировал
    assert gf.apply_repeat_guard(dict(primary=dict(category="bad_plan"),
                                      progress={}), "RESEARCH", doc) == \
        "RESEARCH"
