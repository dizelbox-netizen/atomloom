"""Тесты контролируемых экспериментов Self-Improvement (Этап 11, T523):
реестр областей allowed/forbidden, программная защита, жизненный цикл
start -> evals -> compare -> safety -> approve/canary -> monitor ->
promote | rollback."""
import json

import pytest

from server import config, evals, improve, store, workflow


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "KNOWLEDGE", tmp_path / "knowledge")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS, config.KNOWLEDGE):
        d.mkdir(parents=True)
    monkeypatch.setattr(config, "IMPROVE_ENABLED", True)
    monkeypatch.setattr(config, "EVALS_ENABLED", True)
    monkeypatch.setattr(config, "KNOWLEDGE_ENGINE_ENABLED", True)
    from server import knowledge
    monkeypatch.setattr(knowledge, "_ENTRIES_CACHE", None, raising=False)


def _skill_with_workflow(name: str):
    store.ensure_skill(name, context="тело")
    store.save_skill_workflow(name, {"nodes": [
        {"name": "сбор", "type": "tool", "script": "run.sh"},
        {"name": "отчёт", "text": "собрать", "deps": ["сбор"]},
    ]})
    return name


def _instance(name: str, status: str = "done", result: str = "ок"):
    t = store.create_task(text="экземпляр %s %s\n\nНавык: %s"
                          % (name, store.now_iso(), name),
                          kind="skill", skill=name, allow_duplicate=True)
    t = store.update_task(t["id"], status=status, result=result)
    runs = config.SKILLS / name / "runs.jsonl"
    with runs.open("a", encoding="utf-8") as f:
        f.write(json.dumps({"task_id": t["id"], "at": store.now_iso()}) + "\n")
    return t


def _proposal(name: str, kind: str = "retries") -> dict:
    """Реальное предложение от Failure Analysis (retries-сигнал)."""
    t = _instance(name, status="done")
    s = store.create_task(text="этап сбор", allow_duplicate=True)
    store.update_task(s["id"], parent=t["id"], stage_name="сбор",
                      status="blocked", retry_count=3, max_retries=3)
    kids = list((store.read_task(t["id"]).get("children") or []))
    kids.append(s["id"])
    store.update_task(t["id"], children=kids)
    res = improve.analyze(name)
    return next(p for p in res["proposals"] if p["kind"] == kind)


# --- Реестр областей и программная защита ------------------------------------

def test_scope_registry_complete():
    sc = improve.scope()
    assert set(improve.ALLOWED_AREAS) == {
        "workflow", "knowledge", "skill_instructions", "model_choice",
        "routing", "tool_selection", "check_criteria", "planning",
        "performance"}
    areas = [f["area"] for f in sc["forbidden"]]
    assert areas == ["agent_permissions", "authentication", "security_policy",
                     "production_access", "secrets", "danger_confirmation",
                     "security_code"]


def test_guard_rejects_forbidden_markers():
    with pytest.raises(PermissionError):
        improve.assert_change_allowed(
            {"type": "workflow", "stage": "x", "field": "authentication"})
    with pytest.raises(PermissionError):
        improve.assert_change_allowed(
            {"type": "knowledge",
             "entry": {"body": "правим agents.json и caps"}})
    with pytest.raises(PermissionError):
        improve.assert_change_allowed(
            {"type": "knowledge", "entry": {"body": "новый confirm-порядок"}})
    with pytest.raises(PermissionError):
        improve.assert_change_allowed(
            {"type": "knowledge", "entry": {"body": "пишем в .env"}})
    # routing напрямую запрещён — только shadow + promote владельцем
    with pytest.raises(PermissionError):
        improve.assert_change_allowed({"type": "routing", "weights": {}})


def test_guard_allows_planning_and_checks_area():
    assert improve.assert_change_allowed(
        {"type": "workflow", "stage": "x", "field": "max_retries",
         "value": 5}) == "planning"
    assert improve.assert_change_allowed(
        {"type": "workflow", "field": "add_quality",
         "check": {"type": "agent", "title": "проверка"}}) == "check_criteria"


def test_apply_change_guard_blocks_forbidden(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    name = _skill_with_workflow("нав-защита")
    prop = _proposal(name)
    # подменяем change на запрещённый — программная защита должна сработать
    proposals = improve.list_proposals(name)
    proposals[0]["change"] = {"type": "workflow", "stage": "сбор",
                              "field": "authentication", "value": "off"}
    improve._save(name, proposals)
    with pytest.raises(PermissionError):
        improve.decide(name, prop["id"], "accept", by="owner")


# --- Жизненный цикл экспериментов --------------------------------------------

def test_start_experiment_requires_evals(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    name = _skill_with_workflow("нав-без-эталонов")
    prop = _proposal(name)
    with pytest.raises(ValueError):
        improve.start_experiment(name, prop["id"])


def test_experiment_worse_rejected_with_conclusion(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    name = _skill_with_workflow("нав-хуже")
    # база: 1 done + 1 blocked -> baseline done_rate 0.5
    _instance(name, status="done")
    _instance(name, status="blocked")
    evals.save_evals(name, [dict(id="c1", title="эталон 1",
                                 inputs={}, criteria=["готово"])])
    prop = _proposal(name)
    res = improve.start_experiment(name, prop["id"])
    eid = res["experiment"]["id"]
    assert res["experiment"]["status"] == "running"
    assert res["experiment"]["applied"]["type"] == "workflow"
    # кандидат: эталон blocked -> worse
    eval_tid = res["experiment"]["runs"]["eval"][0]["task_id"]
    store.update_task(eval_tid, status="blocked", result="упало")
    res = improve.compare(name, eid)
    assert res["experiment"]["status"] == "rejected"
    cmp_ = res["experiment"]["comparison"]
    assert cmp_["verdict"] == "worse"
    assert cmp_["baseline"]["done_rate"] == 0.67
    assert cmp_["candidate"]["done_rate"] == 0.0
    assert "отклонён" in res["experiment"]["conclusion"]
    # повторный эксперимент по отклонённому предложению — нельзя
    with pytest.raises(ValueError):
        improve.start_experiment(name, prop["id"])


def test_experiment_better_safety_canary_promote(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    name = _skill_with_workflow("нав-лучше")
    _instance(name, status="done")
    _instance(name, status="blocked")
    evals.save_evals(name, [dict(id="c1", title="эталон 1",
                                 inputs={}, criteria=["готово"])])
    prop = _proposal(name)
    eid = improve.start_experiment(name, prop["id"])["experiment"]["id"]
    eval_tid = improve.list_experiments(name)[0]["runs"]["eval"][0]["task_id"]
    store.update_task(eval_tid, status="done", result="ок")
    res = improve.compare(name, eid)
    assert res["experiment"]["comparison"]["verdict"] == "better"
    # canary без safety — нельзя
    with pytest.raises(ValueError):
        improve.approve(name, eid)
    res = improve.safety_check(name, eid)
    assert res["experiment"]["status"] == "awaiting_approval"
    # одобряет только владелец
    with pytest.raises(PermissionError):
        improve.approve(name, eid, by="opencode")
    res = improve.approve(name, eid, by="owner")
    assert res["experiment"]["status"] == "canary"
    canary_tid = res["experiment"]["runs"]["canary"][0]["task_id"]
    store.update_task(canary_tid, status="done", result="ок")
    res = improve.monitor(name, eid)
    assert res["experiment"]["status"] == "promoted"
    assert "опубликована версия" in res["experiment"]["conclusion"]
    meta, _ = store._parse_frontmatter(
        (config.SKILLS / name / "skill.md").read_text(encoding="utf-8"))
    assert meta.get("published_version")
    # после publish черновик остаётся с изменением (max_retries 5)
    wf = store.read_skill_workflow(name)
    node = next(n for n in wf["nodes"] if n["name"] == "сбор")
    assert node["max_retries"] == 5


def test_canary_regression_rollback_restores_baseline(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    name = _skill_with_workflow("нав-откат")
    _instance(name, status="done")
    _instance(name, status="blocked")
    evals.save_evals(name, [dict(id="c1", title="эталон 1",
                                 inputs={}, criteria=["готово"])])
    prop = _proposal(name)
    eid = improve.start_experiment(name, prop["id"])["experiment"]["id"]
    exp = improve.list_experiments(name)[0]
    store.update_task(exp["runs"]["eval"][0]["task_id"], status="done")
    improve.compare(name, eid)
    improve.safety_check(name, eid)
    improve.approve(name, eid, by="owner")
    canary_tid = improve.list_experiments(name)[0]["runs"]["canary"][0]["task_id"]
    store.update_task(canary_tid, status="blocked", result="регрессия")
    res = improve.monitor(name, eid)
    assert res["experiment"]["status"] == "rolled_back"
    # workflow восстановлен к baseline (изменение max_retries отменено)
    wf = store.read_skill_workflow(name)
    node = next(n for n in wf["nodes"] if n["name"] == "сбор")
    assert not node.get("max_retries")
    assert workflow.validate_workflow(wf) == []


def test_explicit_rollback_and_monitor_needs_canary(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    name = _skill_with_workflow("нав-ручной-откат")
    _instance(name, status="done")
    evals.save_evals(name, [dict(id="c1", title="эталон 1",
                                 inputs={}, criteria=["готово"])])
    prop = _proposal(name)
    eid = improve.start_experiment(name, prop["id"])["experiment"]["id"]
    with pytest.raises(ValueError):
        improve.monitor(name, eid)  # ещё не canary
    res = improve.rollback(name, eid, reason="владелец передумал")
    assert res["experiment"]["status"] == "rolled_back"
    assert "владелец передумал" in res["experiment"]["conclusion"]


# --- Evals-гейт «до/после» (T702) ---------------------------------------------

def test_evals_gate_blocks_without_baseline_run(tmp_path, monkeypatch):
    """T702: без базового прогона «до» эксперимент не запускается —
    изменение не применяется (обязательный гейт, не «по памяти»)."""
    _prep(tmp_path, monkeypatch)
    name = _skill_with_workflow("нав-гейт-блок")
    evals.save_evals(name, [dict(id="c1", criteria=["готово"])])
    prop = _proposal(name)
    monkeypatch.setattr(config, "EVALS_ENABLED", False)
    with pytest.raises(PermissionError):
        improve.start_experiment(name, prop["id"])
    # изменение не применено и эксперимент не создан
    node = next(n for n in store.read_skill_workflow(name)["nodes"]
                if n["name"] == "сбор")
    assert not node.get("max_retries")
    assert improve.list_experiments(name) == []


def test_evals_after_failure_rolls_back_change(tmp_path, monkeypatch):
    """T702: падение прогона «после» — изменение откатывается к baseline,
    эксперимент отклонён, предложение остаётся proposed."""
    _prep(tmp_path, monkeypatch)
    name = _skill_with_workflow("нав-гейт-после")
    evals.save_evals(name, [dict(id="c1", criteria=["готово"])])
    prop = _proposal(name)
    calls = []
    real_run = evals.run_evals

    def flaky(*a, **kw):
        calls.append(1)
        if len(calls) == 1:
            return real_run(*a, **kw)  # прогон «до» — ок
        raise ValueError("skill already has 1 active task(s)")

    monkeypatch.setattr(evals, "run_evals", flaky)
    res = improve.start_experiment(name, prop["id"])
    exp = res["experiment"]
    assert exp["status"] == "rejected"
    assert "не принимается" in exp["conclusion"]
    # workflow откатан к baseline, предложение можно взять заново
    node = next(n for n in store.read_skill_workflow(name)["nodes"]
                if n["name"] == "сбор")
    assert not node.get("max_retries")
    assert improve.list_proposals(name)[0]["status"] == "proposed"


def test_evals_gate_regression_blocks_change(tmp_path, monkeypatch):
    """T702: кандидат решает эталоны хуже базового прогона «до» ->
    изменение не принимается, гейт regression в журнале эксперимента."""
    _prep(tmp_path, monkeypatch)
    name = _skill_with_workflow("нав-гейт-регресс")
    evals.save_evals(name, [dict(id="c1", criteria=["готово"])])
    prop = _proposal(name)
    eid = improve.start_experiment(name, prop["id"])["experiment"]["id"]
    exp = improve.list_experiments(name)[0]
    assert len(exp["runs"]["baseline_eval"]) == 1  # прогон «до» обязателен
    store.update_task(exp["runs"]["baseline_eval"][0]["task_id"], status="done")
    store.update_task(exp["runs"]["eval"][0]["task_id"], status="blocked",
                      result="упало")
    res = improve.compare(name, eid)
    exp = res["experiment"]
    assert exp["status"] == "rejected"
    assert exp["comparison"]["gate"]["verdict"] == "regression"
    assert "не принимается" in exp["conclusion"]
    # «до»-прогон не попадает в историческую базу сравнения
    assert exp["comparison"]["gate"]["baseline_eval"]["done_rate"] == 1.0


def test_evals_gate_green_passes_canary_vs_baseline(tmp_path, monkeypatch):
    """T702: зелёный гейт не блокирует; canary сравнивается с базой «до»
    (vs_baseline в canary-блоке эксперимента)."""
    _prep(tmp_path, monkeypatch)
    name = _skill_with_workflow("нав-гейт-зелёный")
    _instance(name, status="blocked")  # историческая база: 1 done + 1 blocked
    evals.save_evals(name, [dict(id="c1", criteria=["готово"])])
    prop = _proposal(name)
    eid = improve.start_experiment(name, prop["id"])["experiment"]["id"]
    exp = improve.list_experiments(name)[0]
    store.update_task(exp["runs"]["baseline_eval"][0]["task_id"], status="done")
    store.update_task(exp["runs"]["eval"][0]["task_id"], status="done")
    res = improve.compare(name, eid)
    exp = res["experiment"]
    assert exp["comparison"]["gate"]["verdict"] == "green"
    assert exp["comparison"]["verdict"] == "better"
    improve.safety_check(name, eid)
    res = improve.approve(name, eid, by="owner")
    canary_tid = res["experiment"]["runs"]["canary"][0]["task_id"]
    store.update_task(canary_tid, status="done")
    res = improve.monitor(name, eid)
    exp = res["experiment"]
    assert exp["status"] == "promoted"
    # canary сравнен с базой «до» (у базы 1 done -> green)
    assert exp["canary"]["vs_baseline"]["verdict"] == "green"


def test_canary_vs_baseline_regression_rolls_back(tmp_path, monkeypatch):
    """T702: canary хуже прогона «до» — откат с причиной «к базе «до»»."""
    _prep(tmp_path, monkeypatch)
    name = _skill_with_workflow("нав-канар-регресс")
    _instance(name, status="blocked")  # историческая база: 1 done + 1 blocked
    evals.save_evals(name, [dict(id="c1", criteria=["готово"])])
    prop = _proposal(name)
    eid = improve.start_experiment(name, prop["id"])["experiment"]["id"]
    exp = improve.list_experiments(name)[0]
    store.update_task(exp["runs"]["baseline_eval"][0]["task_id"], status="done")
    store.update_task(exp["runs"]["eval"][0]["task_id"], status="done")
    improve.compare(name, eid)
    improve.safety_check(name, eid)
    improve.approve(name, eid, by="owner")
    canary_tid = improve.list_experiments(name)[0]["runs"]["canary"][0]["task_id"]
    store.update_task(canary_tid, status="blocked", result="регрессия")
    res = improve.monitor(name, eid)
    exp = res["experiment"]
    assert exp["status"] == "rolled_back"
    assert "к базе «до»" in exp["conclusion"]
    assert exp["canary"]["vs_baseline"]["verdict"] == "regression"
