"""Тесты Фазы 4 (T384): Agent Profiles + Harness Gateway.

Проверяются: реестр профилей (дефолты + оверрайды, по-полевое наследование),
валидация, сохранение/удаление оверрайда, выбор агента (enabled + caps),
этап workflow с профилем (needs от профиля, неизвестный профиль — ошибка
графа), бонус профиля в ранжировании, реестр адаптеров harness и resolve.
"""
import json

import pytest

from server import agents, config, harness, orchestrator, profiles, store, workflow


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


# --- реестр профилей ---------------------------------------------------------

def test_default_profiles_present():
    all_p = profiles.read_all()
    for name in ("analyst", "architect", "developer", "reviewer", "tester",
                 "security_reviewer", "incident_analyst", "knowledge_curator"):
        assert name in all_p
        assert all_p[name]["title"]
        assert all_p[name]["caps"]


def test_get_unknown_profile():
    assert profiles.get("нет-такого") is None
    assert profiles.get("") is None
    assert profiles.preferred("нет-такого") == []
    assert profiles.needs_for("нет-такого") == []


def test_override_field_inheritance(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    # оверрайд одного поля не затирает остальные поля дефолта
    profiles.save("reviewer", dict(prompt_hints="Свой промпт"))
    prof = profiles.get("reviewer")
    assert prof["prompt_hints"] == "Свой промпт"
    assert prof["title"] == "Code Reviewer"
    assert prof["caps"]
    # неизвестное имя создаёт новый профиль с заполненными полями
    profiles.save("dba", dict(title="DBA", caps=("bash",), tools=("psql",)))
    dba = profiles.get("dba")
    assert dba["title"] == "DBA" and dba["tools"] == ["psql"]
    assert dba["safety"] == dict(approval_required=False)


def test_validate_profile_errors():
    assert profiles.validate("Ок Уже Нет", dict())
    assert profiles.validate("ok", dict(caps=["скайп"]))
    assert profiles.validate("ok", dict(preferred_agents=["terminator"]))
    assert profiles.validate("ok", dict(caps="bash"))
    assert profiles.validate("ok", dict(safety="да"))
    assert not profiles.validate("ok", dict(caps=["bash", "mcp"]))
    with pytest.raises(ValueError):
        profiles.save("ok", dict(caps=["нет"]))
    with pytest.raises(ValueError):
        profiles.save("", dict())


def test_delete_override_restores_default(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    default_hints = profiles.get("tester")["prompt_hints"]
    profiles.save("tester", dict(prompt_hints="Другое"))
    assert profiles.get("tester")["prompt_hints"] == "Другое"
    assert profiles.delete("tester") is True
    assert profiles.get("tester")["prompt_hints"] == default_hints
    assert profiles.delete("tester") is False  # оверрайда больше нет


# --- выбор агента ------------------------------------------------------------

def test_pick_agent_respects_enabled_and_caps(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    # knowledge_curator: preferred только claude
    assert profiles.pick_agent("knowledge_curator") == "claude"
    profiles.save("strict", dict(caps=("mcp",), preferred_agents=("opencode", "codex", "claude")))
    assert profiles.pick_agent("strict") == "codex"
    # выключенный владелец агент пропускается
    monkeypatch.setattr(agents, "is_enabled", lambda a: a != "claude")
    assert profiles.pick_agent("knowledge_curator") is None


def test_stage_with_profile(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    parent = store.create_task(text="родитель", allow_duplicate=True)
    ids = workflow.create_stages(parent["id"], [
        dict(name="анализ", text="анализировать", profile="tester"),
        dict(name="реализация", text="делать", profile="developer",
             needs="mcp"),
    ])
    stages = workflow.stages(parent["id"])
    by_name = {s.get("stage_name"): s for s in stages}
    # needs от профиля проставлены (tester: bash, files)
    assert sorted(by_name["анализ"]["needs"]) == ["bash", "files"]
    assert by_name["анализ"]["profile"] == "tester"
    # явный needs сильнее профиля
    assert by_name["реализация"]["needs"] == "mcp"
    assert ids == [s["id"] for s in stages]


def test_stage_unknown_profile_rejected(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    parent = store.create_task(text="родитель", allow_duplicate=True)
    with pytest.raises(ValueError):
        workflow.create_stages(parent["id"], [
            dict(name="этап", text="делать", profile="нет-такого")])


def test_workflow_json_profile_validation(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    errs = workflow.validate_workflow(dict(nodes=[
        dict(name="a", profile="нет-такого"),
        dict(name="b", deps=["a"])]))
    assert any("профиль" in e for e in errs)
    ok = workflow.validate_workflow(dict(nodes=[
        dict(name="a", profile="reviewer"),
        dict(name="b", deps=["a"])]))
    assert not ok


def test_workflow_json_launch_passes_profile(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("проф-навык", context="шаблон")
    wf = dict(nodes=[dict(name="ревью", text="проверить", profile="reviewer")])
    (config.SKILLS / "проф-навык" / "workflow.json").write_text(
        json.dumps(wf, ensure_ascii=False), encoding="utf-8")
    task = store.run_skill("проф-навык")
    stages = workflow.stages(task["id"])
    assert stages and stages[0]["profile"] == "reviewer"


# --- ранжирование ------------------------------------------------------------

def test_rank_task_profile_bonus():
    task = dict(priority=0.5, tags=[], profile="knowledge_curator")
    base_claude = orchestrator.rank_task(task, "claude", {"bash", "files", "mcp"})
    base_codex = orchestrator.rank_task(task, "codex", {"bash", "files"})
    # claude в preferred_agents knowledge_curator — получает бонус
    task_no = dict(task)
    task_no.pop("profile")
    plain_claude = orchestrator.rank_task(task_no, "claude", {"bash", "files", "mcp"})
    assert base_claude > plain_claude


# --- harness gateway ---------------------------------------------------------

def test_list_adapters_honest_caps():
    ads = {a["name"]: a for a in harness.list_adapters()}
    assert set(ads) == dict.fromkeys(
        ("claude", "codex", "opencode", "engine", "fastpath")).keys()
    assert ads["claude"]["supports"]["mcp"] is True
    assert ads["codex"]["supports"]["mcp"] is True
    assert ads["opencode"]["supports"]["mcp"] is False
    assert ads["engine"]["supports"]["subtasks_only"] is True
    assert ads["engine"]["supports"]["launch"] is False
    assert ads["fastpath"]["supports"]["llm"] is False
    assert ads["fastpath"]["supports"]["events"] is False
    assert ads["opencode"]["supports"]["cancel"] is True


def test_resolve_adapters():
    assert harness.resolve(dict(stage_type="tool"))["adapter"] == "fastpath"
    assert harness.resolve(dict(stage_type="gate"))["adapter"] == "fastpath"
    assert harness.resolve(dict(stage_type="approval"))["adapter"] == "human"
    assert harness.resolve(dict(runner="claude"))["adapter"] == "claude"
    assert harness.resolve(dict(runner="claude#2"))["adapter"] == "claude"
    assert harness.resolve(dict(runner="codex", needs=["mcp"]))["adapter"] == "codex"
    assert harness.resolve(dict(needs=["mcp"]))["adapter"] == "queue"
    assert harness.resolve(dict())["adapter"] == "queue"
    r = harness.resolve(dict(needs="mcp"))
    assert r["adapter"] == "queue" and r["reason"]
