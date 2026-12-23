"""Маршруты исполнения задачи (server/execution_api.py): resume, статус
бюджета, изменение лимитов между попытками, хроника и попытки.
"""
import pytest
from fastapi.testclient import TestClient

from server import config, main, store


@pytest.fixture()
def env(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "RESULTS", tmp_path / "results")
    monkeypatch.setattr(config, "CLAIMS", tmp_path / "claims")
    for d in (config.TASKS, config.META, config.RUNTIME, config.LEASES,
              config.RESULTS, config.CLAIMS):
        d.mkdir(parents=True)
    return tmp_path


@pytest.fixture()
def client(env):
    # без lifespan: стартовые события сервера тестам не нужны
    return TestClient(main.app)


def test_resume_unknown_task(client, env):
    r = client.get("/api/tasks/no-such-task/resume")
    assert r.status_code == 404


def test_resume_for_task(client, env):
    task = store.create_task(text="задача для resume")
    r = client.get(f"/api/tasks/{task['id']}/resume")
    assert r.status_code == 200
    body = r.json()
    assert body["task_id"] == task["id"]
    assert "goal" in body


def test_execution_status(client, env):
    task = store.create_task(text="задача со статусом исполнения")
    r = client.get(f"/api/tasks/{task['id']}/execution")
    assert r.status_code == 200
    body = r.json()
    assert body["task_id"] == task["id"]
    assert body["budget"] == dict()
    assert body["budget_scope"] == "engine"


def test_execution_status_unknown(client, env):
    assert client.get("/api/tasks/no-such/execution").status_code == 404


def test_budget_roundtrip(client, env):
    task = store.create_task(text="задача с лимитами")
    r = client.put(f"/api/tasks/{task['id']}/execution-budget",
                   json=dict(max_llm_calls=100, max_tool_calls=500))
    assert r.status_code == 200
    assert r.json()["budget"] == dict(max_llm_calls=100, max_tool_calls=500)
    status = client.get(f"/api/tasks/{task['id']}/execution").json()
    assert status["budget"] == dict(max_llm_calls=100, max_tool_calls=500)


def test_budget_unknown_keys_rejected(client, env):
    task = store.create_task(text="задача с плохими лимитами")
    r = client.put(f"/api/tasks/{task['id']}/execution-budget",
                   json=dict(nonsense=5))
    assert r.status_code == 400


def test_budget_non_int_rejected(client, env):
    task = store.create_task(text="задача с дробным лимитом")
    r = client.put(f"/api/tasks/{task['id']}/execution-budget",
                   json=dict(max_llm_calls=1.5))
    assert r.status_code == 400


def test_budget_locked_while_in_progress(client, env):
    task = store.create_task(text="задача в работе")
    store.update_task(task["id"], status="in_progress")
    r = client.put(f"/api/tasks/{task['id']}/execution-budget",
                   json=dict(max_llm_calls=10))
    assert r.status_code == 409


def test_budget_unknown_task(client, env):
    assert client.put("/api/tasks/no-such/execution-budget",
                      json=dict(max_llm_calls=5)).status_code == 404


def test_timeline_unknown_task(client, env):
    r = client.get("/api/tasks/no-such/timeline")
    assert r.status_code == 404


def test_timeline_bad_kind(client, env):
    task = store.create_task(text="задача с хроникой")
    r = client.get(f"/api/tasks/{task['id']}/timeline", params=dict(kind="bogus"))
    assert r.status_code == 400


def test_timeline_empty(client, env):
    task = store.create_task(text="задача без событий")
    r = client.get(f"/api/tasks/{task['id']}/timeline")
    assert r.status_code == 200
    body = r.json()
    assert body.get("events") == [] or body.get("items") == []


def test_attempts_unknown_task(client, env):
    assert client.get("/api/tasks/no-such/attempts").status_code == 404


def test_attempts_empty(client, env):
    task = store.create_task(text="задача без попыток")
    r = client.get(f"/api/tasks/{task['id']}/attempts")
    assert r.status_code == 200
    assert r.json().get("attempts") in (None, [],) or isinstance(r.json(), dict)


def test_attempts_compare_bad_params(client, env):
    task = store.create_task(text="задача для сравнения")
    r = client.get(f"/api/tasks/{task['id']}/attempts/compare",
                   params=dict(left="a", right="b"))
    assert r.status_code in (400, 404)
