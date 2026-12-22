"""T365: вкл/выкл ИИ-агентов очереди.

Выключенный агент не берёт НОВЫЕ задачи: next/claim — 403, супервизор и
autoscale не поднимают его циклы, orchestrator.status отдаёт enabled и
desired_slots=[]; claude при этом работает как обычно.
"""
import json
import subprocess
from pathlib import Path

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


def test_orchestrator_status_respects_flag(client, monkeypatch):
    # This test verifies the slot selection and never starts local executors.
    monkeypatch.setattr(orchestrator, "_start_slot", lambda *args: True)
    monkeypatch.setattr(orchestrator, "_stop_slot", lambda *args: True)
    agents.set_enabled("opencode", False)
    st = orchestrator.status(5)
    assert st["agents"]["opencode"]["enabled"] is False
    assert st["agents"]["opencode"]["desired_slots"] == []
    assert st["agents"]["claude"]["enabled"] is True
    assert st["agents"]["claude"]["desired_slots"] != []
    # autoscale не стартует слоты выключенного агента
    started = orchestrator.autoscale_tick().get("started") or []
    assert not any(str(s).startswith("opencode") for s in started)


def test_autoscale_stops_disabled_agent_slots(tmp_path, monkeypatch):
    """Выключение агента гасит его дремлющие слоты (зомби codex 22.11: цикл
    6 суток полнил 403-поллинг после выключения владельцем). Слот с живой
    арендой не трогается — начатая задача дорешивается (T365)."""
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.META, config.LEASES, config.RUNTIME):
        d.mkdir(parents=True, exist_ok=True)
    monkeypatch.setattr(config, "is_sandboxed", lambda: False)
    monkeypatch.setattr(config, "ROOT", tmp_path)
    (tmp_path / "scripts").mkdir()
    (tmp_path / "scripts" / "agent-loop.sh").write_text("#", encoding="utf-8")

    calls = []

    def fake_run(cmd, **kwargs):
        calls.append((Path(cmd[1]).name, cmd[2], cmd[3]))  # (script, agent, mode)
        return subprocess.CompletedProcess(cmd, 0, "остановлен", "")

    # Проверяем команду управления циклом отдельно от системного vm_stat.
    monkeypatch.setattr("server.runtime_control.pressure", lambda: {"limited": False})
    monkeypatch.setattr(orchestrator.subprocess, "run", fake_run)
    monkeypatch.setattr(orchestrator, "slot_alive", lambda aid: True)
    monkeypatch.setattr(orchestrator.shutil, "which", lambda name: "/usr/bin/" + name)

    # выключенный claude с двумя живыми слотами и без аренд — оба гасятся
    agents.set_enabled("claude", False)
    fake_status = {"agents": {
        "claude": {"enabled": False, "desired_slots": [],
                   "alive_slots": [0, 1]},
        "opencode": {"enabled": True, "desired_slots": [0],
                     "alive_slots": []},
    }}
    monkeypatch.setattr(orchestrator, "status", lambda *a, **kw: fake_status)
    res = orchestrator.autoscale_tick()
    assert res["stopped"] == ["claude", "claude#1"]
    assert res["started"] == ["opencode"]
    assert calls == [("agent-loop.sh", "claude", "stop"),
                     ("agent-loop.sh", "claude", "stop")]

    # живая аренда claude — слоты выключенного агента сохраняются
    calls.clear()
    lease = config.LEASES / "t1"
    lease.mkdir()
    (lease / "owner.json").write_text('{"agent": "claude#1"}', encoding="utf-8")
    res = orchestrator.autoscale_tick()
    assert res["stopped"] == [] and calls == []

def test_autoscale_spares_parked_disabled_loop(tmp_path, monkeypatch):
    """03.12 (T3094): спящий цикл выключенного агента (маркер parked от
    agent-loop.sh) не гасится — иначе launchd KeepAlive поднимает убитый
    цикл снова, и пара «stop - respawn» молотит ~1 спавн/мин (5400 циклов
    за 4 суток на выключенном codex)."""
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.META, config.LEASES, config.RUNTIME):
        d.mkdir(parents=True, exist_ok=True)
    monkeypatch.setattr(config, "is_sandboxed", lambda: False)
    monkeypatch.setattr(config, "ROOT", tmp_path)
    (tmp_path / "scripts").mkdir()
    (tmp_path / "scripts" / "agent-loop.sh").write_text("#", encoding="utf-8")

    calls = []

    def fake_run(cmd, **kwargs):
        calls.append(cmd[3])  # режим stop
        return subprocess.CompletedProcess(cmd, 0, "остановлен", "")

    # Проверяем команду управления циклом отдельно от системного vm_stat.
    monkeypatch.setattr("server.runtime_control.pressure", lambda: {"limited": False})
    monkeypatch.setattr(orchestrator.subprocess, "run", fake_run)
    monkeypatch.setattr(orchestrator, "slot_alive", lambda aid: True)
    monkeypatch.setattr(orchestrator.shutil, "which", lambda name: "/usr/bin/" + name)
    agents.set_enabled("codex", False)
    fake_status = dict(agents=dict(
        codex=dict(enabled=False, desired_slots=[], alive_slots=[0]),
        opencode=dict(enabled=True, desired_slots=[0], alive_slots=[]),
    ))
    monkeypatch.setattr(orchestrator, "status", lambda *a, **kw: fake_status)

    # маркер паузы стоит - codex-цикл не гасится
    marker = config.RUNTIME / "agent-loop-codex.parked"
    marker.write_text("123", encoding="utf-8")
    res = orchestrator.autoscale_tick()
    assert res["stopped"] == [] and calls == []

    # маркера нет - штатное гашение работает как раньше
    marker.unlink()
    res = orchestrator.autoscale_tick()
    assert res["stopped"] == ["codex"] and calls == ["stop"]
