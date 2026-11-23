"""T516 (Этап 04): расширения workflow — устойчивые stage_id, бюджеты
автономности, Adaptive Planning (amend_stages), адресные перезапуски,
подпроцессы, порог подтверждения, изоляция рабочих пространств.
"""
import json

import pytest

from server import config, store, workspace, workflow


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.LEASES, config.STATE):
        d.mkdir(parents=True, exist_ok=True)
    (config.STATE / "runtime").mkdir(exist_ok=True)


def _mk(tmp_path, monkeypatch, specs, defn=None):
    _prep(tmp_path, monkeypatch)
    parent = store.create_task(text="Задача с графом этапов")
    if defn is not None:
        ids = workflow.launch_stages(parent["id"], defn)
    else:
        ids = workflow.create_stages(parent["id"], specs)
    return parent, ids


# --- stage_id: устойчивые идентификаторы узлов -------------------------------

def test_stage_id_stable_reference(tmp_path, monkeypatch):
    parent, ids = _mk(tmp_path, monkeypatch, [
        {"name": "анализ", "id": "analyze", "text": "Анализ"},
        {"name": "реализация", "id": "impl", "text": "Разработка",
         "deps": ["analyze"]},  # deps по id, не по имени
    ])
    ov = workflow.overview(parent["id"])
    assert ov[0]["stage_id"] == "analyze"
    # deps по id резолвится и блокирует этап
    assert ov[1]["ready"] is False
    store.update_task(ids[0], status="done")
    workflow.on_step_done(ids[0])
    ov = workflow.overview(parent["id"])
    assert ov[1]["ready"] is True


def test_stage_id_validation(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    parent = store.create_task(text="Родитель")
    with pytest.raises(ValueError):
        workflow.create_stages(parent["id"], [
            {"name": "a", "id": "x"}, {"name": "b", "id": "x"}])
    with pytest.raises(ValueError):
        workflow.create_stages(parent["id"], [{"name": "a", "id": "a"}])
    with pytest.raises(ValueError):
        workflow.create_stages(parent["id"], [{"name": "a", "id": "bad id!"}])
    errs = workflow.validate_workflow({"nodes": [
        {"name": "a", "id": "bad@id"}]})
    assert any("id" in e for e in errs)


def test_validate_workflow_deps_by_id(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    errs = workflow.validate_workflow({"nodes": [
        {"name": "анализ", "id": "analyze"},
        {"name": "реализация", "deps": ["analyze"]},
        {"name": "тест", "deps": ["impl"]},  # неизвестный id — ошибка
    ]})
    assert any("неизвестная зависимость" in e for e in errs)


# --- бюджеты автономности ------------------------------------------------------

def test_validate_budget():
    assert workflow.validate_budget({"max_stages": 5}) == []
    assert workflow.validate_budget({"max_parallel": 0})
    assert workflow.validate_budget("nope")
    assert "неизвестные ключи" in workflow.validate_budget({"foo": 1})[0]


def test_budget_stored_on_launch(tmp_path, monkeypatch):
    parent, ids = _mk(tmp_path, monkeypatch, None, defn={
        "nodes": [{"name": "a", "text": "А"}, {"name": "b", "text": "Б"}],
        "budget": {"max_parallel": 1, "confirm_after": 1},
    })
    p = store.read_task(parent["id"])
    assert p["workflow_budget"] == {"max_parallel": 1, "confirm_after": 1}


def test_budget_max_parallel_blocks_queue(tmp_path, monkeypatch):
    parent, ids = _mk(tmp_path, monkeypatch, None, defn={
        "nodes": [{"name": "a", "text": "А"}, {"name": "b", "text": "Б"}],
        "budget": {"max_parallel": 1},
    })
    store.update_task(ids[0], status="in_progress")
    b = store.read_task(ids[1])
    assert workflow.is_runnable(b) is False  # параллельность исчерпана
    store.update_task(ids[0], status="done")
    assert workflow.is_runnable(store.read_task(ids[1])) is True


def test_budget_max_retries_blocks_queue(tmp_path, monkeypatch):
    parent, ids = _mk(tmp_path, monkeypatch, None, defn={
        "nodes": [{"name": "a", "text": "А"}],
        "budget": {"max_retries": 2},
    })
    store.update_task(ids[0], retry_count=2)
    assert workflow.is_runnable(store.read_task(ids[0])) is False


def test_budget_timeout_blocks_queue(tmp_path, monkeypatch):
    parent, ids = _mk(tmp_path, monkeypatch, None, defn={
        "nodes": [{"name": "a", "text": "А"}],
        "budget": {"timeout_s": 1},
    })
    store.update_task(parent["id"], workflow_budget={"timeout_s": 1},
                      workflow_started="2020-01-01T00:00:00+00:00")
    assert workflow.is_runnable(store.read_task(ids[0])) is False


def test_confirm_gate_after_threshold(tmp_path, monkeypatch):
    """Порог подтверждения: после N готовых этапов открытые этапы ждут
    решения владельца; approve продолжает, reject ставит на паузу."""
    parent, ids = _mk(tmp_path, monkeypatch, None, defn={
        "nodes": [{"name": "a", "text": "А"}, {"name": "b", "text": "Б"}],
        "budget": {"confirm_after": 1},
    })
    store.update_task(ids[0], status="done")
    workflow.on_step_done(ids[0])
    b = store.read_task(ids[1])
    assert b["status"] == "blocked" and b["approval_required"]
    assert workflow.is_runnable(b) is False
    # approve -> этап снова открыт (процесс продолжён)
    workflow.decide_stage(parent["id"], "b", "approve")
    assert store.read_task(ids[1])["status"] == "open"
    assert workflow.is_runnable(store.read_task(ids[1])) is True


def test_confirm_gate_reject_pauses_process(tmp_path, monkeypatch):
    parent, ids = _mk(tmp_path, monkeypatch, None, defn={
        "nodes": [{"name": "a", "text": "А"}, {"name": "b", "text": "Б"}],
        "budget": {"confirm_after": 1},
    })
    store.update_task(ids[0], status="done")
    workflow.on_step_done(ids[0])
    workflow.decide_stage(parent["id"], "b", "reject", comment="стоп")
    assert (store.read_task(parent["id"]) or {}).get("paused") is True


# --- Adaptive Planning ---------------------------------------------------------

def test_amend_adds_stage_without_touching_done(tmp_path, monkeypatch):
    parent, ids = _mk(tmp_path, monkeypatch, [
        {"name": "анализ", "text": "Анализ"},
        {"name": "реализация", "text": "Разработка", "deps": ["анализ"]},
    ])
    store.update_task(ids[0], status="done", result="готово")
    res = workflow.amend_stages(parent["id"], additions=[
        {"name": "доп-проверка", "text": "Новая проверка",
         "deps": ["анализ"]}])
    assert res["added"] == ["доп-проверка"]
    ov = workflow.overview(parent["id"])
    assert [s["name"] for s in ov] == ["анализ", "реализация", "доп-проверка"]
    # завершённый этап не повреждён
    a = store.read_task(ids[0])
    assert a["status"] == "done" and a["result"] == "готово"
    # новый этап зависит от готового — сразу ready
    assert ov[2]["ready"] is True


def test_amend_updates_only_open_stages(tmp_path, monkeypatch):
    parent, ids = _mk(tmp_path, monkeypatch, [
        {"name": "a", "text": "А"}, {"name": "b", "text": "Б"}])
    store.update_task(ids[0], status="done")
    with pytest.raises(ValueError):
        workflow.amend_stages(parent["id"], updates=[
            {"name": "a", "text": "переписать завершённый"}])
    res = workflow.amend_stages(parent["id"], updates=[
        {"id": "b", "text": "Обновлённая постановка"}])
    assert res["updated"] == [ids[1]]
    assert "Обновлённая постановка" in store.read_task(ids[1])["text"]


def test_amend_rejects_cycle(tmp_path, monkeypatch):
    parent, ids = _mk(tmp_path, monkeypatch, [
        {"name": "a", "text": "А"}, {"name": "b", "text": "Б",
                                     "deps": ["a"]}])
    with pytest.raises(ValueError):
        workflow.amend_stages(parent["id"], updates=[
            {"name": "a", "deps": ["b"]}])


def test_amend_requires_workflow(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="без этапов")
    with pytest.raises(ValueError):
        workflow.amend_stages(t["id"], additions=[{"name": "x"}])


# --- адресные перезапуски / Resume после сбоя ----------------------------------

def test_rerun_stage_resets_downstream_only(tmp_path, monkeypatch):
    parent, ids = _mk(tmp_path, monkeypatch, [
        {"name": "a", "text": "А"},
        {"name": "b", "text": "Б", "deps": ["a"]},
        {"name": "c", "text": "В", "deps": ["b"]},
    ])
    store.update_task(ids[0], status="done", result="ок")
    store.update_task(ids[1], status="done", result="ок")
    store.update_task(ids[2], status="done", result="ок")
    res = workflow.rerun_stage(parent["id"], "b")
    b = store.read_task(ids[1])
    c = store.read_task(ids[2])
    a = store.read_task(ids[0])
    assert b["status"] == "open" and c["status"] == "open"
    assert a["status"] == "done" and a["result"] == "ок"  # независимый не тронут


def test_rerun_by_stage_id(tmp_path, monkeypatch):
    parent, ids = _mk(tmp_path, monkeypatch, [
        {"name": "a", "id": "stage-a", "text": "А"}])
    store.update_task(ids[0], status="done")
    res = workflow.rerun_stage(parent["id"], "stage-a")
    assert res["rerun"] == ids[0]
    assert store.read_task(ids[0])["status"] == "open"


def test_retry_failed_reopens_blocked_and_unpauses(tmp_path, monkeypatch):
    parent, ids = _mk(tmp_path, monkeypatch, [
        {"name": "a", "text": "А"}, {"name": "b", "text": "Б"}])
    store.update_task(ids[0], status="blocked", result="упало")
    store.update_task(parent["id"], paused=True)
    res = workflow.retry_failed(parent["id"])
    assert res["reopened"] == [ids[0]]
    assert store.read_task(ids[0])["status"] == "open"
    assert (store.read_task(parent["id"]) or {}).get("paused") is False


# --- подпроцессы ----------------------------------------------------------------

def test_subprocess_nested_graph(tmp_path, monkeypatch):
    """subprocess-узел с вложенным nodes: этап-обёртка становится
    workflow-родителем, вложенные этапы — его детьми той же модели задач."""
    parent, ids = _mk(tmp_path, monkeypatch, None, defn={"nodes": [
        {"name": "подготовка", "text": "Подготовка"},
        {"name": "подпроцесс", "type": "subprocess", "nodes": [
            {"name": "внутр-1", "text": "В1"},
            {"name": "внутр-2", "text": "В2", "deps": ["внутр-1"]},
        ]},
    ]})
    sub_id = ids[1]
    sub = store.read_task(sub_id)
    assert sub["stage_type"] == "subprocess"
    nested = sub.get("children") or []
    assert len(nested) == 2
    nested = [store.read_task(c) for c in nested]
    assert nested[0]["stage_name"] == "внутр-1"
    assert nested[1]["stage_deps"] == ["внутр-1"]
    # вложенный этап в очереди родителя-обёртки блокируется deps
    assert workflow.is_runnable(nested[1]) is False
    # завершение вложенного этапа собирает обёртку и продвигает внешний граф
    store.update_task(nested[0]["id"], status="done", result="в1 ок")
    workflow.on_step_done(nested[0]["id"])
    assert workflow.is_runnable(store.read_task(nested[1]["id"])) is True
    store.update_task(nested[1]["id"], status="done", result="в2 ок")
    workflow.on_step_done(nested[1]["id"])
    # обёртка собралась (агрегация) — и внешние этапы узнали о готовности
    # (зависимых внешних нет, но обёртка должна собрать статус через aggregate)
    sub = store.read_task(sub_id)
    assert sub["status"] in ("done", "blocked")


def test_validate_subprocess_requires_nodes():
    errs = workflow.validate_workflow({"nodes": [
        {"name": "s", "type": "subprocess"}]})
    assert any("subprocess требует" in e for e in errs)
    errs2 = workflow.validate_workflow({"nodes": [
        {"name": "s", "type": "subprocess", "nodes": [
            {"name": "x", "type": "wrong"}]}]})
    assert any("неизвестный тип" in e for e in errs2)


# --- изоляция рабочих пространств ------------------------------------------------

def test_workspace_registry_conflicts(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t1 = store.create_task(text="Правка service A", allow_duplicate=True)
    t2 = store.create_task(text="Правка service A тоже", allow_duplicate=True)
    r1 = workspace.register_paths(t1["id"], ["server/service/a.py"])
    assert r1["conflicts"] == {}
    r2 = workspace.register_paths(t2["id"], ["server/service/a.py",
                                             "server/service/b.py"])
    assert "server/service/a.py" in r2["conflicts"]
    assert r2["conflicts"]["server/service/a.py"] == [t1["id"]]
    # завершение задачи освобождает пути
    store.update_task(t1["id"], status="done")
    r3 = workspace.register_paths(t1["id"], ["server/service/a.py"])
    # t1 перерегистрируется после done — конфликтов нет, t2 держит пути
    assert r3["conflicts"] == {"server/service/a.py": [t2["id"]]}
    workspace.release_paths(t1["id"])
    workspace.release_paths(t2["id"])


def test_workspace_path_conflict_blocks_runnable(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    parent = store.create_task(text="граф")
    ids = workflow.create_stages(parent["id"], [
        {"name": "a", "text": "А"}, {"name": "b", "text": "Б"}])
    store.update_task(ids[0], status="in_progress")
    store.update_task(ids[0], workspace_paths=["server/x.py"])
    workspace.register_paths(ids[0], ["server/x.py"])
    store.update_task(ids[1], workspace_paths=["server/x.py"])
    assert workflow.is_runnable(store.read_task(ids[1])) is False
    store.update_task(ids[1], workspace_paths=["server/y.py"])
    assert workflow.is_runnable(store.read_task(ids[1])) is True
    workspace.release_paths(ids[0])


def test_prepare_worktree_creates_isolated_copy(tmp_path, monkeypatch):
    import subprocess as sp
    _prep(tmp_path, monkeypatch)
    repo = tmp_path / "repo"
    repo.mkdir()
    def git(*args):
        sp.run(["git", *args], cwd=repo, check=True, capture_output=True)
    git("init", "-q")
    git("config", "user.email", "t@t")
    git("config", "user.name", "t")
    (repo / "f.txt").write_text("v1")
    git("add", ".")
    git("commit", "-qm", "init")
    wt = workspace.prepare_worktree("task-1", repo=str(repo))
    assert wt is not None and (wt / "f.txt").exists()
    # изолированность: правка в worktree не видна в основном каталоге
    (wt / "f.txt").write_text("v2")
    assert (repo / "f.txt").read_text() == "v1"
    assert workspace.remove_worktree("task-1", repo=str(repo)) is True
    assert not wt.exists()


def test_prepare_worktree_non_git_returns_none(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    plain = tmp_path / "plain"
    plain.mkdir()
    assert workspace.prepare_worktree("task-x", repo=str(plain)) is None
