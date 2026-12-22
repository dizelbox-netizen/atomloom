import json
import os
from datetime import datetime, timedelta, timezone

import pytest

from server import agent, config, context, knowledge, memory, store


@pytest.fixture(autouse=True)
def isolated_memory(tmp_path, monkeypatch):
    for name in ("TASKS", "META", "RUNTIME", "KNOWLEDGE", "CONTEXT", "INBOX", "SKILLS"):
        path = tmp_path / name.lower()
        path.mkdir()
        monkeypatch.setattr(config, name, path)


def entry(**fields):
    data = {"scope": "project:oms", "title": "Архивирование заказов",
            "body": "Заказы архивируются по терминальному статусу",
            "source": "https://example.test/orders"}
    data.update(fields)
    made = knowledge.create(data)
    knowledge.decide(made["id"], "validate")
    return knowledge.get(made["id"])


def legacy(name, *, status="validated", scope="global", body="Архивирование заказов", **meta):
    fields = {"status": status, "scope": scope, "title": name, **meta}
    metadata = "\n".join(f"{k}: {json.dumps(v, ensure_ascii=False)}" for k, v in fields.items())
    text = "---\n" + metadata
    path = config.KNOWLEDGE / (name + ".md")
    path.write_text(text + "\n---\n\n" + body, encoding="utf-8")
    return path


def test_provenance_review_and_constraints_survive_disk_roundtrip():
    now = datetime.now(timezone.utc)
    e = entry(checked_at=now.isoformat(), valid_until=(now + timedelta(days=1)).isoformat(),
              refs=["https://example.test/source"], constraints=["Не публиковать результаты"])
    assert e["reviewed"]
    assert e["decided_by"] == "owner"
    got = next(x for x in memory.read("project", scope="oms") if x["id"] == e["id"])
    assert got["confidence"] == "validated"
    assert got["requires_verification"] is False
    assert got["scope"] == "project:oms"
    assert got["constraints"] == ["Не публиковать результаты"]
    assert got["provenance"]["source"] == "https://example.test/orders"
    assert got["provenance"]["checked_at"] == now.isoformat()
    assert "history" not in got


def test_agent_search_uses_current_owner_decision_and_ignores_old_reports():
    legacy("Логистика", body="Маршрутизация перемещений")
    legacy("Рассылка", body="Рассылка дайджестов")
    task = {"id": "task", "text": "Разобраться\n\n## Уточнения\n- [агент] Рассылка дайджестов",
            "notes": ["[статус] Рассылка", "[агент] Рассылка дайджестов",
                      "[обсуждение] Рассылка", "[решение] Маршрутизация перемещений"]}
    query = context.task_query(task)
    assert "Маршрутизация" in query and "Рассылка" not in query
    assert [row["title"] for row in context.relevant_for_task(task)] == ["Логистика"]


def test_agent_query_bounds_long_notes_and_keeps_the_last_condition():
    task = {"text": "Задача", "tags": ["отчёт"], "intent": {"goal": "Проверить отправку"},
            "notes": ["[объём] Подготовить " + "пример " * 2000 + "только черновик"]}
    query = context.task_query(task)
    assert query.startswith("Задача Проверить отправку отчёт Подготовить")
    assert query.endswith("только черновик") and len(query) < 700


def test_validated_without_primary_source_stays_visible_but_unverified():
    e = entry(source="memory:agent")
    collected = next(x for x in knowledge.collect(["project:oms"]) if x["id"] == e["id"])
    assert collected["status"] == "validated"
    assert collected["confidence"] == "unverified"
    assert collected["requires_verification"] is True
    recalled = next(x for x in knowledge.recall("архивирование заказов") if x["id"] == e["id"])
    assert "Непроверено" in recalled["snippet"]
    assert "нет первоисточника" in recalled["warning"]
    assert memory.read("project", scope="oms")[0]["confidence"] == "unverified"


@pytest.mark.parametrize("status", ["rejected", "superseded", "archived"])
def test_legacy_status_is_respected_by_every_agent_read_path(status):
    legacy("hidden", status=status)
    assert knowledge.recall("архивирование заказов") == []
    assert knowledge.collect([]) == []
    assert context.relevant_for_task({"id": "task", "text": "архивирование заказов"}) == []
    hits = context.search("архивирование заказов")
    assert hits and hits[0]["status"] == status
    assert hits[0]["requires_verification"] is True


@pytest.mark.parametrize("scope", ["personal:preferences", "personal", " Personal:preferences "])
def test_personal_legacy_is_not_implicitly_shared_with_agent(scope):
    legacy("private", scope=scope)
    assert knowledge.recall("архивирование заказов") == []
    assert knowledge.collect([]) == []
    assert knowledge.collect([scope]) == []
    if scope == scope.strip():
        assert knowledge.collect([scope], actor="owner")
    assert memory.read("project", scope="oms") == []
    assert context.relevant_for_task({"id": "task", "text": "архивирование заказов"}) == []
    assert context.search("архивирование заказов")[0]["scope"] == scope


def test_undocumented_legacy_is_not_duplicated_or_promoted_to_fact():
    legacy("old-notes")
    hits = knowledge.recall("архивирование заказов", limit=10)
    assert len(hits) == 1
    assert hits[0]["confidence"] == "unverified"
    assert hits[0]["requires_verification"] is True
    assert "нет первоисточника" in hits[0]["warning"]
    assert "нет даты" in hits[0]["warning"]


def test_recall_uses_relevant_passage_and_preserves_its_source():
    body = ("Общие заметки о проекте без нужных подробностей. " * 40
            + "\nТерминальное архивирование заказов выполняется после двух лет.")
    legacy("archive-notes", body=body, source="https://example.test/archive", created="2026-11-17")
    hit = knowledge.recall("терминальное архивирование заказов")[0]
    assert "Терминальное архивирование" in hit["snippet"]
    assert hit["provenance"]["source"] == "https://example.test/archive"
    assert hit["confidence"] == "validated"


def test_expired_knowledge_requires_review_in_every_read_path():
    expired = (datetime.now(timezone.utc) - timedelta(days=1)).isoformat()
    e = entry(valid_until=expired)
    views = [knowledge.collect(["project:oms"])[0], memory.read("project", scope="oms")[0],
             knowledge.recall("архивирование заказов")[0],
             context.search("архивирование заказов")[0]]
    for view in views:
        assert view["status"] == "validated"
        assert view["confidence"] == "stale"
        assert view["requires_verification"] is True
        assert view["provenance"]["valid_until"] == expired
    assert context.search("архивирование заказов")[0]["freshness"] == "stale"
    assert knowledge.get(e["id"])["status"] == "validated"


def test_status_change_invalidates_cached_retrieval_even_below_max_mtime():
    e = entry()
    p = config.KNOWLEDGE / "entries" / (e["id"] + ".md")
    other = legacy("later-file", body="несвязанные сведения")
    os.utime(p, ns=(2_000_000_000_000_000_000, 2_000_000_000_000_000_000))
    os.utime(other, ns=(2_000_000_010_000_000_000, 2_000_000_010_000_000_000))
    task = {"id": "task", "text": "архивирование заказов"}
    assert context.relevant_for_task(task)
    knowledge.decide(e["id"], "reject")
    os.utime(p, ns=(2_000_000_000_000_000_150, 2_000_000_000_000_000_150))
    assert context.relevant_for_task(task) == []
    assert knowledge.recall(task["text"]) == []
    assert context.search(task["text"])[0]["status"] == "rejected"


@pytest.mark.parametrize("left,right", [("a/b", "ab"), ("x" * 90 + "a", "x" * 90 + "b")])
def test_runtime_memory_roundtrip_and_scope_isolation(left, right):
    memory.write("task", scope=left, key="state", text="левый контекст")
    memory.write("task", scope=right, key="state", text="правый контекст")
    assert "левый контекст" in memory.read("task", scope=left)[0]["line"]
    assert "правый контекст" in memory.read("task", scope=right)[0]["line"]
    assert memory.clear_runtime("task", scope=left) == 1
    assert memory.read("task", scope=left) == []
    assert memory.read("task", scope=right)


def test_runtime_scope_cannot_read_or_delete_an_unrelated_file():
    outside = config.RUNTIME / "victim.md"
    outside.write_text("# чужой контекст\n\n- не удалять", encoding="utf-8")
    (config.RUNTIME / "memory" / "task-x").mkdir(parents=True)
    scope = "x/../../victim"
    assert memory.read("task", scope=scope) == []
    assert memory.clear_runtime("task", scope=scope) == 0
    assert outside.is_file()
    memory.write("task", scope=scope, key="state", text="свой контекст")
    assert "свой контекст" in memory.read("task", scope=scope)[0]["line"]
    assert outside.is_file()


def test_legacy_runtime_migration_checks_scope_and_clear_does_not_resurrect_notes():
    root = config.RUNTIME / "memory"
    root.mkdir()
    legacy_file = root / "task-ab.md"
    legacy_file.write_text("# task memory · a b\n\n- старая заметка\n", encoding="utf-8")
    assert memory.read("task", scope="ab") == []
    assert memory.clear_runtime("task", scope="ab") == 0
    memory.write("task", scope="a b", key="state", text="новая заметка")
    assert len(memory.read("task", scope="a b")) == 2
    assert memory.clear_runtime("task", scope="a b") == 2
    assert memory.read("task", scope="a b") == []


def test_invalid_freshness_date_is_rejected_before_write():
    with pytest.raises(ValueError, match="valid_until"):
        knowledge.create({"title": "x", "valid_until": "не дата"})


def test_future_record_date_does_not_confirm_a_legacy_fact():
    tomorrow = (datetime.now(timezone.utc) + timedelta(days=1)).isoformat()
    legacy("future", source="https://example.test/source", created=tomorrow)
    item = knowledge.collect([])[0]
    assert item["confidence"] == "unverified"
    assert "ещё не наступила" in item["warning"]


def test_sourced_proposal_is_still_marked_unconfirmed_in_recall_snippet():
    knowledge.create({"title": "Архивирование заказов", "body": "Заказы архивируются",
                      "source": "https://example.test/orders"})
    item = knowledge.recall("архивирование заказов")[0]
    assert item["confidence"] == "proposed"
    assert "Непроверено" in item["snippet"]
    assert "ещё не подтверждена" in item["snippet"]


def test_compact_provenance_keeps_complete_urls_and_reports_extra_references():
    long_url = "https://example.test/" + "source/" * 100
    e = entry(source="", refs=[long_url] + [f"https://example.test/{i}" for i in range(6)])
    item = knowledge.collect(["project:oms"])[0]
    assert item["provenance"]["refs"][0] == long_url
    assert len(item["provenance"]["refs"]) == 5
    assert item["provenance"]["refs_total"] == 7
    assert knowledge.get(e["id"])["refs"] == e["refs"]


def test_corrupt_document_does_not_break_recall_of_valid_knowledge():
    made = entry()
    (config.KNOWLEDGE / "broken.md").write_bytes(b"\xff\xfeinvalid")
    (config.KNOWLEDGE / "entries" / "broken.md").write_bytes(b"\xffinvalid")
    assert [x["id"] for x in knowledge.collect(["project:oms"])] == [made["id"]]
    assert [x["id"] for x in knowledge.recall("архивирование заказов")] == [made["id"]]
    assert len(context.relevant_for_task({"id": "task", "text": "архивирование заказов"})) == 1


@pytest.mark.parametrize("field,value", [
    ("refs", [None]), ("refs", [{}]), ("refs", [""]), ("refs", ["   "]),
    ("refs", {"url": "https://example.test/source"}),
    ("source", {"not": "a source"}), ("source", 123), ("source", None),
    ("code_ref", ["no-path"]), ("source_task", ["not-id"]),
])
def test_provenance_types_are_validated_before_storage(field, value):
    with pytest.raises(ValueError, match=field):
        knowledge.create({"title": "Типизированный источник", field: value})


@pytest.mark.parametrize("field,value", [
    ("refs", [None]), ("refs", [{}]), ("refs", ["https://example.test/ok", None]),
    ("refs", {"url": "https://example.test/source"}),
    ("source", {"not": "a source"}), ("source", 123),
    ("code_ref", ["no-path"]), ("source_task", ["not-id"]),
])
def test_malformed_legacy_provenance_is_unverified_even_with_other_valid_source(
        field, value):
    raw = {"status": "validated", "source": "https://example.test/source",
           "created": knowledge._now(), field: value}
    view = knowledge.context_view(raw)
    assert view["confidence"] == "unverified"
    assert view["requires_verification"] is True
    assert "неверный формат" in view["warning"]
    assert all(isinstance(ref, str) and ref not in ("None", "{}")
               for ref in view["provenance"]["refs"])


@pytest.mark.parametrize("source", ["memory:agent", "Memory:agent", " MEMORY:agent "])
def test_synthetic_memory_source_is_not_a_primary_source_in_any_case(source):
    view = knowledge.context_view({"status": "validated", "source": source,
                                   "created": knowledge._now()})
    assert view["confidence"] == "unverified"
    assert "нет первоисточника" in view["warning"]


def test_project_memory_uses_exact_scope_plus_exact_global():
    own = entry(scope="project:oms", title="Свой проект")
    private = entry(scope="project:oms:private", title="Дочерняя область")
    shared = entry(scope="global", title="Общее знание")
    global_child = entry(scope="global:private", title="Дочернее глобальное")
    assert {e["id"] for e in memory.read("project", scope="oms")} == {own["id"], shared["id"]}
    assert private["id"] in {e["id"] for e in knowledge.list_entries(scope="project:oms")}
    assert global_child["id"] not in {e["id"] for e in memory.read("project", scope="oms")}


@pytest.mark.parametrize("confidence", ["unverified", "stale"])
def test_cli_task_prompt_preserves_memory_trust_sources_dates_and_constraints(
        monkeypatch, confidence):
    checked = datetime.now(timezone.utc).isoformat()
    fields = {"checked_at": checked, "constraints": ["Не публиковать результаты"]}
    if confidence == "unverified":
        fields["source"] = ""
    else:
        fields["valid_until"] = (datetime.now(timezone.utc) - timedelta(days=1)).isoformat()
    entry(**fields)
    task = {"id": "task", "text": "Архивирование заказов", "body": "Проверить архивирование"}
    monkeypatch.setattr(store, "read_task", lambda _task_id: task)
    monkeypatch.setattr(agent, "_read_scenario", lambda _attr: "сценарий")
    prompt = agent.task_prompt("task")
    assert "Достоверность: " + confidence in prompt
    assert "Непроверено" in prompt
    assert checked in prompt
    assert "Не публиковать результаты" in prompt
    if confidence == "stale":
        assert "https://example.test/orders" in prompt
        assert "истёк срок актуальности" in prompt
    else:
        assert "нет первоисточника" in prompt


def test_active_rejection_keeps_decision_and_revisit_condition_through_recall_and_prompt(monkeypatch):
    condition = "Все условия перехода отдельно проверены и согласованы владельцем. " * 10
    condition += "Более 5000 активных задач"
    decision_date = "2026-11-01T10:00:00+00:00"
    made = knowledge.create({
        "kind": "rejected", "scope": "global", "title": "Переписать задачи на SQLite",
        "body": "Переписать задачи на SQLite", "source": "task:T-test",
        "decided_by": "Архсовет", "decided_at": decision_date, "revisit_if": condition,
    })
    knowledge.decide(made["id"], "validate", by="owner")
    stored = knowledge.get(made["id"])
    assert stored["decided_by"] == "Архсовет"
    assert stored["decided_at"] == decision_date
    recalled = knowledge.recall("SQLite")[0]
    assert recalled["kind"] == "rejected"
    assert recalled["confidence"] == "validated"
    assert recalled["decided_by"] == "Архсовет"
    assert recalled["revisit_if"] == condition
    assert "Отклонённая рекомендация" in recalled["snippet"]
    assert condition in recalled["snippet"]
    hit = context.search("SQLite")[0]
    assert hit["kind"] == "knowledge"
    assert hit["knowledge_kind"] == "rejected"
    assert hit["fact_status"] == "подтверждённый отказ"
    assert hit["decided_by"] == "Архсовет"
    assert hit["revisit_if"] == condition
    task = {"id": "task", "text": "SQLite", "body": "Проверить необходимость миграции"}
    monkeypatch.setattr(store, "read_task", lambda _task_id: task)
    monkeypatch.setattr(agent, "_read_scenario", lambda _attr: "сценарий")
    prompt = agent.task_prompt("task")
    assert "подтверждённый отказ" in prompt
    assert "Отклонённая рекомендация" in prompt
    assert "Архсовет" in prompt
    assert condition in prompt
