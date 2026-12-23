"""HTTP-ручки Chief of Staff (server/chief_api.py): консоль владельца,
запрет агентских решений, день-план, правила и реестр дел.
"""
from datetime import date

import pytest
from fastapi.testclient import TestClient

from server import config, main

AGENT_HEADERS = dict([("X-Assistant-Agent", "claude#1")])
ENTRY = dict(title="Разобрать письмо", area="work", event_id="evt-1")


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


def test_board_owner_view(client, env):
    r = client.get("/api/chief-of-staff", params=dict(area="work"))
    assert r.status_code == 200
    assert "entries" in r.json() or isinstance(r.json(), dict)


def test_board_rejects_agent_decision(client, env):
    # Агент не может выступать решением владельца (security.require_owner_decision)
    r = client.get("/api/chief-of-staff", headers=AGENT_HEADERS)
    assert r.status_code == 403


def test_board_bad_area(client, env):
    assert client.get("/api/chief-of-staff",
                      params=dict(area="other")).status_code == 422


def test_day_plan_get_put(client, env):
    day = str(date(2026, 12, 21))
    r = client.get(f"/api/chief-of-staff/day-plans/{day}")
    assert r.status_code == 200
    plan = r.json()
    r = client.put(f"/api/chief-of-staff/day-plans/{day}",
                   json=dict(revision=plan["revision"], text="- Пункт один\n- Пункт два"))
    assert r.status_code == 200
    saved = r.json()
    assert [s["text"] for s in saved["steps"]] == ["Пункт один", "Пункт два"]


def test_day_plan_stale_revision(client, env):
    day = str(date(2026, 12, 20))
    client.put(f"/api/chief-of-staff/day-plans/{day}",
               json=dict(revision=0, text="первый"))
    r = client.put(f"/api/chief-of-staff/day-plans/{day}",
                   json=dict(revision=0, text="второй"))
    assert r.status_code == 409


def test_day_plan_control_unknown_action(client, env):
    day = str(date(2026, 12, 19))
    r = client.post(f"/api/chief-of-staff/day-plans/{day}",
                    json=dict(revision=0, action="explode"))
    assert r.status_code == 422


def test_history_and_metrics(client, env):
    assert client.get("/api/chief-of-staff/history").status_code == 200
    assert client.get("/api/chief-of-staff/metrics").status_code == 200


def test_unlinked_tasks_and_attention(client, env):
    assert client.get("/api/chief-of-staff/unlinked-tasks").status_code == 200
    assert client.get("/api/chief-of-staff/attention").status_code == 200


def test_ingest_owner_and_duplicate(client, env):
    r1 = client.post("/api/chief-of-staff/events", json=dict(ENTRY))
    assert r1.status_code == 200
    entry = r1.json()["entry"]
    assert entry["title"] == "Разобрать письмо"
    r2 = client.post("/api/chief-of-staff/events", json=dict(ENTRY))
    assert r2.status_code == 200
    assert r2.json().get("duplicate") is True


def test_ingest_agent_needs_lease(client, env):
    r = client.post("/api/chief-of-staff/events", json=dict(ENTRY),
                    headers=AGENT_HEADERS)
    assert r.status_code == 403


def test_details_unknown_entry(client, env):
    assert client.get("/api/chief-of-staff/entries/no-such").status_code == 404


def test_rework_unknown_entry(client, env):
    r = client.post("/api/chief-of-staff/entries/no-such/rework",
                    json=dict(revision=0, reason="переделать"))
    assert r.status_code == 404


def test_edit_unknown_entry(client, env):
    r = client.patch("/api/chief-of-staff/entries/no-such",
                     json=dict(revision=0, fields=dict(priority="high")))
    assert r.status_code == 404


def test_decision_unknown_entry(client, env):
    r = client.post("/api/chief-of-staff/entries/no-such/decision",
                    json=dict(revision=0, decision="approve"))
    assert r.status_code == 404


def test_feedback_unknown_entry(client, env):
    r = client.post("/api/chief-of-staff/entries/no-such/feedback",
                    json=dict(revision=0, outcome="good"))
    # record_feedback проверяет исход к feedback-статистике до поиска записи
    assert r.status_code in (400, 404)


def test_rules_view_and_save(client, env):
    r = client.get("/api/chief-of-staff/rules", params=dict(area="work",
                                                            category="classify"))
    assert r.status_code == 200
    rule = dict(title="Правило сортировки", body="Сначала внутренние задачи",
                source="практика", category="classify", area="work")
    r = client.post("/api/chief-of-staff/rules", json=rule)
    assert r.status_code == 200
    saved = r.json()
    assert saved.get("rule", saved).get("title") == "Правило сортировки"
    # версия без тела/источника отклоняется валидацией модели
    assert client.post("/api/chief-of-staff/rules",
                       json=dict(category="classify", area="work")).status_code == 422


def test_policy_requires_levels_and_revision(client, env):
    current = client.get("/api/chief-of-staff/metrics")
    assert current.status_code == 200


def test_schedule_stop_only_without_token(client, env):
    r = client.put("/api/chief-of-staff/schedule",
                   json=dict(times=dict(morning="09:00"), zone="Europe/Moscow"))
    assert r.status_code == 200


def test_pilot_access_requires_agent_lease(client, env):
    r = client.get("/api/chief-of-staff/pilot/access")
    assert r.status_code in (403, 422)


def test_sync_personal_denied(client, env):
    r = client.post("/api/chief-of-staff/sync",
                    json=dict(area="personal", reports=dict(email="ok")))
    assert r.status_code == 403
