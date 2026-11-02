"""Тесты нового системного слоя: оркестратор, кэш, обучение, плагины, backup."""
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

from server import backup, cache, config, learning, orchestrator, plugins, store


@pytest.fixture()
def client(tmp_path, monkeypatch):
    attrs = ["TASKS", "META", "INBOX", "RUNTIME", "KNOWLEDGE", "CONTEXT",
             "SKILLS", "PLUGINS_DIR", "BACKUPS_DIR"]
    for attr in attrs:
        monkeypatch.setattr(config, attr, tmp_path / attr.lower())
        getattr(config, attr).mkdir(parents=True, exist_ok=True)
    cache.clear()
    return TestClient(__import__("server.main", fromlist=["app"]).app)


def test_cache_persists_and_expires(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    config.META.mkdir()
    cache.clear()
    key = cache.key("test", {"a": 1})
    cache.set_value(key, {"value": 42}, ttl_s=60)
    assert cache.get(key) == {"value": 42}
    cache.set_value(key, {"value": 43}, ttl_s=-1)
    assert cache.get(key) is None


def test_orchestrator_selects_more_important_task():
    low = {"id": "low", "importance": "low", "tags": [], "text": "обычное",
           "attempts": 0}
    high = {"id": "high", "importance": "high", "tags": [], "text": "важное",
            "attempts": 0}
    chosen = orchestrator.select_task([low, high], "opencode", {"bash"})
    assert chosen["id"] == "high"


def test_learning_updates_and_predicts(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "LEARNING_DB", tmp_path / "learning.json")
    learning.reset()
    t = {"id": "t", "text": "сделай простой отчёт", "importance": "normal",
         "tags": ["test"], "skill": "report"}
    learning.record_outcome(t, "opencode", "done")
    t2 = {"id": "t2", "text": "сложная миграция", "importance": "high",
          "tags": ["deploy"], "attempts": 5}
    learning.record_outcome(t2, "opencode", "blocked")
    assert learning.stats()["events"] == 1  # блокировка — нейтральный исход
    learning.record_outcome(t2, "opencode", "failed")
    stats = learning.stats()
    assert stats["events"] == 2
    assert 0.0 <= learning.predict_success(t, "opencode") <= 1.0


def test_plugins_api_http(client, monkeypatch):
    class FakeResp:
        status_code = 200
        text = "ok"
        def json(self): return {"ok": True}
    monkeypatch.setattr(plugins.httpx, "request",
                        lambda method, url, **kw: FakeResp())
    r = client.post("/api/plugins", json={
        "name": "test-http", "type": "http", "url": "https://example.com/api",
        "method": "GET", "description": "test"})
    assert r.status_code == 200
    assert r.json()["name"] == "test-http"


def test_backup_roundtrip(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "ROOT", tmp_path)
    monkeypatch.setattr(config, "TASKS", tmp_path / "state" / "tasks")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "state" / "skills")
    monkeypatch.setattr(config, "KNOWLEDGE", tmp_path / "state" / "knowledge")
    monkeypatch.setattr(config, "CONTEXT", tmp_path / "state" / "context")
    monkeypatch.setattr(config, "INBOX", tmp_path / "state" / "inbox")
    monkeypatch.setattr(config, "META", tmp_path / "state" / "meta")
    monkeypatch.setattr(config, "BACKUPS_DIR", tmp_path / "state" / "backups")
    for p in (config.TASKS, config.SKILLS, config.KNOWLEDGE, config.CONTEXT,
              config.INBOX, config.META, config.BACKUPS_DIR):
        p.mkdir(parents=True, exist_ok=True)
    (config.TASKS / "x.md").write_text("---\nid: x\n---\n\n", encoding="utf-8")
    b = backup.create_backup("test")
    assert Path(b["path"]).exists()
    assert backup.restore(b["file"], confirm=True)["restored"] == b["file"]


def test_system_status_and_feedback(client, tmp_path):
    t = store.create_task(text="проверка обратной связи")
    assert client.get("/api/system/status").status_code == 200
    r = client.post(f"/api/tasks/{t['id']}/feedback", json={"score": 1.0})
    assert r.status_code == 200
    assert r.json()["feedback_score"] == 1.0
    r = client.post(f"/api/tasks/{t['id']}/feedback", json={"score": 3.0})
    assert r.status_code == 400
