"""Смоук-тесты новых слоёв: observability, security, queue, index, context, LLM."""
from datetime import datetime, timezone

import pytest

from fastapi.testclient import TestClient

from server import config, context, llm, main, observability, queue_service, search_index, security, store


def test_observability_records_last_status(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    (config.RUNTIME).mkdir()
    observability.record_ok("test-loop", {"items": 1})
    observability.record_fail("test-loop", "boom")
    status = observability.status()
    assert status["test-loop"]["ok"] is False
    assert status["test-loop"]["error"] == "boom"
    assert observability.read_events("loop")[-1]["error"] == "boom"


def test_security_blocks_private_literal_and_dangerous_cmd():
    with pytest.raises(ValueError):
        security.assert_fetch_allowed("http://169.254.169.254/latest/meta-data")
    with pytest.raises(ValueError):
        security.assert_fetch_allowed("http://metadata.google.internal/computeMetadata")
    assert security.is_command_allowed("printf ok")[0] is True
    assert security.is_command_allowed("sudo rm -rf /")[0] is False


def test_bridge_token_requires_header(client, monkeypatch):
    """Токен моста: неверный — 401 даже локально; верный — ок; пустой без
    токена локально допустим (десктопный UI без ?bt=). Не-loopback без
    токена закрыт совсем (403) — покрывается require_bridge_access (T038)."""
    monkeypatch.setenv("ASSISTANT_BRIDGE_TOKEN", "secret")
    r = client.post("/api/bridge/fetch", headers={"X-Assistant-Token": "wrong"},
                    json={"url": "https://example.com"})
    assert r.status_code == 401
    r = client.post("/api/bridge/fetch", headers={"X-Assistant-Token": "secret"},
                    json={"url": "https://example.com"})
    # при тестовом DNS может вернуть http_error, но не 401
    assert r.status_code == 200


def test_mobile_qr_local_only(client, monkeypatch):
    """QR с токеном моста отдаётся только loopback-клиентам (T038);
    /api/mobile/info — без токена, доступен всем (фронт решает, что показать)."""
    from server import main as main_mod
    monkeypatch.setenv("ASSISTANT_BRIDGE_TOKEN", "secret")
    monkeypatch.setattr(main_mod, "_lan_ip", lambda: "192.168.1.10")
    r = client.get("/api/mobile/qr")
    assert r.status_code == 200
    assert r.json()["url"].endswith("?bt=secret")
    assert "192.168.1.10:8700" in r.json()["url"]
    r = client.get("/api/mobile/qr.svg")
    assert r.status_code == 200 and "svg" in r.headers["content-type"]
    r = client.get("/api/mobile/info")
    assert r.status_code == 200 and "url" in r.json()
    assert main_mod.security_mod._is_local_client("127.0.0.1")
    assert main_mod.security_mod._is_local_client("testclient")
    assert not main_mod.security_mod._is_local_client("192.168.1.50")


def test_queue_history_and_backoff(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir()
    t = store.create_task(text="проверка истории")
    card = queue_service.next_for("agent-a", {"bash"}, lease_s=60)
    assert card and card["id"] == t["id"]
    assert card["history"][-1]["to"] == "in_progress"
    queue_service.mark_backoff(t["id"], "agent-a")
    assert (store.read_task(t["id"]).get("next_claim_after") or "")


def test_sqlite_index(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir()
    search_index.DB = config.META / "tasks.index.db"
    t = store.create_task(text="уникальный SQL индекс", tags=["db"])
    found = search_index.search("SQL индекс")
    assert any(x["id"] == t["id"] for x in found)


def test_local_context_search(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "ROOT", tmp_path)
    monkeypatch.setattr(config, "KNOWLEDGE", tmp_path / "knowledge")
    monkeypatch.setattr(config, "CONTEXT", tmp_path / "context")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    config.KNOWLEDGE.mkdir()
    (config.KNOWLEDGE / "payments.md").write_text(
        "---\ntitle: Payments\n---\n# Payments\nRetry идёт через SQS и dead letter queue.")
    hits = context.search("dead letter queue")
    assert hits and hits[0]["path"].endswith("payments.md")


def test_context_search_finds_tasks_and_results(tmp_path, monkeypatch):
    """T030: поиск находит задачи (в т.ч. по result/notes) и отдаёт task_id."""
    monkeypatch.setattr(config, "ROOT", tmp_path)
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "KNOWLEDGE", tmp_path / "knowledge")
    monkeypatch.setattr(config, "CONTEXT", tmp_path / "context")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    search_index.DB = config.META / "tasks.index.db"
    config.TASKS.mkdir(parents=True)
    t = store.create_task(text="починить поиск по задачам", tags=[])
    store.update_task(t["id"], result="поиск теперь находит результат задачи")
    hits = context.search("находит результат задачи")
    assert hits and hits[0]["kind"] == "task" and hits[0]["task_id"] == t["id"]
    # задача не подсказывается сама к себе в relevant_for_task (T209)
    task = store.read_task(t["id"])
    self_hits = context.relevant_for_task(task)
    assert not any(h.get("task_id") == t["id"] for h in self_hits)


def test_llm_metrics_and_reset(monkeypatch, tmp_path):
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    config.META.mkdir()
    llm._metric("fake", "m", ok=True, duration_ms=11)
    metrics = llm.llm_metrics(limit=10)
    assert metrics["by_provider"]["fake"]["ok"] == 1
    llm.reset_circuit_breakers()


@pytest.fixture()
def client(tmp_path, monkeypatch):
    for attr in ("TASKS", "META", "INBOX", "RUNTIME", "KNOWLEDGE", "CONTEXT", "SKILLS"):
        monkeypatch.setattr(config, attr, tmp_path / attr.lower())
        getattr(config, attr).mkdir(parents=True, exist_ok=True)
    return TestClient(main.app)


def test_api_diagnostics_routes(client):
    r = client.get("/api/llm/metrics")
    assert r.status_code == 200
    r = client.get("/api/tasks/search", params={"q": "нет такой"})
    assert r.status_code == 200 and isinstance(r.json(), list)
    r = client.get("/api/context/search", params={"q": "нет такой"})
    assert r.status_code == 200 and isinstance(r.json(), list)
