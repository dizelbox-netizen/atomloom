"""Тесты Фазы 3 (T384): Workflow Engine — workflow.json в навыке, типы
узлов (agent/tool/approval/gate), валидация графа, исполнение tool/gate
этапов скриптом (fastpath), approval-цикл, условные этапы run_if,
feature-флаг WORKFLOW_ENABLED."""
import json

import pytest

from server import config, queue_service, store, workflow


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


# --- валидация графа ---------------------------------------------------------

def test_validate_workflow_errors(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    assert workflow.validate_workflow(dict(nodes=[]))
    errs = workflow.validate_workflow(dict(nodes=[
        dict(name="a", deps=["b"]), dict(name="b", deps=["a"])]))
    assert any("цикл" in e for e in errs)
    errs = workflow.validate_workflow(dict(nodes=[
        dict(name="a"), dict(name="b", deps=["нет"])]))
    assert any("неизвестная зависимость" in e for e in errs)
    errs = workflow.validate_workflow(dict(nodes=[dict(name="a", deps=["a"])]))
    assert any("себя" in e for e in errs)
    errs = workflow.validate_workflow(dict(nodes=[dict(name="a", type="magic")]))
    assert any("неизвестный тип" in e for e in errs)
    errs = workflow.validate_workflow(dict(nodes=[dict(name="a", type="tool")]))
    assert any("требует script" in e for e in errs)
    errs = workflow.validate_workflow(dict(nodes=[
        dict(name="a", type="tool", script="../etc/passwd")]))
    assert any("относительный путь" in e for e in errs)
    errs = workflow.validate_workflow(dict(nodes=[
        dict(name="a", type="gate", script="check.sh")]),
        scripts_dir=tmp_path)  # скрипта нет
    assert any("не найден" in e for e in errs)
    errs = workflow.validate_workflow(dict(nodes=[
        dict(name="a"), dict(name="b", run_if=dict(op="magic", stage="a"))]))
    assert any("run_if.op" in e for e in errs)
    errs = workflow.validate_workflow(dict(nodes=[
        dict(name="a"), dict(name="a")]))
    assert any("дубли" in e for e in errs)
    # max_retries: отрицательное/нечисловое — ошибка, корректное проходит
    errs = workflow.validate_workflow(dict(nodes=[
        dict(name="a", max_retries=-1)]))
    assert any("max_retries" in e for e in errs)
    errs = workflow.validate_workflow(dict(nodes=[
        dict(name="a", max_retries="много")]))
    assert any("max_retries" in e for e in errs)
    assert not workflow.validate_workflow(dict(nodes=[
        dict(name="a", max_retries=3)]))


def test_validate_workflow_ok_and_launch(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    (tmp_path / "ok.sh").write_text("echo ok", encoding="utf-8")
    wf = dict(nodes=[
        dict(name="анализ", text="Анализ"),
        dict(name="тесты", type="tool", script="ok.sh", deps=["анализ"]),
        dict(name="сборка", deps=["тесты"]),
    ])
    assert workflow.validate_workflow(wf, scripts_dir=tmp_path) == []
    parent = store.create_task(text="Родитель workflow")
    ids = workflow.launch_stages(parent["id"], wf, scripts_dir=tmp_path)
    assert len(ids) == 3
    t_tool = store.read_task(ids[1])
    assert t_tool["stage_type"] == "tool"
    assert t_tool["stage_script"] == "ok.sh"
    assert store.read_task(ids[2])["stage_deps"] == ["тесты"]
    parent2 = store.create_task(text="Родитель 2")
    with pytest.raises(ValueError):
        workflow.launch_stages(parent2["id"], dict(nodes=[]))


def test_launch_stages_rejects_cycle(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[dict(name="a", deps=["b"]), dict(name="b", deps=["a"])])
    parent = store.create_task(text="Родитель-цикл")
    with pytest.raises(ValueError):
        workflow.launch_stages(parent["id"], wf)


# --- rework-циклы (T415): возврат цели на доработку --------------------------

def test_validate_rework_errors(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    # rework без rework_if
    errs = workflow.validate_workflow(dict(nodes=[
        dict(name="разработка"), dict(name="тесты", deps=["разработка"],
                                      rework=["разработка"])]))
    assert any("rework_if" in e for e in errs)
    # неизвестная цель
    errs = workflow.validate_workflow(dict(nodes=[
        dict(name="разработка"),
        dict(name="тесты", deps=["разработка"], rework=["нет"],
             rework_if=dict(op="result_contains", value="УПАЛО"))]))
    assert any("неизвестный этап" in e for e in errs)
    # самовозврат
    errs = workflow.validate_workflow(dict(nodes=[
        dict(name="тесты", rework=["тесты"],
             rework_if=dict(op="failed"))]))
    assert any("сам себя" in e for e in errs)
    # плохой op
    errs = workflow.validate_workflow(dict(nodes=[
        dict(name="разработка"),
        dict(name="тесты", deps=["разработка"], rework=["разработка"],
             rework_if=dict(op="magic"))]))
    assert any("rework_if.op" in e for e in errs)
    # result_contains без value
    errs = workflow.validate_workflow(dict(nodes=[
        dict(name="разработка"),
        dict(name="тесты", deps=["разработка"], rework=["разработка"],
             rework_if=dict(op="result_contains"))]))
    assert any("value обязателен" in e for e in errs)
    # корректный rework (в т.ч. ромб с обратным ребром) — валиден
    wf = dict(nodes=[
        dict(name="разработка", max_rework=3),
        dict(name="тесты", deps=["разработка"], rework=["разработка"],
             rework_if=dict(op="result_contains", value="УПАЛО")),
    ])
    assert workflow.validate_workflow(wf) == []


def test_rework_reopens_target_and_resets_downstream(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[
        dict(name="разработка", text="Пишу код", max_rework=3),
        dict(name="тесты", text="Гоняю тесты", deps=["разработка"],
             rework=["разработка"],
             rework_if=dict(op="result_contains", value="УПАЛО")),
        dict(name="ревью", text="Смотрю код", deps=["тесты"],
             run_if=dict(stage="тесты", op="result_contains",
                         value="ПРОШЛО")),
    ])
    parent = store.create_task(text="Родитель rework")
    ids = workflow.launch_stages(parent["id"], wf)
    dev, tst, rev = ids
    # разработка завершена, тесты провалились
    store.update_task(dev, status="done", result="код написан")
    res = workflow.on_step_done(dev)
    store.update_task(tst, status="done", result="УПАЛО: 2 теста красные")
    workflow.on_step_done(tst)
    # цель переоткрыта с обратной связью и счётчиком
    d = store.read_task(dev)
    assert d["status"] == "open" and d.get("rework_count") == 1
    assert any("УПАЛО" in str(n) for n in (d.get("notes") or []))
    # downstream сброшен: тесты снова open без результата, ревью не скипнуто
    t = store.read_task(tst)
    assert t["status"] == "open" and not t.get("result")
    r = store.read_task(rev)
    assert r["status"] == "open" and not r.get("stage_skipped")
    # повторный проход: тесты снова провалились
    store.update_task(tst, status="done", result="УПАЛО: ещё 1 тест")
    workflow.on_step_done(tst)
    assert store.read_task(dev)["rework_count"] == 2
    # разработка дорабатывает и завершается снова, затем тесты проходят
    store.update_task(dev, status="done", result="код v3")
    workflow.on_step_done(dev)
    store.update_task(tst, status="done", result="ПРОШЛО: все зелёные")
    workflow.on_step_done(tst)
    d = store.read_task(dev)
    assert d["status"] == "done" and d.get("rework_count") == 2
    workflow.apply_conditions(parent["id"])
    r = store.read_task(rev)
    assert r["status"] == "open" and not r.get("stage_skipped")


def test_rework_limit_blocks_target(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[
        dict(name="разработка", text="Пишу код", max_rework=2),
        dict(name="тесты", text="Гоняю тесты", deps=["разработка"],
             rework=["разработка"],
             rework_if=dict(op="result_contains", value="УПАЛО")),
    ])
    parent = store.create_task(text="Родитель лимит")
    ids = workflow.launch_stages(parent["id"], wf)
    dev, tst = ids
    for i in range(1, 4):
        if i > 1:
            store.update_task(dev, status="done", result="код v%d" % i)
            workflow.on_step_done(dev)
        store.update_task(tst, status="done", result="УПАЛО (попытка %d)" % i)
        workflow.on_step_done(tst)
    # попытки 1 и 2 переоткрывают, третья упирается в предел (max_rework=2)
    assert store.read_task(dev)["rework_count"] == 2
    d = store.read_task(dev)
    assert d["status"] == "blocked"
    assert "предел доработок" in (d.get("result") or "")


# --- run_skill: workflow.json -> родитель + этапы ----------------------------

def test_run_skill_launches_workflow(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[
        dict(name="шаг-1", text="Первый"),
        dict(name="шаг-2", text="Второй", deps=["шаг-1"]),
    ])
    _mk_skill(tmp_path, "процесс", wf=wf)
    t = store.run_skill("процесс")
    assert t is not None
    t = store.read_task(t["id"])
    assert t["children"] and len(t["children"]) == 2
    ov = workflow.overview(t["id"])
    assert [s["name"] for s in ov] == ["шаг-1", "шаг-2"]


def test_run_skill_invalid_workflow_falls_back(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[dict(name="a", deps=["a"])])  # самодеп — невалидно
    _mk_skill(tmp_path, "битый", wf=wf)
    t = store.run_skill("битый")
    assert t is not None
    t = store.read_task(t["id"])
    assert not t.get("children")            # одиночная задача
    assert "невалиден" in (t.get("text") or "")  # причина видна владельцу


def test_run_skill_workflow_disabled(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[dict(name="s1", text="Этап 1"),
                     dict(name="s2", text="Этап 2", deps=["s1"])])
    _mk_skill(tmp_path, "флаг", wf=wf)
    monkeypatch.setattr(config, "WORKFLOW_ENABLED", False)
    t = store.run_skill("флаг")
    t = store.read_task(t["id"])
    assert not t.get("children")


# --- tool/gate этапы: исполнение скриптом ------------------------------------

def test_tool_stage_script_success(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[
        dict(name="а", text="Агентный этап"),
        dict(name="tool", type="tool", script="good.sh", deps=["а"]),
    ])
    _mk_skill(tmp_path, "тул", wf=wf, scripts={"good.sh": "echo сделано"})
    t = store.run_skill("тул")
    pid = t["id"]
    stages = workflow.stages(pid)
    tool_id = [s for s in stages if s.get("stage_type") == "tool"][0]["id"]
    # deps не выполнены — тик не запускает скрипт
    res = workflow.maintenance_tick(sync=True)
    assert tool_id not in res["started"]
    assert store.read_task(tool_id)["status"] == "open"
    # deps выполнены — скрипт исполняется, этап done
    store.update_task(stages[0]["id"], status="done", result="ок")
    workflow.maintenance_tick(sync=True)
    tt = store.read_task(tool_id)
    assert tt["status"] == "done", tt.get("result")
    assert "сделано" in (tt.get("result") or "")


def test_tool_stage_script_failure(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[dict(name="tool", type="tool", script="bad.sh")])
    _mk_skill(tmp_path, "тул2", wf=wf,
              scripts={"bad.sh": "echo упс >&2; exit 3"})
    t = store.run_skill("тул2")
    tool_id = store.read_task(t["id"])["children"][0]
    workflow.maintenance_tick(sync=True)
    tt = store.read_task(tool_id)
    assert tt["status"] == "blocked"
    assert "с кодом 3" in (tt.get("result") or "")


def test_missing_script_blocks_stage(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[dict(name="tool", type="tool", script="нет.sh")])
    _mk_skill(tmp_path, "тул3", wf=wf, scripts={"нет.sh": "exit 0"})
    t = store.run_skill("тул3")
    tool_id = store.read_task(t["id"])["children"][0]
    (config.SKILLS / "тул3" / "scripts" / "нет.sh").unlink()
    workflow.maintenance_tick(sync=True)
    tt = store.read_task(tool_id)
    assert tt["status"] == "blocked"
    assert "не найден" in (tt.get("result") or "")


def test_gate_stage_pass_and_fail(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[dict(name="gate", type="gate", script="gate.sh")])
    _mk_skill(tmp_path, "гейт", wf=wf, scripts={"gate.sh": "exit 0"})
    t = store.run_skill("гейт")
    gid = store.read_task(t["id"])["children"][0]
    workflow.maintenance_tick(sync=True)
    assert store.read_task(gid)["status"] == "done"

    _mk_skill(tmp_path, "гейт2", wf=wf, scripts={"gate.sh": "exit 1"})
    t2 = store.run_skill("гейт2")
    gid2 = store.read_task(t2["id"])["children"][0]
    workflow.maintenance_tick(sync=True)
    assert store.read_task(gid2)["status"] == "blocked"


def test_service_stages_not_issued_to_agents(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[dict(name="tool", type="tool", script="x.sh"),
                     dict(name="appr", type="approval")])
    _mk_skill(tmp_path, "служ", wf=wf, scripts={"x.sh": "exit 1"})
    t = store.run_skill("служ")
    kids = store.read_task(t["id"])["children"]
    open_ids = [x["id"] for x in queue_service.open_tasks()]
    for kid in kids:
        assert kid not in open_ids


# --- approval-цикл -----------------------------------------------------------

def test_approval_flow(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[
        dict(name="работа", text="Работа"),
        dict(name="подтверждение", type="approval", deps=["работа"]),
        dict(name="финал", text="Финал", deps=["подтверждение"]),
    ])
    _mk_skill(tmp_path, "одобр", wf=wf)
    t = store.run_skill("одобр")
    pid = t["id"]
    kids = store.read_task(pid)["children"]
    work_id, appr_id, fin_id = kids
    # deps выполнены -> тик переводит approval в blocked + approval_required
    store.update_task(work_id, status="done", result="готово")
    workflow.maintenance_tick(sync=True)
    appr = store.read_task(appr_id)
    assert appr["status"] == "blocked"
    assert appr["approval_required"] is True
    ov = workflow.overview(pid)
    assert [o for o in ov if o["name"] == "подтверждение"][0]["approval_required"]
    # reject -> доработка (open), затем approve закрывает этап
    st = workflow.decide_stage(pid, "подтверждение", "reject", "переделать")
    assert st["status"] == "open"
    store.update_task(appr_id, status="blocked", approval_required=True)
    st = workflow.decide_stage(pid, "подтверждение", "approve", "ок")
    assert st["status"] == "done"
    # approve -> on_step_done: финал готов к запуску
    assert store.read_task(fin_id)["status"] == "open"


def test_decide_stage_validation(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[dict(name="обычный", text="Просто этап")])
    _mk_skill(tmp_path, "реш", wf=wf)
    t = store.run_skill("реш")
    with pytest.raises(KeyError):
        workflow.decide_stage(t["id"], "нет", "approve")
    with pytest.raises(ValueError):
        workflow.decide_stage(t["id"], "обычный", "approve")  # не approval
    with pytest.raises(ValueError):
        workflow.decide_stage(t["id"], "обычный", "magic")


# --- run_if: условные этапы --------------------------------------------------

def test_run_if_skip_on_success(tmp_path, monkeypatch):
    # этап "доработка" с run_if failed по "работа": работа успешна -> пропуск
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[
        dict(name="работа", text="Работа"),
        dict(name="доработка", text="Доработка", deps=["работа"],
             run_if=dict(stage="работа", op="failed")),
        dict(name="отчёт", text="Отчёт", deps=["доработка"]),
    ])
    _mk_skill(tmp_path, "услв", wf=wf)
    t = store.run_skill("услв")
    pid = t["id"]
    kids = store.read_task(pid)["children"]
    work_id, rework_id, report_id = kids
    store.update_task(work_id, status="done", result="без замечаний")
    skipped = workflow.maintenance_tick()["skipped"]
    assert rework_id in skipped
    rr = store.read_task(rework_id)
    assert rr["status"] == "done" and rr.get("stage_skipped") is True
    # пропущенный этап удовлетворяет deps следующего
    by_name = workflow._name_index(workflow.stages(pid))
    assert workflow.deps_satisfied(store.read_task(report_id), by_name)


def test_run_if_keeps_stage_on_failure(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[
        dict(name="работа", text="Работа"),
        dict(name="доработка", text="Доработка", deps=["работа"],
             run_if=dict(stage="работа", op="failed")),
    ])
    _mk_skill(tmp_path, "услв2", wf=wf)
    t = store.run_skill("услв2")
    kids = store.read_task(t["id"])["children"]
    store.update_task(kids[0], status="blocked", result="провал")
    skipped = workflow.maintenance_tick()["skipped"]
    assert kids[1] not in skipped
    assert store.read_task(kids[1])["status"] == "open"


def test_run_if_result_contains(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[
        dict(name="поиск", text="Поиск"),
        dict(name="расследование", text="Расследование", deps=["поиск"],
             run_if=dict(stage="поиск", op="result_contains",
                         value="ИНЦИДЕНТ")),
    ])
    _mk_skill(tmp_path, "услв3", wf=wf)
    t = store.run_skill("услв3")
    kids = store.read_task(t["id"])["children"]
    store.update_task(kids[0], status="done", result="найден ИНЦИДЕНТ")
    skipped = workflow.maintenance_tick()["skipped"]
    assert kids[1] not in skipped   # условие выполнено — этап остаётся


# --- обзор и совместимость ---------------------------------------------------

def test_overview_contains_types(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[dict(name="tool", type="tool", script="x.sh"),
                     dict(name="appr", type="approval")])
    _mk_skill(tmp_path, "обз", wf=wf, scripts={"x.sh": "exit 0"})
    t = store.run_skill("обз")
    ov = workflow.overview(t["id"])
    types = dict((o["name"], o["type"]) for o in ov)
    assert types["tool"] == "tool"
    assert types["appr"] == "approval"


# --- T487: «кто может взять» — runner этапа -----------------------------------

def test_validate_workflow_runner_errors(tmp_path, monkeypatch):
    """runner узла: неизвестное имя/не строка — ошибка; any/пусто/агент — ок."""
    _prep(tmp_path, monkeypatch)
    errs = workflow.validate_workflow(dict(nodes=[
        dict(name="a", runner="гиперагент")]))
    assert any("неизвестный runner" in e for e in errs)
    errs = workflow.validate_workflow(dict(nodes=[
        dict(name="a", runner=["claude"])]))
    assert any("runner — строка" in e for e in errs)
    assert not workflow.validate_workflow(dict(nodes=[
        dict(name="a", runner="claude")]))
    assert not workflow.validate_workflow(dict(nodes=[
        dict(name="a", runner="any")]))
    assert not workflow.validate_workflow(dict(nodes=[
        dict(name="a", runner="")]))


def test_stage_runner_propagates_and_overview(tmp_path, monkeypatch):
    """runner узла пишется в задачу-этап (очередь выдаст только ему),
    обзор графа отдаёт его для UI; без runner — наследуется от родителя."""
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[
        dict(name="только-claude", text="Этап A", runner="claude"),
        dict(name="любой", text="Этап B"),
    ])
    parent = store.create_task(text="Родитель runner")
    ids = workflow.launch_stages(parent["id"], wf)
    assert store.read_task(ids[0])["runner"] == "claude"
    assert not store.read_task(ids[1]).get("runner")
    ov = {o["name"]: o for o in workflow.overview(parent["id"])}
    assert ov["только-claude"]["runner"] == "claude"
    assert not ov["любой"]["runner"]


def test_plain_tasks_unaffected(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Обычная задача")
    assert workflow.is_runnable(store.read_task(t["id"])) is True
    assert t["id"] in [x["id"] for x in queue_service.open_tasks()]


def test_tool_stage_cwd_is_project_root(tmp_path, monkeypatch):
    """Находка №1 аудита T392 (workflow.py): tool-этап исполняется с cwd
    корня проекта, а не state/."""
    _prep(tmp_path, monkeypatch)
    root = config.SKILLS.parent.parent
    body = '[ "$(pwd)" = "%s" ] || exit 1\necho "cwd ок"' % root
    wf = dict(nodes=[dict(name="tool", type="tool", script="cwd.sh")])
    _mk_skill(tmp_path, "тулcwd", wf=wf, scripts={"cwd.sh": body})
    t = store.run_skill("тулcwd")
    tool_id = store.read_task(t["id"])["children"][0]
    workflow.maintenance_tick(sync=True)
    tt = store.read_task(tool_id)
    assert tt["status"] == "done", tt.get("result")


# --- deps с суффиксами и этап «решение владельца» (T415, уточнение 20:18) ----

def test_dep_suffix_failed_unlocks_owner_decision(tmp_path, monkeypatch):
    """Этап «решение владельца»: deps «этап@failed» разблокируется провалом
    этапа; решение владельца (approve) возвращает провалившийся этап
    (rework), downstream сбрасывается."""
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[
        dict(name="перевод", type="tool", script="do.sh", text="Перевод",
             max_rework=2),
        dict(name="решение-владельца", type="approval", text="Решение",
             deps=["перевод@failed"],
             run_if=dict(stage="перевод", op="failed"),
             rework=["перевод"],
             rework_if=dict(op="succeeded")),
    ])
    _mk_skill(tmp_path, "решвл", wf=wf,
              scripts={"do.sh": "#!/bin/bash\ntrue\n"})
    t = store.run_skill("решвл")
    pid = t["id"]
    kids = store.read_task(pid)["children"]
    stage_id, owner_id = kids
    # провал этапа -> deps «@failed» выполнены, run_if не пропускает,
    # approval переводится в ожидание владельца
    store.update_task(stage_id, status="blocked", result="нет доступа")
    res = workflow.maintenance_tick(sync=True)
    assert owner_id not in res["skipped"]
    own = store.read_task(owner_id)
    assert own["status"] == "blocked" and own["approval_required"] is True
    # «Решено»: этап завершён -> rework возвращает «перевод» с фидбеком.
    # Сам узел решения после rework сброшен (снова ждёт провала цели).
    st = workflow.decide_stage(pid, "решение-владельца", "approve", "разобрался")
    assert st["status"] == "open"
    stage = store.read_task(stage_id)
    assert stage["status"] == "open"
    assert stage.get("rework_count") == 1
    # downstream цели (само решение) сброшен и снова ждёт провала
    own = store.read_task(owner_id)
    assert own["status"] == "open" and not own.get("approval_required")
    # второй провал -> снова ожидание; approve -> rework_count 2/2
    store.update_task(stage_id, status="blocked", result="опять нет доступа")
    workflow.maintenance_tick(sync=True)
    assert store.read_task(owner_id)["approval_required"] is True
    workflow.decide_stage(pid, "решение-владельца", "approve")
    assert store.read_task(stage_id).get("rework_count") == 2
    # третий провал: предел доработок (max_rework=2) — цель блокируется
    store.update_task(stage_id, status="blocked", result="и снова провал")
    workflow.maintenance_tick(sync=True)
    assert store.read_task(owner_id)["approval_required"] is True
    workflow.decide_stage(pid, "решение-владельца", "approve")
    stage = store.read_task(stage_id)
    assert stage["status"] == "blocked"
    assert "предел доработок" in str(stage.get("result") or "")


def test_dep_suffix_success_does_not_unlock(tmp_path, monkeypatch):
    # успех этапа НЕ разблокирует «решение владельца» (run_if failed -> пропуск)
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[
        dict(name="перевод", text="Перевод"),
        dict(name="решение-владельца", type="approval", text="Решение",
             deps=["перевод@failed"],
             run_if=dict(stage="перевод", op="failed"),
             rework=["перевод"],
             rework_if=dict(op="succeeded")),
    ])
    _mk_skill(tmp_path, "решвл2", wf=wf)
    t = store.run_skill("решвл2")
    kids = store.read_task(t["id"])["children"]
    store.update_task(kids[0], status="done", result="ок")
    res = workflow.maintenance_tick()["skipped"]
    assert kids[1] in res


def test_validate_dep_bad_suffix(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    wf = dict(nodes=[
        dict(name="a", text="A"),
        dict(name="b", text="B", deps=["a@опечатка"]),
        dict(name="c", text="C", deps=["a@skipped"]),  # корректный суффикс
    ])
    errs = workflow.validate_workflow(wf)
    assert any("суффикс" in e and "a@опечатка" in e for e in errs)
    assert not any("a@skipped" in e for e in errs)


def test_dep_suffix_skipped_state(tmp_path, monkeypatch):
    # «этап@skipped»: зависимость выполнена пропуском (done + stage_skipped)
    _prep(tmp_path, monkeypatch)
    by_name = dict()
    by_name["a"] = dict(status="done", stage_skipped=True)
    by_name["b"] = dict(status="done")
    task = dict(stage_deps=["a@skipped"])
    assert workflow.deps_satisfied(task, by_name)
    task2 = dict(stage_deps=["b@skipped"])
    assert not workflow.deps_satisfied(task2, by_name)
