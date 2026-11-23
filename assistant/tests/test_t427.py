"""Тесты улучшений T427 (владелец: «внедри все»).

Покрывают: рестарт-детектор, self-probe-петлю (поля health), debounce ручного
запуска навыка, anti-churn (release open на done), дашборд качества,
авто-recall знаний при claim, дистилляцию опыта, разовые напоминания.
"""
import json

import pytest

from fastapi.testclient import TestClient

from server import config, main, store, scheduler


@pytest.fixture()
def client(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "KNOWLEDGE", tmp_path / "knowledge")
    monkeypatch.setattr(config, "CONTEXT", tmp_path / "context")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.LEASES, config.KNOWLEDGE, config.CONTEXT, config.SKILLS):
        d.mkdir(parents=True)
    return TestClient(main.app)


def test_health_has_restart_detector(client):
    """P0-2: health сообщает про код на диске vs рантайм."""
    r = client.get("/api/health")
    assert r.status_code == 200
    code = r.json().get("code")
    assert isinstance(code, dict)
    assert "restart_needed" in code
    assert code["restart_needed"] in (True, False)


def test_health_self_probe_registered(client):
    """P0-3: self-probe цикл заведён (появляется в loops после первого тика
    или отсутствует до него — но не ломает health)."""
    r = client.get("/api/health")
    assert r.status_code == 200
    assert "loops" in r.json()


def test_run_skill_debounce(client):
    """P0-4: повторный ручной запуск навыка раньше 60 c — 429, дубля нет."""
    client.post("/api/skills", json=dict(
        name="deb-test", text="тестовый навык", enabled=True))
    r1 = client.post("/api/skills/deb-test/run")
    assert r1.status_code == 200
    r2 = client.post("/api/skills/deb-test/run")
    assert r2.status_code == 429
    # force обходит debounce (но не лимит max_concurrent: первый экземпляр
    # ещё открыт — store отклоняет второй активный, и это правильно)
    r3 = client.post("/api/skills/deb-test/run", json=dict(force=True))
    assert r3.status_code == 400
    assert "active task" in r3.json()["detail"]


def test_release_open_on_done_blocked(client):
    """P1-9: release open на завершённой задаче — 409 (anti-churn)."""
    t = client.post("/api/tasks", json=dict(text="задача")).json()
    tid = t["id"]
    # fencing (assistant-006): release обязан предъявить run_id из claim
    lease = client.post("/api/tasks/" + tid + "/claim",
                        json=dict(agent="claude")).json()["lease"]
    client.post("/api/tasks/" + tid + "/release",
                json=dict(agent="claude", status="done", result="готово",
                          run_id=lease["run_id"]))
    r = client.post("/api/tasks/" + tid + "/release",
                    json=dict(agent="claude", status="open"))
    assert r.status_code == 409
    # reopen через уточнение владельца работает
    r2 = client.post("/api/tasks/" + tid + "/note",
                     json=dict(text="доработай ещё", resume=True))
    assert r2.status_code == 200
    assert client.get("/api/tasks/" + tid).json()["status"] == "open"


def test_quality_dashboard(client):
    """P4-17: дашборд качества считает reopen и blocked из фактов."""
    t = client.post("/api/tasks", json=dict(text="метрики")).json()
    tid = t["id"]
    lease = client.post("/api/tasks/" + tid + "/claim",
                        json=dict(agent="claude")).json()["lease"]
    client.post("/api/tasks/" + tid + "/release",
                json=dict(agent="claude", status="done", result="ok",
                          run_id=lease["run_id"]))
    t2 = client.post("/api/tasks", json=dict(text="сломалась")).json()
    lease2 = client.post("/api/tasks/" + t2["id"] + "/claim",
                         json=dict(agent="claude")).json()["lease"]
    client.post("/api/tasks/" + t2["id"] + "/release",
                json=dict(agent="claude", status="blocked",
                          result="нужен доступ", run_id=lease2["run_id"]))
    r = client.get("/api/quality/dashboard")
    assert r.status_code == 200
    d = r.json()
    assert d["done"] >= 1
    assert d["blocked"] >= 1
    assert 0.0 <= d["reopen_rate"] <= 1.0
    assert isinstance(d["trend"], list)


def test_quality_dashboard_reliability(client):
    """T695 (пункт 1.1 плана T694): метрики надёжности очереди — done с
    первого claim, ретраи, re-open после уточнения, вмешательства владельца.
    Заодно: история пишется ключами from/to — метрики не должны быть нулями
    при живых фактах (раньше дашборд читал несуществующие to_status)."""
    # задача 1: done с первого claim
    t1 = client.post("/api/tasks", json=dict(text="с первого раза")).json()
    lease1 = client.post("/api/tasks/" + t1["id"] + "/claim",
                         json=dict(agent="claude")).json()["lease"]
    client.post("/api/tasks/" + t1["id"] + "/release",
                json=dict(agent="claude", status="done", result="ok",
                          run_id=lease1["run_id"]))
    # задача 2: done, затем re-open уточнением владельца, второй claim, снова done
    t2 = client.post("/api/tasks", json=dict(text="с доработкой")).json()
    lease2 = client.post("/api/tasks/" + t2["id"] + "/claim",
                         json=dict(agent="claude")).json()["lease"]
    client.post("/api/tasks/" + t2["id"] + "/release",
                json=dict(agent="claude", status="done", result="почти",
                          run_id=lease2["run_id"]))
    r = client.post("/api/tasks/" + t2["id"] + "/note",
                    json=dict(text="доработай ещё"))
    assert r.status_code == 200
    lease2b = client.post("/api/tasks/" + t2["id"] + "/claim",
                          json=dict(agent="claude")).json()["lease"]
    # Уточнение выполнено. Технический блок проверки можно закрыть отдельно.
    marked = client.post(f"/api/tasks/{t2['id']}/plan/toggle",
                         json={"path": [0], "done": True})
    assert marked.status_code == 200
    released = client.post("/api/tasks/" + t2["id"] + "/release",
                           json=dict(agent="claude", status="done", result="готово",
                                     confirm_unchecked_plan=True,
                                     run_id=lease2b["run_id"]))
    assert released.status_code == 200
    d = client.get("/api/quality/dashboard").json()
    assert d["first_try_done"] >= 1
    assert d["retried_done"] >= 1
    assert d["first_try_rate"] is not None and 0.0 < d["first_try_rate"] < 1.0
    assert d["reopened"] >= 1
    assert d["owner_interventions"] >= 1  # уточнение владельца по задаче 2
    assert d["avg_attempts"] is not None and d["avg_attempts"] >= 1.0
    assert d["median_solve_s"] is not None  # from/to починен и здесь
    # задача 3: blocked — попадает в среднее попыток
    t3 = client.post("/api/tasks", json=dict(text="упёрлась")).json()
    lease3 = client.post("/api/tasks/" + t3["id"] + "/claim",
                         json=dict(agent="claude")).json()["lease"]
    client.post("/api/tasks/" + t3["id"] + "/release",
                json=dict(agent="claude", status="blocked",
                          result="нужен доступ", run_id=lease3["run_id"]))
    d3 = client.get("/api/quality/dashboard").json()
    assert d3["done"] == d["done"] + 0
    assert d3["avg_attempts"] is not None


def test_recall_knowledge(tmp_path, monkeypatch):
    """P2-11: recall находит знание по токенам задачи."""
    monkeypatch.setattr(config, "KNOWLEDGE", tmp_path / "knowledge")
    (tmp_path / "knowledge").mkdir()
    (tmp_path / "knowledge" / "net-fix.md").write_text(
        "# Внешняя сеть\nЕсли WebFetch proxy refused — используй браузерный MCP chrome-devtools.",
        encoding="utf-8")
    hits = __import__("server.knowledge", fromlist=["recall"]).recall(
        "WebFetch proxy refused — как чинить внешний доступ?", limit=3)
    assert hits, "recall не нашёл очевидное знание"
    assert any(h.get("source") == "file" for h in hits)


def test_distill_experience(tmp_path, monkeypatch):
    """P3-14: после 5 прогонов опыт сворачивается в Шаги-подсказки."""
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    (tmp_path / "skills").mkdir()
    sk = store.ensure_skill("dist-test", context="тестовый навык")
    assert sk
    for i in range(5):
        store.append_experience("dist-test", "2026-11-04-T%d" % (100 + i),
                                "шаг %d: проверить результат. Затем закрыть." % i)
    res = store.distill_experience("dist-test")
    assert res.get("distilled") is True
    body = (tmp_path / "skills" / "dist-test" / "skill.md").read_text(encoding="utf-8")
    assert "## Шаги-подсказки" in body
    assert "(из 2026-11-04-T104)" in body or "шаг" in body
    # до 5 прогонов дистилляции нет
    store.ensure_skill("dist-test2", context="навык два")
    store.append_experience("dist-test2", "t1", "одно решение")
    res2 = store.distill_experience("dist-test2")
    assert res2.get("distilled") is False


def test_oneoff_reminder_archives_after_fire(tmp_path, monkeypatch):
    """P0-6: разовое напоминание после срабатывания уходит в архив шаблона."""
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    (tmp_path / "tasks").mkdir()
    (tmp_path / "runtime").mkdir()
    (tmp_path / "meta").mkdir()
    tmpl = store.create_task(
        text="⏰ НАПОМИНАНИЕ (разовое): позвонить в банк",
        tags=["напоминание"], source="web")
    store.update_task(tmpl["id"], status="scheduled", schedule="0 12 30 10 *",
                      schedule_next="2026-11-01T09:00:00+00:00")
    created = scheduler.tick()
    assert tmpl["id"] in created
    body = (tmp_path / "tasks" / store.task_path(tmpl["id"]).name).read_text(encoding="utf-8") \
        if hasattr(store, "task_path") else ""
    updated = store.read_task(tmpl["id"])
    assert updated and updated["status"] == "archived"

