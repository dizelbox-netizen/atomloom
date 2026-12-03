"""Живая карта проектов (промпт 23/30, T1519): извлечение прямых связей,
дедуп рёбер, удалённые сущности, ACL-скоупы, лимиты impact, propose/approve.

Обязательные кейсы промпта: один источник дважды → одно ребро; удалённая
сущность не роняет граф; нет прав на закрытую запись → даже id не виден;
неподтверждённая связь отличается от факта; огромный граф не выдаёт
тысячи узлов сразу.
"""
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

from server import config, decisions, graph_map, knowledge, main, store


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "KNOWLEDGE", tmp_path / "knowledge")
    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS, config.KNOWLEDGE):
        d.mkdir(parents=True, exist_ok=True)
    graph_map.invalidate_cache()


def _task(text, **kw):
    return store.create_task(text=text, **kw)


# --- извлечение связей -------------------------------------------------------

def test_task_frontmatter_edges(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t1 = _task("Основная задача")
    t2 = _task("Связанная", context_links=[t1["id"], "https://example.com/doc"])
    t3 = _task("Дубль", attachments=["2026/11/30/notes.md"])
    store.update_task(t3["id"], duplicate_of=t2["id"])
    skill_task = _task("Прогон навыка", kind="skill", skill="дачи-в-мурыгино")
    edges = graph_map._derive_edges()
    by = lambda fk, tk, rel, tid: [e for e in edges if e["from_"]["id"] == tid
                                   and e["to"]["kind"] == tk
                                   and e["relation"] == rel]
    assert by("task", "task", "relates", t2["id"])[0]["to"]["id"] == t1["id"]
    doc = by("task", "doc", "relates", t2["id"])
    assert doc and doc[0]["to"]["id"] == "https://example.com/doc"
    assert by("task", "doc", "attachment", t3["id"])[0]["to"]["id"] == \
        "2026/11/30/notes.md"
    assert by("task", "task", "duplicate_of", t3["id"])[0]["to"]["id"] == t2["id"]
    assert by("task", "skill", "runs_skill", skill_task["id"])[0]["to"]["id"] == \
        "дачи-в-мурыгино"
    for e in edges:
        assert e["status"] in ("confirmed", "inferred")


def test_knowledge_and_decision_edges(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = _task("Задача по сервису")
    e = knowledge.create(dict(
        scope="service:oms", kind="reference", status="validated",
        title="Правило ретраев", source_task=t["id"], service="oms-go-core",
        code_ref="oms/go/soft/assistant/server", refs=["https://confluence/x"],
        actor="owner"))
    d = decisions.create(dict(
        scope="service:oms", decision_type="accepted", topic="Ретраи через мост",
        reason="проверено на практике", choice="ретраи через мост",
        related_tasks=[t["id"]],
        service="oms-go-core"), actor="owner")
    edges = graph_map._derive_edges()
    dec = [x for x in edges if x["from_"]["kind"] == "decision"]
    assert any(x["relation"] == "decides" and x["to"]["id"] == t["id"]
               for x in dec)
    assert any(x["relation"] == "about_service" and x["to"]["id"] == "oms-go-core"
               for x in dec)
    kn = [x for x in edges if x["from_"]["kind"] == "knowledge"
          and x["from_"]["id"] == e["id"]]
    assert any(x["relation"] == "sourced_from" and x["to"]["id"] == t["id"]
               for x in kn)
    assert any(x["relation"] == "touches_code" for x in kn)
    assert any(x["relation"] == "refs" for x in kn)
    assert any(x["relation"] == "about_service" for x in kn)


def test_supersedes_and_dependency_edges(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    old = knowledge.create(dict(scope="global", kind="reference",
                                title="Старое правило", actor="owner"))
    new = knowledge.create(dict(scope="global", kind="reference",
                                title="Новое правило", supersedes=old["id"],
                                dependency_refs=[old["id"]], actor="owner"))
    edges = graph_map._derive_edges()
    out = [x for x in edges if x["from_"]["id"] == new["id"]]
    assert any(x["relation"] == "supersedes" and x["to"]["id"] == old["id"]
               for x in out)
    assert any(x["relation"] == "depends_on" and x["to"]["id"] == old["id"]
               for x in out)


def test_service_mention_from_tag_is_inferred(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    knowledge.create(dict(scope="service:oms-go-core", kind="reference",
                          title="Заметка", service="oms-go-core",
                          status="validated", actor="owner"))
    t = _task("Задача", tags=["oms-go-core"])
    edges = [e for e in graph_map._derive_edges()
             if e["relation"] == "mentions_service"]
    assert len(edges) == 1
    assert edges[0]["to"]["id"] == "oms-go-core"
    assert edges[0]["status"] == "inferred"
    assert edges[0]["confidence"] < 1.0


# --- дедуп и ручные рёбра ----------------------------------------------------

def test_propose_dedup_same_fact_one_edge(tmp_path, monkeypatch):
    # один источник дважды → одно ребро (промпт, раздел 7)
    _prep(tmp_path, monkeypatch)
    ref = dict(kind="task", id="2026-11-30-T001")
    e1 = graph_map.propose_edge(ref, dict(kind="service", id="svc"),
                                "mentions_service", note="раз")
    e2 = graph_map.propose_edge(ref, dict(kind="service", id="svc"),
                                "mentions_service", note="два")
    assert e1["edge_id"] == e2["edge_id"]
    assert e1["status"] == "proposed"


def test_propose_then_approve(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    e = graph_map.propose_edge(dict(kind="task", id="2026-11-30-T001"),
                               dict(kind="service", id="svc"), "mentions_service")
    assert e["status"] == "proposed"
    out = graph_map.approve_edge(e["edge_id"], by="owner", approve=True)
    assert out["status"] == "confirmed"
    assert graph_map.approve_edge(e["edge_id"], by="owner", approve=False)["status"] == "rejected"


def test_propose_validates_relation_and_refs():
    with pytest.raises(ValueError):
        graph_map.propose_edge(dict(kind="task", id="x"),
                               dict(kind="service", id="y"), "нет такой связи")
    with pytest.raises(ValueError):
        graph_map.propose_edge(dict(kind="task"),
                               dict(kind="service", id="y"), "relates")


# --- ACL ---------------------------------------------------------------------

def test_personal_knowledge_hidden_from_agent(tmp_path, monkeypatch):
    # нет прав на закрытый документ → даже название/идентификатор не появляются
    _prep(tmp_path, monkeypatch)
    t = _task("Задача владельца")
    knowledge.create(dict(scope="personal:preferences", kind="reference",
                          title="Личное правило владельца",
                          source_task=t["id"], actor="owner"))
    edges_owner = graph_map.neighbors("task", t["id"], viewer="owner")
    edges_agent = graph_map.neighbors("task", t["id"], viewer="agent")
    assert any(e["relation"] == "sourced_from" for e in edges_owner["edges"])
    assert not any(e["relation"] == "sourced_from" for e in edges_agent["edges"])
    assert not any("Личное" in json_dumps(e) for e in edges_agent["edges"])


def json_dumps(obj):
    import json
    return json.dumps(obj, ensure_ascii=False)


def test_acl_entry_hidden_from_actor_not_in_list(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = _task("Задача")
    knowledge.create(dict(scope="project:secret", kind="reference",
                          title="Закрытая заметка проекта", acl=["claude"],
                          source_task=t["id"], actor="owner"))
    agent_view = graph_map.neighbors("task", t["id"], viewer="codex")
    assert not any(e["relation"] == "sourced_from" for e in agent_view["edges"])
    claude_view = graph_map.neighbors("task", t["id"], viewer="claude")
    assert any(e["relation"] == "sourced_from" for e in claude_view["edges"])


# --- устойчивость ------------------------------------------------------------

def test_deleted_entity_does_not_crash(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t1 = _task("Скоро удалённая")
    t2 = _task("Живая задача", context_links=[t1["id"]])
    # удаляем файл задачи t1 (цель связи) — ребро остаётся, граф не падает
    found = list(config.TASKS.rglob("%s.md" % t1["id"]))
    assert found, "файл задачи должен существовать"
    found[0].unlink()
    graph_map.invalidate_cache()
    out = graph_map.neighbors("task", t2["id"], viewer="owner")
    assert out["exists"] is True
    print("EDGES:", out["edges"])
    edge = [e for e in out["edges"] if e["relation"] == "relates"][0]
    assert edge["target_missing"] is True
    assert "(задача удалена)" in edge["to_label"]
    # и impact от удалённой сущности не падает
    imp = graph_map.impact("task", t1["id"], viewer="owner")
    assert imp["exists"] is False
    # удалённая запись знаний: ребро о ней исчезает, исключения нет
    k = knowledge.create(dict(scope="global", kind="reference",
                              title="Заметка", source_task=t2["id"],
                              actor="owner"))
    graph_map.invalidate_cache()
    assert any(e["relation"] == "sourced_from"
               for e in graph_map.neighbors("task", t2["id"])["edges"])
    (config.KNOWLEDGE / "entries" / (k["id"] + ".md")).unlink()
    graph_map.invalidate_cache()
    assert not any(e["relation"] == "sourced_from"
                   for e in graph_map.neighbors("task", t2["id"])["edges"])


def test_impact_limits(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    svc = "svc-big"
    knowledge.create(dict(scope="service:" + svc, kind="reference",
                          title="з", service=svc, status="validated",
                          actor="owner"))
    tasks = [_task("Задача %d" % i, tags=[svc]) for i in range(30)]
    imp = graph_map.impact("service", svc, depth=1, max_nodes=10)
    assert imp["counts"]["nodes"] <= 10
    assert imp["truncated"] is True
    full = graph_map.impact("service", svc, depth=1, max_nodes=200)
    assert full["counts"]["nodes"] == len(tasks) + 1  # 30 задач + запись знаний
    with pytest.raises(ValueError):
        graph_map.impact("service", svc, depth="abc")


def test_impact_reverse_reachability_depth(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = _task("Корневая задача")
    d = decisions.create(dict(scope="global", decision_type="accepted",
                              topic="Решение", reason="так решено", choice="делать так",
                              related_tasks=[t["id"]]), actor="owner")
    imp = graph_map.impact("task", t["id"], depth=3)
    kinds_ids = [(a["kind"], a["id"]) for a in imp["affected"]]
    assert ("decision", d["id"]) in kinds_ids
    assert imp["affected"][0]["depth"] == 1


# --- API ---------------------------------------------------------------------

def test_api_neighbors_and_impact(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = _task("API-задача", kind="skill", skill="какой-то-навык")
    client = TestClient(main.app)
    r = client.get("/api/graph/neighbors",
                   params=dict(kind="task", id=t["id"]))
    assert r.status_code == 200
    data = r.json()
    assert any(e["relation"] == "runs_skill" for e in data["edges"])
    r = client.get("/api/graph/impact",
                   params=dict(kind="skill", id="какой-то-навык"))
    assert r.status_code == 200
    assert any(a["id"] == t["id"] for a in r.json()["affected"])


def test_api_bad_kind_and_disabled(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    client = TestClient(main.app)
    assert client.get("/api/graph/neighbors",
                      params=dict(kind="нет", id="x")).status_code == 400
    monkeypatch.setattr(config, "GRAPH_ENABLED", False)
    assert client.get("/api/graph/neighbors",
                      params=dict(kind="task", id="x")).status_code == 404


def test_api_propose_approve_flow(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = _task("Задача для связи")
    client = TestClient(main.app)
    r = client.post("/api/graph/edges/propose", json=dict(
        **{"from": dict(kind="task", id=t["id"])},
        **{"to": dict(kind="service", id="svc-x")},
        relation="mentions_service", note="встречается в тексте"))
    assert r.status_code == 200
    edge = r.json()
    assert edge["status"] == "proposed"
    # proposed не равен confirmed: в neighbors статус различим
    data = client.get("/api/graph/neighbors",
                      params=dict(kind="task", id=t["id"])).json()
    by_id = [e for e in data["edges"] if e["edge_id"] == edge["edge_id"]][0]
    assert by_id["status"] == "proposed"
    # подтверждает только владелец
    r = client.post("/api/graph/edges/%s/approve" % edge["edge_id"],
                    json=dict(approve=True, by="agent"))
    assert r.status_code == 403
    r = client.post("/api/graph/edges/%s/approve" % edge["edge_id"],
                    json=dict(approve=True, by="owner"))
    assert r.status_code == 200
    assert r.json()["status"] == "confirmed"
    assert client.post("/api/graph/edges/no-such/approve",
                       json=dict(approve=True)).status_code == 404


def test_api_e2e_service_change_scenario(tmp_path, monkeypatch):
    """Сквозной сценарий: изменился сервис — карта показывает затронутые
    задачи, решения и скилы (только чтение)."""
    _prep(tmp_path, monkeypatch)
    svc = "oms-go-service-core"
    knowledge.create(dict(scope="service:" + svc, kind="reference",
                          title="Особенности деплоя", service=svc,
                          status="validated", actor="owner"))
    t1 = _task("Починить деградацию", tags=[svc])
    t2 = _task("Прогон навыка мониторинга", kind="skill",
               skill="deploy-assistant", tags=[svc])
    decisions.create(dict(scope="service:" + svc, decision_type="accepted",
                          topic="Ретраи через мост", reason="стабильнее", choice="ретраи через мост",
                          related_tasks=[t1["id"]], service=svc), actor="owner")
    client = TestClient(main.app)
    imp = client.get("/api/graph/impact",
                     params=dict(kind="service", id=svc, depth=2)).json()
    affected = dict(((a["kind"], a["id"]), a) for a in imp["affected"])
    assert ("task", t1["id"]) in affected
    assert ("task", t2["id"]) in affected
    assert any(k == "decision" for k, _ in affected)
    assert any(k == "knowledge" for k, _ in affected)
    # переход от задачи к решению и источнику
    nb = client.get("/api/graph/neighbors",
                    params=dict(kind="task", id=t1["id"])).json()
    rel = dict((e["relation"], e) for e in nb["edges"])
    assert "mentions_service" in rel and "sourced_from" not in rel


def test_schedule_parent_skill_prefix(tmp_path, monkeypatch):
    # schedule_parent вида "skill:<имя>" — ссылка на навык, не на задачу
    _prep(tmp_path, monkeypatch)
    t = _task("Прогон", kind="skill", skill="deploy-assistant")
    store.update_task(t["id"], schedule_parent="skill:deploy-assistant")
    edges = graph_map._derive_edges()
    out = [e for e in edges if e["relation"] == "schedule_of"]
    assert len(out) == 1
    assert out[0]["to"]["kind"] == "skill"
    assert out[0]["to"]["id"] == "deploy-assistant"


def test_duplicate_frontmatter_value_one_edge(tmp_path, monkeypatch):
    # обязательный кейс промпта: один источник дважды → одно ребро,
    # распространяется и на производные рёбра (F002 ревью T1603)
    _prep(tmp_path, monkeypatch)
    t = _task("Задача", context_links=["2026/11/30/notes.md",
                                       "2026/11/30/notes.md"])
    edges = graph_map._derive_edges()
    rel = [e for e in edges if e["from_"]["id"] == t["id"]
           and e["relation"] == "relates"]
    assert len(rel) == 1
    assert len({e["edge_id"] for e in edges}) == len(edges)
