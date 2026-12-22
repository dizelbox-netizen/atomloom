"""Фаза 7 (задание 2026-12-02-T2594): Goal Autopilot UX + Telegram.

§7.1/7.2: goal_view показывает ход прогона — текущая стратегия,
подтверждённые результаты, неудачные гипотезы, причины перепланирования,
бюджет, решения владельца; события ссылаются на реальные данные.
§7.3: Telegram-уведомления только о значимых переходах (начало работы,
препятствие, план изменён, требуется решение, цель достигнута, лимит
исчерпан), без спама на каждый тик.
"""
import asyncio

import pytest

from server import config, events, goals, goal_loop, notify, results, store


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


def _goal(max_iterations=3):
    doc = goals.create_goal(dict(
        title="Снизить p95 latency на 30%", direction="decrease",
        baseline=400.0, target=280.0, unit="ms",
        max_iterations=max_iterations, allowed_actions=["task.create"],
        risk_class="low", scope="stg", owner="owner"))
    started = goals.start_goal(doc["goal_id"])
    return doc["goal_id"], started["run"]["task_ids"][0]


def test_goal_view_shows_progress_and_budget(env):
    goal_id, task_id = _goal()
    store.update_task(task_id, status="done", result="оптимизация кэша")
    results.save_result(task_id, dict(
        summary="Кэш дал 5%", outcome="completed_unverified",
        checks=[dict(name="измерение", status="passed")]), by="opencode")
    results.mark_verified(task_id, by="reviewer", note="ревью без замечаний")
    goals.evaluate_goal(goal_id, 380.0, evidence_refs=["grafana:p95"])
    doc = goals.get_goal(goal_id)
    doc["run"]["plan_changes"] = [dict(
        kind="add_step", reason="кэш дал только 5%",
        from_version=1, to_version=2)]
    goals._save(doc)

    view = goal_loop.goal_view(goal_id)

    assert view["strategy"]["plan_version"] >= 1
    assert view["budget"]["iterations_used"] == 1
    assert view["budget"]["max_iterations"] == 3
    assert len(view["failed_attempts"]) == 1
    assert view["failed_attempts"][0]["observed"] == 380.0
    assert view["failed_attempts"][0]["target"] == 280.0
    assert view["replan_reasons"] == [dict(
        kind="add_step", reason="кэш дал только 5%",
        from_version=1, to_version=2)]
    # подтверждённый результат виден (verified-итерация)
    assert any(c["task_id"] == task_id for c in view["confirmed_results"])
    assert view["decisions_needed"] == []


def test_goal_view_decisions_needed_on_limit(env):
    goal_id, task_id = _goal(max_iterations=1)
    store.update_task(task_id, status="done", result="готово")
    goals.evaluate_goal(goal_id, 380.0, evidence_refs=["grafana:p95"])

    view = goal_loop.goal_view(goal_id)

    assert goals.get_goal(goal_id)["run"]["stage"] == "needs_owner"
    assert view["decisions_needed"], "владельцу нужна подсказка решения"
    assert "лимит" in view["decisions_needed"][0]


def test_telegram_only_significant_transitions(env, monkeypatch):
    """§7.3: значимые переходы уходят в Telegram, рабочие тики — нет."""
    sent: list[str] = []

    async def fake_tg_send(text, kb=None):
        sent.append(text)

    monkeypatch.setattr(notify, "tg_send", fake_tg_send)
    notify._GOAL_NOTIFIED.clear()

    def ev(kind, **payload):
        async def drive():
            notify.on_goal_event(dict(
                type=kind, payload=dict(goal_id="g-1", **payload)))
            await asyncio.sleep(0)
            await asyncio.sleep(0)
        asyncio.run(drive())

    # работа началась — один раз
    ev("GOAL_PLANNED", mode="fast_path")
    ev("GOAL_PLANNED", mode="fast_path")  # дубль гасится
    assert len(sent) == 1
    assert "началась" in sent[0]

    # рабочие переходы — не спамим
    ev("GOAL_STAGE_CHANGED", frm="executing", to="verifying")
    assert len(sent) == 1

    # план изменён
    ev("GOAL_PLAN_CHANGED", plan_version=2, reason="кэш дал только 5%")
    assert len(sent) == 2
    assert "План цели изменён" in sent[-1]

    # требуется решение
    ev("GOAL_NEEDS_OWNER", reason="лимит итераций исчерпан")
    ev("GOAL_NEEDS_OWNER", reason="лимит итераций исчерпан")  # дубль той же причины
    assert len(sent) == 3
    assert "требует вашего решения" in sent[-1]

    # цель достигнута
    ev("GOAL_STAGE_CHANGED", frm="verifying", to="achieved")
    assert len(sent) == 4
    assert "достигнута" in sent[-1]

    # препятствие
    ev("GOAL_ITERATION_BLOCKED", reason="инструмент недоступен")
    assert len(sent) == 5

    # незначимые типы — молча
    ev("GOAL_STAGE_CHANGED", frm="planned", to="executing")
    ev("GOAL_WAITING_EVALUATION", task_id="t1")
    assert len(sent) == 5


def test_telegram_event_signature_dedup_per_goal(env, monkeypatch):
    sent: list[str] = []

    async def fake_tg_send(text, kb=None):
        sent.append(text)

    monkeypatch.setattr(notify, "tg_send", fake_tg_send)
    notify._GOAL_NOTIFIED.clear()

    def ev(goal_id, kind, **payload):
        async def drive():
            notify.on_goal_event(dict(
                type=kind, payload=dict(goal_id=goal_id, **payload)))
            await asyncio.sleep(0)
            await asyncio.sleep(0)
        asyncio.run(drive())

    ev("g-1", "GOAL_NEEDS_OWNER", reason="лимит исчерпан")
    ev("g-2", "GOAL_NEEDS_OWNER", reason="лимит исчерпан")
    assert len(sent) == 2, "разные цели — разные уведомления"

    ev("g-1", "GOAL_NEEDS_OWNER", reason="другая причина: блокировка задачи")
    assert len(sent) == 3


def test_on_goal_event_ignores_non_goal_events():
    notify._GOAL_NOTIFIED.clear()
    notify.on_goal_event(dict(type="task:status", payload={}))
    notify.on_goal_event(dict(type="RESULT_SAVED", payload={}))
    # без исключений и без нового состояния
    assert notify._GOAL_NOTIFIED == {}


def test_goal_event_without_loop_can_be_delivered_from_worker(env, monkeypatch):
    from server import main
    sent = []

    async def collect(text):
        sent.append(text)

    monkeypatch.setattr(notify, "tg_send", collect)
    monkeypatch.setattr(notify, "_GOAL_NOTIFIED", {})
    monkeypatch.setattr(main, "_MAIN_LOOP", None)
    event = dict(type="GOAL_PLANNED", payload=dict(goal_id="worker"))
    notify.on_goal_event(event)
    assert not notify._GOAL_NOTIFIED

    async def worker():
        monkeypatch.setattr(main, "_MAIN_LOOP", asyncio.get_running_loop())
        await asyncio.to_thread(notify.on_goal_event, event)
        await asyncio.sleep(0)

    asyncio.run(worker())
    assert len(sent) == 1
