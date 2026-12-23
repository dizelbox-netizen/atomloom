"""API фабрики тестов (server/test_factory_api.py): маршруты /api/tasks/{id}/tests/*
и /api/test-factory — права, коды ошибок, идемпотентность suggest.
"""
import pytest
from fastapi.testclient import TestClient

from server import config, main, store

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
    # без контекст-менеджера: lifespan сервера не нужен и шлёт уведомления
    return TestClient(main.app)


DIFF = """--- a/server/x.py
+++ b/server/x.py
@@ -1,2 +1,3 @@
+def new_feature():
+    return 42
"""


def test_suggest_requires_actor(client, env):
    # Заголовок агента без живой аренды не даёт прав (unattributed)
    r = client.post("/api/tasks/unknown/tests/suggest", json=dict(diff=DIFF),
                    headers=AGENT_HEADERS)
    assert r.status_code == 403


def test_suggest_unknown_task(client, env):
    r = client.post("/api/tasks/unknown/tests/suggest", json=dict(diff=DIFF))
    assert r.status_code == 404
    assert r.json()["detail"]["code"] == "unknown_task"


def test_suggest_bad_risk_class(client, env):
    task = store.create_task(text="задача про дифф")
    r = client.post(f"/api/tasks/{task['id']}/tests/suggest",
                    json=dict(diff=DIFF, risk_class="critical"))
    assert r.status_code == 400
    assert r.json()["detail"]["code"] == "bad_risk_class"


def test_suggest_rejects_secret_in_diff(client, env):
    task = store.create_task(text="задача с секретом")
    r = client.post(f"/api/tasks/{task['id']}/tests/suggest",
                    json=dict(diff="+token = 'ghp_" + "a" * 36 + "'"))
    assert r.status_code == 400
    assert r.json()["detail"]["code"] == "secret_in_diff"


def test_suggest_idempotent_per_diff(client, env):
    task = store.create_task(text="задача для плана")
    r1 = client.post(f"/api/tasks/{task['id']}/tests/suggest", json=dict(diff=DIFF))
    assert r1.status_code == 200
    r2 = client.post(f"/api/tasks/{task['id']}/tests/suggest", json=dict(diff=DIFF))
    assert r2.status_code == 200
    assert r1.json()["plan_id"] == r2.json()["plan_id"]


def test_suggest_reports_requirements(client, env):
    task = store.create_task(text="задача с требованиями")
    r = client.post(f"/api/tasks/{task['id']}/tests/suggest",
                    json=dict(diff=DIFF, requirements=["ручка возвращает 200"]))
    plan = r.json()
    assert plan["task_id"] == task["id"]
    assert plan["requirements"] == ["ручка возвращает 200"]


def test_run_unknown_plan(client, env):
    r = client.post("/api/tasks/t1/tests/run", json=dict(plan_id="nope", artifact_id="a"))
    assert r.status_code == 404
    assert r.json()["detail"]["code"] == "plan_not_found"


def test_accept_is_owner_only(client, env):
    r = client.post("/api/tasks/t1/tests/accept", json=dict(plan_id="p", artifact_id="a",
                                                            decision="accepted"),
                    headers=AGENT_HEADERS)
    assert r.status_code == 403


def test_accept_unknown_plan(client, env):
    r = client.post("/api/tasks/t1/tests/accept", json=dict(plan_id="nope",
                                                            artifact_id="a",
                                                            decision="accepted"))
    assert r.status_code == 404


def test_accept_bad_decision(client, env):
    r = client.post("/api/tasks/t1/tests/accept", json=dict(plan_id="nope",
                                                            artifact_id="a",
                                                            decision="maybe"))
    assert r.status_code == 400
    assert r.json()["detail"]["code"] == "bad_decision"


def test_gate_unknown_task(client, env):
    r = client.post("/api/tasks/unknown/tests/gate", json=dict())
    assert r.status_code == 404


def test_report_empty(client, env):
    r = client.get("/api/tasks/unknown/tests/report")
    assert r.status_code == 200
    assert "plans" in r.json()


def test_factory_list_empty(client, env):
    r = client.get("/api/test-factory")
    assert r.status_code == 200
    assert r.json() == dict(plans=[])


def test_full_flow_suggest_gate_report(client, env):
    task = store.create_task(text="сквозной сценарий фабрики")
    plan = client.post(f"/api/tasks/{task['id']}/tests/suggest",
                       json=dict(diff=DIFF, requirements=["тесты зелёные"])).json()
    gate = client.post(f"/api/tasks/{task['id']}/tests/gate",
                       json=dict(plan_id=plan["plan_id"]))
    assert gate.status_code == 200
    report = client.get(f"/api/tasks/{task['id']}/tests/report").json()
    assert any(p["plan_id"] == plan["plan_id"] for p in report["plans"])
    listing = client.get("/api/test-factory").json()
    assert any(p["plan_id"] == plan["plan_id"] for p in listing["plans"])
