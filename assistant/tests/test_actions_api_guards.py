"""Стражи API действий (server/actions_api.py): разграничение владельца и
агента, коды ошибок approve/cancel/apply, аудит-маршрут.
"""
import pytest
from fastapi.testclient import TestClient

from server import actions, config, main

AGENT_HEADERS = dict([("X-Assistant-Agent", "claude#1"), ("X-Assistant-Task", "t1"),
                      ("X-Assistant-Run", "run1")])


@pytest.fixture()
def env(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    for d in (config.TASKS, config.META, config.RUNTIME, config.LEASES):
        d.mkdir(parents=True)
    return tmp_path


@pytest.fixture()
def client(env):
    # без lifespan: стартовые события сервера тестам не нужны
    return TestClient(main.app)


def test_preview_agent_without_lease_denied(client, env):
    # Заголовок агента без живой аренды — unattributed, прав нет
    r = client.post("/api/actions/preview",
                    json=dict(tool_id="task.update", actions=[]),
                    headers=AGENT_HEADERS)
    assert r.status_code == 403


def test_preview_unknown_tool(client, env):
    r = client.post("/api/actions/preview",
                    json=dict(tool_id="no.such.tool", actions=[]))
    assert r.status_code == 400


def test_approve_unknown_plan(client, env):
    assert client.post("/api/actions/nope/approve", json=dict()).status_code == 404


def test_cancel_unknown_plan(client, env):
    assert client.post("/api/actions/nope/cancel", json=dict()).status_code == 404


def test_apply_requires_idempotency_key(client, env):
    # ключ идемпотентности обязателен до поиска плана
    r = client.post("/api/actions/nope/apply", json=dict())
    assert r.status_code == 400
    r = client.post("/api/actions/nope/apply", json=dict(idempotency_key="k"))
    assert r.status_code == 404


def test_get_unknown_plan_and_audit(client, env):
    assert client.get("/api/actions/nope").status_code == 404
    assert client.get("/api/actions/nope/audit").status_code == 404


def test_list_empty(client, env):
    r = client.get("/api/actions", params=dict(status="pending"))
    assert r.status_code == 200
    assert r.json() == dict(plans=[])


def test_full_owner_flow_with_audit(client, env):
    plan = client.post("/api/actions/preview",
                       json=dict(tool_id="task.update",
                                 actions=[dict(task_ids=[], fields=dict(priority="high"))],
                                 title="Поднять приоритет")).json()
    plan_id = plan["plan_id"]
    approved = client.post(f"/api/actions/{plan_id}/approve",
                           json=dict(comment="одобряю")).json()
    assert approved["status"] == "approved"
    applied = client.post(f"/api/actions/{plan_id}/apply",
                          json=dict(idempotency_key="key-1")).json()
    assert applied["status"] == "applied"
    replay = client.post(f"/api/actions/{plan_id}/apply",
                         json=dict(idempotency_key="key-1")).json()
    assert replay["status"] == "applied"  # идемпотентный повтор
    audit = client.get(f"/api/actions/{plan_id}/audit").json()
    assert audit["plan_id"] == plan_id
    assert audit["events"], "журнал событий плана не пуст"
