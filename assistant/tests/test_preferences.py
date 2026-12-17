"""Тесты обучения на действиях владельца (промпт 04/30, T1513).

Покрывают обязательные сценарии:
- правило не действует до approve;
- правило scope=теги не влияет на задачи без тега;
- конфликт двух активных правил одного уровня специфичности не решается молча;
- удалённое/отключённое правило исключается из новых применений;
- повторный event_id не создаёт второй пример (idempotency);
- ошибочное предложение отклоняется с сохранением решения;
- сквозной сценарий через API (TestClient) с изолированным state/.
"""
from __future__ import annotations

import pytest
from fastapi.testclient import TestClient

from server import config, preferences, store


@pytest.fixture()
def prefs_state(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "PREFERENCES_DB", tmp_path / "preferences.json")
    monkeypatch.setattr(config, "PREFERENCES_ENABLED", True)
    return preferences


@pytest.fixture()
def client(prefs_state, tmp_path, monkeypatch):
    from server.main import app
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    with TestClient(app) as c:
        yield c


def _mk_task(client, tags=None):
    # allow_duplicate: текст фиксированный, а реестр дублей (config.META /
    # dupes.json) не изолируется tmp_path - без флага create_task вернёт
    # пустой dict по пути дубля из прошлого прогона
    t = store.create_task(text="Тестовая задача: проверка правил",
                          tags=tags or [], allow_duplicate=True)
    return t["id"]


# --- unit: жизненный цикл правила --------------------------------------------

def test_rule_not_active_until_approved(prefs_state):
    res = prefs_state.capture_feedback("T-1", "для этой команды отвечай кратко",
                                       original="длинный ответ",
                                       edited="короткий ответ")
    rule = res["rule"]
    assert rule["status"] == "proposed"
    # proposed не применяется
    m = prefs_state.match_rules(tags=[])
    assert m["applied"] == []
    # после approve действует
    prefs_state.decide_rule(rule["rule_id"], "approve", by="owner")
    m = prefs_state.match_rules(tags=[])
    assert [r["rule_id"] for r in m["applied"]] == [rule["rule_id"]]


def test_scope_filtering(prefs_state):
    res = prefs_state.capture_feedback(
        "T-2", "для этой команды отвечай кратко",
        context_scope={"tags": ["oms-team"]})
    rule = res["rule"]
    prefs_state.decide_rule(rule["rule_id"], "approve")
    # задача с тегом — применяется
    m = prefs_state.match_rules(tags=["oms-team"])
    assert len(m["applied"]) == 1
    # личная задача без тега — НЕ применяется
    m = prefs_state.match_rules(tags=[])
    assert m["applied"] == [] and m["weaker"] == []


def test_conflict_not_silently_resolved(prefs_state):
    r1 = prefs_state.capture_feedback("T-3", "отвечай кратко",
                                      context_scope={"tags": ["a", "b"]})["rule"]
    r2 = prefs_state.capture_feedback("T-4", "отвечай подробно",
                                      context_scope={"tags": ["a", "b"]})["rule"]
    prefs_state.decide_rule(r1["rule_id"], "approve")
    prefs_state.decide_rule(r2["rule_id"], "approve")
    m = prefs_state.match_rules(tags=["a", "b"])
    # одинаковая специфичность (2 тега) + разные требования -> конфликт
    assert m["conflicts"] and len(m["conflicts"]) == 2
    assert m["applied"] == []
    # более специфичное правило перекрывает общее без конфликта
    r3 = prefs_state.capture_feedback("T-5", "для oms только таблицей",
                                      context_scope={"tags": ["a", "b", "c"]})["rule"]
    prefs_state.decide_rule(r3["rule_id"], "approve")
    m = prefs_state.match_rules(tags=["a", "b", "c"])
    assert [r["rule_id"] for r in m["applied"]] == [r3["rule_id"]]
    assert m["conflicts"] == []


def test_disabled_rule_excluded(prefs_state):
    rule = prefs_state.capture_feedback("T-6", "отвечай кратко")["rule"]
    prefs_state.decide_rule(rule["rule_id"], "approve")
    assert prefs_state.match_rules(tags=[])["applied"]
    prefs_state.decide_rule(rule["rule_id"], "disable")
    assert prefs_state.match_rules(tags=[])["applied"] == []


def test_deleted_rule_excluded_examples_kept(prefs_state):
    rule = prefs_state.capture_feedback("T-7", "отвечай кратко")["rule"]
    prefs_state.decide_rule(rule["rule_id"], "approve")
    prefs_state.delete_rule(rule["rule_id"])
    assert prefs_state.match_rules(tags=[])["applied"] == []
    # история исходных примеров не переписывается
    assert prefs_state.list_rules() == []
    s = prefs_state.stats()
    assert s["examples"] >= 1


def test_duplicate_event_single_example(prefs_state):
    eid = "note:T-8:abc123"
    prefs_state.capture_feedback("T-8", "отвечай кратко", event_id=eid)
    res = prefs_state.capture_feedback("T-8", "отвечай кратко", event_id=eid)
    assert res["duplicate"] is True
    assert len(prefs_state.list_rules()) == 1
    s = prefs_state.stats()
    assert s["examples"] == 1


def test_reject_keeps_decision(prefs_state):
    rule = prefs_state.capture_feedback("T-9", "неверное предложение")["rule"]
    prefs_state.decide_rule(rule["rule_id"], "reject", by="owner")
    rules = prefs_state.list_rules()
    assert rules[0]["status"] == "rejected"
    assert rules[0]["approved_by"] == "owner"
    assert prefs_state.match_rules(tags=[])["applied"] == []


def test_usage_recording(prefs_state):
    rule = prefs_state.capture_feedback("T-10", "отвечай кратко")["rule"]
    prefs_state.decide_rule(rule["rule_id"], "approve")
    prefs_state.record_usage(rule["rule_id"], "T-10", reason="matched")
    u = prefs_state.rule_usage(rule["rule_id"])
    assert u["total"] == 1 and u["usage"][0]["task_id"] == "T-10"


def test_secrets_not_saved(prefs_state):
    res = prefs_state.capture_feedback("T-11", "token=ghp_abcdefabcdefabcdef значение")
    assert res.get("error")
    assert prefs_state.stats()["examples"] == 0


# --- интеграция: сквозной сценарий через API ----------------------------------

def test_e2e_scenario(client):
    # 1) задача с тегом команды + уточнение владельца с предпочтением
    tid = _mk_task(client, tags=["oms-team"])
    r = client.post(f"/api/tasks/{tid}/note",
                    json={"text": "для этой команды отвечай кратко"})
    assert r.status_code == 200
    # 2) появилось предложение
    props = client.get("/api/learning/proposals").json()["proposals"]
    assert len(props) == 1
    assert props[0]["example"]["task_id"] == tid
    rule_id = props[0]["rule"]["rule_id"]
    # 3) правило до approve не применяется к задачам
    m = client.get(f"/api/learning/rules/for-task/{tid}").json()
    assert m["applied"] == []
    # 4) approve с правкой текста и скоупа
    r = client.post(f"/api/learning/rules/{rule_id}/approve",
                    json={"text": "для oms-team: отвечай кратко",
                          "scope": {"tags": ["oms-team"], "project": "oms"}})
    assert r.status_code == 200
    # 5) применимо к задаче с тегом, использование записано
    m = client.get(f"/api/learning/rules/for-task/{tid}").json()
    assert [x["rule_id"] for x in m["applied"]] == [rule_id]
    u = client.get(f"/api/learning/rules/{rule_id}/usage").json()
    assert u["total"] >= 1
    # 6) idempotency: повторная отправка того же уточнения не создаёт дубль
    client.post(f"/api/tasks/{tid}/note",
                json={"text": "для этой команды отвечай кратко"})
    props2 = client.get("/api/learning/proposals").json()["proposals"]
    assert len(props2) == 0  # то же правило, дубль-примера нет
    # 7) disable исключает из применений
    client.post(f"/api/learning/rules/{rule_id}/disable", json={})
    m = client.get(f"/api/learning/rules/for-task/{tid}").json()
    assert m["applied"] == []


def test_explicit_preference_scoped_and_removable(prefs_state):
    rule = preferences.remember("Пиши коротко", ["дежурство"])
    assert not preferences.match_rules([])["applied"]
    assert preferences.match_rules(["дежурство"])["applied"] == [rule]
    preferences.delete_rule(rule["rule_id"])
    assert not preferences.match_rules(["дежурство"])["applied"]
    with pytest.raises(ValueError):
        preferences.remember("password = xxx", [])


def test_preference_included_only_when_applicable_and_enabled(prefs_state, monkeypatch):
    rule = preferences.remember("Приложи ссылку на задачу", ["дежурство"])
    task = {"id": "T001", "tags": ["дежурство"]}
    assert not preferences.prompt_context({"id": "T002", "tags": []})
    assert rule["text"] in preferences.prompt_context(task, "run-1")
    assert preferences.rule_usage(rule["rule_id"])["usage"][0]["run_id"] == "run-1"
    monkeypatch.setattr(config, "PREFERENCES_ENABLED", False)
    assert not preferences.prompt_context(task)
