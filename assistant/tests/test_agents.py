"""T365: вкл/выкл ИИ-агентов очереди.

Выключенный агент не берёт НОВЫЕ задачи: next/claim — 403, супервизор и
autoscale не поднимают его циклы, orchestrator.status отдаёт enabled и
desired_slots=[]; claude при этом работает как обычно.
"""
import json

import pytest
from fastapi.testclient import TestClient

from server import agents, config, orchestrator


@pytest.fixture()
def client(tmp_path, monkeypatch):
    attrs = ["TASKS", "META", "INBOX", "RUNTIME", "KNOWLEDGE", "CONTEXT",
             "SKILLS", "PLUGINS_DIR", "BACKUPS_DIR"]
    for attr in attrs:
        monkeypatch.setattr(config, attr, tmp_path / attr.lower())
        getattr(config, attr).mkdir(parents=True, exist_ok=True)
    return TestClient(__import__("server.main", fromlist=["app"]).app)


def test_flags_default_enabled_and_persist(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    config.META.mkdir(parents=True, exist_ok=True)
    # без файла — все включены; слот наследует флаг базы
    assert agents.is_enabled("opencode")
    assert agents.is_enabled("opencode#1")
    flags = agents.set_enabled("opencode", False)
    assert flags["opencode"] is False
    # файл на диске в ожидаемом формате (его читает и agent-loop.sh)
    on_disk = json.loads((config.META / "agents.json").read_text())
    assert on_disk == dict(opencode=False)
    assert agents.is_enabled("opencode") is False
    assert agents.is_enabled("opencode#2") is False
    assert agents.is_enabled("claude") is True
    agents.set_enabled("opencode", True)
    assert agents.is_enabled("opencode") is True


def test_set_enabled_rejects_unknown_agent(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    config.META.mkdir(parents=True, exist_ok=True)
    with pytest.raises(ValueError):
        agents.set_enabled("skynet", False)


def test_api_toggle_and_next_claim_guard(client):
    # погрешности между тестами не должно быть: явно включаем всех
    agents.set_enabled("opencode", True)
    task = client.post("/api/tasks", json=dict(text="задача для очереди")).json()
    tid = task["id"]

    r = client.get("/api/agents")
    assert r.status_code == 200
    assert r.json()["agents"]["opencode"]["enabled"] is True

    # выключаем opencode через API
    r = client.post("/api/agents/opencode/enabled", json=dict(enabled=False))
    assert r.status_code == 200
    assert r.json()["enabled"] is False

    # next и claim отказывают выключенному агенту (в т.ч. слоту)
    assert client.get("/api/tasks/next",
                      params=dict(agent="opencode", caps="bash")).status_code == 403
    assert client.get("/api/tasks/next",
                      params=dict(agent="opencode#1", caps="bash")).status_code == 403
    assert client.post("/api/tasks/" + tid + "/claim",
                       json=dict(agent="opencode")).status_code == 403

    # claude не затронут: берёт задачу без ограничений
    r = client.get("/api/tasks/next",
                   params=dict(agent="claude", caps="bash,web,files,mcp"))
    assert r.status_code == 200
    assert r.json()["id"] == tid
    client.post("/api/tasks/" + tid + "/release",
                json=dict(agent="claude", status="open"))

    # неизвестный агент — 400
    assert client.post("/api/agents/skynet/enabled",
                       json=dict(enabled=False)).status_code == 400


def test_orchestrator_status_respects_flag(client):
    agents.set_enabled("opencode", False)
    st = orchestrator.status(5)
    assert st["agents"]["opencode"]["enabled"] is False
    assert st["agents"]["opencode"]["desired_slots"] == []
    assert st["agents"]["claude"]["enabled"] is True
    assert st["agents"]["claude"]["desired_slots"] != []
    # autoscale не стартует слоты выключенного агента
    started = orchestrator.autoscale_tick().get("started") or []
    assert not any(str(s).startswith("opencode") for s in started)
