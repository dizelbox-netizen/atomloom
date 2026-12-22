import asyncio
import socket
import threading
import time
import json

import pytest
from fastapi.testclient import TestClient

from server import agent, config, main, plan, store


def test_testclient_never_starts_a_local_queue_worker(tmp_path, monkeypatch):
    calls = []

    async def supervise():
        calls.append("supervisor")

    monkeypatch.setattr(main, "_agent_loop_supervisor", supervise)
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    with TestClient(main.app) as client:
        assert client.get("/api/health").status_code == 200
    assert not calls


def test_manual_run_cannot_control_real_queue_slots(monkeypatch):
    from server import orchestrator

    script = config.ROOT / "scripts" / "agent-loop.sh"
    monkeypatch.setattr(orchestrator, "known_agents", lambda: ["claude"])
    monkeypatch.setattr(orchestrator.shutil, "which", lambda name: name)
    monkeypatch.setattr(orchestrator.agents, "is_enabled", lambda base: True)
    monkeypatch.setattr(orchestrator, "_slot_lease_held", lambda base: False)
    monkeypatch.setattr(orchestrator.subprocess, "Popen", lambda *a, **kw: pytest.fail("worker started"))
    monkeypatch.setattr(orchestrator.subprocess, "run", lambda *a, **kw: pytest.fail("worker stopped"))
    monkeypatch.setattr(orchestrator, "slot_alive", lambda agent: False)
    assert not orchestrator._start_slot("claude", 0, script)
    monkeypatch.setattr(orchestrator, "slot_alive", lambda agent: True)
    assert not orchestrator._stop_slot("claude", 0, script)


def test_bridge_exec_disabled_returns_403(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "BRIDGE_EXEC_ENABLED", False)
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    with TestClient(main.app) as c:
        r = c.post("/api/bridge/exec",
                   json={"cmd": "echo hi", "timeout_s": 5})
    assert r.status_code == 403


def test_task_report_endpoint(client):
    """T981: GET /api/tasks/<id>/report — полный текст отчёта из файла
    отчёта попытки; без файла — фолбэк-заглушка, 404 для отсутствующей."""
    r = client.post("/api/tasks", json={"text": "задача про отчёт",
                                        "source": "web"})
    tid = r.json()["id"]
    (config.RUNTIME / f"{tid}-report.md").write_text(
        "# Отчёт\n\nполное решение задачи", encoding="utf-8")
    r2 = client.get(f"/api/tasks/{tid}/report")
    assert r2.status_code == 200 and r2.json()["ok"] is True
    assert "полное решение задачи" in r2.json()["text"]
    r3 = client.post("/api/tasks", json={"text": "без отчёта",
                                         "source": "web"})
    assert "не сохранён" in client.get(
        f"/api/tasks/{r3.json()['id']}/report").json()["text"]
    assert client.get("/api/tasks/нет-такого/report").status_code == 404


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


def test_create_and_list(client):
    r = client.post("/api/tasks", json={"text": "высокий приоритет",
                                        "importance": "high"})
    assert r.status_code == 200
    task = r.json()
    assert task["status"] == "open"
    # T984: параметр priority убран из ответа API
    assert "priority" not in task
    # T049: список сортируется по updated desc (точность — секунды), поэтому
    # между созданиями пауза >1 с, иначе порядок недетерминирован (флаки
    # полного прогона 04.11). Приоритетная сортировка осталась в next.
    time.sleep(1.1)
    client.post("/api/tasks", json={"text": "обычное"})
    lst = client.get("/api/tasks").json()
    ids = [t["text"] for t in lst]
    assert ids[0] == "обычное"
    assert all("priority" not in t for t in lst)


def test_create_scheduled_via_api(client):
    r = client.post("/api/tasks", json={
        "text": "ежедневный отчёт",
        "schedule": "0 9 * * *",
    })
    assert r.status_code == 200
    t = r.json()
    assert t["status"] == "scheduled"
    assert t["schedule"] == "0 9 * * *"
    assert "schedule_next" in t
    # не попадает в список открытых
    assert all(x["id"] != t["id"] for x in client.get("/api/tasks?status=open").json())


def test_custom_worker_can_claim_with_capabilities_from_peek(client):
    task = store.create_task(text="Проверить обработку аудио", needs=["audio"])
    peek = client.get("/api/tasks/next", params={"agent": "custom", "caps": "audio", "peek": 1})
    assert peek.status_code == 200
    assert peek.json()["id"] == task["id"]
    assert "text" in peek.json()
    compact = client.get("/api/tasks/next?agent=custom&caps=audio&peek=1&id_only=1")
    assert compact.json() == {"id": task["id"]}
    assert store.read_task(task["id"])["status"] == "open"
    url = f"/api/tasks/{task['id']}/claim"
    assert client.post(url, json={"agent": "custom", "caps": "files"}).status_code == 409
    assert client.post(url, json={"agent": "custom", "caps": "audio"}).status_code == 200


def test_long_poll_stops_before_another_scan_after_disconnect(monkeypatch):
    from unittest.mock import AsyncMock, Mock
    from server import queue_service
    scan = Mock(return_value=None)
    monkeypatch.setattr(queue_service, "next_for", scan)
    monkeypatch.setattr(asyncio, "sleep", AsyncMock())
    request = Mock(is_disconnected=AsyncMock(return_value=True))
    response = asyncio.run(main.next_task(request, agent="custom", wait_s=10, peek=1))
    assert response.status_code == 204
    assert scan.call_count == 1


def test_duplicate_returns_reference(client):
    a = client.post("/api/tasks", json={"text": "одна и та же формулировка"}).json()
    b = client.post("/api/tasks", json={"text": "  одна и та же   формулировка  "}).json()
    assert b.get("duplicate_of") == a["id"]


def test_patch_priority_is_gone(client):
    """T984: параметр priority убран — PATCH с priority игнорируется."""
    t = client.post("/api/tasks", json={"text": "задача", "importance": "low"}).json()
    t2 = client.patch(f"/api/tasks/{t['id']}", json={"priority": 99}).json()
    assert "priority" not in t2


def test_upload_saves_to_inbox(client):
    r = client.post("/api/upload",
                    files={"files": ("note.txt", b"hello", "text/plain")})
    assert r.status_code == 200
    rel = r.json()["files"][0]
    assert (config.INBOX / rel).read_text() == "hello"


def test_inbox_attachment_download(client):
    r = client.post("/api/upload",
                    files={"files": ("note.txt", b"hello-inbox", "text/plain")})
    rel = r.json()["files"][0]
    d = client.get(f"/api/inbox/{rel}")
    assert d.status_code == 200
    assert d.content == b"hello-inbox"


def test_inbox_path_traversal_blocked(client):
    r = client.get("/api/inbox/..%2F..%2Fconfig.py")
    assert r.status_code == 404
    assert client.get("/api/inbox/нет-такого.txt").status_code == 404


def _noop_runner(monkeypatch):
    """Автозапуск подзадач в тестах не должен спавнить реальные потоки."""
    from server import runner
    monkeypatch.setattr(runner, "start",
                        lambda tid, **kw: {"ok": True, "task_id": tid})


def test_create_big_task_no_subtasks_by_default(client, monkeypatch):
    """T018: даже большая задача с переносами строк создаётся ОДНОЙ задачей
    (дробление — только по явному флагу decompose=true)."""
    monkeypatch.setattr(config, "_ROLE_PROVIDERS", {"exec": [], "adviser": []})
    _noop_runner(monkeypatch)
    big = "\n\n".join(f"Раздел {i}: " + "текст " * 40 for i in range(20))
    r = client.post("/api/tasks", json={"text": big})
    assert r.status_code == 200
    t = r.json()
    assert not (t.get("children") or [])
    assert "subtask" not in (t.get("tags") or [])


def test_create_big_task_splits_with_decompose_flag(client, monkeypatch):
    """Явный decompose=true — сложная задача (multi-agent/parallel по
    классификации T516, не по длине) разбивается на подзадачи."""
    monkeypatch.setattr(config, "_ROLE_PROVIDERS", {"exec": [], "adviser": []})
    _noop_runner(monkeypatch)
    big = "\n\n".join(f"Раздел {i}: " + "текст " * 40 for i in range(20))
    big += ("\n\nВыполни массово и параллельно по всем разделам, каждый "
            "раздел независимо.")
    r = client.post("/api/tasks", json={"text": big, "decompose": True})
    assert r.status_code == 200
    t = r.json()
    children = t.get("children") or []
    assert len(children) > 1  # родитель разбит
    kids = {x["id"]: x for x in client.get("/api/tasks").json()
            if x["id"] in children}
    assert len(kids) == len(children)
    assert all("subtask" in (k.get("tags") or []) for k in kids.values())


def test_create_small_task_no_subtasks(client, monkeypatch):
    monkeypatch.setattr(config, "_ROLE_PROVIDERS", {"exec": [], "adviser": []})
    r = client.post("/api/tasks", json={"text": "маленькая задача"})
    assert r.status_code == 200
    assert not (r.json().get("children") or [])


def test_create_scheduled_big_task_not_split(client, monkeypatch):
    """Расписания не дробятся: повторяющийся большой сценарий — цельный."""
    monkeypatch.setattr(config, "_ROLE_PROVIDERS", {"exec": [], "adviser": []})
    _noop_runner(monkeypatch)
    big = "\n\n".join(f"Раздел {i}: " + "текст " * 40 for i in range(20))
    r = client.post("/api/tasks", json={"text": big, "schedule": "0 9 * * *"})
    assert r.status_code == 200
    assert not (r.json().get("children") or [])


def test_run_parent_task_rejected(client, monkeypatch):
    """Родитель с подзадачами сам не запускается — собирается автоматически."""
    monkeypatch.setattr(config, "_ROLE_PROVIDERS", {"exec": [], "adviser": []})
    _noop_runner(monkeypatch)
    big = "\n\n".join(f"Раздел {i}: " + "текст " * 40 for i in range(20))
    big += ("\n\nВыполни массово и параллельно по всем разделам, каждый "
            "раздел независимо.")
    t = client.post("/api/tasks", json={"text": big, "decompose": True}).json()
    r = client.post(f"/api/tasks/{t['id']}/run")
    assert r.status_code == 409
    assert "подзадачи" in r.json()["detail"]


def test_launch_subtasks_runs_parallel(tmp_path, monkeypatch):
    """Подзадачи стартую одновременно (каждая — своим исполнителем), пока
    позволяет лимит страниц RUNNER_MAX_CONCURRENT."""
    from server import runner

    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "RUNNER_MAX_CONCURRENT", 4)
    monkeypatch.setattr(config, "_ROLE_SET", {"exec": True, "adviser": False})
    monkeypatch.setattr(config, "_ROLE_PROVIDERS",
                        {"exec": [{"provider": "a", "model": "m1"},
                                  {"provider": "b", "model": "m2"}],
                         "adviser": []})
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    big = "\n\n".join(f"Раздел {i}: " + "текст " * 40 for i in range(20))
    big += ("\n\nВыполни массово и параллельно по всем разделам, каждый "
            "раздел независимо.")
    parent = store.create_task(text=big, allow_duplicate=True)
    child_ids = plan.maybe_decompose_task(parent)
    assert child_ids and len(child_ids) >= 2
    seen = []
    executors = []

    def fake_start(tid, **kw):
        seen.append(tid)
        executors.append(kw.get("executor"))
        return {"ok": True, "task_id": tid}

    monkeypatch.setattr(runner, "start", fake_start)
    monkeypatch.setattr(runner, "active_count", lambda: 0)
    asyncio.run(main_launch(child_ids))
    assert set(seen) == set(child_ids)  # ВСЕ подзадачи стартованы
    # исполнители распределены: есть и a/, и b/
    assert any(e and e.get("provider") == "a" for e in executors)
    assert any(e and e.get("provider") == "b" for e in executors)


def main_launch(child_ids):
    # асинхронная обёртка: main._launch_subtasks требует живого loop
    return _launch_subtasks_for_test(child_ids)


def _launch_subtasks_for_test(child_ids):
    from server import main as main_mod
    return main_mod._launch_subtasks(child_ids)


def test_note_appends_and_keeps_status(client):
    """Уточнение к задаче дописывается в неё и не меняет её жизненный цикл."""
    tid = client.post("/api/tasks", json={"text": "сверстать блок"}).json()["id"]
    r = client.post(f"/api/tasks/{tid}/note", json={"text": "Сделай фон темнее"})
    assert r.status_code == 200
    # T442: ответ — brief-карточка (полные заметки не гоняем туда-обратно);
    # новый текст — в хвосте заметок, счётчик увеличился
    body = r.json()
    assert body.get("brief") is True
    tail = body.get("notes_tail") or []
    assert any("темнее" in n for n in tail), f"notes_tail={tail}"
    assert body.get("notes_count", 0) >= 1
    assert "notes" not in body
    assert "history" not in body
    t = client.get(f"/api/tasks/{tid}").json()
    assert any("темнее" in n for n in (t.get("notes") or []))


def test_note_on_skill_instance_goes_to_experience(client):
    """T021: уточнение владельца по задаче-навыку попадает в опыт навыка,
    чтобы последующие запуски учитывали замечания."""
    from server import store
    sk = client.post("/api/skills", json={"name": "тест-навык",
                                          "text": "плановая проверка"}).json()
    assert sk and sk.get("name")
    tid = client.post(f"/api/skills/{sk['name']}/run").json()["id"]
    r = client.post(f"/api/tasks/{tid}/note",
                    json={"text": "не трогай продовые данные"})
    assert r.status_code == 200
    exp = store.read_skill(sk["name"]).get("experience") or ""
    assert "уточнение владельца" in exp and "не трогай продовые данные" in exp


def test_note_resumes_done_task(tmp_path, monkeypatch):
    """Возобновление: к done/blocked задаче добавили уточнение — она снова open."""
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "KNOWLEDGE", tmp_path / "knowledge")
    monkeypatch.setattr(config, "CONTEXT", tmp_path / "context")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.KNOWLEDGE, config.CONTEXT):
        d.mkdir(parents=True)
    with TestClient(main.app) as c:
        tid = c.post("/api/tasks", json={"text": "почини кнопку"}).json()["id"]
        c.patch(f"/api/tasks/{tid}", json={"status": "done", "result": "починено"})
        r = c.post(f"/api/tasks/{tid}/note",
                   json={"text": "теперь не открывается на мобиле", "resume": True})
        assert r.status_code == 200
        t = r.json()
        assert t["status"] == "open"  # задача вернулась в работу


def test_patch_status_change_is_logged_in_history(client):
    """T639: смена статуса PATCH-ом (reopen done-задачи) фиксируется в
    истории и логе задачи — раньше была молчаливой, и повторный claim
    выглядел беспричинным."""
    t = client.post("/api/tasks", json={"text": "reopen-тест"}).json()
    tid = t["id"]
    client.patch(f"/api/tasks/{tid}", json={"status": "done"})
    r = client.patch(f"/api/tasks/{tid}", json={"status": "open"})
    assert r.status_code == 200
    task = client.get(f"/api/tasks/{tid}").json()
    reopens = [h for h in task.get("history") or []
               if h.get("to") == "open" and h.get("actor") == "owner"
               and "PATCH" in (h.get("reason") or "")]
    assert len(reopens) == 1
    assert reopens[0]["from"] == "done"


def test_task_notes_pagination(client):
    """T657: серверная пагинация чата. GET /api/tasks/{id}?notes_limit=N
    возвращает последние N заметок + notes_offset/notes_total; старые
    добираются GET /api/tasks/{id}/notes?before=&limit=. Без параметра —
    полная карточка как раньше (совместимость с agent-loop.sh)."""
    tid = client.post("/api/tasks", json={"text": "пагинация чата"}).json()["id"]
    for i in range(7):
        client.post(f"/api/tasks/{tid}/note", json={"text": "сообщение %d" % i})
    full = client.get(f"/api/tasks/{tid}").json()
    assert len(full["notes"]) == 7
    assert full["notes_offset"] == 0
    assert full["notes_total"] == 7
    # окно последних 3
    card = client.get(f"/api/tasks/{tid}?notes_limit=3").json()
    assert len(card["notes"]) == 3
    assert card["notes"][0].endswith("сообщение 4")
    assert card["notes_offset"] == 4
    assert card["notes_total"] == 7
    # подгрузка предыдущего чанка: before=4, limit=3 -> сообщения 1-3
    chunk = client.get(f"/api/tasks/{tid}/notes?before=4&limit=3").json()
    assert chunk["ok"] is True
    assert [n[-1] for n in chunk["notes"]] == ["1", "2", "3"]
    assert chunk["offset"] == 1
    assert chunk["total"] == 7
    assert chunk["has_more"] is True
    # самый старый чанк — has_more=False, offset=0
    head = client.get(f"/api/tasks/{tid}/notes?before=1&limit=3").json()
    assert len(head["notes"]) == 1
    assert head["offset"] == 0
    assert head["has_more"] is False
    # 404 на чужой id; limit капится сверху
    assert client.get("/api/tasks/2026-01-01-T000/notes").status_code == 404
    big = client.get(f"/api/tasks/{tid}/notes?before=7&limit=10000").json()
    assert len(big["notes"]) == 7


def test_task_notes_pagination_etag_window(client):
    """T657: ETag учитывает окно пагинации — 304 отдаётся только при том же
    notes_limit/offset, а не для любого запроса с тем же updated."""
    tid = client.post("/api/tasks", json={"text": "etag окна"}).json()["id"]
    for i in range(6):
        client.post(f"/api/tasks/{tid}/note", json={"text": "etag %d" % i})
    r1 = client.get(f"/api/tasks/{tid}?notes_limit=5")
    etag = r1.headers["ETag"]
    r2 = client.get(f"/api/tasks/{tid}?notes_limit=5",
                    headers={"If-None-Match": etag})
    assert r2.status_code == 304
    r3 = client.get(f"/api/tasks/{tid}?notes_limit=2",
                    headers={"If-None-Match": etag})
    assert r3.status_code == 200


def test_note_requires_text(client):
    tid = client.post("/api/tasks", json={"text": "задача"}).json()["id"]
    assert client.post(f"/api/tasks/{tid}/note", json={"text": "  "}).status_code == 400
    assert client.post(f"/api/tasks/{tid}/note", json={}).status_code == 400


def test_note_with_attachments_adds_files_to_task(client):
    """Уточнение с вложениями через API — файлы попадают в attachments задачи."""
    tid = client.post("/api/tasks", json={"text": "сверстать блок"}).json()["id"]
    r = client.post(f"/api/tasks/{tid}/note", json={
        "text": "вот макет",
        "attachments": ["2026-10-17-mock.png"],
    })
    assert r.status_code == 200
    t = r.json()
    assert "2026-10-17-mock.png" in t["attachments"]
    assert any("mock.png" in n for n in (t.get("notes_tail") or []))


def test_notes_count_endpoint_agent_notes_not_owner(client):
    """T502: notes-count — счётчик уточнений владельца для цикла агента.
    Заметка агента (actor=agent, маркер в тексте) не считается уточнением
    владельца: иначе решённая done задача возвращалась циклом в очередь
    («необработанные уточнения», правило T420) и переисполнялась другим
    агентом (гонка 06.11: T501 claude закрыл done, opencode подхватил)."""
    tid = client.post("/api/tasks", json={"text": "анализ дня"}).json()["id"]
    r = client.get(f"/api/tasks/{tid}/notes-count")
    assert r.status_code == 200
    assert r.json()["owner_notes"] == 0
    assert r.json()["last_is_agent"] is False
    assert isinstance(r.json()["owner_updates_version"], str)
    # многострочный отчёт агента (как постит решатель в чат) — не уточнение
    report = "## Отчёт\n\n- пункт один\n- пункт два\n\nВывод: сделано."
    client.post(f"/api/tasks/{tid}/note",
                json={"text": report, "actor": "agent"})
    client.post(f"/api/tasks/{tid}/note", json={"text": "добавь график"})
    r = client.get(f"/api/tasks/{tid}/notes-count").json()
    assert r["notes"] == 2
    assert r["owner_notes"] == 1
    assert r["last_is_agent"] is False
    # ответ агента после уточнения владельца — снова не уточнение
    client.post(f"/api/tasks/{tid}/note",
                json={"text": "график добавлен", "actor": "agent"})
    r = client.get(f"/api/tasks/{tid}/notes-count").json()
    assert r["owner_notes"] == 1
    assert r["last_is_agent"] is True
    assert client.get("/api/tasks/2026-01-01-T000/notes-count").status_code == 404


def test_release_rejects_edited_or_new_clarification_until_reviewed(client):
    tid = client.post("/api/tasks", json={"text": "Подготовить подборку"}).json()["id"]
    url = f"/api/tasks/{tid}"
    client.post(url + "/note", json={"text": "Нужны чёрные рамки"})
    claim = client.post(url + "/claim", json={"agent": "codex"}).json()
    rid = claim["lease"]["run_id"]
    original = claim["resume"]["owner_updates_version"]
    assert client.patch(url + "/note/0", json={"text": "Нужны белые рамки"}).status_code == 200
    current = client.get(url + "/notes-count").json()
    assert current["owner_notes"] == 1 and current["owner_updates_version"] != original
    client.post(url + "/note", json={"text": "Как идёт работа?", "kind": "status"})
    client.post(url + "/note", json={"text": "Отчёт по старому заданию", "actor": "agent"})
    assert client.get(url + "/notes-count").json()["owner_updates_version"] == current["owner_updates_version"]

    payload = {"agent": "codex", "run_id": rid, "status": "done",
               "confirm_unchecked_plan": True, "result": "Подборка готова"}
    for fields in ({}, {"owner_updates_version": None}, {"owner_updates_version": original}):
        stale = client.post(url + "/release", json={**payload, **fields})
        assert stale.status_code == 409
        assert stale.json()["detail"]["code"] == "owner_updates_changed"
    assert client.get(url).json()["status"] == "in_progress"
    updated = client.get(url + "/resume").json()
    assert updated["owner_updates"][0]["text"] == "Нужны белые рамки"

    client.post(url + "/note", json={"text": "Вот вторая картина",
                                    "attachments": ["pictures/second.jpg"]})
    payload["owner_updates_version"] = updated["owner_updates_version"]
    assert client.post(url + "/release", json=payload).status_code == 409
    updated = client.get(url + "/resume").json()
    assert [row["kind"] for row in updated["owner_updates"]] == ["clarify", "clarify"]
    assert "pictures/second.jpg" in updated["owner_updates"][-1]["text"]
    payload["owner_updates_version"] = updated["owner_updates_version"]
    refused = client.post(url + "/release", json=payload)
    assert refused.status_code == 409
    assert refused.json()["detail"]["code"] == "owner_clarifications_incomplete"
    for index, item in enumerate(client.get(url).json()["plan"]):
        if item["text"].startswith("Уточнение владельца"):
            client.post(url + "/plan/toggle", json={"path": [index], "done": True})
    assert client.post(url + "/release", json=payload).status_code == 200
    assert client.get(url).json()["status"] == "done"


def test_patch_result_persists(client):
    """Результат решения можно записать через PATCH (баг: result не в allowlist)."""
    tid = client.post("/api/tasks", json={"text": "записать результат"}).json()["id"]
    r = client.patch(f"/api/tasks/{tid}", json={"status": "done",
                                                "result": "итог: выполнено"})
    assert r.status_code == 200
    assert r.json()["status"] == "done"
    assert r.json()["result"] == "итог: выполнено"


def test_run_with_mocked_agent(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "EXECUTOR", "headless")
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    (config.TASKS).mkdir(parents=True)
    (config.META).mkdir(parents=True)
    (config.RUNTIME).mkdir(parents=True)

    def fake_run(task_id_, *, on_line=None, timeout=None, _make_proc=None):
        if on_line:
            on_line("шаг из мока")
        store.update_task(task_id_, status="done", result="готово")
        return {"ok": True, "status": "done", "task_id": task_id_,
                "result": "готово", "lines": ["шаг из мока"]}

    # with-контекст держит event loop живым, чтобы фоновая задача выполнилась
    with TestClient(main.app) as c:
        created = c.post("/api/tasks", json={"text": "реш помок"})
        task_id = created.json()["id"]
        monkeypatch.setattr(agent, "run_agent", fake_run)
        r = c.post(f"/api/tasks/{task_id}/run")
        assert r.status_code == 200 and r.json()["ok"] is True
        time.sleep(1.0)  # фоновая задача выполняется после ответа
        t = c.get(f"/api/tasks/{task_id}").json()
        assert t["status"] == "done"


def test_run_internal_error_does_not_stick_in_progress(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "EXECUTOR", "headless")
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)

    def boom(*args, **kwargs):
        raise RuntimeError("внутренний сбой")

    with TestClient(main.app) as c:
        task_id = c.post("/api/tasks", json={"text": "сбой"}).json()["id"]
        monkeypatch.setattr(agent, "run_agent", boom)
        # websocket должен быть открыт ДО /run, иначе события уйдут без клиента
        with c.websocket_connect("/ws/tasks") as ws:
            ws.receive_json()  # hello
            assert c.post(f"/api/tasks/{task_id}/run").status_code == 200
            # Хвостовое событие предыдущих тестов может вклиниться перед
            # in_progress (флаки полного прогона 04.11) — сначала добираемся
            # до task:status in_progress своей задачи, затем берём 2 события.
            first = None
            for _ in range(20):
                first = ws.receive_json()
                if first.get("type") == "task:status":
                    break
            assert first and first.get("type") == "task:status"
            events = [first]
            for _ in range(2):
                events.append(ws.receive_json())
            # фоновая задача завершилась событием, а не зависла in_progress
            assert events[0]["status"] == "in_progress"
            assert any(e["type"] == "agent:done" and e.get("task_id") == task_id
                       and e.get("ok") is False and e.get("error") == "внутренний сбой"
                       for e in events)
        assert c.get(f"/api/tasks/{task_id}").json()["status"] != "in_progress"


def test_list_tasks_sorted_by_updated_desc(tmp_path, monkeypatch):
    """T049: /api/tasks отдаёт список по времени обновления, новые сверху."""
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    import itertools
    counter = itertools.count(1)
    from server import store as _store
    monkeypatch.setattr(_store, "now_iso",
                        lambda: f"2026-10-20T00:00:{next(counter):02d}")
    # id задачи строится из _today_str() (реальные часы) — мокаем и его,
    # иначе тест падает в любой день кроме 20.10.2026
    monkeypatch.setattr(_store, "_today_str", lambda: "2026-10-20")
    with TestClient(main.app) as c:
        c.post("/api/tasks", json={"text": "первая"}).json()
        c.post("/api/tasks", json={"text": "вторая"}).json()
        c.post("/api/tasks", json={"text": "третья"}).json()
        ids = [t["id"] for t in c.get("/api/tasks").json()]
        assert ids == ["2026-10-20-T003", "2026-10-20-T002", "2026-10-20-T001"]
        # смена статуса старой задачи поднимает её наверх списка
        c.patch("/api/tasks/2026-10-20-T001", json={"status": "in_progress"})
        ids2 = [t["id"] for t in c.get("/api/tasks").json()]
        assert ids2[0] == "2026-10-20-T001"


def test_autopilot_takes_most_prioritized_open(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "EXECUTOR", "headless")  # headless-путь автопилота
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    with TestClient(main.app) as c:
        low = c.post("/api/tasks", json={"text": "низкий",
                                         "importance": "low"}).json()
        high = c.post("/api/tasks", json={"text": "высокий",
                                          "importance": "high"}).json()
        calls = []
        started = threading.Event()

        def fake_run(task_id_, *, on_line=None, timeout=None, _make_proc=None):
            calls.append(task_id_)
            store.update_task(task_id_, status="done", result="сам решил")
            started.set()
            return {"ok": True, "status": "done", "task_id": task_id_,
                    "result": "сам решил", "lines": []}

        monkeypatch.setattr(agent, "run_agent", fake_run)
        asyncio.run(main._maybe_take_next_open_task())
        # автопилот берёт самую приоритетную открытую задачу
        assert started.wait(3)
        assert calls == [high["id"]]


def test_autopilot_idle_when_agent_busy(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    with TestClient(main.app) as c:
        c.post("/api/tasks", json={"text": "подождёт"})

        def must_not_start(*args, **kwargs):
            raise AssertionError("агент занят — стартовать нельзя")

        monkeypatch.setattr(agent, "agent_running", lambda tid: True)
        monkeypatch.setattr(agent, "run_agent", must_not_start)
        asyncio.run(main._maybe_take_next_open_task())


def test_autopilot_ignores_non_open(client, monkeypatch):
    done = client.post("/api/tasks", json={"text": "сделано"}).json()
    store.update_task(done["id"], status="done")
    blocked = client.post("/api/tasks", json={"text": "заблокировано"}).json()
    store.update_task(blocked["id"], status="blocked")

    def must_not_start(*args, **kwargs):
        raise AssertionError("автопилот не должен брать done/blocked")

    monkeypatch.setattr(agent, "run_agent", must_not_start)
    monkeypatch.setattr(agent, "agent_running", lambda tid: False)
    asyncio.run(main._maybe_take_next_open_task())


def test_stop_returns_ok(client):
    created = client.post("/api/tasks", json={"text": "стоп"})
    r = client.post(f"/api/tasks/{created.json()['id']}/stop")
    assert r.status_code == 200 and r.json()["ok"] in (True, False)


def test_health(client):
    r = client.get("/api/health")
    assert r.status_code == 200 and r.json()["ok"] is True


def test_run_interactive_hands_off_to_agent(tmp_path, monkeypatch):
    """В o3-окружении кнопка «Решать» не спавнит headless (он мёртв), а
    ставит задачу в работу интерактивному агенту: пометка в логе, статус
    остаётся open, задача берётся агентом по CLAUDE.md."""
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "EXECUTOR", "interactive")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)

    def must_not_spawn(*args, **kwargs):
        raise AssertionError("interactive не должен запускать headless-агента")

    monkeypatch.setattr(agent, "run_agent", must_not_spawn)
    with TestClient(main.app) as c:
        task_id = c.post("/api/tasks", json={"text": "реши руками"}).json()["id"]
        r = c.post(f"/api/tasks/{task_id}/run")
        assert r.status_code == 200 and r.json()["ok"] is True
        assert r.json().get("executor") == "interactive"
        t = c.get(f"/api/tasks/{task_id}").json()
        assert t["status"] == "open"  # не in_progress и не заблокирована
        assert "интерактивн" in store.read_log(task_id)


def test_run_engine_empty_exec_roles_hands_off_to_agent(tmp_path, monkeypatch):
    """Если исполнители движка не выбраны (роль exec очищена) — движок НЕ
    запускается; задачу решает ИИ-агент (интерактивный путь), статус open."""
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "EXECUTOR", "engine")
    monkeypatch.setattr(config, "_ROLE_SET", {"exec": True, "adviser": True})
    monkeypatch.setattr(config, "_ROLE_PROVIDERS", {"exec": [], "adviser": []})
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)

    from server import runner
    calls = []
    monkeypatch.setattr(runner, "start",
                        lambda tid_, **kw: (calls.append(tid_), {"ok": True,
                                                                 "executor": "engine",
                                                                 "task_id": tid_})[1])
    with TestClient(main.app) as c:
        task_id = c.post("/api/tasks", json={"text": "пусто движку"}).json()["id"]
        r = c.post(f"/api/tasks/{task_id}/run")
        assert r.status_code == 200
        assert r.json().get("executor") == "interactive"  # отдали агенту
        assert calls == []  # движок не запускался
        t = c.get(f"/api/tasks/{task_id}").json()
        assert t["status"] == "open"
        assert "интерактивн" in store.read_log(task_id)


def test_autopilot_engine_empty_exec_roles_idle(tmp_path, monkeypatch):
    """Автопилот в engine-режиме при пустых ролях exec не запускает движок
    (не на что исполнять) — задачу ждёт ИИ-агент, а не движок."""
    from server import runner

    monkeypatch.setattr(config, "EXECUTOR", "engine")
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "_ROLE_SET", {"exec": True, "adviser": True})
    monkeypatch.setattr(config, "_ROLE_PROVIDERS", {"exec": [], "adviser": []})
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    calls = []
    monkeypatch.setattr(runner, "start",
                        lambda tid_, **kw: (calls.append(tid_), {"ok": True,
                                                                 "executor": "engine",
                                                                 "task_id": tid_})[1])
    monkeypatch.setattr(runner, "active_limit_reached", lambda: False)
    store.create_task(text="ждёт агента")

    asyncio.run(main._maybe_take_next_open_task())
    assert calls == []  # движок не взял — задача для агента


def test_run_interactive_emits_status_event(tmp_path, monkeypatch):
    """«Решать» в interactive-режиме должна дать мгновенную обратную связь UI:
    WS-событие task:status (иначе после нажатия «ничего не происходит»)."""
    monkeypatch.setattr(config, "EXECUTOR", "interactive")
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    events = []

    def fake_post_event(loop, event):
        events.append(event)

    monkeypatch.setattr(main, "_post_event", fake_post_event)
    with TestClient(main.app) as c:
        task_id = c.post("/api/tasks", json={"text": "фидбек"}).json()["id"]
        r = c.post(f"/api/tasks/{task_id}/run")
        assert r.status_code == 200
    assert any(e.get("type") == "task:status" and e.get("task_id") == task_id
               for e in events), f"нет task:status события, events={events}"


def test_stop_interactive_unsticks_in_progress(tmp_path, monkeypatch):
    """«Остановить» в interactive-режиме не находит подпроцесс (его нет), но
    НЕ должна «молчать»: снимает in_progress -> open, пишет в лог и шлёт
    WS-событие, чтобы кнопка сменилась на «Решать»."""
    monkeypatch.setattr(config, "EXECUTOR", "interactive")
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)

    with TestClient(main.app) as c:
        task_id = c.post("/api/tasks", json={"text": "висит"}).json()["id"]
        store.update_task(task_id, status="in_progress")
        with c.websocket_connect("/ws/tasks") as ws:
            assert ws.receive_json()["type"] == "hello"
            r = c.post(f"/api/tasks/{task_id}/stop")
            assert r.status_code == 200 and r.json()["ok"] is True
            t = c.get(f"/api/tasks/{task_id}").json()
            assert t["status"] == "open"  # не висит in_progress навсегда
            assert "Остановлено" in store.read_log(task_id)


def test_harvest_runs_mocked(client, monkeypatch):
    def fake_harvest(*, on_line=None, timeout=None, _make_proc=None):
        if on_line:
            on_line("прочитал чатзон")
        return {"ok": True, "task_id": "harvest", "result": "готово", "lines": []}

    monkeypatch.setattr(agent, "run_harvest", fake_harvest)
    r = client.post("/api/harvest")
    assert r.status_code == 200 and r.json()["ok"] is True


def test_ws_hello_and_pong(client):
    with client.websocket_connect("/ws/tasks") as ws:
        assert ws.receive_json() == {"type": "hello"}
        ws.send_text("ping")
        assert ws.receive_text() == "pong"


def test_ws_rejects_foreign_origin(client):
    # чужой сайт не должен подключиться к каналу событий (CSWSH)
    with pytest.raises(Exception):
        with client.websocket_connect(
                "/ws/tasks", headers={"origin": "https://evil.example"}):
            pass


def test_mutations_reject_foreign_origin(client):
    # «слепые» простые POST со сторонней страницы не должны проходить
    r = client.post("/api/tasks", json={"text": "атака"},
                    headers={"origin": "https://evil.example"})
    assert r.status_code == 403
    # ... при этом вызывающий телеграф-без-origin (curl/smoke) работает
    r = client.post("/api/tasks", json={"text": "локально"})
    assert r.status_code == 200


def test_ws_accepts_local_origin(client):
    # локальный UI (произвольный порт, напр. vite dev) — подключается
    with client.websocket_connect(
            "/ws/tasks", headers={"origin": "http://localhost:5173"}) as ws:
        assert ws.receive_json() == {"type": "hello"}


def test_ws_emits_in_progress_on_run(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "EXECUTOR", "headless")
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)

    def fake_run(task_id_, *, on_line=None, timeout=None, _make_proc=None):
        store.update_task(task_id_, status="done", result="готово")
        return {"ok": True, "status": "done", "task_id": task_id_,
                "result": "готово", "lines": []}

    with TestClient(main.app) as c:
        task_id = c.post("/api/tasks", json={"text": "ws статус"}).json()["id"]
        monkeypatch.setattr(agent, "run_agent", fake_run)
        with c.websocket_connect("/ws/tasks") as ws:
            assert ws.receive_json()["type"] == "hello"
            assert c.post(f"/api/tasks/{task_id}/run").status_code == 200
            # UI должен сразу увидеть in_progress (кнопка «Остановить»);
            # событие несёт уже полную карточку — клиенту не нужен лишний GET.
            # Хвостовое событие предыдущих тестов (например task:created) может
            # прийти раньше — пропускаем чужие, ждём task:status своей задачи.
            ev = None
            for _ in range(20):
                ev = ws.receive_json()
                if ev.get("type") == "task:status" and ev.get("task_id") == task_id:
                    break
            assert ev and ev["type"] == "task:status" and ev["task_id"] == task_id
            assert ev["status"] == "in_progress"
            assert ev.get("task", {}).get("id") == task_id
            assert "priority" not in ev["task"]


def test_bridge_tools_endpoint(client):
    r = client.get("/api/bridge/tools")
    assert r.status_code == 200
    names = {t["name"] for t in r.json()["tools"]}
    assert "bash" in names and "finish" in names


def test_run_engine_starts_runner(tmp_path, monkeypatch):
    from server import runner

    monkeypatch.setattr(config, "EXECUTOR", "engine")
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    calls = []

    def fake_start(task_id_, *, on_line=None, on_done=None):
        calls.append(task_id_)
        return {"ok": True, "executor": "engine", "task_id": task_id_}

    monkeypatch.setattr(runner, "start", fake_start)
    with TestClient(main.app) as c:
        tid = c.post("/api/tasks", json={"text": "движок"}).json()["id"]
        store.update_task(tid, parent="2026-10-17-P")  # движок решает только подзадачи
        r = c.post(f"/api/tasks/{tid}/run")
        assert r.status_code == 200 and r.json()["executor"] == "engine"
        assert calls == [tid]  # стартовал именно движок, не headless


def test_run_engine_rejects_when_busy(tmp_path, monkeypatch):
    from server import runner

    monkeypatch.setattr(config, "EXECUTOR", "engine")
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    monkeypatch.setattr(runner, "start",
                        lambda tid_, **kw: {"ok": False,
                                            "error": "already_running",
                                            "task_id": tid_})
    with TestClient(main.app) as c:
        tid = c.post("/api/tasks", json={"text": "занято"}).json()["id"]
        store.update_task(tid, parent="2026-10-17-P")  # подзадача — движок
        r = c.post(f"/api/tasks/{tid}/run")
        assert r.status_code == 409


def test_stop_engine_calls_runner_stop(tmp_path, monkeypatch):
    from server import runner

    monkeypatch.setattr(config, "EXECUTOR", "engine")
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    stopped = []

    def fake_stop(task_id_):
        stopped.append(task_id_)
        return True

    monkeypatch.setattr(runner, "stop", fake_stop)
    with TestClient(main.app) as c:
        tid = c.post("/api/tasks", json={"text": "стоп движок"}).json()["id"]
        r = c.post(f"/api/tasks/{tid}/stop")
        assert r.status_code == 200 and r.json()["ok"] is True
        assert stopped == [tid]


def test_autopilot_engine_takes_most_prioritized(tmp_path, monkeypatch):
    from server import runner

    monkeypatch.setattr(config, "EXECUTOR", "autopilot")
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    with TestClient(main.app) as c:
        low = c.post("/api/tasks", json={"text": "низкий",
                                         "importance": "low"}).json()
        high = c.post("/api/tasks", json={"text": "высокий",
                                          "importance": "high"}).json()
        # движок берёт только подзадачи (дети большой задачи), не очередь
        store.update_task(low["id"], parent="2026-10-17-PARENT")
        store.update_task(high["id"], parent="2026-10-17-PARENT")
        calls = []

        def fake_start(task_id_, **kw):
            calls.append(task_id_)
            return {"ok": True, "executor": "engine", "task_id": task_id_}

        monkeypatch.setattr(runner, "start", fake_start)
        monkeypatch.setattr(runner, "active_count", lambda: 0)
        asyncio.run(main._maybe_take_next_open_task())
        assert calls == [high["id"]]


def test_autopilot_engine_skips_queue_tasks(tmp_path, monkeypatch):
    """Движок НЕ берёт обычные задачи из очереди — только подзадачи.
    Очередь решают локальные агенты (claude/opencode/codex)."""
    from server import runner

    monkeypatch.setattr(config, "EXECUTOR", "engine")
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    calls = []
    monkeypatch.setattr(runner, "start",
                        lambda tid_, **kw: (calls.append(tid_), {"ok": True,
                                                                 "executor": "engine",
                                                                 "task_id": tid_})[1])
    monkeypatch.setattr(runner, "active_limit_reached", lambda: False)
    store.create_task(text="обычная задача из очереди")

    asyncio.run(main._maybe_take_next_open_task())
    assert calls == []  # движок очередь не трогает


def test_run_engine_hands_queue_task_to_local_agents(client, monkeypatch):
    """/run для обычной задачи в engine-режиме передаёт её локальным агентам,
    а не движку (движок — только подзадачи)."""
    from server import runner

    monkeypatch.setattr(config, "EXECUTOR", "engine")
    monkeypatch.setattr(config, "_ROLE_SET", {"exec": True, "adviser": True})
    monkeypatch.setattr(config, "_ROLE_PROVIDERS",
                        {"exec": [{"provider": "anthropic", "model": "claude-sonnet"}],
                         "adviser": []})

    def must_not_start(task_id_, **kw):
        raise AssertionError("движок не должен решать задачи из очереди")

    monkeypatch.setattr(runner, "start", must_not_start)
    tid = client.post("/api/tasks", json={"text": "обычная"}).json()["id"]
    r = client.post(f"/api/tasks/{tid}/run")
    assert r.status_code == 200 and r.json()["executor"] == "agents"
    assert "локальн" in store.read_log(tid)
    # статус остаётся open — задачу возьмёт живой агент
    assert client.get(f"/api/tasks/{tid}").json()["status"] == "open"


def test_autopilot_engine_takes_second_while_running_under_limit(
        tmp_path, monkeypatch):
    # RUNNER_MAX_CONCURRENT>1: автопилот не должен блокироваться на первом
    # активном runner — берёт следующую задачу, пока лимит не достигнут
    from server import runner

    monkeypatch.setattr(config, "EXECUTOR", "autopilot")
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "RUNNER_MAX_CONCURRENT", 2)
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    calls = []

    def fake_start(task_id_, **kw):
        calls.append(task_id_)
        return {"ok": True, "executor": "engine", "task_id": task_id_}

    monkeypatch.setattr(runner, "start", fake_start)
    monkeypatch.setattr(runner, "active_count", lambda: 1)  # один уже занят
    monkeypatch.setattr(runner, "active_limit_reached", lambda: False)  # лимит 2
    tid = store.create_task(text="следующая").get("id") or "T0"
    store.update_task(tid, parent="2026-10-17-PARENT")  # движок берёт только подзадачи

    asyncio.run(main._maybe_take_next_open_task())
    assert calls == [tid]  # должна взять, несмотря на одного активного


def test_autopilot_engine_idle_at_limit(tmp_path, monkeypatch):
    from server import runner

    monkeypatch.setattr(config, "EXECUTOR", "autopilot")
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "RUNNER_MAX_CONCURRENT", 1)
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    calls = []
    monkeypatch.setattr(runner, "start",
                        lambda tid_, **kw: (calls.append(tid_), {"ok": True,
                                                                 "executor": "engine",
                                                                 "task_id": tid_})[1])
    monkeypatch.setattr(runner, "active_count", lambda: 1)
    monkeypatch.setattr(runner, "active_limit_reached", lambda: True)
    store.update_task(store.create_task(text="пока занято")["id"], parent="2026-10-17-P")

    asyncio.run(main._maybe_take_next_open_task())
    assert calls == []  # лимит достигнут — не берём


# --- Мультиагентность: /api/tasks/next, claim/heartbeat/release -------------

def test_checkpoint_api_fencing_and_roundtrip(client):
    """assistant-006: контрольные точки привязаны к run_id — пропущенный/
    устаревший идентификатор отклоняется 409, валидный сохраняется и читается
    следующим исполнителем (GET checkpoints)."""
    tid = client.post("/api/tasks", json={"text": "длинная с чекпоинтами"}
                      ).json()["id"]
    rid = client.post(f"/api/tasks/{tid}/claim",
                      json={"agent": "opencode"}).json()["lease"]["run_id"]
    # без run_id — 409 (fencing)
    r0 = client.post(f"/api/tasks/{tid}/checkpoint",
                     json={"action": "send email"})
    assert r0.status_code == 409
    r1 = client.post(f"/api/tasks/{tid}/checkpoint",
                     json={"run_id": rid, "action": "send email",
                           "phase": "before", "intention": "уведомить",
                           "idempotency_key": "mail-1"})
    assert r1.status_code == 200
    r2 = client.post(f"/api/tasks/{tid}/checkpoint",
                     json={"run_id": rid, "action": "send email",
                           "phase": "after", "response": "250 OK",
                           "postcondition": "письмо отправлено",
                           "verified": True})
    assert r2.status_code == 200
    # без action — 400
    assert client.post(f"/api/tasks/{tid}/checkpoint",
                       json={"run_id": rid}).status_code == 400
    rows = client.get(f"/api/tasks/{tid}/checkpoints").json()
    assert rows["ok"] is True
    assert [c["phase"] for c in rows["checkpoints"]] == ["before", "after"]
    assert rows["last"]["verified"] is True


def test_release_parent_child_single_status_event(client, monkeypatch):
    """T3657 F001: release подзадачи с parent шлёт ОДНО событие task:status
    (с actor). Дубль без actor дедуп уведомлений принимал за ручное закрытие
    владельцем — подзадача вне критерия ревью получала второй пуш
    «Задача решена» к финальному «Итоговый ответ готов»."""
    from server import review as review_mod
    monkeypatch.setattr(review_mod, "maybe_auto_review", lambda *a, **k: None)
    events = []
    monkeypatch.setattr(main, "_post_event", lambda loop, ev: events.append(ev))
    parent = client.post("/api/tasks", json={"text": "родитель"}).json()["id"]
    child = client.post("/api/tasks", json={"text": "подзадача"}).json()["id"]
    store.update_task(parent, children=[child])
    store.update_task(child, parent=parent)
    rid = client.post(f"/api/tasks/{child}/claim",
                      json={"agent": "opencode"}).json()["lease"]["run_id"]
    r = client.post(f"/api/tasks/{child}/release",
                    json={"agent": "opencode", "status": "done",
                          "run_id": rid, "result": "готово"})
    assert r.status_code == 200
    evs = [e for e in events if e.get("type") == "task:status"
           and e.get("task_id") == child and e.get("status") == "done"]
    assert len(evs) == 1, evs
    assert evs[0].get("actor")


def test_release_handoff_stored_and_visible(client):
    """assistant-006: release с handoff фиксирует передачу (цель, сделанное,
    доказательства, незавершённое, решения, следующий шаг) — новый исполнитель
    читает её в карточке задачи."""
    tid = client.post("/api/tasks", json={"text": "передача состояния"}
                      ).json()["id"]
    rid = client.post(f"/api/tasks/{tid}/claim",
                      json={"agent": "opencode"}).json()["lease"]["run_id"]
    r = client.post(f"/api/tasks/{tid}/release",
                    json={"agent": "opencode", "status": "open",
                          "run_id": rid, "result": "половина сделана",
                          "handoff": {"goal": "собрать отчёт",
                                      "done": "данные собраны",
                                      "evidence": "curl-вывод в журнале",
                                      "unfinished": "раздел «Выводы»",
                                      "decisions": "без внешних писем",
                                      "next_step": "дописать выводы"}})
    assert r.status_code == 200
    t = client.get(f"/api/tasks/{tid}").json()
    h = t["handoff"]
    assert h["goal"] == "собрать отчёт"
    assert h["done"] == "данные собраны"
    assert h["evidence"] == "curl-вывод в журнале"
    assert h["unfinished"] == "раздел «Выводы»"
    assert h["next_step"] == "дописать выводы"
    assert h["agent"] == "opencode" and h["run_id"] == rid


def test_next_claims_highest_priority(client):
    client.post("/api/tasks", json={"text": "неважная", "importance": "low"})
    hi = client.post("/api/tasks", json={"text": "важная",
                                         "importance": "high"}).json()
    r = client.get("/api/tasks/next", params={"agent": "opencode",
                                              "caps": "bash,web"})
    assert r.status_code == 200
    data = r.json()
    assert data["id"] == hi["id"]
    assert data["status"] == "in_progress"
    assert data["lease"]["agent"] == "opencode"
    assert data["assignee"] == "opencode"
    # вторая — оставшаяся
    r2 = client.get("/api/tasks/next", params={"agent": "claude",
                                               "caps": "bash,mcp"})
    assert r2.status_code == 200
    # больше нет — 404
    r3 = client.get("/api/tasks/next", params={"agent": "codex", "caps": "bash"})
    assert r3.status_code == 404


def test_next_respects_runner_routing(client):
    client.post("/api/tasks", json={"text": "только для claude",
                                    "runner": "claude"})
    r = client.get("/api/tasks/next", params={"agent": "opencode",
                                              "caps": "bash,web"})
    assert r.status_code == 404
    r2 = client.get("/api/tasks/next", params={"agent": "claude",
                                               "caps": "bash,mcp"})
    assert r2.status_code == 200


def test_next_respects_needs_routing(client):
    client.post("/api/tasks", json={"text": "нужен mcp", "needs": "mcp"})
    r = client.get("/api/tasks/next", params={"agent": "opencode",
                                              "caps": "bash,web"})
    assert r.status_code == 404
    r2 = client.get("/api/tasks/next", params={"agent": "codex",
                                               "caps": "bash,web,mcp"})
    assert r2.status_code == 200


def test_next_does_not_hand_out_in_progress(client):
    tid = client.post("/api/tasks", json={"text": "одна"}).json()["id"]
    client.get("/api/tasks/next", params={"agent": "opencode", "caps": "bash"})
    r = client.post(f"/api/tasks/{tid}/claim",
                    json={"agent": "claude"})
    assert r.status_code == 409


def test_heartbeat_and_release_lifecycle(client):
    tid = client.post("/api/tasks", json={"text": "жизненный цикл"}).json()["id"]
    rid = client.post(f"/api/tasks/{tid}/claim",
                      json={"agent": "opencode", "lease_s": 600}
                      ).json()["lease"]["run_id"]
    hb = client.post(f"/api/tasks/{tid}/heartbeat",
                     json={"agent": "opencode", "lease_s": 900,
                           "run_id": rid})
    assert hb.status_code == 200
    # чужой heartbeat — 409
    assert client.post(f"/api/tasks/{tid}/heartbeat",
                       json={"agent": "codex"}).status_code == 409
    # release чужой — 409
    assert client.post(f"/api/tasks/{tid}/release",
                       json={"agent": "codex", "status": "done"}).status_code == 409
    # свой release со статусом done (с run_id попытки)
    rel = client.post(f"/api/tasks/{tid}/release",
                      json={"agent": "opencode", "status": "done",
                            "run_id": rid, "result": "готово"})
    assert rel.status_code == 200
    t = client.get(f"/api/tasks/{tid}").json()
    assert t["status"] == "done" and t["result"] == "готово"
    assert t["assignee"] == ""
    # heartbeat после release — аренды нет
    assert client.post(f"/api/tasks/{tid}/heartbeat",
                       json={"agent": "opencode"}).status_code == 409


def test_release_open_returns_to_queue(client):
    tid = client.post("/api/tasks", json={"text": "не по силам",
                                          "needs": "bash"}).json()["id"]
    rid = client.get("/api/tasks/next",
                     params={"agent": "opencode", "caps": "bash"}
                     ).json()["lease"]["run_id"]
    r = client.post(f"/api/tasks/{tid}/release",
                    json={"agent": "opencode", "status": "open",
                          "run_id": rid})
    assert r.status_code == 200
    t = client.get(f"/api/tasks/{tid}").json()
    assert t["status"] == "open"
    # снова можно взять
    r2 = client.get("/api/tasks/next", params={"agent": "codex", "caps": "bash"})
    assert r2.status_code == 200 and r2.json()["id"] == tid


def test_release_done_clears_intermediate_log(client):
    """Уточнение владельца 30.10 (T331): после release done промежуточные
    шаги/мысли исчезают из чата (живой лог пуст), но сохраняются в архиве
    state/logs/archive/<id>.log и «## Журнале» задачи."""
    tid = client.post("/api/tasks", json={"text": "шаги в чате"}).json()["id"]
    rid = client.post(f"/api/tasks/{tid}/claim",
                      json={"agent": "opencode"}).json()["lease"]["run_id"]
    store.append_log(tid, "💭 промежуточная мысль")
    store.append_log(tid, "🔧 bash: ls")
    r = client.post(f"/api/tasks/{tid}/release",
                    json={"agent": "opencode", "status": "done",
                          "run_id": rid, "result": "готово"})
    assert r.status_code == 200
    # живой лог пуст — из чата шаги исчезли. T3657: может остаться одна
    # системная строка финализации итогового ответа (шлёт её фон-хук
    # review после архивации); промежуточных шагов агента быть не должно
    log = client.get(f"/api/tasks/{tid}/log").json()["log"]
    assert "💭" not in log and "🔧" not in log
    # сырое содержимое — в архиве
    arch = config.LOGS / "archive" / f"{tid}.log"
    assert arch.exists() and "💭 промежуточная мысль" in arch.read_text()
    # и в «## Журнале» файла задачи
    tf = store._task_path(tid).read_text()
    assert "## Журнал" in tf and "💭 промежуточная мысль" in tf


def test_task_log_default_tail_10(client):
    """T676 (11.11): при выводе при решении задачи лог ограничен последними
    10 строками (дефолт tail); больше — только явно ?tail=N."""
    tid = client.post("/api/tasks", json={"text": "хвост лога"}).json()["id"]
    for i in range(15):
        store.append_log(tid, f"шаг {i}")
    lines = client.get(f"/api/tasks/{tid}/log").json()["log"].splitlines()
    assert lines == [f"шаг {i}" for i in range(5, 15)]
    # явно можно взять больше
    full = client.get(f"/api/tasks/{tid}/log", params={"tail": 5000}).json()["log"]
    assert full.count("\n") == 14


def test_release_blocked_keeps_log(client):
    """Blocked — задача не завершена: шаги остаются (контекст для владельца)."""
    tid = client.post("/api/tasks", json={"text": "затык"}).json()["id"]
    rid = client.post(f"/api/tasks/{tid}/claim",
                      json={"agent": "opencode"}).json()["lease"]["run_id"]
    store.append_log(tid, "💭 контекст для владельца")
    r = client.post(f"/api/tasks/{tid}/release",
                    json={"agent": "opencode", "status": "blocked",
                          "run_id": rid, "result": "нужен доступ"})
    assert r.status_code == 200
    assert "💭 контекст для владельца" in \
        client.get(f"/api/tasks/{tid}/log").json()["log"]


def test_resume_route_returns_context(client):
    """T1128: GET /api/tasks/<id>/resume отдаёт сводку продолжения — ту же,
    что claim/next вкладывают в поле resume (по GET её перечитывает
    agent-loop.sh при новых уточнениях; 404 на этот маршрут уводил агента
    в release blocked без вопроса, случай T1042)."""
    tid = client.post("/api/tasks", json={"text": "длинная задача"}).json()["id"]
    rid = client.post(f"/api/tasks/{tid}/claim",
                      json={"agent": "opencode"}).json()["lease"]["run_id"]
    r = client.get(f"/api/tasks/{tid}/resume")
    assert r.status_code == 200
    data = r.json()
    assert data["task_id"] == tid and data["run_id"] == rid
    assert isinstance(data["remaining_plan"], list)
    assert isinstance(data["actions"], dict)
    assert client.get("/api/tasks/no-such/resume").status_code == 404


def test_release_blocked_shows_reason_without_requesting_owner_action(client, monkeypatch):
    """T1128 (владелец, 17.11): release blocked без неотвеченной
    clarify-карточки — сервер сам публикует агентскую заметку с result,
    иначе владелец видит «Ждёт владельца» без вопроса/формы (случай T1042)."""
    spoken = []
    monkeypatch.setattr(main.notify, "speak_owner_action", spoken.append)
    tid = client.post("/api/tasks",
                      json={"text": "затык без вопроса"}).json()["id"]
    rid = client.post(f"/api/tasks/{tid}/claim",
                      json={"agent": "opencode"}).json()["lease"]["run_id"]
    r = client.post(f"/api/tasks/{tid}/release",
                    json={"agent": "opencode", "status": "blocked",
                          "run_id": rid, "result": "нужен доступ к БД"})
    assert r.status_code == 200
    notes = client.get(f"/api/tasks/{tid}").json()["notes"]
    assert any("[агент]" in n and "Работа приостановлена" in n
               and "нужен доступ к БД" in n for n in notes)
    assert r.json()["task"]["notes"] == notes
    assert spoken == []


def test_release_blocked_no_duplicate_when_clarify_pending(client):
    """Карточка уже есть (агент опубликовал clarify-блок до release) —
    сервер не дублирует вопрос системной заметкой."""
    tid = client.post("/api/tasks",
                      json={"text": "затык с карточкой"}).json()["id"]
    rid = client.post(f"/api/tasks/{tid}/claim",
                      json={"agent": "opencode"}).json()["lease"]["run_id"]
    block = json.dumps({"title": "Нужны уточнения",
                       "questions": [{"text": "Какой доступ?"}]})
    client.post(f"/api/tasks/{tid}/note",
                json={"text": "Нужны уточнения\n\n```clarify\n" + block
                              + "\n```", "actor": "agent"})
    r = client.post(f"/api/tasks/{tid}/release",
                    json={"agent": "opencode", "status": "blocked",
                          "run_id": rid, "result": "нужен выбор"})
    assert r.status_code == 200
    task = client.get(f"/api/tasks/{tid}?notes_limit=1").json()
    assert task["status"] == "waits_owner"
    assert task["notes_total"] == 1
    assert json.loads(task["pending_clarify"]["json"])["questions"] == [{"text": "Какой доступ?"}]


def test_release_owner_question_opens_form_and_resumes_after_reply(client, monkeypatch):
    spoken = []
    monkeypatch.setattr(main.notify, "speak_owner_action", spoken.append)
    tid = client.post("/api/tasks", json={"text": "Опубликовать готовый черновик"}).json()["id"]
    rid = client.post(f"/api/tasks/{tid}/claim",
                      json={"agent": "codex"}).json()["lease"]["run_id"]
    question = "Разрешаете опубликовать форму в главном чате?"
    payload = {"agent": "codex", "status": "waits_owner", "run_id": rid,
               "owner_question": question, "result": "Черновик проверен. Осталась публикация."}
    assert client.post(f"/api/tasks/{tid}/release",
                       json={**payload, "run_id": "stale"}).status_code == 409
    assert not client.get(f"/api/tasks/{tid}").json()["notes"]
    response = client.post(f"/api/tasks/{tid}/release", json=payload)
    assert response.status_code == 200
    task = client.get(f"/api/tasks/{tid}?notes_limit=1").json()
    form = json.loads(task["pending_clarify"]["json"])
    assert form["questions"] == [{"text": question, "type": "text"}]
    assert task["status"] == "waits_owner"
    assert task["assignee"] == ""
    assert spoken == [tid]
    assert client.post(f"/api/tasks/{tid}/release", json=payload).status_code == 409
    assert client.post(f"/api/tasks/{tid}/claim", json={"agent": "codex"}).status_code == 409

    answer = f"{form['title']}\n1. {question} — Да, опубликуйте."
    assert client.post(f"/api/tasks/{tid}/note", json={"text": answer}).status_code == 200
    task = client.get(f"/api/tasks/{tid}?notes_limit=1").json()
    assert task["status"] == "open"
    assert task["pending_clarify"] is None
    assert task["notes_total"] == 2


def test_release_waits_owner_without_question_keeps_lease(client):
    tid = client.post("/api/tasks", json={"text": "Задача без формы"}).json()["id"]
    rid = client.post(f"/api/tasks/{tid}/claim",
                      json={"agent": "codex"}).json()["lease"]["run_id"]
    payload = {"agent": "codex", "status": "waits_owner", "run_id": rid}
    assert client.post(f"/api/tasks/{tid}/release", json=payload).status_code == 400
    assert client.post(f"/api/tasks/{tid}/release",
                       json={**payload, "owner_question": " "}).status_code == 400
    assert client.get(f"/api/tasks/{tid}").json()["status"] == "in_progress"
    assert client.post(f"/api/tasks/{tid}/heartbeat",
                       json={"agent": "codex", "run_id": rid}).status_code == 200


def test_root_only_questions_leave_completed_child_out_of_waiting(client):
    skill = config.SKILLS / "root-questions"
    skill.mkdir()
    (skill / "skill.md").write_text(
        '---\nsettings: {"owner_question_scope": "root"}\n---\nГотовим результат.\n',
        encoding="utf-8",
    )
    root = store.create_task(text="Главная задача", kind="skill", skill="root-questions")["id"]
    child = store.create_task(text="Собрать черновик")["id"]
    store.update_task(root, children=[child])
    store.update_task(child, parent=root)
    rid = client.post(f"/api/tasks/{child}/claim", json={"agent": "codex"}).json()["lease"]["run_id"]
    base = {"agent": "codex", "run_id": rid}
    question = "Согласовать черновик?"
    bad_release = client.post(f"/api/tasks/{child}/release", json={
        **base, "status": "waits_owner", "owner_question": question})
    assert bad_release.status_code == 409
    assert bad_release.json()["detail"]["task_id"] == root

    form = json.dumps({"title": "Согласование", "questions": [{"text": question}]})
    note = {"actor": "agent", "text": f"```clarify\n{form}\n```"}
    bad_note = client.post(f"/api/tasks/{child}/note", json=note)
    assert bad_note.status_code == 409
    assert bad_note.json()["detail"]["code"] == "owner_question_in_root"
    current = client.post(f"/api/tasks/{root}/note", json=note).json()
    assert current["status"] == "waits_owner" and current["pending_clarify"]
    assert client.post(f"/api/tasks/{child}/release", json={
        **base, "status": "done", "result": "Черновик передан в главную задачу."}).status_code == 200
    assert store.read_task(child)["status"] == "done"
    assert store.read_task(root)["status"] == "waits_owner"
    answer = f"Согласование\n1. {question} — Да"
    assert client.post(f"/api/tasks/{root}/note", json={"text": answer}).json()["status"] == "open"
    assert not plan.unstrand_reopened_parents()
    assert store.read_task(root)["children"] == [child]
    assert client.post(f"/api/tasks/{root}/claim", json={"agent": "codex"}).status_code == 200


def test_coordinator_resumes_when_last_child_blocker_clears(client):
    root = store.create_task(text="Координация", kind="skill", skill="audit")
    skill_path = config.SKILLS / "audit" / "skill.md"
    skill_path.write_text('---\nsettings: {"owner_question_scope": "root"}\n---\nКоординация.\n')
    root_id = root["id"]
    child = client.post("/api/tasks", json={"text": "Проверить запрос", "parent": root_id}).json()["id"]
    store.update_task(child, stage_name="Проверка")
    store.set_plan(root_id, ["Этап «Проверка»"])

    def finish(status, result):
        claim = client.post(f"/api/tasks/{child}/claim", json={"agent": "codex"})
        assert claim.status_code == 200
        response = client.post(f"/api/tasks/{child}/release", json={
            "agent": "codex", "run_id": claim.json()["lease"]["run_id"],
            "status": status, "result": result, "confirm_unchecked_plan": True,
        })
        assert response.status_code == 200

    finish("blocked", "Стенд выключен")
    assert store.read_task(root_id)["status"] == "blocked"
    client.post(f"/api/tasks/{child}/note", json={"text": "Стенд отвечает", "kind": "clarify"})
    client.post(f"/api/tasks/{child}/plan/toggle", json={"path": [0], "done": True})
    finish("done", "Проверка пройдена")
    current = client.get(f"/api/tasks/{root_id}?notes_limit=1").json()
    assert current["status"] == "open" and current["pending_clarify"] is None
    assert current["plan"][0]["done"]
    assert any(row["from"] == "blocked" and row["to"] == "open" for row in current["history"])


def test_completed_card_hides_historical_unanswered_form(client):
    tid = store.create_task(text="Результат уже принят")["id"]
    store.append_note(tid, '[агент] ```clarify\n{"questions": [{"text": "Согласовать?"}]}\n```')
    store.update_task(tid, status="done")
    assert client.get(f"/api/tasks/{tid}?notes_limit=1").json()["pending_clarify"] is None
    assert main._brief_card(store.read_task(tid))["pending_clarify"] is None


def test_heartbeat_unknown_task_404(client):
    assert client.post("/api/tasks/no-such/heartbeat",
                       json={"agent": "x"}).status_code == 404


def test_zombie_heartbeat_notifies_only_on_repeat(client, monkeypatch):
    """T466: первый 409-heartbeat после release — штатный финальный бит
    companion-цикла (гонка release агента и kill бийта циклом, окно до ~60 с),
    письмо владельцу НЕ шлём. Повторный 409 — отправитель игнорирует 409
    (настоящий зомби) — одно уведомление на пару (задача, агент)."""
    sent = []

    async def fake_notify(msg):
        sent.append(msg)

    async def fake_noop(*a, **kw):
        return None

    monkeypatch.setattr(main.notify, "notify_all", fake_notify)
    # T893/T898: каналы раздельны, done web-задачи без галки писем не шлёт —
    # глушим email/tg, чтобы on_task_event не делал реальных отправок
    monkeypatch.setattr(main.notify, "email_send", fake_noop)
    monkeypatch.setattr(main.notify, "tg_send", fake_noop)
    monkeypatch.setattr(main, "_zombie_409", {})
    monkeypatch.setattr(main, "_zombie_notified", set())
    tid = client.post("/api/tasks", json={"text": "зомби"}).json()["id"]
    rid = client.post(f"/api/tasks/{tid}/claim",
                      json={"agent": "opencode", "lease_s": 600}
                      ).json()["lease"]["run_id"]
    client.post(f"/api/tasks/{tid}/release",
                json={"agent": "opencode", "status": "done", "run_id": rid,
                      "result": "готово"})
    # T898 (13.11): web-задача без галки email_result — уведомлений о
    # завершении нет ни в один канал; sent считает только зомби-письма
    done_base = len(sent)
    assert done_base == 0
    # финальный бит companion: первый 409 — тихо
    assert client.post(f"/api/tasks/{tid}/heartbeat",
                       json={"agent": "opencode"}).status_code == 409
    assert len(sent) == done_base
    # зомби стучит повторно, игнорируя 409 — ровно одно письмо
    assert client.post(f"/api/tasks/{tid}/heartbeat",
                       json={"agent": "opencode"}).status_code == 409
    assert len(sent) == done_base + 1 and "Зомби-heartbeat" in sent[-1]
    client.post(f"/api/tasks/{tid}/heartbeat", json={"agent": "opencode"})
    assert len(sent) == done_base + 1  # повторно на ту же пару не спамим
    # успешный heartbeat сбрасывает счётчик 409 (новый цикл lease)
    t2 = client.post("/api/tasks", json={"text": "зомби-2"}).json()["id"]
    rid2 = client.post(f"/api/tasks/{t2}/claim",
                       json={"agent": "opencode", "lease_s": 600}
                       ).json()["lease"]["run_id"]
    assert client.post(f"/api/tasks/{t2}/heartbeat",
                       json={"agent": "opencode",
                             "run_id": rid2}).status_code == 200
    client.post(f"/api/tasks/{t2}/release",
                json={"agent": "opencode", "status": "done", "run_id": rid2,
                      "result": "r"})
    done_base = len(sent)  # 1 = зомби-письмо первого таска; завершения web-
    assert done_base == 1  # задач писем не дают (T898)
    assert client.post(f"/api/tasks/{t2}/heartbeat",
                       json={"agent": "opencode"}).status_code == 409
    assert len(sent) == done_base  # снова первый 409 — тихо


# --- Типизированные задачи (навыки): API ------------------------------------

def test_create_and_list_skill_via_api(client):
    r = client.post("/api/tasks", json={
        "text": "дежурство OMS duty: читать чаты, готовить ответ",
        "kind": "skill", "skill": "oms-duty"})
    assert r.status_code == 200
    t = r.json()
    assert t["kind"] == "skill"
    assert t["skill"] == "oms-duty"
    names = [s["name"] for s in client.get("/api/skills").json()]
    assert "oms-duty" in names
    sk = client.get("/api/skills/oms-duty").json()
    assert "## Что нужно сделать" in sk["skill"]
    assert sk["runs"] == 0


def test_skill_settings_patch_and_read(client):
    """Настройки скила (T438): PATCH settings мержится во frontmatter
    skill.md, GET отдаёт словарь, неизвестный флаг отклоняется (400)."""
    client.post("/api/tasks", json={
        "text": "дежурство", "kind": "skill", "skill": "oms-duty"})
    r = client.patch("/api/skills/oms-duty",
                     json={"settings": {"auto_send_first": True}})
    assert r.status_code == 200
    sk = client.get("/api/skills/oms-duty").json()
    assert sk["settings"]["auto_send_first"] is True
    # повторный PATCH мержится, а не заменяет словарь целиком
    r2 = client.patch("/api/skills/oms-duty",
                      json={"settings": {"auto_send_first": False}})
    assert r2.status_code == 200
    sk2 = client.get("/api/skills/oms-duty").json()
    assert sk2["settings"]["auto_send_first"] is False
    # неизвестный флаг — ошибка (опечатка в UI не создаёт «мёртвую» настройку)
    r3 = client.patch("/api/skills/oms-duty",
                      json={"settings": {"nope": True}})
    assert r3.status_code == 400
    # правка других полей шаблона не теряет settings
    client.patch("/api/skills/oms-duty", json={"settings": {"auto_send_first": True}})
    client.patch("/api/skills/oms-duty", json={"title": "Дежурство OMS"})
    sk3 = client.get("/api/skills/oms-duty").json()
    assert sk3["settings"]["auto_send_first"] is True
    assert sk3["title"] == "Дежурство OMS"


def test_skill_settings_auto_dialog_flag(client):
    """Вторая галочка настроек скила (T438, уточнение 20:01 «две галочки» и
    20:15 «реалтайм»): auto_dialog хранится и мержится независимо от
    auto_send_first; обе галочки живут в одном словаре frontmatter."""
    client.post("/api/tasks", json={
        "text": "дежурство", "kind": "skill", "skill": "oms-duty"})
    r = client.patch("/api/skills/oms-duty",
                     json={"settings": {"auto_dialog": True}})
    assert r.status_code == 200
    sk = client.get("/api/skills/oms-duty").json()
    assert sk["settings"]["auto_dialog"] is True
    assert sk["settings"].get("auto_send_first", False) is False
    # включаем обе — мерж не теряет первую галочку
    r2 = client.patch("/api/skills/oms-duty",
                      json={"settings": {"auto_send_first": True}})
    assert r2.status_code == 200
    sk2 = client.get("/api/skills/oms-duty").json()
    assert sk2["settings"] == {"auto_send_first": True, "auto_dialog": True}
    # реалтайм у запущенной задачи: читается из skill.md напрямую (вотч
    # перечитывает frontmatter на каждом тике), т.е. изменение сразу
    # видно исполнителю без рестарта
    import re
    md = store.read_skill("oms-duty")
    assert md["settings"]["auto_dialog"] is True


def test_append_experience_via_api(client):
    client.post("/api/tasks", json={"text": "дежурство", "kind": "skill", "skill": "oms-duty"})
    r = client.post("/api/skills/oms-duty/experience",
                    json={"task_id": "2026-10-17-T001",
                          "text": "нашёл ответ в конференции OMS duty"})
    assert r.status_code == 200
    sk = client.get("/api/skills/oms-duty").json()
    assert sk["runs"] == 1
    assert "OMS duty" in sk["experience"]


def test_release_done_skill_accumulates_experience(client):
    t = client.post("/api/tasks", json={
        "text": "дежурство", "kind": "skill", "skill": "oms-duty"}).json()
    rid = client.post(f"/api/tasks/{t['id']}/claim",
                      json={"agent": "test"}).json()["lease"]["run_id"]
    r = client.post(f"/api/tasks/{t['id']}/release",
                    json={"agent": "test", "status": "done", "run_id": rid,
                          "result": "готово: сделал X"})
    assert r.status_code == 200
    sk = client.get("/api/skills/oms-duty").json()
    assert sk["runs"] == 1
    assert "сделал X" in sk["experience"]


def test_note_resets_attempts_so_blocked_task_can_be_closed(client):
    """Уточнение владельца сбрасывает attempts: иначе задача после 5 крашей
    не берётся и не закрывается вручную («Слишком много неудачных попыток»)."""
    tid = client.post("/api/tasks", json={"text": "залипшая"}).json()["id"]
    store.update_task(tid, attempts=5, status="blocked",
                      result="Слишком много неудачных попыток (5)")
    r = client.post(f"/api/tasks/{tid}/note",
                    json={"text": "закрыть задачу", "resume": True})
    assert r.status_code == 200
    assert r.json()["attempts"] == 0
    assert r.json()["status"] == "open"  # возобновлена — можно взять/закрыть
    # теперь закрытие доступно
    r2 = client.post(f"/api/tasks/{tid}/release",
                     json={"agent": "opencode", "status": "dropped",
                           "result": "отменено владельцем"})
    assert r2.status_code == 200
    assert client.get(f"/api/tasks/{tid}").json()["status"] == "dropped"


def test_release_allows_dropped(client):
    tid = client.post("/api/tasks", json={"text": "отмена"}).json()["id"]
    rid = client.post(f"/api/tasks/{tid}/claim",
                      json={"agent": "opencode"}).json()["lease"]["run_id"]
    r = client.post(f"/api/tasks/{tid}/release",
                    json={"agent": "opencode", "status": "dropped",
                          "run_id": rid, "result": "владелец отменил"})
    assert r.status_code == 200
    assert client.get(f"/api/tasks/{tid}").json()["status"] == "dropped"

def test_skill_workflow_empty_graph_removes_workflow(client):
    """T419: пустой граф (nodes: []) = навык без многоэтапного процесса.
    Сохранение пустого графа удаляет workflow.json (навык снова запускается
    одиночной задачей) вместо ошибки «nodes: непустой список этапов». """
    client.post("/api/tasks", json={"text": "дежурство", "kind": "skill", "skill": "oms-duty"})
    # 1) невалидный непустой граф по-прежнему не сохраняется
    r = client.post("/api/skills/oms-duty/workflow",
                    json={"workflow": {"nodes": [{"name": "a", "type": "tool"}]}})
    assert r.status_code == 400
    assert "непустой" not in r.text  # ошибка теперь только про script у tool
    # 2) валидный граф сохраняется
    wf = {"nodes": [{"name": "этап"}]}
    r = client.post("/api/skills/oms-duty/workflow", json={"workflow": wf})
    assert r.status_code == 200 and r.json()["ok"]
    assert client.get("/api/skills/oms-duty/workflow").status_code == 200
    # 3) пустой граф удаляет workflow.json — навык без многоэтапного процесса
    r = client.post("/api/skills/oms-duty/workflow",
                    json={"workflow": {"nodes": []}})
    assert r.status_code == 200
    body = r.json()
    assert body["ok"] and body["removed"] is True
    assert client.get("/api/skills/oms-duty/workflow").status_code == 404
    # 4) повторное сохранение пустого графа — ок (удалять нечего)
    r = client.post("/api/skills/oms-duty/workflow",
                    json={"workflow": {"nodes": []}})
    assert r.status_code == 200 and r.json()["removed"] is False



def test_list_brief_strips_heavy_fields(client):
    """T442: brief-список лёгкий — без notes/history/journal/plan/body и
    хвоста заметок (только счётчик), текст-превью; полный список остаётся
    полным."""
    big = "слово " * 500
    t = client.post("/api/tasks", json={"text": big}).json()
    client.post(f"/api/tasks/{t['id']}/note", json={"text": "уточнение раз"})
    client.post(f"/api/tasks/{t['id']}/note", json={"text": "уточнение два"})
    lst = client.get("/api/tasks", params={"brief": "1"}).json()
    row = next(x for x in lst if x["id"] == t["id"])
    assert row["brief"] is True
    assert len(row["text"]) <= 401  # превью, не полный текст
    assert "notes" not in row
    assert row["notes_count"] == 2
    # второй раунд T442: список ещё легче — хвост заметок уходит из списка
    # (борд показывает только счётчик; хвост-дельта нужен лишь WS-событиям
    # для открытого чата), plan/body-дубль и длинный result тоже
    assert "notes_tail" not in row
    assert "plan" not in row
    assert "body" not in row
    assert "history" not in row
    assert "journal" not in row
    # полный список не изменился
    full = next(x for x in client.get("/api/tasks").json() if x["id"] == t["id"])
    assert len(full["notes"]) == 2
    assert len(full["text"]) > 1000


def test_list_brief_drops_intent_and_handoff(client):
    """T3469 (09.12): intent и handoff уходят из brief-списка — борда их не
    читает, а на больших карточках они больше половины payload (T3174:
    intent 2 МБ). Панель задачи берёт их из GET /api/tasks/{id}."""
    tid = client.post("/api/tasks", json={"text": "задача с intent"}).json()["id"]
    client.patch(f"/api/tasks/{tid}", json=dict(
        intent={"mode": "execute", "goal": "цель",
                "requirements": ["требование"], "changes": ["источник"]}))
    store.update_task(tid, handoff={"goal": "цель", "done": "сделано"})
    lst = client.get("/api/tasks", params={"brief": "1"}).json()
    row = next(x for x in lst if x["id"] == tid)
    assert "intent" not in row
    assert "handoff" not in row
    # полная карточка и WS-вариант карточки intent сохраняют
    full = client.get(f"/api/tasks/{tid}").json()
    assert full["intent"]["mode"] == "execute"
    assert full["handoff"]["goal"] == "цель"


def test_amend_intent_capped(client):
    """T3469 (09.12): intent-карточка не растёт неограниченно — amend_intent
    копил ВСЕ уточнения владельца в requirements/changes (T3174: intent
    = 2 МБ). Капа: последние 50 записей, каждая не длиннее 2000 знаков."""
    from server import note_kind
    task = {"id": "2026-12-09-T1", "text": "задача", "title": "задача",
            "notes": []}
    long_text = "уточнение " * 500  # 5000 знаков
    for i in range(60):
        task["notes"].append(f"2026-12-09T10:00:{i:02d}: {long_text}")
    intent = note_kind.amend_intent(task, "", "clarify", at="2026-12-09T10:00:00")
    assert intent is not None
    assert len(intent["requirements"]) <= note_kind.INTENT_MAX_ENTRIES
    assert len(intent["changes"]) <= note_kind.INTENT_MAX_ENTRIES
    assert all(len(r) <= note_kind._INTENT_MAX_LEN + 1 for r in intent["requirements"])
    assert all(len(c) <= note_kind._INTENT_MAX_LEN + 1 for c in intent["changes"])
    # последние записи сохранены (свежий контекст не теряется)
    assert any("10:00:59" in c for c in intent["changes"])


def test_cap_intent_strings_singleline():
    """T3718: капа intent-строк схлопывает переносы — многострочное
    уточнение (реестр дежурства с fence) в requirements при рендере
    плана раньше ломало структуру файла задачи."""
    from server import note_kind
    out = note_kind._cap_intent_strings(["а\n\nб\nв", "  г  "])
    assert out == ["а б в", "г"]


def test_cap_intent_strings_non_string_entries():
    """14.12: PATCH intent со словарём в requirements/changes ронял
    PATCH ошибкой 500 (re.sub на dict в _cap_intent_strings); элементы
    не-строки сериализуются в одну строку вместо падения."""
    from server import note_kind
    out = note_kind._cap_intent_strings([{"a": 1, "b": "два"}, 5, "ок"])
    assert out == ['{"a": 1, "b": "два"}', "5", "ок"]


def test_plan_intent_singleline_keeps_notes_parseable(client):
    """T3718: многострочный текст в требованиях intent и пунктах плана
    при записи плана в файл задачи создавал col-0 заголовки и незакрытый
    fence — парсер «Уточнений» переставал видеть заметки (API
    notes_total=0, вкладка реестра дежурства исчезала). Теперь пункт
    плана и intent-строка всегда однострочные, заметки парсятся."""
    t = client.post("/api/tasks", json={"text": "задача T3718"}).json()
    tid = t["id"]
    bad = ("## 🔔 требует внимания\n\n---\n\n## 🧵 реестр\n\n"
           "```threads\n{\"threads\": [\n")
    # уточнение владельца с fence и заголовками
    client.post(f"/api/tasks/{tid}/note", json={"text": bad})
    # intent с многострочным требованием (эндпоинт капит строки сам)
    r = client.patch(f"/api/tasks/{tid}", json={"intent": {
        "goal": "починить вкладку реестра",
        "requirements": ["Уточнение владельца: " + bad]}})
    assert r.status_code == 200, r.text
    intent = r.json()["intent"]
    assert all("\n" not in req for req in intent["requirements"])
    # план с многострочным пунктом
    r = client.put(f"/api/tasks/{tid}/plan", json={"plan": [
        {"text": "Шаг\n## лишний заголовок\n```", "children": []}]})
    assert r.status_code == 200, r.text
    full = client.get(f"/api/tasks/{tid}").json()
    # заметки парсятся — чат задачи не потерян
    assert len(full["notes"]) == 1
    assert "требует внимания" in full["notes"][0]
    # пункты плана однострочные
    def walk(nodes):
        for n in nodes:
            assert "\n" not in n["text"], n["text"]
            walk(n.get("children") or [])
    walk(full["plan"])


def test_registry_tag_at_end_of_long_note_is_not_owner_word(client):
    """T3718 (кросс-ревью F001): реальный реестр дежурства — длинная
    многострочная заметка без маркера [агент], тег [registry:…] в КОНЦЕ
    текста. Раньше такая заметка считалась уточнением владельца, целиком
    копировалась в intent.requirements и ломала файл задачи. Тег в конце
    должен исключать заметку из слов владельца так же, как в начале."""
    from server import note_kind
    registry = ("## 🔔 дежурство OMS: требует внимания\n\n---\n\n"
                "## 🧵 Реестр тредов\n\n```threads\n"
                '{"threads": [{"id": "t1", "title": "Тред 1"}]}\n```\n\n'
                "Контакты: дежурный смены.\n\n"
                "[registry:oms-duty-registry]")
    assert not note_kind.is_owner_note(registry)
    tid = client.post("/api/tasks", json={"text": "дежурство"}).json()["id"]
    store.update_task(tid, status="in_progress", run_id="same-run",
                      intent={"goal": "дежурство смены"})
    r = client.post(f"/api/tasks/{tid}/note", json={"text": registry})
    assert r.status_code == 200, r.text
    counts = client.get(f"/api/tasks/{tid}/notes-count").json()
    assert counts["owner_notes"] == 0
    task = client.get(f"/api/tasks/{tid}").json()
    assert not any("[registry:" in req
                   for req in task["intent"].get("requirements", []))


def test_get_task_etag_304(client):
    """T442: повторный GET с If-None-Match по тому же updated — 304 без тела;
    после уточнения updated меняется — снова 200."""
    t = client.post("/api/tasks", json={"text": "etag"}).json()
    r1 = client.get(f"/api/tasks/{t['id']}")
    etag = r1.headers["ETag"]
    assert r1.status_code == 200
    r2 = client.get(f"/api/tasks/{t['id']}", headers={"If-None-Match": etag})
    assert r2.status_code == 304
    assert r2.content == b""
    client.post(f"/api/tasks/{t['id']}/note", json={"text": "новое уточнение"})
    r3 = client.get(f"/api/tasks/{t['id']}", headers={"If-None-Match": etag})
    assert r3.status_code == 200
    assert len(r3.json()["notes"]) == 1


def test_list_etag_304(client):
    t = client.post("/api/tasks", json={"text": "список etag"}).json()
    r1 = client.get("/api/tasks", params={"brief": "1"})
    etag = r1.headers["ETag"]
    r2 = client.get("/api/tasks", params={"brief": "1"},
                    headers={"If-None-Match": etag})
    assert r2.status_code == 304
    client.post(f"/api/tasks/{t['id']}/note", json={"text": "меняем список"})
    r3 = client.get("/api/tasks", params={"brief": "1"},
                    headers={"If-None-Match": etag})
    assert r3.status_code == 200


def test_ws_brief_keeps_notes_tail(client):
    """T442 (второй раунд): WS-события несут хвост заметок (дельта для
    открытого чата), а список — нет; ETag списка различает варианты."""
    from server import main as m
    card = {"id": "x", "text": "текст", "body": "текст",
            "notes": ["заметка-1", "заметка-2"], "plan": [{"text": "шаг"}],
            "result": "итог" * 500}
    ws_card = m._brief_card(dict(card))
    lst_card = m._list_brief(dict(card))
    assert ws_card["notes_tail"] and len(ws_card["notes_tail"]) == 2
    assert "notes_tail" not in lst_card
    assert "plan" not in lst_card and "body" not in lst_card
    assert len(lst_card["result"]) <= m._BRIEF_RESULT_LIMIT + 1
    assert lst_card["notes_count"] == 2 and ws_card["notes_count"] == 2


def test_list_etag_differs_between_variants(client):
    """T442 (второй раунд): ETag brief-списка != ETag полного списка —
    иначе 304 отдавался бы не для того варианта ответа."""
    client.post("/api/tasks", json={"text": "задача под etag-варианты"})
    et_full = client.get("/api/tasks").headers["etag"]
    et_brief = client.get("/api/tasks", params={"brief": "1"}).headers["etag"]
    assert et_full != et_brief
    r = client.get("/api/tasks", params={"brief": "1"},
                   headers={"if-none-match": et_brief})
    assert r.status_code == 304


def test_stop_kills_external_agent_processes(tmp_path, monkeypatch):
    """Кнопка «Остановить» гасит процессы внешнего решателя (T453): дети
    владельца аренды (CLI + его скрипты) умирают, сам цикл (корень) жив,
    аренда снята, задача вернулась в open с паузой next_claim_after."""
    import json as _json
    import subprocess as sp
    import time as _time

    from server import procs

    monkeypatch.setattr(config, "EXECUTOR", "engine")
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    for d in (config.TASKS, config.META, config.RUNTIME, config.LEASES):
        d.mkdir(parents=True)
    # pgrep/ps в песочнице тестов недоступны: дети «решателя» задаём явно
        monkeypatch.setattr(
        procs, "child_pids",
        lambda pid: [child] if pid == parent.pid else [])
    with TestClient(main.app) as c:
        tid = c.post("/api/tasks", json={"text": "стоп внешний агент"}).json()["id"]
        store.update_task(tid, status="in_progress", assignee="claude#1")
        # «решатель»: процесс с ребёнком — как CLI-агент внутри цикла
        parent = sp.Popen(["/bin/sh", "-c", "sleep 30 & echo $!; wait $!"],
                          stdout=sp.PIPE)
        child = int(parent.stdout.readline().strip())
        owner = (config.LEASES / tid)
        owner.mkdir()
        (owner / "owner.json").write_text(_json.dumps(
            dict(agent="claude#1", pid=parent.pid, started="", lease_until="")),
            encoding="utf-8")
        try:
            r = c.post(f"/api/tasks/{tid}/stop")
            assert r.status_code == 200 and r.json()["ok"] is True
            _time.sleep(0.3)
            assert not procs.pid_alive(child), "ребёнок (CLI) должен быть погашен"
            assert procs.pid_alive(parent.pid), "сам цикл (корень) гасить нельзя"
            from server import leases as _leases
            assert _leases.info(tid) is None, "аренда должна быть снята"
            t = c.get(f"/api/tasks/{tid}").json()
            assert t["status"] == "open"
            assert t.get("next_claim_after"), "должна быть пауза после остановки"
            c.post(f"/api/tasks/{tid}/note", json={"text": "Статус?", "kind": "status"})
            assert c.get(f"/api/tasks/{tid}").json().get("next_claim_after")
            reply = c.post(f"/api/tasks/{tid}/note",
                           json={"text": "Продолжите с новым планом", "resume": True})
            assert reply.status_code == 200 and not reply.json().get("next_claim_after")
        finally:
            parent.kill()
            try:
                import os as _os
                _os.kill(child, 9)
            except (OSError, ProcessLookupError, TypeError):
                pass


def test_run_lifts_pause_and_wakes_capacity(tmp_path, monkeypatch):
    """Кнопка «Решить» снимает паузу остановленной задачи и немедленно
    поднимает свободный слот агента (T453)."""
    from server import orchestrator

    monkeypatch.setattr(config, "EXECUTOR", "engine")
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    calls = []

    def fake_capacity(task):
        calls.append(task["id"])
        return dict(started=[], skipped="тест")

    monkeypatch.setattr(orchestrator, "ensure_runner_capacity", fake_capacity)
    with TestClient(main.app) as c:
        tid = c.post("/api/tasks", json={"text": "запусти немедленно"}).json()["id"]
        store.update_task(tid, next_claim_after="2099-01-01T00:00:00+00:00")
        r = c.post(f"/api/tasks/{tid}/run")
        assert r.status_code == 200
        assert calls == [tid]
        t = c.get(f"/api/tasks/{tid}").json()
        assert not t.get("next_claim_after"), "пауза должна быть снята"


def test_ensure_runner_capacity_starts_free_slot(tmp_path, monkeypatch):
    """ensure_runner_capacity поднимает следующий слот, когда все живые
    заняты, и не трогает ничего при свободном живом цикле."""
    from server import orchestrator

    monkeypatch.setattr(config, "is_sandboxed", lambda: False)
    monkeypatch.setattr(config, "ROOT", tmp_path)
    (tmp_path / "scripts").mkdir()
    (tmp_path / "scripts" / "agent-loop.sh").write_text("#", encoding="utf-8")
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    for d in (config.TASKS, config.META, config.RUNTIME, config.LEASES):
        d.mkdir(parents=True)
    task = store.create_task(text="нужен слот", runner="claude")

    started = []
    monkeypatch.setattr(orchestrator, "_start_slot",
                        lambda base, slot, script: started.append(
                            orchestrator.agent_id(base, slot)) or True)
    # занятый базовый слот: одна живая аренда, живой цикл есть
    monkeypatch.setattr(orchestrator, "alive_slots",
                        lambda: dict(opencode=[], claude=[0], codex=[]))
    monkeypatch.setattr(orchestrator, "active_by_base",
                        lambda: dict(opencode=0, claude=1, codex=0))
    res = orchestrator.ensure_runner_capacity(task)
    assert started == ["claude#1"], res

    # свободный живой цикл — ничего не запускаем
    started.clear()
    monkeypatch.setattr(orchestrator, "active_by_base",
                        lambda: dict(opencode=0, claude=0, codex=0))
    res = orchestrator.ensure_runner_capacity(task)
    assert started == [] and "свободный живой цикл" in res["skipped"]

    # мёртвый цикл, активных аренд нет — поднимаем базовый слот заново
    started.clear()
    monkeypatch.setattr(orchestrator, "alive_slots",
                        lambda: dict(opencode=[], claude=[], codex=[]))
    res = orchestrator.ensure_runner_capacity(task)
    assert started == ["claude"], res


# ── T503 (P0): auth-middleware на весь /api/*, Host-allowlist ────────────

class _FakeRequest:
    """Заглушка Request для unit-тестов security_mod.api_access."""

    def __init__(self, client_host, headers=None):
        self.client = type("C", (), {"host": client_host})()
        self.headers = headers or {}


def test_api_access_loopback_allowed():
    ok, code, _ = main.security_mod.api_access(_FakeRequest("127.0.0.1"))
    assert ok and code == 0
    ok, code, _ = main.security_mod.api_access(_FakeRequest("testclient"))
    assert ok and code == 0


def test_api_access_lan_without_token_403(monkeypatch):
    monkeypatch.setenv("ASSISTANT_BRIDGE_TOKEN", "secret-token")
    req = _FakeRequest("192.168.1.50", {})
    ok, code, msg = main.security_mod.api_access(req)
    assert not ok and code == 403 and "токен" in msg
    # с валидным токеном — пускаем
    req = _FakeRequest("192.168.1.50", {"x-assistant-token": "secret-token"})
    ok, code, _ = main.security_mod.api_access(req)
    assert ok
    # с неверным токеном — 403
    req = _FakeRequest("192.168.1.50", {"x-assistant-token": "wrong"})
    ok, code, _ = main.security_mod.api_access(req)
    assert not ok and code == 403


def test_api_access_lan_without_configured_token_403(monkeypatch):
    # токен не настроен вообще — fail-closed, LAN закрыт совсем
    monkeypatch.setenv("ASSISTANT_BRIDGE_TOKEN", "")
    ok, code, _ = main.security_mod.api_access(_FakeRequest("192.168.1.50"))
    assert not ok and code == 403


def test_host_allowlist():
    ha = main.security_mod.host_allowed
    assert ha("")
    assert ha("127.0.0.1:8700")
    assert ha("localhost:8700")
    assert ha("[::1]:8700")
    assert ha("testserver")            # single-label: тестовый клиент
    assert ha(f"{socket.gethostname()}.local:8700")
    # чужой домен (в т.ч. резолвящийся в loopback при rebinding) — запрет
    assert not ha("attacker.com:8700")
    assert not ha("evil.example")


def test_middleware_foreign_host_403(client):
    r = client.get("/api/tasks", headers={"Host": "attacker.com"})
    assert r.status_code == 403
    # health при чужом Host остаётся открытым
    r = client.get("/api/health", headers={"Host": "attacker.com"})
    assert r.status_code == 200


def test_middleware_lan_without_token_403(client, monkeypatch):
    # имитируем LAN-клиента: запрос идёт, но клиент не-loopback
    monkeypatch.setattr(main.security_mod, "_is_local_client",
                        lambda client_ip: False)
    r = client.get("/api/tasks")
    assert r.status_code == 403
    # с токеном — проходим
    monkeypatch.setenv("ASSISTANT_BRIDGE_TOKEN", "secret-token")
    r = client.get("/api/tasks", headers={"x-assistant-token": "secret-token"})
    assert r.status_code == 200
    # /api/health остаётся открытым и с LAN без токена
    r = client.get("/api/health")
    assert r.status_code == 200

def test_note_on_done_parent_creates_clarification_subtask(tmp_path, monkeypatch):
    """T529: уточнение владельца на done-родителе не оставляет его висеть open:
    уточнение оформляется подзадачей (агенты пропускают родителя по is_parent)."""
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "KNOWLEDGE", tmp_path / "knowledge")
    monkeypatch.setattr(config, "CONTEXT", tmp_path / "context")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.KNOWLEDGE, config.CONTEXT):
        d.mkdir(parents=True)
    with TestClient(main.app) as c:
        parent = c.post("/api/tasks", json=dict(text="родительская задача")).json()["id"]
        kid = c.post("/api/tasks", json=dict(text="этап")).json()["id"]
        store.update_task(kid, parent=parent)
        store.update_task(parent, children=[kid])
        c.patch("/api/tasks/" + kid, json=dict(status="done", result="сделано"))
        c.patch("/api/tasks/" + parent, json=dict(status="done", result="собрано"))
        r = c.post("/api/tasks/" + parent + "/note",
                   json=dict(text="тезисно в 30 тезисах", resume=True))
        assert r.status_code == 200
        p = store.read_task(parent)
        assert len(p["children"]) == 2
        sub = store.read_task(p["children"][-1])
        assert sub["status"] == "open" and "clarification" in sub["tags"]
        assert "тезисно в 30 тезисах" in sub["text"]


def test_parent_with_done_children_is_issued(tmp_path, monkeypatch):
    """T775: родитель, реоупненный после завершения ВСЕХ подзадач, снова
    выдаётся очередью. Раньше is_parent (bool(children)) отсекал его навсегда:
    циклы пропускали, новых подзадач нет — задача висела open вечно.
    Фикс: очередь отсекает родителя только при живых подзадачах
    (plan.has_live_children)."""
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "KNOWLEDGE", tmp_path / "knowledge")
    monkeypatch.setattr(config, "CONTEXT", tmp_path / "context")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.KNOWLEDGE, config.CONTEXT):
        d.mkdir(parents=True)
    with TestClient(main.app) as c:
        parent = c.post("/api/tasks", json=dict(text="родительская задача")).json()["id"]
        kid = c.post("/api/tasks", json=dict(text="этап")).json()["id"]
        store.update_task(kid, parent=parent)
        store.update_task(parent, children=[kid])
        c.patch("/api/tasks/" + kid, json=dict(status="done", result="сделано"))
        # родитель остался open — все дети завершены
        assert store.read_task(parent)["status"] == "open"
        from server import queue_service
        ready_ids = [t["id"] for t in queue_service.ready_tasks()]
        assert parent in ready_ids
        # next его отдаёт (не 404 «задач нет»)
        t = queue_service.next_for("claude", caps=set())
        assert t and t["id"] == parent


# --- T622: каскадное закрытие открытых подзадач при закрытии родителя ---

def _mk_parent_with_subtask(client, text="часть родителя"):
    pid = client.post("/api/tasks", json={"text": "родитель: большая задача"}).json()["id"]
    ids = plan.create_subtasks(store.read_task(pid), [text])
    return pid, ids


def test_release_done_cascades_open_subtasks(client):
    """T622 (P1 из T558): release родителя (done) закрывает открытые
    подзадачи каскадом — раньше они висели в очереди и брались агентами
    впустую (17 subtask заморожены в цепочке go-dev)."""
    pid, ids = _mk_parent_with_subtask(client)
    rid = client.post(f"/api/tasks/{pid}/claim",
                      json={"agent": "claude"}).json()["lease"]["run_id"]
    r = client.post(f"/api/tasks/{pid}/release",
                    json={"agent": "claude", "status": "done", "run_id": rid,
                          "result": "готово"})
    assert r.status_code == 200
    k = client.get(f"/api/tasks/{ids[0]}").json()
    assert k["status"] == "dropped"
    assert "родитель закрыт" in (k.get("result") or "")


def test_release_blocked_cascades_open_subtasks(client):
    pid, ids = _mk_parent_with_subtask(client)
    rid = client.post(f"/api/tasks/{pid}/claim",
                      json={"agent": "claude"}).json()["lease"]["run_id"]
    r = client.post(f"/api/tasks/{pid}/release",
                    json={"agent": "claude", "status": "blocked",
                          "run_id": rid, "result": "не хватает доступа"})
    assert r.status_code == 200
    assert client.get(f"/api/tasks/{ids[0]}").json()["status"] == "dropped"


def test_release_open_does_not_cascade(client):
    """release open — задача не закрыта, подзадачи остаются в очереди."""
    pid, ids = _mk_parent_with_subtask(client)
    rid = client.post(f"/api/tasks/{pid}/claim",
                      json={"agent": "claude"}).json()["lease"]["run_id"]
    r = client.post(f"/api/tasks/{pid}/release",
                    json={"agent": "claude", "status": "open",
                          "run_id": rid})
    assert r.status_code == 200
    assert client.get(f"/api/tasks/{ids[0]}").json()["status"] == "open"


def test_patch_dropped_cascades_open_subtasks(client):
    """Владелец отменил родителя (PATCH status=dropped) — открытые
    подзадачи закрываются каскадом."""
    pid, ids = _mk_parent_with_subtask(client)
    r = client.patch(f"/api/tasks/{pid}", json={"status": "dropped"})
    assert r.status_code == 200
    k = client.get(f"/api/tasks/{ids[0]}").json()
    assert k["status"] == "dropped"
    assert "владельцем" in (k.get("result") or "")

def test_patch_task_intent(client):
    """assistant-001 (12.11): PATCH принимает intent-карточку цели —
    опциональное поле-словарь; неизвестные ключи отбрасываются,
    не-словарь — 400, intent=None снимает карточку."""
    tid = client.post("/api/tasks", json=dict(text="задача")).json()["id"]
    intent = dict(mode="execute", goal="результат",
                  requirements=["не пушить"], лишнее="поле")
    r = client.patch(f"/api/tasks/{tid}", json=dict(intent=intent))
    assert r.status_code == 200
    saved = client.get(f"/api/tasks/{tid}").json()["intent"]
    assert saved["mode"] == "execute"
    assert saved["requirements"] == ["не пушить"]
    assert "лишнее" not in saved
    # intent=None снимает карточку
    assert client.patch(f"/api/tasks/{tid}",
                        json=dict(intent=None)).status_code == 200
    assert "intent" not in client.get(f"/api/tasks/{tid}").json()
    # не-словарь — 400
    assert client.patch(f"/api/tasks/{tid}",
                        json=dict(intent="не словарь")).status_code == 400


def test_patch_task_intent_capped(client):
    """T3469 (09.12): PATCH intent режет списки requirements/changes до
    капы — intent-карточка компактна, архив остаётся в notes/журнале."""
    from server import note_kind
    tid = client.post("/api/tasks", json=dict(text="задача")).json()["id"]
    big = ["x" * 3000] * 60
    client.patch(f"/api/tasks/{tid}", json=dict(
        intent={"mode": "execute", "goal": "цель",
                "requirements": big, "changes": big}))
    saved = client.get(f"/api/tasks/{tid}").json()["intent"]
    assert len(saved["requirements"]) == note_kind.INTENT_MAX_ENTRIES
    assert len(saved["changes"]) == note_kind.INTENT_MAX_ENTRIES
    assert all(len(v) <= note_kind._INTENT_MAX_LEN + 1
               for v in saved["requirements"] + saved["changes"])


def test_subtask_parent_link(client):
    """T789 (13.11): структурная связь «дочерняя задача → родитель» через API.
    POST /api/tasks с parent связывает сразу; PATCH /api/tasks/<id> с parent
    привязывает существующую (навыки создавали подзадачи без связки — бейдж
    «↖ Родительская задача» в UI не показывался). parent=null снимает связь."""
    pid = client.post("/api/tasks", json=dict(text="родитель")).json()["id"]
    # POST: связка при создании
    cid = client.post("/api/tasks",
                      json=dict(text="подзадача", parent=pid)).json()["id"]
    child = client.get(f"/api/tasks/{cid}").json()
    assert child["parent"] == pid
    assert child["subtask"] is True
    parent = client.get(f"/api/tasks/{pid}").json()
    assert cid in (parent.get("children") or [])
    # PATCH: привязка существующей задачи (второй ребёнок)
    cid2 = client.post("/api/tasks", json=dict(text="ещё подзадача")).json()["id"]
    assert client.patch(f"/api/tasks/{cid2}",
                        json=dict(parent=pid)).status_code == 200
    parent = client.get(f"/api/tasks/{pid}").json()
    assert sorted(parent["children"]) == sorted([cid, cid2])
    assert client.get(f"/api/tasks/{cid2}").json()["parent"] == pid
    # валидация: несуществующий родитель, самородитель, цикл A-B
    assert client.patch(f"/api/tasks/{cid2}",
                        json=dict(parent="no-such-task")).status_code == 404
    assert client.patch(f"/api/tasks/{cid2}",
                        json=dict(parent=cid2)).status_code == 400
    assert client.patch(f"/api/tasks/{pid}",
                        json=dict(parent=cid)).status_code == 400
    # перелинковка: cid2 переезжает к новому родителю, старый чистит children
    pid2 = client.post("/api/tasks", json=dict(text="второй родитель")).json()["id"]
    assert client.patch(f"/api/tasks/{cid2}",
                        json=dict(parent=pid2)).status_code == 200
    parent = client.get(f"/api/tasks/{pid}").json()
    assert cid2 not in (parent.get("children") or [])
    assert client.get(f"/api/tasks/{pid2}").json()["children"] == [cid2]
    # parent=null снимает связь (children родителя чистится)
    assert client.patch(f"/api/tasks/{cid2}",
                        json=dict(parent=None)).status_code == 200
    assert "parent" not in client.get(f"/api/tasks/{cid2}").json()
    parent = client.get(f"/api/tasks/{pid}").json()
    assert cid2 not in (parent.get("children") or [])


def test_task_card_nan_float_does_not_500(client, monkeypatch):
    """NaN/Inf в данных задачи не роняют GET /api/tasks/<id>: карточка
    сериализуется с allow_nan=False — нечисловой float давал 500
    (13.11 T852, GET T735?notes_limit=40). Заменяются на None."""
    # T984: параметр priority убран из карточки (вместо NaN-гварда скоринга)
    t = client.post("/api/tasks", json={"text": "nan-guard"}).json()
    r = client.get(f"/api/tasks/{t['id']}")
    assert r.status_code == 200
    assert "priority" not in r.json()


def test_task_list_nan_float_does_not_500(client, monkeypatch):
    """Инцидент 18.11: inf в карточке ронял 500-м не только карточку
    (T852), но и весь список /api/tasks и очередь /api/tasks/next
    (413x500 за 22 мин). Гвард _finite_of теперь и на списке, и на next."""
    client.post("/api/tasks", json={"text": "nan-guard-list"})
    from server import store
    real_list = store.list_tasks
    def poisoned(*a, **kw):
        out = real_list(*a, **kw)
        if out:
            out[0]["review_attempt_id"] = float("inf")
        return out
    monkeypatch.setattr(store, "list_tasks", poisoned)
    r = client.get("/api/tasks", params=dict(brief=True))
    assert r.status_code == 200
    assert r.json()[0]["review_attempt_id"] is None


def test_note_edit_replaces_text_and_resume(client):
    """T961: PATCH уточнения заменяет текст (с пометкой «(изменено …)»),
    заметку агента и заметку-реестр править нельзя, пустой текст — 400;
    правка уточнения на done-задаче возвращает её в работу."""
    from server import store
    tid = client.post("/api/tasks", json={"text": "сверстать блок"}).json()["id"]
    client.post(f"/api/tasks/{tid}/note", json={"text": "Сделай фон темнее"})
    r = client.patch(f"/api/tasks/{tid}/note/0", json={"text": "Фон темнее и уже"})
    assert r.status_code == 200
    notes = r.json().get("notes") or []
    assert any("Фон темнее и уже" in n and "(изменено " in n for n in notes)
    assert not any("Сделай фон темнее" in n for n in notes)
    # заметка агента не редактируется
    client.post(f"/api/tasks/{tid}/note", json={"text": "отчёт агента", "actor": "agent"})
    notes = client.get(f"/api/tasks/{tid}").json()["notes"]
    agent_idx = next(i for i, n in enumerate(notes) if "[агент]" in n)
    r = client.patch(f"/api/tasks/{tid}/note/{agent_idx}", json={"text": "подделка"})
    assert r.status_code == 400
    # пустой текст
    r = client.patch(f"/api/tasks/{tid}/note/0", json={"text": "  "})
    assert r.status_code == 400
    # правка уточнения на done-задаче — resume в open
    store.update_task(tid, status="done")
    r = client.patch(f"/api/tasks/{tid}/note/0", json={"text": "Фон темнее, уже и синее"})
    assert r.status_code == 200
    assert r.json()["status"] == "open"


def test_note_edit_agent_note_by_agent(client):
    """T2885 (поручение владельца 03.12): агент правит СВОЮ заметку
    (галочки плана этапа в карточке :::plan) — PATCH с actor="agent".
    Только замена текста с префиксом «[агент] », без семантики уточнения
    владельца: план, попытки и статус не меняются. Без actor — 400."""
    tid = client.post("/api/tasks", json={"text": "этап с планом"}).json()["id"]
    client.post(f"/api/tasks/{tid}/note", json={"text": ":::plan\n- [ ] Шаг один\n- [ ] Шаг два\n:::", "actor": "agent"})
    notes = client.get(f"/api/tasks/{tid}").json()["notes"]
    idx = next(i for i, n in enumerate(notes) if "[агент]" in n)
    updated = ":::plan\n- [x] Шаг один\n- [ ] Шаг два\n:::"
    r = client.patch(f"/api/tasks/{tid}/note/{idx}", json={"text": updated, "actor": "agent"})
    assert r.status_code == 200
    notes = client.get(f"/api/tasks/{tid}").json()["notes"]
    assert any("[агент]" in n and "- [x] Шаг один" in n for n in notes)
    card = client.get(f"/api/tasks/{tid}").json()
    assert card["plan"] == []
    assert card["status"] in ("open", "in_progress")
    r = client.patch(f"/api/tasks/{tid}/note/{idx}", json={"text": "подделка"})
    assert r.status_code == 400


def test_clone_status_board(client):
    """Табло «Мой клон»: /api/clone/status без status.json - ok=False
    с подсказкой; с файлом - отдаёт сводку и списки тредов/задач."""
    r = client.get("/api/clone/status")
    assert r.status_code == 200 and r.json()["ok"] is False
    assert "не собиралось" in r.json()["reason"]
    board = dict(summary=dict(chats_total=1, chats_waits_owner=1),
                 chats=[dict(channel="oms-public", state="waits_owner")],
                 tasks=[dict(key="OMS-10142", status="In Review")])
    path = config.SKILLS / "мой-клон" / "status.json"
    path.parent.mkdir(parents=True)
    path.write_text(json.dumps(board, ensure_ascii=False), encoding="utf-8")
    r2 = client.get("/api/clone/status")
    assert r2.status_code == 200 and r2.json()["ok"] is True
    assert r2.json()["board"]["summary"]["chats_total"] == 1
    assert r2.json()["board"]["tasks"][0]["key"] == "OMS-10142"


def test_reqmetrics_records_requests(client):
    """T3469: метрики запросов агрегируются по маршрутам — счётчик растёт,
    ручка отдаёт топ с латентностями, ошибки 5xx считаются отдельно."""
    from server import reqmetrics
    reqmetrics._routes.clear()
    client.post("/api/tasks", json={"text": "задача для метрик"})
    r = client.get("/api/reqmetrics")
    assert r.status_code == 200
    data = r.json()
    assert "window_s" in data and "routes" in data
    routes = {x["route"]: x for x in data["routes"]}
    posted = routes.get("/api/tasks")
    assert posted and posted["count"] >= 1
    assert posted["errors"] == 0
    assert posted["max_ms"] >= posted["avg_ms"] >= 0
    # 404 попадает с нормализованным путём, не ломает агрегацию
    client.get("/api/tasks/2026-01-01-T0000/nonexistent")
    data2 = client.get("/api/reqmetrics").json()
    names = [x["route"] for x in data2["routes"]]
    assert all("<id>" not in n or "/<id>" in n for n in names)
    assert len(names) <= reqmetrics._MAX_ROUTES


def test_reqmetrics_counts_server_errors():
    """T3469: ответ 5xx увеличивает счётчик ошибок маршрута, не падая."""
    from server import reqmetrics
    reqmetrics._routes.clear()
    reqmetrics.record("/api/health", 500, 0.4)
    reqmetrics.record("/api/health", 200, 0.1)
    data = reqmetrics.snapshot()
    health = next(x for x in data["routes"] if x["route"] == "/api/health")
    assert health["count"] == 2 and health["errors"] == 1
    assert health["max_ms"] == 400.0 and health["p50_ms"] > 0


def test_reqmetrics_route_cap():
    """T3469: капа числа маршрутов — агрегация не растёт бесконечно."""
    from server import reqmetrics
    reqmetrics._routes.clear()
    for i in range(reqmetrics._MAX_ROUTES + 10):
        reqmetrics.record(f"/route-{i}", 200, 0.01)
    snap = reqmetrics.snapshot(limit=reqmetrics._MAX_ROUTES + 10)
    assert len(reqmetrics._routes) == reqmetrics._MAX_ROUTES
    assert len(snap["routes"]) == reqmetrics._MAX_ROUTES


def test_reqmetrics_long_poll_separate_section():
    """T3469, rework F001: long-poll маршрут (ручка очереди, ожидание клиента)
    не попадает в топ total_s — он там дезинформирует разбор CPU-виновника;
    отдаётся отдельной секцией long_poll."""
    from server import reqmetrics
    reqmetrics._routes.clear()
    reqmetrics.record("/api/tasks/next", 200, 48.0, long_poll=True)
    reqmetrics.record("/api/health", 200, 0.02)
    snap = reqmetrics.snapshot()
    top_names = [x["route"] for x in snap["routes"]]
    assert "/api/tasks/next" not in top_names
    assert "/api/health" in top_names
    lp = {x["route"]: x for x in snap["long_poll"]}
    assert "/api/tasks/next" in lp
    assert lp["/api/tasks/next"]["count"] == 1
    assert lp["/api/tasks/next"]["total_s"] == 48.0


def test_reqmetrics_long_poll_flag_via_middleware(client):
    """T3469, rework F001: middleware помечает /api/tasks/next?wait_s>0 как
    long-poll, обычный вызов без wait_s остаётся в обычном топе."""
    from server import reqmetrics
    reqmetrics._routes.clear()
    r = client.get("/api/tasks/next?agent=probe-lp&wait_s=0")
    assert r.status_code in (200, 404)
    r = client.get("/api/tasks/next?agent=probe-lp")
    assert r.status_code in (200, 404)
    data = client.get("/api/reqmetrics").json()
    top = {x["route"]: x for x in data["routes"]}
    assert "/api/tasks/next" in top
    # wait_s=0 и отсутствие wait_s — не long-poll: в секции long_poll пусто
    assert not data.get("long_poll")


def test_result_author_survives_release_and_review():
    from server import main
    card = {"id": "T1", "assignee": "", "runner": "any", "status": "done",
            "history": [{"actor": "codex", "to": "done"},
                        {"actor": "claude#2", "to": "done"},
                        {"actor": "system", "to": "review"},
                        {"actor": "system", "to": "done"}]}
    for render in (main._list_brief, main._brief_card):
        brief = render(card)
        assert brief["result_agent"] == "claude#2"
        assert "history" not in brief and not brief["assignee"]
        assert "result_agent" not in render(dict(card, status="open"))
        assert "result_agent" not in render(dict(card, history=[None, {"to": "done", "actor": "owner"}]))
    assert len(card["history"]) == 4 and "result_agent" not in card


def test_patch_blocked_parent_child_reaggregates(client):
    """Если все дети родителя в blocked-блокировщике завершены или сняты,
    PATCH по любому ребёнку пересобирает родителя сразу, без запуска агента.
    У открытого родителя агрегации нет — его выдаёт очередь."""
    parent = client.post("/api/tasks", json={"text": "большая работа"}).json()
    c1 = client.post("/api/tasks", json={"text": "часть 1"}).json()
    c2 = client.post("/api/tasks", json={"text": "часть 2"}).json()
    client.patch(f"/api/tasks/{c1['id']}", json={"parent": parent["id"]})
    client.patch(f"/api/tasks/{c2['id']}", json={"parent": parent["id"]})

    # владелец ставит родителя в blocked: открытые дети снимаются каскадом
    client.patch(f"/api/tasks/{parent['id']}", json={"status": "blocked"})
    assert client.get(f"/api/tasks/{c1['id']}").json()["status"] == "dropped"

    # touch по ребёнку — родитель пересобирается (dropped не блокер)
    client.patch(f"/api/tasks/{c1['id']}", json={"status": "dropped"})
    p = client.get(f"/api/tasks/{parent['id']}").json()
    assert p["status"] == "done"
