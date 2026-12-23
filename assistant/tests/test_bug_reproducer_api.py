"""API воспроизводителя ошибок (server/bug_reproducer_api.py): права,
коды ошибок, production-запрет, гигиена тест-артефакта и сквозной прогон.
"""
import pytest
from fastapi.testclient import TestClient

from server import bug_reproducer, config, main, store

AGENT_HEADERS = dict([("X-Assistant-Agent", "claude#1"), ("X-Assistant-Task", "t1"),
                      ("X-Assistant-Run", "run1")])

FAILING_TEST = "def test_repro_bug():\n    assert 1 == 2\n"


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


def _case(client, env, **over):
    task = store.create_task(text="задача с багом")
    payload = dict(task_id=task["id"], title="падает ручка",
                   observed_behavior="500", expected_behavior="200",
                   test=FAILING_TEST)
    payload.update(over)
    r = client.post("/api/bugs", json=payload)
    assert r.status_code == 200, r.text
    return r.json()


def test_create_requires_actor(client, env):
    r = client.post("/api/bugs", json=dict(task_id="x"), headers=AGENT_HEADERS)
    assert r.status_code == 403


def test_create_unknown_task(client, env):
    r = client.post("/api/bugs", json=dict(task_id="no-such-task", title="t",
                                           test=FAILING_TEST))
    assert r.status_code == 404
    assert r.json()["detail"]["code"] == "unknown_task"


def test_create_requires_title_and_test(client, env):
    task = store.create_task(text="задача")
    r = client.post("/api/bugs", json=dict(task_id=task["id"], title="", test=FAILING_TEST))
    assert r.status_code == 400
    assert r.json()["detail"]["code"] == "bad_title"
    r = client.post("/api/bugs", json=dict(task_id=task["id"], title="t", test="  "))
    assert r.status_code == 400
    assert r.json()["detail"]["code"] == "bad_test"


def test_create_rejects_dangerous_test(client, env):
    task = store.create_task(text="задача с опасным тестом")
    r = client.post("/api/bugs", json=dict(task_id=task["id"], title="t",
                                           test="import subprocess\nsubprocess.run(['ls'])"))
    assert r.status_code == 400
    assert "опасный вызов" in r.json()["detail"]["message"]


def test_create_rejects_production(client, env):
    _case(client, env, environment="production") if False else None
    task = store.create_task(text="задача prod")
    r = client.post("/api/bugs", json=dict(task_id=task["id"], title="t",
                                           test=FAILING_TEST, environment="production"))
    assert r.status_code == 400
    assert r.json()["detail"]["code"] == "production_denied"


def test_create_records_base_ref(client, env):
    case = _case(client, env)
    assert case["case_id"].startswith("bug-")
    assert case["base_ref"]
    state = client.get(f"/api/bugs/{case['case_id']}/repro").json()
    assert state["case_id"] == case["case_id"]


def test_repro_unknown_case(client, env):
    r = client.post("/api/bugs/reproduce", json=dict(case_id="bug-nope"))
    assert r.status_code == 404
    assert r.json()["detail"]["code"] == "case_not_found"


def test_verify_unknown_case(client, env):
    r = client.post("/api/bugs/bug-nope/verify-fix", json=dict(fix_diff=""))
    assert r.status_code == 404
    assert r.json()["detail"]["code"] == "case_not_found"


def test_repro_state_unknown(client, env):
    r = client.get("/api/bugs/bug-nope/repro")
    assert r.status_code == 404


def test_list_cases(client, env):
    case = _case(client, env)
    listing = client.get("/api/bug-reproducer").json()
    assert any(c["case_id"] == case["case_id"] for c in listing["cases"])


def test_disabled_flag(client, env, monkeypatch):
    monkeypatch.setattr(config, "BUG_REPRODUCER_ENABLED", False)
    r = client.post("/api/bugs", json=dict(task_id="x", title="t", test=FAILING_TEST))
    assert r.status_code == 400
    assert r.json()["detail"]["code"] == "disabled"


def test_full_repro_fails_on_head(client, env):
    """Сквозной прогон: тест падает в чистом worktree на base_ref."""
    case = _case(client, env)
    r = client.post("/api/bugs/reproduce", json=dict(case_id=case["case_id"],
                                                     attempts=1, timeout_s=120))
    assert r.status_code == 200, r.text
    body = r.json()
    assert body["status"] == "reproduced"
    assert "assert" in (body.get("signature") or body.get("output") or "")
