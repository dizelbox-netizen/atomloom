"""Тесты Self-Improvement Engine (T384, §36): анализ фактов -> предложения
улучшений, дедуп, решения accept/reject с применением черновых изменений,
флаг, API."""
import json

import pytest

from server import config, improve, store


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
    monkeypatch.setattr(config, "KNOWLEDGE_ENGINE_ENABLED", True)
    # кэш каталога знаний сбросить (изоляция тестов)
    from server import knowledge
    monkeypatch.setattr(knowledge, "_ENTRIES_CACHE", None, raising=False)


def _skill_instance(name: str, status: str = "done", result: str = "ок"):
    """Экземпляр навыка + запись в runs.jsonl."""
    store.ensure_skill(name, context="тело")
    t = store.create_task(text="экземпляр %s %s\n\nНавык: %s"
                          % (name, store.now_iso(), name),
                          kind="skill", skill=name, allow_duplicate=True)
    t = store.update_task(t["id"], status=status, result=result)
    runs = config.SKILLS / name / "runs.jsonl"
    with runs.open("a", encoding="utf-8") as f:
        f.write(json.dumps({"task_id": t["id"], "at": store.now_iso()}) + "\n")
    return t


def _add_stage(parent: dict, sname: str, **fields):
    s = store.create_task(text="этап %s" % sname, allow_duplicate=True)
    store.update_task(s["id"], parent=parent["id"], stage_name=sname,
                      **fields)
    kids = list((store.read_task(parent["id"]).get("children") or []))
    kids.append(s["id"])
    store.update_task(parent["id"], children=kids)
    return store.read_task(s["id"])


# --- Анализ и сигналы --------------------------------------------------------

def test_retries_signal_creates_proposal(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = _skill_instance("нав-ретрай", status="done")
    _add_stage(t, "сбор", status="blocked", retry_count=3, max_retries=3,
               result="retry 3/3: скрипт падает")
    res = improve.analyze("нав-ретрай")
    assert res["new"] == 1
    p = res["proposals"][0]
    assert p["kind"] == "retries"
    assert p["change"]["field"] == "max_retries"
    assert p["change"]["value"] == 5  # 3 + 2
    assert p["status"] == "proposed"


def test_dedup_bumps_occurrences(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = _skill_instance("нав-дедуп", status="done")
    _add_stage(t, "контроль", status="blocked", retry_count=2, max_retries=2)
    r1 = improve.analyze("нав-дедуп")
    assert r1["new"] == 1
    # второй экземпляр с тем же сигналом — дубликата нет
    t2 = _skill_instance("нав-дедуп", status="done")
    _add_stage(t2, "контроль", status="blocked", retry_count=2, max_retries=2)
    r2 = improve.analyze("нав-дедуп")
    assert r2["new"] == 2  # новое наблюдение retries и рецепт по двум прогонам
    retries = [p for p in r2["proposals"] if p["kind"] == "retries"]
    assert len(retries) == 1
    assert retries[0]["occurrences"] == 2
    assert len([p for p in r2["proposals"] if p["kind"] == "recipe"]) == 1
    # повторный анализ без новых фактов ничего не меняет
    r3 = improve.analyze("нав-дедуп")
    assert r3["new"] == 0
    assert len(r3["proposals"]) == 2
    assert next(p for p in r3["proposals"] if p["kind"] == "retries")["occurrences"] == 2


def test_rework_and_knowledge_signals(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = _skill_instance("нав-рework", status="done")
    _add_stage(t, "проверка", status="blocked", rework_count=2, max_rework=2)
    # два заблокированных экземпляра с одинаковой причиной -> знание
    _skill_instance("нав-рework", status="blocked",
                    result="нет доступа к БД стейджинга")
    _skill_instance("нав-рework", status="blocked",
                    result="нет доступа к БД стейджинга")
    res = improve.analyze("нав-рework")
    kinds = {p["kind"] for p in res["proposals"]}
    assert "rework" in kinds
    assert "knowledge" in kinds
    kp = next(p for p in res["proposals"] if p["kind"] == "knowledge")
    assert kp["change"]["type"] == "knowledge"
    assert kp["change"]["entry"]["scope"] == "skill:нав-рework"


def test_slow_signal(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("нав-метрики", context="т")
    # длительности подставляем фактовыми карточками (update_task не меняет
    # created/updated) — проверяем сам сигнал
    fake = [dict(id="t%d" % i, skill="нав-метрики", status="done",
                 created="2026-11-04T00:00:00", updated="2026-11-04T00:01:00")
            for i in (1, 2, 3)]
    slow = dict(id="t9", skill="нав-метрики", status="done",
                created="2026-11-04T01:00:00", updated="2026-11-04T01:10:00")
    monkeypatch.setattr(improve, "_instances", lambda name: fake + [slow])
    res = improve.analyze("нав-метрики")
    kinds = {p["kind"] for p in res["proposals"]}
    assert "slow" in kinds
    sp = next(p for p in res["proposals"] if p["kind"] == "slow")
    assert sp["task_id"] == "t9"
    assert sp["severity"] == "low"


def test_quality_checker_signal(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    check = {"id": "q-1", "type": "script", "title": "pytest",
             "status": "failed", "result": "3 failed", "evidence": []}
    for _ in range(2):
        t = _skill_instance("нав-чекер", status="done")
        store.update_task(t["id"], quality=[dict(check)])
    res = improve.analyze("нав-чекер")
    kinds = {p["kind"] for p in res["proposals"]}
    assert "checker" in kinds
    cp = next(p for p in res["proposals"] if p["kind"] == "checker")
    assert cp["change"]["type"] == "workflow"
    assert cp["change"]["field"] == "add_quality"


# --- Решения -----------------------------------------------------------------

def test_accept_applies_workflow_change(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("нав-accept", context="тело")
    store.save_skill_workflow("нав-accept", {"nodes": [
        {"name": "сбор", "type": "tool", "script": "run.sh"},
        {"name": "отчёт", "text": "собрать", "deps": ["сбор"]},
    ]})
    t = _skill_instance("нав-accept", status="done")
    _add_stage(t, "сбор", status="blocked", retry_count=3, max_retries=3)
    res = improve.analyze("нав-accept")
    iid = res["proposals"][0]["id"]
    d = improve.decide("нав-accept", iid, "accept", by="owner")
    assert d["status"] == "accepted"
    assert d["applied"]["type"] == "workflow" and d["applied"]["saved"]
    wf = json.loads((config.SKILLS / "нав-accept" / "workflow.json")
                    .read_text(encoding="utf-8"))
    node = next(n for n in wf["nodes"] if n["name"] == "сбор")
    assert node["max_retries"] == 5
    # публикация осталась ручной: published_version в черновике нет
    meta, _ = store._parse_frontmatter(
        (config.SKILLS / "нав-accept" / "skill.md").read_text(encoding="utf-8"))
    assert "published_version" not in meta


def test_accept_knowledge_creates_proposed_entry(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _skill_instance("нав-знание", status="blocked", result="нет доступа к БД")
    _skill_instance("нав-знание", status="blocked", result="нет доступа к БД")
    res = improve.analyze("нав-знание")
    kp = next(p for p in res["proposals"] if p["kind"] == "knowledge")
    d = improve.decide("нав-знание", kp["id"], "accept", by="owner")
    assert d["applied"]["type"] == "knowledge"
    kid = d["applied"]["kid"]
    from server import knowledge
    entry = knowledge.get(kid)
    assert entry and entry["status"] == "proposed"
    assert entry["source"] == "improve:%s" % kp["id"]
    assert entry["scope"] == "skill:нав-знание"


def test_reject_records_comment(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = _skill_instance("нав-reject", status="done")
    _add_stage(t, "этап", status="blocked", retry_count=1, max_retries=1)
    res = improve.analyze("нав-reject")
    iid = res["proposals"][0]["id"]
    d = improve.decide("нав-reject", iid, "reject", comment="этап стабильный")
    assert d["status"] == "rejected"
    stored = improve.list_proposals("нав-reject")[0]
    assert stored["comment"] == "этап стабильный"
    assert stored["decided_by"] == "owner"


def test_decide_validations(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    with pytest.raises(ValueError):
        improve.decide("нав-неважно", "imp-1", "maybe")
    with pytest.raises(KeyError):
        improve.analyze("нет-такого-навыка")


# --- Флаг и API --------------------------------------------------------------

def test_flag_off_blocks_writes(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    monkeypatch.setattr(config, "IMPROVE_ENABLED", False)
    _skill_instance("нав-флаг", status="done")
    with pytest.raises(PermissionError):
        improve.analyze("нав-флаг")
    # чтение работает
    assert improve.list_proposals("нав-флаг") == []


def test_api_endpoints(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.ensure_skill("нав-апи", context="тело")
    t = _skill_instance("нав-апи", status="done")
    _add_stage(t, "сбор", status="blocked", retry_count=2, max_retries=2)
    from fastapi.testclient import TestClient
    from server.main import app
    client = TestClient(app)
    # GET — пусто до анализа
    r = client.get("/api/skills/нав-апи/improvements")
    assert r.status_code == 200 and r.json()["proposals"] == []
    # analyze
    r = client.post("/api/skills/нав-апи/improvements/analyze")
    assert r.status_code == 200 and r.json()["new"] == 1
    iid = r.json()["proposals"][0]["id"]
    # decision reject (не применяем workflow-изменение — workflow нет)
    r = client.post("/api/skills/нав-апи/improvements/%s/decision"
                    % iid, json={"decision": "reject", "comment": "позже"})
    assert r.status_code == 200 and r.json()["status"] == "rejected"
    # плохое решение -> 400
    r = client.post("/api/skills/нав-апи/improvements/%s/decision"
                    % iid, json={"decision": "хм"})
    assert r.status_code == 400
    # 404
    r = client.get("/api/skills/нет-такого/improvements")
    assert r.status_code == 404
    r = client.post("/api/skills/нав-апи/improvements/imp-999/decision",
                    json={"decision": "accept"})
    assert r.status_code == 404


def test_on_release_hook_silent(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = _skill_instance("нав-хук", status="done")
    _add_stage(t, "сбор", status="blocked", retry_count=1, max_retries=1)
    # хук не бросает исключений и создаёт предложения
    improve.on_release(store.read_task(t["id"]))
    assert len(improve.list_proposals("нав-хук")) == 1
    # мусорная задача — тоже тихо
    improve.on_release({"id": "нет-такого", "skill": "нав-хук",
                        "status": "done"})
    assert len(improve.list_proposals("нав-хук")) == 1
