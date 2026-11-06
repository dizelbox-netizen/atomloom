"""Тесты Фазы 6 (T384): Quality Engine.

Проверяются: добавление проверок (script/human/agent) с валидацией, статусы
(pending по умолчанию; passed/failed/needs_rework/blocked/inconclusive),
evidence (kind/ref с валидацией), исполнение script-проверок тиком,
human-проверка переводит завершённый этап в ожидание владельца,
rework-циклы (failed -> этап в open, счётчик, предел max_rework -> blocked),
workflow.json с quality[] (валидация + перенос в этапы), флаг движка.
"""
import json

import pytest

from server import config, quality, store, workflow


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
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


def _stage_with_check(tmp_path, monkeypatch, scripts=None, qspec=None,
                      skill="процесс"):
    """Родитель + этап с проверкой script (по умолчанию). Возвращает
    (parent, stage_id)."""
    scripts = scripts if scripts is not None else {"ok.sh": "echo ok"}
    qspec = qspec if qspec is not None else [
        {"type": "script", "title": "тесты", "script": "ok.sh"}]
    wf = dict(nodes=[dict(name="этап", text="Работа", quality=qspec)])
    _mk_skill(tmp_path, skill, wf=wf, scripts=scripts)
    parent = store.create_task(text="Родитель")
    ids = workflow.launch_stages(parent["id"], wf,
                                 scripts_dir=config.SKILLS / skill / "scripts")
    store.update_task(parent["id"], skill=skill)  # _script_path ищет скрипты навыка родителя
    return parent, ids[0]


# --- добавление и валидация --------------------------------------------------

def test_add_check_validation(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    with pytest.raises(ValueError):
        quality.add_check(t["id"], dict(type="magic", title="x"))
    with pytest.raises(ValueError):
        quality.add_check(t["id"], dict(type="script", title="x"))  # нет script
    with pytest.raises(ValueError):
        quality.add_check(t["id"], dict(type="human", script="x.sh"))
    with pytest.raises(ValueError):
        quality.add_check(t["id"], dict(type="human"))  # нет title
    with pytest.raises(ValueError):
        quality.add_check(t["id"], dict(type="human", title="x", max_rework=0))
    assert quality.overview(t["id"])["checks"] == []


def test_add_check_ok(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    cs = quality.add_check(t["id"], dict(type="human", title="ревью"))
    assert len(cs) == 1
    assert cs[0]["id"] == "q-1"
    assert cs[0]["status"] == "pending"  # отсутствие проверки — не успех
    ov = quality.overview(t["id"])
    assert ov["blocking"] == ["q-1"]
    assert not ov["all_passed"]
    cs = quality.add_check(t["id"], dict(type="script", title="тесты",
                                         script="a.sh"))
    assert [c["id"] for c in cs] == ["q-1", "q-2"]


def test_quality_disabled_flag(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    monkeypatch.setattr(config, "QUALITY_ENABLED", False)
    with pytest.raises(PermissionError):
        quality.add_check(t["id"], dict(type="human", title="x"))
    assert quality.overview(t["id"])["checks"] == []  # чтение работает


# --- результат, evidence, human-цикл -----------------------------------------

def test_set_result_and_evidence(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Задача")
    quality.add_check(t["id"], dict(type="human", title="ревью"))
    with pytest.raises(ValueError):
        quality.set_result(t["id"], "q-1", "да")  # неизвестный статус
    with pytest.raises((ValueError, KeyError)):
        quality.set_result(t["id"], "q-9", "passed")
    with pytest.raises(ValueError):
        quality.set_result(t["id"], "q-1", "passed",
                           evidence=[{"kind": "нет", "ref": "x"}])
    with pytest.raises(ValueError):
        quality.set_result(t["id"], "q-1", "passed",
                           evidence=[{"kind": "log"}])  # нет ref
    quality.add_check(t["id"], dict(type="script", title="тесты",
                                    script="a.sh"))
    with pytest.raises(ValueError):
        quality.set_result(t["id"], "q-2", "passed")  # script — не вручную
    st = quality.set_result(t["id"], "q-1", "passed", result="ок",
                            evidence=[{"kind": "log",
                                       "ref": "state/runtime/x.log"},
                                      {"kind": "commit", "ref": "abc123"}])
    c = st["quality"][0]
    assert c["status"] == "passed" and c["checked_at"]
    assert len(c["evidence"]) == 2
    # q-2 (script) ещё pending — «не смешивать отсутствие проверки с успехом»
    ov = quality.overview(t["id"])
    assert not ov["all_passed"] and ov["blocking"] == ["q-2"]


def test_human_check_blocks_done_stage_then_passes(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    qspec = [{"type": "human", "title": "одобрение владельца"}]
    wf = dict(nodes=[dict(name="этап", text="Работа", quality=qspec),
                     dict(name="финиш", text="Финиш", deps=["этап"])])
    _mk_skill(tmp_path, "процесс", wf=wf)
    parent = store.create_task(text="Родитель")
    ids = workflow.launch_stages(parent["id"], wf)
    stage, finish = ids
    store.update_task(stage, status="done", result="готово")
    workflow.on_step_done(stage)
    st = store.read_task(stage)
    assert st["status"] == "blocked" and st["approval_required"]
    assert not workflow.is_runnable(st)  # очередь не выдаёт ожидающий этап
    quality.set_result(stage, "q-1", "passed", by="owner")
    st = store.read_task(stage)
    assert st["status"] == "done" and not st.get("approval_required")
    assert store.read_task(finish)["status"] == "open"


def test_human_reject_returns_to_rework(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    qspec = [{"type": "human", "title": "ревью"}]
    wf = dict(nodes=[dict(name="этап", text="Работа", quality=qspec)])
    _mk_skill(tmp_path, "процесс", wf=wf)
    parent = store.create_task(text="Родитель")
    ids = workflow.launch_stages(parent["id"], wf)
    stage = ids[0]
    store.update_task(stage, status="done", result="готово")
    workflow.on_step_done(stage)
    quality.set_result(stage, "q-1", "failed", result="не учтены края",
                       by="owner")
    st = store.read_task(stage)
    assert st["status"] == "open"
    assert st["rework_count"] == 1
    assert st["quality"][0]["status"] == "pending"  # сброс на повтор
    notes = st.get("notes") or []
    assert any("Доработка 1/3" in str(n) for n in notes)


# --- script-проверки ---------------------------------------------------------

def test_script_check_pass(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _, stage = _stage_with_check(
        tmp_path, monkeypatch, scripts={"check.sh": "echo проверки ок"},
        qspec=[{"type": "script", "title": "тесты", "script": "check.sh"}])
    store.update_task(stage, status="done", result="готово")
    workflow.maintenance_tick(sync=True)
    st = store.read_task(stage)
    assert st["quality"][0]["status"] == "passed"
    assert "проверки ок" in st["quality"][0]["result"]
    workflow.maintenance_tick(sync=True)  # повторный тик не перезапускает
    assert store.read_task(stage)["quality"][0]["status"] == "passed"


def test_script_check_fail_triggers_rework(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _, stage = _stage_with_check(
        tmp_path, monkeypatch,
        scripts={"check.sh": "echo нет тестов >&2; exit 1"},
        qspec=[{"type": "script", "title": "тесты", "script": "check.sh"}])
    store.update_task(stage, status="done", result="готово")
    workflow.maintenance_tick(sync=True)
    st = store.read_task(stage)
    assert st["status"] == "open"          # возвращён на доработку
    assert st["rework_count"] == 1
    assert st["quality"][0]["status"] == "pending"
    assert "exit 1" in st["quality"][0].get("result", "")


def test_script_check_missing_script_blocks(tmp_path, monkeypatch):
    """Скрипт, удалённый после запуска workflow (валидация графа его бы
    отловила), даёт blocked, а не тихий успех."""
    _prep(tmp_path, monkeypatch)
    _, stage = _stage_with_check(tmp_path, monkeypatch)
    quality.add_check(stage, dict(type="script", title="потерян",
                                  script="нет.sh"))
    store.update_task(stage, status="done")
    workflow.maintenance_tick(sync=True)
    cs = store.read_task(stage)["quality"]
    lost = next(c for c in cs if c["title"] == "потерян")
    assert lost["status"] == "blocked"
    assert "не найден" in lost["result"]


# --- предел доработок --------------------------------------------------------

def test_rework_limit_blocks_stage(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[dict(name="этап", text="Работа",
                          quality=[{"type": "human", "title": "ревью"}],
                          max_rework=2)])
    _mk_skill(tmp_path, "процесс", wf=wf)
    parent = store.create_task(text="Родитель")
    ids = workflow.launch_stages(parent["id"], wf)
    stage = ids[0]
    store.update_task(stage, status="done")
    workflow.on_step_done(stage)
    quality.set_result(stage, "q-1", "failed", result="раз", by="owner")
    assert store.read_task(stage)["status"] == "open"    # 1/2
    store.update_task(stage, status="done")
    workflow.on_step_done(stage)
    quality.set_result(stage, "q-1", "failed", result="два", by="owner")
    st = store.read_task(stage)
    assert st["status"] == "blocked"                     # предел 2/2
    assert st["rework_count"] == 2
    assert "предел доработок (2)" in (st.get("result") or "")
    assert st["quality"][0]["status"] == "failed"
    notes = st.get("notes") or []
    assert any("1/2" in str(n) for n in notes)
    assert any("2/2" in str(n) for n in notes)


def test_rework_limit_default_three(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Обычная задача")
    quality.add_check(t["id"], dict(type="human", title="ревью"))
    for i in range(3):
        if store.read_task(t["id"])["status"] != "open":
            store.update_task(t["id"], status="open")
        quality.set_result(t["id"], "q-1", "failed", result=str(i))
    st = store.read_task(t["id"])
    assert st["status"] == "blocked"
    assert st["rework_count"] == 3


# --- workflow.json: quality[] в узлах ----------------------------------------

def test_workflow_quality_validation(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    errs = workflow.validate_workflow(dict(nodes=[
        dict(name="a", quality=[{"type": "magic", "title": "x"}])]))
    assert any("quality[1]" in e for e in errs)
    errs = workflow.validate_workflow(dict(nodes=[
        dict(name="a", quality=[{"type": "script", "title": "x"}])]))
    assert any("скрипта" in e for e in errs)
    errs = workflow.validate_workflow(dict(nodes=[
        dict(name="a", quality=[{"type": "script", "title": "x",
                                 "script": "ok.sh"}]),
        dict(name="b", max_rework=0)]))
    assert any("max_rework" in e for e in errs)


def test_workflow_quality_launch_transfers(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    (tmp_path / "ok.sh").write_text("echo ok", encoding="utf-8")
    wf = dict(nodes=[
        dict(name="работа", text="Работа",
             quality=[{"type": "human", "title": "ревью"},
                      {"type": "script", "title": "тесты",
                       "script": "ok.sh"}],
             max_rework=2)])
    assert workflow.validate_workflow(wf, scripts_dir=tmp_path) == []
    parent = store.create_task(text="Родитель")
    ids = workflow.launch_stages(parent["id"], wf, scripts_dir=tmp_path)
    st = store.read_task(ids[0])
    assert {c["type"] for c in st["quality"]} == {"human", "script"}
    assert [c["id"] for c in st["quality"]] == ["q-1", "q-2"]
    assert st["max_rework"] == 2


def test_stage_done_with_script_check_waits_for_tick(tmp_path, monkeypatch):
    """Этап с script-проверкой: после done остаётся done, но проверка
    pending видна как блокирующая; тик её исполняет."""
    _prep(tmp_path, monkeypatch)
    _, stage = _stage_with_check(tmp_path, monkeypatch)
    store.update_task(stage, status="done", result="готово")
    workflow.on_step_done(stage)
    assert store.read_task(stage)["status"] == "done"
    assert quality.overview(stage)["blocking"] == ["q-1"]
    workflow.maintenance_tick(sync=True)
    assert quality.overview(stage)["all_passed"]


def test_script_check_cwd_is_project_root(tmp_path, monkeypatch):
    """Находка №1 аудита T392: script-проверки исполняются с cwd корня
    проекта (scripts/ -> <навык> -> skills/ -> state/ -> <корень>), а не
    state/ — иначе скрипты с относительными путями дают ложные провалы."""
    _prep(tmp_path, monkeypatch)
    root = config.SKILLS.parent.parent
    body = '[ "$(pwd)" = "%s" ] || exit 1\necho "cwd ok"' % root
    _, stage = _stage_with_check(
        tmp_path, monkeypatch, scripts={"check.sh": body},
        qspec=[{"type": "script", "title": "тесты", "script": "check.sh"}])
    store.update_task(stage, status="done", result="готово")
    workflow.maintenance_tick(sync=True)
    st = store.read_task(stage)
    assert st["quality"][0]["status"] == "passed", st["quality"][0].get("result")
