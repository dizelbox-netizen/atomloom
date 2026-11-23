"""Полная стоимость и скорость поручения (assistant-013, T740).

Фазы времени из истории, токены из прокси-лога (атрибуция + unknown),
эндпоинты /api/tasks/<id>/cost и /api/cost/pending."""
import time as _time

import pytest
from fastapi.testclient import TestClient

from server import config, cost, main


@pytest.fixture()
def client(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "KNOWLEDGE", tmp_path / "knowledge")
    monkeypatch.setattr(config, "CONTEXT", tmp_path / "context")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.LEASES, config.KNOWLEDGE, config.CONTEXT, config.SKILLS):
        d.mkdir(parents=True)
    return TestClient(main.app)


HIST = [
    dict(at="2026-11-12T10:00:00", to="in_progress", actor="claude", reason="claim"),
    dict(at="2026-11-12T10:10:00", to="done", actor="claude", reason="release"),
]
NOW = "2026-11-12T12:00:00"


def _req(dt, task="", agent="claude", status=200, **kw):
    from datetime import datetime
    r = dict(dt=datetime.fromisoformat(dt), task=task, agent=agent,
             status=status, launch="", session="s", duration=1.0,
             ttfb_ms=100.0, tool_calls=0, retry=0)
    r["in"] = 100
    r["out"] = 10
    r["cache"] = 0
    r["cache_w"] = 0
    r.update(kw)
    return r


def test_time_breakdown_phases():
    from datetime import datetime
    phases, attempts = cost.time_breakdown(HIST, "2026-11-12T09:55:00",
                                           "done", datetime.fromisoformat(NOW))
    # очередь = created -> claim = 5 мин; работа = claim -> release = 10 мин
    assert abs(phases["queue_s"] - 300.0) < 1.0
    assert abs(phases["work_s"] - 600.0) < 1.0
    assert phases["owner_wait_s"] == 0.0
    assert len(attempts) == 1
    assert abs(attempts[0]["wall_s"] - 600.0) < 1.0


def test_time_breakdown_owner_wait():
    from datetime import datetime
    hist = [
        dict(at="2026-11-12T10:00:00", to="in_progress", actor="claude", reason="claim"),
        dict(at="2026-11-12T10:05:00", to="blocked", actor="claude", reason="release"),
        dict(at="2026-11-12T10:35:00", to="in_progress", actor="claude", reason="claim"),
    ]
    phases, attempts = cost.time_breakdown(
        hist, "2026-11-12T10:00:00", "in_progress",
        datetime.fromisoformat("2026-11-12T10:40:00"))
    assert abs(phases["owner_wait_s"] - 1800.0) < 1.0
    assert len(attempts) == 2
    # вторая попытка открыта до now — закрыта на now
    assert abs(attempts[1]["wall_s"] - 300.0) < 1.0


def test_time_history_uses_utc_and_claiming_actor():
    from datetime import datetime, timezone
    history = [
        dict(at="2026-11-12T13:00:00+03:00", to="in_progress", actor="codex", reason="claim"),
        dict(at="2026-11-12T10:05:00Z", to="done", actor="owner", reason="accepted"),
    ]
    phases, attempts = cost.time_breakdown(history, "2026-11-12T09:59:00Z", "done",
                                           datetime(2026, 11, 12, 11, tzinfo=timezone.utc))
    assert phases["queue_s"] == 60
    assert phases["work_s"] == 300
    assert attempts[0]["agent"] == "codex"
    assert attempts[0]["wall_s"] == 300


def test_serialized_history_separates_review_and_owner_wait():
    import json
    from datetime import datetime
    history = [
        dict(at="2026-11-12T10:00:00", to="in_progress", actor="codex", reason="claim"),
        dict(at="2026-11-12T10:01:00", to="review", actor="codex"),
        dict(at="2026-11-12T10:03:00", to="waits_owner", actor="reviewer"),
        dict(at="2026-11-12T10:08:00", to="done", actor="owner"),
    ]
    phases, attempts = cost.time_breakdown(json.dumps(history), "2026-11-12T10:00:00", "done",
                                           datetime(2026, 11, 12, 12))
    assert phases["work_s"] == 60
    assert phases["review_s"] == 120
    assert phases["owner_wait_s"] == 300
    assert attempts[0]["wall_s"] == 60


def test_adjacent_attempts_do_not_double_count_boundary_request():
    from datetime import datetime
    history = [
        dict(at="2026-11-12T10:00:00", to="in_progress", actor="codex", reason="claim"),
        dict(at="2026-11-12T10:01:00", to="in_progress", actor="claude", reason="claim"),
        dict(at="2026-11-12T10:02:00", to="done", actor="claude"),
    ]
    _, attempts = cost.time_breakdown(history, "2026-11-12T10:00:00", "done", datetime(2026, 11, 12, 12))
    _, _, rows = cost.model_breakdown("task", attempts, [_req("2026-11-12T10:01:00", task="task")])
    assert [r["tokens"]["requests"] for r in rows] == [0, 1]
    assert [a["wall_s"] for a in attempts] == [60, 60]


def test_missing_history_has_unknown_phase_and_usage():
    from datetime import datetime
    result = cost.task_cost(dict(id="missing-history", status="done", history=[],
        created="2026-11-12T10:00:00", updated="2026-11-12T10:05:00"), [], {},
        now=datetime(2026, 11, 12, 12))
    assert result["time"]["unknown_s"] == 300
    assert result["time"]["queue_s"] == 0
    assert result["coverage"]["history_available"] is False
    assert result["coverage"]["cli_usage_complete"] is False


def test_task_cost_tokens_and_unknown():
    task = dict(id="2026-11-12-T1", status="done", created="2026-11-12T10:00:00",
                history=HIST)
    reqs = [
        _req("2026-11-12T10:01:00", task="2026-11-12-T1", duration=2.0, retry=1),
        _req("2026-11-12T10:02:00", task="2026-11-12-T1", status=500),
        _req("2026-11-12T10:03:00", task=""),  # окно без атрибуции = unknown
        _req("2026-11-12T09:00:00", task=""),  # вне окна — не считается
    ]
    c = cost.task_cost(task, reqs, {}, now=None)
    assert c["tokens"]["requests"] == 2
    assert c["tokens"]["input"] == 200
    assert c["tokens"]["errors"] == 1
    assert c["tokens"]["retries"] == 1
    assert abs(c["tokens"]["model_s"] - 3.0) < 0.01
    # unknown: только неатрибутированный запрос ВНУТРИ окна
    assert c["unknown"]["requests"] == 1
    assert c["unknown"]["input"] == 100
    # T1166: unknown подписан агентом окна попытки
    assert c["unknown"]["agents"] == ["claude"]
    # инструментальное/прочее = работа (600 c) - модель (3 c)
    assert abs(c["time"]["tool_and_other_s"] - 597.0) < 1.0
    assert abs(c["time"]["model_s"] - 3.0) < 0.01


def test_unknown_signed_with_agent_of_window():
    # T1166 (18.11, владелец): неатрибутированный codex-запрос окна
    # подписывается именем агента, а не безличным unknown
    task = dict(id="2026-11-18-T1", status="done", created="2026-11-18T15:28:00",
                history=[
                    dict(at="2026-11-18T15:28:46", to="in_progress", actor="codex", reason="claim"),
                    dict(at="2026-11-18T15:37:14", to="done", actor="codex", reason="release"),
                ])
    reqs = [_req("2026-11-18T15:30:00", task="", agent="codex")]
    c = cost.task_cost(task, reqs, {}, now=None)
    assert c["tokens"]["requests"] == 0
    assert c["unknown"]["requests"] == 1
    assert c["unknown"]["agents"] == ["codex"]


def test_pending_summary_skips_terminal():
    tasks = [
        dict(id="a", status="open", created="2026-11-12T10:00:00", history=[]),
        dict(id="b", status="done", created="2026-11-12T10:00:00", history=[]),
    ]
    reqs = [_req("2026-11-12T10:30:00", task="a")]
    s = cost.pending_summary(tasks, reqs, {})
    assert s["count"] == 1
    assert s["items"][0]["task_id"] == "a"
    assert s["total"]["tokens"]["requests"] == 1


def test_overlapping_unknown_requests_are_counted_once():
    tasks = [dict(id=tid, status="blocked", created="2026-11-12T10:00:00", history=[
        {**HIST[0], "actor": "claude#" + str(i)}, {**HIST[1], "to": "blocked"}])
        for i, tid in enumerate(("a", "b"))]
    result = cost.pending_summary(tasks, [_req("2026-11-12T10:01:00")], {}, now=NOW)
    assert [r["unknown"]["requests"] for r in result["items"]] == [1, 1]
    assert result["total"]["unknown"]["requests"] == 1


def test_engine_time_is_assigned_to_run_without_double_counting_proxy(monkeypatch):
    from server import execution
    monkeypatch.setattr(execution, "status", lambda tid, **kw: dict(
        runs=[dict(run_id="run-one", model_s=12)], totals={"model_s": 12}, usage_known=True))
    task = dict(id="task", status="done", created="2026-11-12T10:00:00", history=[
        {**HIST[0], "actor": "engine", "run_id": "run-one"}, HIST[1]])
    result = cost.task_cost(task, [_req("2026-11-12T10:01:00", task="task", agent="engine", duration=12)], {}, now=NOW)
    assert result["time"]["model_s"] == 12
    assert result["attempts"][0]["model_s"] == 12
    assert result["attempts"][0]["run_id"] == "run-one"
    assert result["coverage"]["model_time_complete"] is False


def test_old_attempt_time_survives_trimmed_execution_response(client):
    import json
    path = config.META / "execution" / "many-runs"
    path.mkdir(parents=True)
    for i in range(31):
        (path / (f"run-{i}.json")).write_text(json.dumps(dict(task_id="many-runs", run_id=f"run-{i}",
            started=i, model_calls=1, tool_calls=0, input=0, output=0,
            unknown_model_calls=1, model_s=7)))
    result = cost.task_cost(dict(id="many-runs", status="done", created="2026-11-12T10:00:00",
        history=[{**HIST[0], "actor": "engine", "run_id": "run-0"}, HIST[1]]), [], {}, now=NOW)
    assert result["attempts"][0]["model_s"] == 7
    assert result["time"]["model_s"] == 31 * 7
    assert len(result["execution"]["runs"]) == 30


def test_cost_endpoint(client, monkeypatch):
    r = client.post("/api/tasks", json=dict(text="стоимость"))
    tid = r.json()["id"]
    main._LLM_USAGE_SNAPSHOT.update(ts=_time.time(), reqs=[
        _req("2026-11-12T20:00:00", task=tid, duration=1.5),
    ], windows={})
    resp = client.get(f"/api/tasks/{tid}/cost")
    assert resp.status_code == 200
    data = resp.json()
    assert data["ok"] is True
    assert data["tokens"]["requests"] == 1
    assert "queue_s" in data["time"]
    main._LLM_USAGE_SNAPSHOT.update(ts=0.0, reqs=None, windows=None)


def test_cost_endpoint_unknown_task(client):
    assert client.get("/api/tasks/нет-такой/cost").status_code == 404


def test_pending_endpoint(client, monkeypatch):
    client.post("/api/tasks", json=dict(text="незавершённая"))
    main._LLM_USAGE_SNAPSHOT.update(ts=_time.time(), reqs=[], windows={})
    resp = client.get("/api/cost/pending")
    assert resp.status_code == 200
    data = resp.json()
    assert data["ok"] is True
    assert data["count"] >= 1
    main._LLM_USAGE_SNAPSHOT.update(ts=0.0, reqs=None, windows=None)
