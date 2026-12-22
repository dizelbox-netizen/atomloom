import json
import os
import time

import pytest

from server import agents, config, llm, main


@pytest.fixture(autouse=True)
def isolated_health(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "STATE", tmp_path)
    for name in ("TASKS", "META", "RUNTIME", "LEASES", "SKILLS", "BACKUPS_DIR"):
        path = tmp_path / name.lower()
        path.mkdir()
        monkeypatch.setattr(config, name, path)
    monkeypatch.setattr(config, "_ROLE_SET", {"exec": True, "adviser": True})
    monkeypatch.setattr(config, "_ROLE_PROVIDERS", {"exec": [], "adviser": []})
    monkeypatch.setattr(config, "AGENT_LOOP_AGENTS", [])
    monkeypatch.setattr(llm, "_metrics_path", lambda: config.AUDIT / "llm-metrics.jsonl")
    monkeypatch.setitem(llm.PROVIDERS, "health-test", lambda *a, **kw: llm.LLMResponse())


def test_configured_model_without_key_is_unavailable(monkeypatch):
    roles = {r: [{"provider": "anthropic", "model": "m"}] for r in ("exec", "adviser")}
    monkeypatch.setattr(config, "_ROLE_PROVIDERS", roles)
    monkeypatch.setattr(config, "LLM_ANTHROPIC_API_KEY", "")
    health = main.health()
    assert health["exec_roles"] == 1
    assert health["engine_ready"] is False
    assert health["adviser_ready"] is False
    readiness = health["llm_readiness"]["exec"]
    assert readiness["configured"] is True
    assert readiness["state"] == "UNAVAILABLE"
    assert "ANTHROPIC_API_KEY" in readiness["reason"]


def test_unprobed_model_can_be_tried_without_claiming_verified_readiness(monkeypatch):
    monkeypatch.setattr(config, "_ROLE_PROVIDERS", {
        "exec": [{"provider": "health-test", "model": "m"}], "adviser": [],
    })
    health = main.health()
    assert health["engine_ready"] is True
    assert health["llm_readiness"]["exec"]["state"] == "DEGRADED"
    assert "нет свежих" in health["llm_readiness"]["exec"]["reason"]
    llm._metrics_path().write_text(json.dumps({
        "provider": "health-test", "model": "m", "at": time.time(), "ok": True,
        "duration_ms": 10,
    }) + "\n", encoding="utf-8")
    assert main.health()["llm_readiness"]["exec"]["state"] == "READY"


def test_open_circuit_is_not_available_even_with_recent_success(monkeypatch):
    monkeypatch.setattr(config, "_ROLE_PROVIDERS", {
        "exec": [{"provider": "health-test", "model": "m"}], "adviser": [],
    })
    monkeypatch.setitem(llm._CB_STATE, "health-test/m", {
        "failures": 2, "until": time.time() + 60,
    })
    health = main.health()
    assert health["engine_ready"] is False
    assert health["llm_readiness"]["exec"]["state"] == "DEGRADED"
    assert "circuit breaker" in health["llm_readiness"]["exec"]["reason"]


def test_available_fallback_keeps_role_available(monkeypatch):
    monkeypatch.setattr(config, "LLM_ANTHROPIC_API_KEY", "")
    monkeypatch.setattr(config, "_ROLE_PROVIDERS", {
        "exec": [{"provider": "anthropic", "model": "missing-key"},
                 {"provider": "health-test", "model": "m"}], "adviser": [],
    })
    assert main.health()["engine_ready"] is True
    monkeypatch.setattr(config, "LLM_DISABLED", {"health-test"})
    assert main.health()["engine_ready"] is False


def test_health_detects_changes_in_nested_server_packages(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "ROOT", tmp_path)
    source = tmp_path / "server" / "tools" / "tool.py"
    source.parent.mkdir(parents=True)
    source.write_text("pass\n", encoding="utf-8")
    os.utime(source, (main._PROC_START + 60, main._PROC_START + 60))
    code = main.health()["code"]
    assert code["restart_needed"] is True
    assert code["newest_file"] == "tools/tool.py"


def test_disabled_agent_heartbeat_does_not_claim_a_live_queue(monkeypatch):
    monkeypatch.setattr(config, "AGENT_LOOP_AGENTS", ["codex"])
    monkeypatch.setattr(main.shutil, "which", lambda _name: "/test/agent")
    (config.RUNTIME / "agent-loop-codex.heartbeat").touch()
    (config.RUNTIME / "agent-loop-opencode.heartbeat").touch()
    agents.set_enabled("codex", False)
    assert main.health()["loop_alive"] is False
    agents.set_enabled("codex", True)
    assert main.health()["loop_alive"] is True


def test_malformed_metric_lines_do_not_break_health():
    valid = {"provider": "health-test", "model": "m", "at": time.time(),
             "ok": True, "duration_ms": 8}
    rows = [None, [], "bad", {"at": time.time()},
            {**valid, "provider": []}, {**valid, "duration_ms": "oops"},
            {**valid, "at": float("nan")}, valid]
    llm._metrics_path().write_text(
        "{unfinished\n" + "\n".join(json.dumps(r) for r in rows) + "\n", encoding="utf-8")
    health = main.health()
    assert health["ok"] is True
    assert health["llm_metrics"]["recent"] == [valid]
    assert health["llm_metrics"]["by_provider"]["health-test"]["avg_ms"] == 8


def test_slow_report_is_shared_without_blocking_liveness(monkeypatch):
    import threading
    from concurrent.futures import ThreadPoolExecutor
    monkeypatch.setattr(config, "EVAL_REPLAY", False)
    started, finish = threading.Event(), threading.Event()
    calls = []

    def slow():
        calls.append(1)
        started.set()
        assert finish.wait(5)
        return "ready"

    with ThreadPoolExecutor(max_workers=6) as workers:
        reports = [workers.submit(main._detail, ("quality-report", 14), slow) for _ in range(5)]
        assert started.wait(2)
        try:
            assert workers.submit(main._detail, "health-test", lambda: 42).result(timeout=2) == 42
        finally:
            finish.set()
        assert [r.result() for r in reports] == ["ready"] * 5
    assert calls == [1]


def test_idle_peek_uses_observed_directory_and_new_task_invalidates(monkeypatch):
    from server import queue_service, store
    store.observe_task_files()
    original = store.task_files
    scans = []
    def scan():
        scans.append(1)
        return original()
    monkeypatch.setattr(store, "task_files", scan)
    assert queue_service.next_for("codex", {"bash"}, peek=True) is None
    assert not scans
    task = store.create_task(text="Check queue invalidation")
    assert queue_service.next_for("codex", {"bash"}, peek=True)["id"] == task["id"]
    assert scans and store.read_task(task["id"])["status"] == "open"


def test_peek_with_open_tasks_reuses_catalog_but_claim_scans(monkeypatch):
    from server import queue_service, store
    task = store.create_task(text="Проверить очередь")
    store.observe_task_files()
    scans = []
    files = store.task_files
    def scan():
        scans.append(1)
        return files()
    monkeypatch.setattr(store, "task_files", scan)
    assert queue_service.next_for("codex", {"bash"}, peek=True)["id"] == task["id"]
    assert not scans
    assert queue_service.next_for("codex", {"bash"})["id"] == task["id"]
    assert scans


def test_http_liveness_bypasses_busy_diagnostics(monkeypatch):
    import threading
    from concurrent.futures import ThreadPoolExecutor
    from fastapi.testclient import TestClient

    started, release = threading.Event(), threading.Event()

    def slow():
        started.set()
        assert release.wait(8)
        return {"ok": True, "diagnostic": "full"}

    monkeypatch.setattr(main, "health", slow)
    client = TestClient(main.app, base_url="http://127.0.0.1")
    with ThreadPoolExecutor(max_workers=2) as pool:
        details = pool.submit(client.get, "/api/health")
        try:
            assert started.wait(3)
            response = pool.submit(client.get, "/api/health?live=1").result(timeout=3)
            assert response.status_code == 200 and response.json() == {"ok": True}
            assert not details.done()
        finally:
            release.set()
        assert details.result().json()["diagnostic"] == "full"
