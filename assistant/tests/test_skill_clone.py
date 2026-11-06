"""Тесты клонирования навыков (T384, §23.1/§32/§39.1): копия каталога,
свои версии у клона, конфликт имён, 404, перенос опыта/скриптов/workflow."""
import json

import pytest

from server import config, store


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS):
        d.mkdir(parents=True)


def test_clone_copies_template_experience_scripts_workflow(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("источник", context="тело источника")
    store.update_skill("источник", title="Аудит сервиса")
    store.append_experience("источник", "t1", "опыт: делать так")
    sk = store.save_skill_workflow("источник", {"stages": [{"name": "a"}]})
    assert sk.exists()
    scripts = config.SKILLS / "источник" / "scripts"
    scripts.mkdir(parents=True, exist_ok=True)
    (scripts / "check.sh").write_text("#!/bin/sh\necho ok\n", encoding="utf-8")

    clone = store.clone_skill("источник", "приёмник")
    assert clone is not None
    assert clone["name"] == "приёмник"
    d_new = config.SKILLS / "приёмник"
    # шаблон и настройки перенесены, title помечен
    assert "тело источника" in (d_new / "skill.md").read_text(encoding="utf-8")
    meta_text = (d_new / "skill.md").read_text(encoding="utf-8")
    assert "cloned_from" in meta_text and "источник" in meta_text
    # опыт, скрипты и workflow перенесены
    assert (d_new / "experience.md").exists()
    assert "опыт: делать так" in (d_new / "experience.md").read_text(encoding="utf-8")
    assert (d_new / "scripts" / "check.sh").exists()
    wf = json.loads((d_new / "workflow.json").read_text(encoding="utf-8"))
    assert wf["stages"][0]["name"] == "a"
    # источник не тронут
    assert (config.SKILLS / "источник" / "skill.md").exists()


def test_clone_fresh_versions_and_no_run_history(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("база", context="v0")
    store.update_skill("база", text="v1")
    store.update_skill("база", text="v2")
    runs = config.SKILLS / "база" / "runs.jsonl"
    runs.write_text(json.dumps({"task_id": "t1", "at": "2026-01-01"}),
                    encoding="utf-8")

    store.clone_skill("база", "копия")
    # у источника 2 версии (2 правки), у клона — своя v1 (снапшот клона)
    assert [i["v"] for i in store.skill_versions("база")] == [1, 2]
    items = store.skill_versions("копия")
    assert [i["v"] for i in items] == [1]
    assert "клон" in (items[0].get("comment") or "")
    snap = store.read_skill_version("копия", 1)
    assert snap and "v2" in snap["text"]
    # история запусков не наследуется
    assert not (config.SKILLS / "копия" / "runs.jsonl").exists()


def test_clone_source_instances_untouched(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("ориг", context="тело")
    t = store.create_task(text="задача по навыку\n\nНавык: ориг",
                          kind="skill", skill="ориг")
    store.clone_skill("ориг", "дубль")
    t2 = store.read_task(t["id"])
    assert t2["skill"] == "ориг"


def test_clone_name_conflict_and_same_name(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("навык-а", context="тело")
    store.ensure_skill("навык-б", context="другое тело")
    with pytest.raises(ValueError):
        store.clone_skill("навык-а", "навык-б")  # уже существует
    with pytest.raises(ValueError):
        store.clone_skill("навык-а", "навык-а")  # то же имя
    # мусорных каталогов не осталось
    assert not (config.SKILLS / "навык-б" / "cloned_from").exists()


def test_clone_missing_skill_returns_none(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    assert store.clone_skill("нет-такого", "копия") is None


def test_clone_api_endpoint(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("апи-навык", context="тело")
    from fastapi.testclient import TestClient
    from server.main import app
    client = TestClient(app)
    r = client.post("/api/skills/апи-навык/clone",
                    json={"name": "апи-копия"})
    assert r.status_code == 200, r.text
    assert r.json()["name"] == "апи-копия"
    assert (config.SKILLS / "апи-копия" / "skill.md").exists()
    # конфликт имён -> 400
    r2 = client.post("/api/skills/апи-навык/clone",
                     json={"name": "апи-копия"})
    assert r2.status_code == 400
    # пустое имя -> 400
    r3 = client.post("/api/skills/апи-навык/clone", json={"name": ""})
    assert r3.status_code == 400
    # 404
    r4 = client.post("/api/skills/нет-такого/clone", json={"name": "x"})
    assert r4.status_code == 404
