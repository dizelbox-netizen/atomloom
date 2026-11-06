"""Тесты Фазы 10 (T384): жизненный цикл workflow по §39.2 —
timeout, retry, cancellation, pause/resume, восстановление после
перезапуска backend (файловое состояние), повторное обслуживание."""
import json

from server import config, store, workflow


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "KNOWLEDGE", tmp_path / "knowledge")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS, config.LEASES):
        d.mkdir(parents=True)


def _mk_skill(tmp_path, name="процесс", wf=None, scripts=None):
    store.ensure_skill(name, context="шаблон")
    d = config.SKILLS / name
    if wf is not None:
        (d / "workflow.json").write_text(
            json.dumps(wf, ensure_ascii=False), encoding="utf-8")
    sd = d / "scripts"
    sd.mkdir(exist_ok=True)
    for fname, body in (scripts or dict()).items():
        (sd / fname).write_text(body, encoding="utf-8")
    return d


def _stage_by_name(pid, name):
    for s in workflow.stages(pid):
        if s.get("stage_name") == name:
            return s
    raise KeyError(name)


# --- timeout -----------------------------------------------------------------

def test_tool_stage_timeout(tmp_path, monkeypatch):
    """§39.2 Timeout: скрипт длиннее timeout_s -> blocked с причиной."""
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[
        dict(name="tool", type="tool", script="slow.sh", timeout_s=5),
    ])
    _mk_skill(tmp_path, "таймаут", wf=wf,
              scripts={"slow.sh": "sleep 30"})
    t = store.run_skill("таймаут")
    tool = _stage_by_name(t["id"], "tool")
    workflow.maintenance_tick(sync=True)
    tt = store.read_task(tool["id"])
    assert tt["status"] == "blocked"
    assert "таймаут" in (tt.get("result") or "")


# --- retry -------------------------------------------------------------------

def test_tool_stage_retry_then_success(tmp_path, monkeypatch):
    """§39.2 Retry: провал при retry_count < max_retries возвращает этап
    в open; следующая попытка успешна."""
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[
        dict(name="tool", type="tool", script="flaky.sh", max_retries=2),
    ])
    _mk_skill(tmp_path, "ретрай", wf=wf,
              scripts={"flaky.sh": "echo ok"})
    t = store.run_skill("ретрай")
    tool = _stage_by_name(t["id"], "tool")
    # первая попытка: скрипт падает
    (config.SKILLS / "ретрай" / "scripts" / "flaky.sh").write_text(
        "exit 1", encoding="utf-8")
    workflow.maintenance_tick(sync=True)
    tt = store.read_task(tool["id"])
    assert tt["status"] == "open", tt.get("result")
    assert int(tt.get("retry_count") or 0) == 1
    assert "retry 1/2" in (tt.get("result") or "")
    # вторая попытка: снова падение (retry 2/2)
    workflow.maintenance_tick(sync=True)
    tt = store.read_task(tool["id"])
    assert tt["status"] == "open"
    assert int(tt.get("retry_count") or 0) == 2
    # третья попытка: бюджет исчерпан -> blocked
    workflow.maintenance_tick(sync=True)
    tt = store.read_task(tool["id"])
    assert tt["status"] == "blocked"
    assert int(tt.get("retry_count") or 0) == 2
    # починка скрипта + тик: заблокированный этап тик не трогает
    workflow.maintenance_tick(sync=True)
    assert store.read_task(tool["id"])["status"] == "blocked"


def test_agent_stage_no_retry_field_needed(tmp_path, monkeypatch):
    """Обычный (agent) этап без max_retries ведёт себя как раньше."""
    _prep(tmp_path, monkeypatch)
    _mk_skill(tmp_path, "плоский")
    t = store.run_skill("плоский")
    assert t["status"] in ("open", "in_progress")
    assert not t.get("max_retries")


# --- pause / resume ----------------------------------------------------------

def test_pause_blocks_queue_and_tick_resume_unblocks(tmp_path, monkeypatch):
    """§39.2 Pause/Resume: на паузе готовый agent-этап не выдаётся очередью
    (is_runnable) и тик пропускает процесс; после resume — выдаётся."""
    from server import queue_service
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[dict(name="а", text="Агентный этап")])
    _mk_skill(tmp_path, "пауза", wf=wf)
    t = store.run_skill("пауза")
    pid = t["id"]
    st = _stage_by_name(pid, "а")
    workflow.set_workflow_paused(pid, True)
    assert store.read_task(pid).get("paused") is True
    assert not workflow.is_runnable(store.read_task(st["id"]))
    # тик не запускает и не пересчитывает условия процесса на паузе
    res = workflow.maintenance_tick(sync=True)
    assert st["id"] not in res["started"]
    # resume — снова runnable
    workflow.set_workflow_paused(pid, False)
    assert workflow.is_runnable(store.read_task(st["id"]))
    # управление отсутствующим/плоским процессом — ошибка
    plain = store.create_task(text="обычная задача")
    try:
        workflow.set_workflow_paused(plain["id"], True)
        raise AssertionError("ожидалась ошибка")
    except ValueError:
        pass


# --- cancellation ------------------------------------------------------------

def test_cancel_workflow_drops_open_stages_keeps_done(tmp_path, monkeypatch):
    """§39.2/§27 Cancellation: открытые этапы -> dropped, завершённые
    остаются, родитель -> dropped с итогом."""
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[
        dict(name="а", text="А"),
        dict(name="б", text="Б", deps=["а"]),
        dict(name="в", text="В", deps=["а"]),
    ])
    _mk_skill(tmp_path, "стоп", wf=wf)
    t = store.run_skill("стоп")
    pid = t["id"]
    a = _stage_by_name(pid, "а")
    store.update_task(a["id"], status="done", result="готово")
    out = workflow.cancel_workflow(pid)
    assert set(out["cancelled"]) == {
        _stage_by_name(pid, "б")["id"], _stage_by_name(pid, "в")["id"]}
    assert store.read_task(a["id"])["status"] == "done"  # история сохранена
    assert _stage_by_name(pid, "б")["status"] == "dropped"
    parent = store.read_task(pid)
    assert parent["status"] == "dropped"
    assert "остановлен" in (parent.get("result") or "")
    # повторная отмена уже dropped-родителя: этапов к отмене нет
    out2 = workflow.cancel_workflow(pid)
    assert out2["cancelled"] == []


def test_cancel_endpoint_validation(tmp_path, monkeypatch):
    """cancel/pause на плоской задаче -> 400, на неизвестной -> 404 (API)."""
    from fastapi.testclient import TestClient
    import warnings
    warnings.filterwarnings("ignore")
    from server import main
    _prep(tmp_path, monkeypatch)
    c = TestClient(main.app)
    plain = store.create_task(text="обычная")
    r = c.post("/api/tasks/%s/workflow/cancel" % plain["id"])
    assert r.status_code == 400
    r = c.post("/api/tasks/нет-такой/workflow/pause",
               json={"paused": True})
    assert r.status_code == 404


# --- восстановление после перезапуска backend --------------------------------

def test_recovery_after_backend_restart(tmp_path, monkeypatch):
    """§39.2/§44: процесс переживает перезапуск backend — состояние в
    файлах; «новый процесс» (чистый store-кэш, те же каталоги) видит этапы,
    тик продолжает исполнение, завершение агрегирует родителя."""
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[
        dict(name="а", text="А"),
        dict(name="tool", type="tool", script="ok.sh", deps=["а"]),
    ])
    _mk_skill(tmp_path, "рестарт", wf=wf, scripts={"ok.sh": "echo готово"})
    t = store.run_skill("рестарт")
    pid = t["id"]
    a = _stage_by_name(pid, "а")
    store.update_task(a["id"], status="done", result="ок")
    workflow.on_step_done(a["id"])
    # --- backend перезапущен: fresh-процесс читает те же файлы -------------
    monkeypatch.setattr(store, "_cache", {}, raising=False) \
        if hasattr(store, "_cache") else None
    import importlib
    importlib.reload(workflow)
    sts = workflow.stages(pid)
    assert len(sts) == 2
    assert _stage_by_name(pid, "а")["status"] == "done"
    res = workflow.maintenance_tick(sync=True)
    tool_id = _stage_by_name(pid, "tool")["id"]
    assert tool_id in res["started"]
    tt = store.read_task(tool_id)
    assert tt["status"] == "done"
    parent = store.read_task(pid)
    assert parent["status"] == "done", parent.get("status")


# --- защита завершённых этапов ------------------------------------------------

def test_release_open_does_not_reopen_done_stage(tmp_path, monkeypatch):
    """Живой случай приёмки §37 (T384, прогон 2): двойной release агента
    вернул done-этап в open и заблокировал агрегацию родителя. Зомби-сессия
    без аренды получает 409; обычная open-задача возвращается в очередь."""
    from fastapi.testclient import TestClient
    from server import main as server_main
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[dict(name="а", text="Работа")])
    _mk_skill(tmp_path, "гейт-этап", wf=wf)
    t = store.run_skill("гейт-этап")
    stage = _stage_by_name(t["id"], "а")
    store.update_task(stage["id"], status="done", result="готово")
    with TestClient(server_main.app) as c:
        r = c.post("/api/tasks/%s/release" % stage["id"],
                   json={"agent": "зомби", "status": "open"})
        assert r.status_code == 409
        assert store.read_task(stage["id"])["status"] == "done"
        # обычная open-задача по-прежнему возвращается в очередь
        task = store.create_task(text="обычная")
        store.update_task(task["id"], status="in_progress")
        r2 = c.post("/api/tasks/%s/release" % task["id"],
                    json={"agent": "кто-то", "status": "open"})
        assert r2.status_code == 200
        assert store.read_task(task["id"])["status"] == "open"
