import asyncio
import threading
import time

import pytest
from fastapi.testclient import TestClient

from server import agent, config, main, plan, store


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
    assert task["priority"] > 0
    # T049: список сортируется по updated desc (точность — секунды), поэтому
    # между созданиями пауза >1 с, иначе порядок недетерминирован (флаки
    # полного прогона 04.11). Приоритетная сортировка осталась в next.
    time.sleep(1.1)
    client.post("/api/tasks", json={"text": "обычное"})
    lst = client.get("/api/tasks").json()
    ids = [t["text"] for t in lst]
    assert ids[0] == "обычное"
    prios = dict((t["text"], t["priority"]) for t in lst)
    assert prios["высокий приоритет"] > prios["обычное"]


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


def test_duplicate_returns_reference(client):
    a = client.post("/api/tasks", json={"text": "одна и та же формулировка"}).json()
    b = client.post("/api/tasks", json={"text": "  одна и та же   формулировка  "}).json()
    assert b.get("duplicate_of") == a["id"]


def test_patch_recomputes_priority(client):
    t = client.post("/api/tasks", json={"text": "задача", "importance": "low"}).json()
    low = t["priority"]
    t2 = client.patch(f"/api/tasks/{t['id']}", json={"importance": "high"}).json()
    assert t2["priority"] > low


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
    """Явный decompose=true — большая задача разбивается на подзадачи."""
    monkeypatch.setattr(config, "_ROLE_PROVIDERS", {"exec": [], "adviser": []})
    _noop_runner(monkeypatch)
    big = "\n\n".join(f"Раздел {i}: " + "текст " * 40 for i in range(20))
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
            assert "priority" in ev["task"]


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
    client.post(f"/api/tasks/{tid}/claim", json={"agent": "opencode",
                                                 "lease_s": 600})
    hb = client.post(f"/api/tasks/{tid}/heartbeat",
                     json={"agent": "opencode", "lease_s": 900})
    assert hb.status_code == 200
    # чужой heartbeat — 409
    assert client.post(f"/api/tasks/{tid}/heartbeat",
                       json={"agent": "codex"}).status_code == 409
    # release чужой — 409
    assert client.post(f"/api/tasks/{tid}/release",
                       json={"agent": "codex", "status": "done"}).status_code == 409
    # свой release со статусом done
    rel = client.post(f"/api/tasks/{tid}/release",
                      json={"agent": "opencode", "status": "done",
                            "result": "готово"})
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
    client.get("/api/tasks/next", params={"agent": "opencode", "caps": "bash"})
    r = client.post(f"/api/tasks/{tid}/release",
                    json={"agent": "opencode", "status": "open"})
    assert r.status_code == 200
    t = client.get(f"/api/tasks/{tid}").json()
    assert t["status"] == "open"
    # снова можно взять
    r2 = client.get("/api/tasks/next", params={"agent": "codex", "caps": "bash"})
    assert r2.status_code == 200 and r2.json()["id"] == tid


def test_release_done_clears_intermediate_log(client):
    """Уточнение владельца 30.10 (T331): после release done промежуточные
    шаги/мысли исчезают из чата (живой лог пуст), но сохраняются в архиве
    state/runtime/archive/<id>.log и «## Журнале» задачи."""
    tid = client.post("/api/tasks", json={"text": "шаги в чате"}).json()["id"]
    client.post(f"/api/tasks/{tid}/claim", json={"agent": "opencode"})
    store.append_log(tid, "💭 промежуточная мысль")
    store.append_log(tid, "🔧 bash: ls")
    r = client.post(f"/api/tasks/{tid}/release",
                    json={"agent": "opencode", "status": "done",
                          "result": "готово"})
    assert r.status_code == 200
    # живой лог пуст — из чата шаги исчезли
    assert client.get(f"/api/tasks/{tid}/log").json()["log"] == ""
    # сырое содержимое — в архиве
    arch = config.RUNTIME / "archive" / f"{tid}.log"
    assert arch.exists() and "💭 промежуточная мысль" in arch.read_text()
    # и в «## Журнале» файла задачи
    tf = store._task_path(tid).read_text()
    assert "## Журнал" in tf and "💭 промежуточная мысль" in tf


def test_release_blocked_keeps_log(client):
    """Blocked — задача не завершена: шаги остаются (контекст для владельца)."""
    tid = client.post("/api/tasks", json={"text": "затык"}).json()["id"]
    client.post(f"/api/tasks/{tid}/claim", json={"agent": "opencode"})
    store.append_log(tid, "💭 контекст для владельца")
    r = client.post(f"/api/tasks/{tid}/release",
                    json={"agent": "opencode", "status": "blocked",
                          "result": "нужен доступ"})
    assert r.status_code == 200
    assert "💭 контекст для владельца" in \
        client.get(f"/api/tasks/{tid}/log").json()["log"]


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

    monkeypatch.setattr(main.notify, "notify_all", fake_notify)
    monkeypatch.setattr(main, "_zombie_409", {})
    monkeypatch.setattr(main, "_zombie_notified", set())
    tid = client.post("/api/tasks", json={"text": "зомби"}).json()["id"]
    client.post(f"/api/tasks/{tid}/claim",
                json={"agent": "opencode", "lease_s": 600})
    client.post(f"/api/tasks/{tid}/release",
                json={"agent": "opencode", "status": "done", "result": "готово"})
    # финальный бит companion: первый 409 — тихо
    assert client.post(f"/api/tasks/{tid}/heartbeat",
                       json={"agent": "opencode"}).status_code == 409
    assert sent == []
    # зомби стучит повторно, игнорируя 409 — ровно одно письмо
    assert client.post(f"/api/tasks/{tid}/heartbeat",
                       json={"agent": "opencode"}).status_code == 409
    assert len(sent) == 1 and "Зомби-heartbeat" in sent[0]
    client.post(f"/api/tasks/{tid}/heartbeat", json={"agent": "opencode"})
    assert len(sent) == 1  # повторно на ту же пару не спамим
    # успешный heartbeat сбрасывает счётчик 409 (новый цикл lease)
    t2 = client.post("/api/tasks", json={"text": "зомби-2"}).json()["id"]
    client.post(f"/api/tasks/{t2}/claim",
                json={"agent": "opencode", "lease_s": 600})
    assert client.post(f"/api/tasks/{t2}/heartbeat",
                       json={"agent": "opencode"}).status_code == 200
    client.post(f"/api/tasks/{t2}/release",
                json={"agent": "opencode", "status": "done", "result": "r"})
    assert client.post(f"/api/tasks/{t2}/heartbeat",
                       json={"agent": "opencode"}).status_code == 409
    assert len(sent) == 1  # снова первый 409 — тихо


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
    client.post(f"/api/tasks/{t['id']}/claim", json={"agent": "test"})
    r = client.post(f"/api/tasks/{t['id']}/release",
                    json={"agent": "test", "status": "done",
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
    client.post(f"/api/tasks/{tid}/claim", json={"agent": "opencode"})
    r = client.post(f"/api/tasks/{tid}/release",
                    json={"agent": "opencode", "status": "dropped",
                          "result": "владелец отменил"})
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
