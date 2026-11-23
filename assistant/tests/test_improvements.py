"""Смоук-тесты новых слоёв: observability, security, queue, index, context, LLM."""
import time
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


def test_security_rejects_mixed_public_private_dns(monkeypatch):
    import socket

    monkeypatch.setattr(config, "BRIDGE_FETCH_DNS_PRIVATE_CHECK", True)
    monkeypatch.setattr(
        security.socket, "getaddrinfo",
        lambda *_a, **_kw: [
            (socket.AF_INET, socket.SOCK_STREAM, 6, "", ("8.8.8.8", 0)),
            (socket.AF_INET, socket.SOCK_STREAM, 6, "", ("127.0.0.1", 0)),
        ],
    )
    with pytest.raises(ValueError, match="non-public"):
        security.assert_fetch_allowed("https://mixed.example/path")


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


def test_queue_metrics_use_lifecycle_timestamps(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir()
    search_index.DB = config.META / "tasks.index.db"
    task = store.create_task(text="метрика цикла")
    queue_service.append_history(task["id"], from_status="open",
                                 to_status="in_progress", actor="codex",
                                 reason="claim")
    queue_service.append_history(task["id"], from_status="in_progress",
                                 to_status="done", actor="codex",
                                 reason="finish")
    store.update_task(task["id"], status="done", history=[
        *store.read_task(task["id"])["history"], "legacy malformed entry",
    ])

    stats = search_index.stats()
    assert stats["claim_samples"] == 1
    assert stats["sampled_tasks"] == 1
    assert stats["avg_claim_latency_s"] is not None
    assert stats["last_terminal"]["id"] == task["id"]
    assert stats["last_terminal"]["status"] == "done"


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


def test_context_search_includes_fts_task_hits(client):
    """T776: запрос по ID из хода работы (напр. «OMS-10088») отдаёт задачу
    первой даже на фоне generic oms-документов — дословное FTS-совпадение
    важнее размытого скоринга context-поиска."""
    config.TASKS.mkdir(parents=True, exist_ok=True)
    config.KNOWLEDGE.mkdir(parents=True, exist_ok=True)
    (config.KNOWLEDGE / "oms-guide.md").write_text(
        "---\ntitle: oms-guide\n---\nOMS — общее руководство по системе OMS.")
    t = store.create_task(
        text="перенос миграции OMS-99999: ветка от develop, отдельный MR", tags=[])
    r = client.get("/api/context/search", params={"q": "OMS-99999"})
    hits = r.json()
    assert hits, "должен быть хоть один хит"
    assert hits[0]["kind"] == "task" and hits[0]["task_id"] == t["id"]
    assert hits[0]["ref"] == "task:" + t["id"]
    # пустой/мусорный запрос не тянет fallback «свежие задачи» из FTS
    r = client.get("/api/context/search", params={"q": "нет такой комбинации xyzq"})
    assert isinstance(r.json(), list)


def test_context_search_multiword_finds_task_via_fts(client):
    """T776 (rework 2, уточнение владельца): многословный запрос без точной
    фразы («миграция OMS-12345 курьер постинга») находит задачу — FTS
    fallback на AND-пересечение токенов, а не только дословная фраза."""
    config.TASKS.mkdir(parents=True, exist_ok=True)
    t = store.create_task(
        text="миграция группы 1 OMS-12345 выполнена: группа «Курьер постинга», MR !123",
        tags=[])
    store.create_task(text="правка фронтенда поиска: фильтры и сортировка", tags=[])
    r = client.get(
        "/api/context/search",
        params={"q": "миграция OMS-12345 курьер постинга"})
    hits = r.json()
    assert hits, "должен быть хоть один хит"
    assert any(h.get("task_id") == t["id"] for h in hits[:5]), hits[:5]


def test_context_search_sees_task_notes_and_updates(monkeypatch, tmp_path):
    """T776 (rework, уточнение владельца): контент чата задачи (заметки)
    находится поиском, а правки задачи подхватываются без полной пересборки
    индекса (юнит-кэш ключуется по содержимому)."""
    monkeypatch.setattr(config, "ROOT", tmp_path)
    monkeypatch.setattr(config, "KNOWLEDGE", tmp_path / "knowledge")
    monkeypatch.setattr(config, "CONTEXT", tmp_path / "context")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(context, "_CACHE_REBUILD_GAP_S", 0.0)
    monkeypatch.setattr(context, "_UNIT_CACHE", {})
    monkeypatch.setattr(context, "_DOC_CACHE", dict(fp=None, docs=None,
                                                    built=0.0, stems_tf=None,
                                                    stems=None,
                                                    stem_tokens=None))
    config.TASKS.mkdir(parents=True, exist_ok=True)
    config.KNOWLEDGE.mkdir(parents=True, exist_ok=True)
    t = store.create_task(text="задача про очистку кэша диска", tags=[],
                          allow_duplicate=True)
    store.append_note(t["id"],
                      "договорились использовать OMS-55501 в качестве пилота")
    hits = context.search("OMS-55501", limit=5)
    assert any(h.get("task_id") == t["id"] for h in hits), hits
    # правка заметки подхватывается: новое упоминание находится
    store.append_note(t["id"], "финальный код пилота OMS-77700")
    hits2 = context.search("OMS-77700", limit=5)
    assert any(h.get("task_id") == t["id"] for h in hits2), hits2


def test_llm_metrics_and_reset(monkeypatch, tmp_path):
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    config.META.mkdir()
    llm._metric("fake", "m", ok=True, duration_ms=11)
    metrics = llm.llm_metrics(limit=10)
    assert metrics["by_provider"]["fake"]["ok"] == 1
    llm.reset_circuit_breakers()


def test_context_search_prefix_and_recency(tmp_path, monkeypatch):
    """Переделка поиска (T407, уточнение владельца «поиск отстой»):
    усечённый запрос находит слово по префиксу, свежие документы выше."""
    monkeypatch.setattr(config, "ROOT", tmp_path)
    monkeypatch.setattr(config, "KNOWLEDGE", tmp_path / "knowledge")
    monkeypatch.setattr(config, "CONTEXT", tmp_path / "context")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    config.KNOWLEDGE.mkdir()
    (config.KNOWLEDGE / "design.md").write_text(
        "---\ntitle: Редизайн UI\n---\nРедизайн ассистента затрагивает токены и темы.")
    # префикс: «редиз» → «редизайн» (точного совпадения токена нет)
    hits = context.search("редиз")
    assert hits and hits[0]["title"] == "Редизайн UI"
    # сниппет строится по реальному токену документа, а не по усечению
    assert "Редизайн" in hits[0]["snippet"] or "редизайн" in hits[0]["snippet"]
    # свежесть: документ со свежим mtime ранжируется выше равного по тексту
    (config.KNOWLEDGE / "design.md").write_text(
        "---\ntitle: Редизайн UI\n---\nРедизайн ассистента затрагивает токены и темы.")
    old = tmp_path / "old.md"
    (config.KNOWLEDGE / "design2.md").write_text(
        "---\ntitle: Редизайн UI второй\n---\nРедизайн ассистента затрагивает токены и темы.")
    import os
    two_weeks_ago = time.time() - 14 * 86400
    os.utime(config.KNOWLEDGE / "design2.md", (two_weeks_ago, two_weeks_ago))
    hits = context.search("редизайн ассистента")
    assert hits[0]["path"].endswith("design.md")  # свежий — выше
    assert hits[1]["path"].endswith("design2.md")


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


def test_skill_input_api_preview_and_run(client):
    store.ensure_skill("api-summary", context="Подготовить сводку")
    patched = client.patch("/api/skills/api-summary", json={
        "inputs": [{"name": "date", "type": "string", "required": True}],
        "success_criteria": ["Указать период"],
    })
    assert patched.status_code == 200

    preview = client.post("/api/skills/api-summary/preview", json={
        "inputs": {"date": "2026-11-01"},
    })
    assert preview.status_code == 200
    assert "2026-11-01" in preview.json()["text"]
    assert "Указать период" in preview.json()["text"]
    assert client.post("/api/skills/api-summary/preview", json={
        "inputs": {"unknown": "value"},
    }).status_code == 400

    run = client.post("/api/skills/api-summary/run", json={
        "inputs": {"date": "2026-11-01"},
    })
    assert run.status_code == 200
    assert run.json()["skill_inputs"] == {"date": "2026-11-01"}
    assert run.json()["status"] == "open"


def test_adviser_endpoints_clear_error_when_not_configured(client, monkeypatch):
    """Уточнение владельца 04.11: нерабочих механизмов быть не должно — без
    настроенного советника AI-эндпоинты дают внятную 400 («выберите модель на
    странице Подключения»), а не 502 «...None»; health отдаёт adviser_ready."""
    monkeypatch.setattr(config, "_ROLE_SET",
                        {"exec": False, "adviser": True})
    monkeypatch.setattr(config, "_ROLE_PROVIDERS",
                        {"exec": [], "adviser": []})
    h = client.get("/api/health").json()
    assert h.get("adviser_ready") is False
    r = client.post("/api/skills/ai-draft", json={"prompt": "навык"})
    assert r.status_code == 400
    assert "советник не настроен" in r.json()["detail"]
    t = store.create_task(text="задача для советника")
    r = client.post("/api/tasks/%s/suggest-stages" % t["id"])
    assert r.status_code == 400
    assert "советник не настроен" in r.json()["detail"]
