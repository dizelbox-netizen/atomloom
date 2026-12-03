"""Тесты контактов и Relationship Context (промпт 11/30, волна P1, T1509).

Обязательные сценарии промпта (раздел 7): два разных человека с одним
именем не объединяются; корпоративная роль не видит личный контакт;
старая неподтверждённая договорённость помечена устаревшей; удалённый
источник больше не используется; карточка показывает только факты
с источниками. Плюс валидация, merge/split с аудитом, scope-изоляция.
"""
from datetime import datetime, timedelta, timezone

import pytest

from server import config, contacts


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "STATE", tmp_path)
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    (tmp_path / "tasks").mkdir(parents=True, exist_ok=True)
    contacts._LOCK.acquire()
    contacts._LOCK.release()
    yield


def _task_file(task_id: str, text: str, status: str = "open") -> None:
    """Файл задачи в tmp-хранилище (плоский путь — id без даты)."""
    p = config.TASKS / f"{task_id}.md"
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(
        f"---\nid: {task_id}\nstatus: {status}\ntags: []\n---\n\n"
        f"## Что нужно сделать\n\n{text}\n",
        encoding="utf-8")


def _iso(days_ago: float = 0.0) -> str:
    dt = datetime.now(timezone.utc) - timedelta(days=days_ago)
    return dt.strftime("%Y-%m-%dT%H:%M:%S+00:00")


# --- создание и валидация ------------------------------------------------------

def test_create_contact_ok(tmp_path, monkeypatch):
    for _ in _prep(tmp_path, monkeypatch):
        pass
    c = contacts.create_contact(dict(
        scope="personal", display_name="Иван Петров",
        identifiers=["email:ivan@corp.ru", "handle:ivanp"]), actor="owner")
    assert c["scope"] == "personal"
    assert c["schema_version"] == 1
    assert c["id"].startswith("c-")
    back = contacts.get_contact(c["id"], actor="owner")
    assert back is not None
    assert back["identifiers"] == ["email:ivan@corp.ru", "handle:ivanp"]


def test_create_contact_validation_errors(tmp_path, monkeypatch):
    for _ in _prep(tmp_path, monkeypatch):
        pass
    with pytest.raises(ValueError):
        contacts.create_contact(dict(display_name="x"))  # нет identifiers
    with pytest.raises(ValueError):
        contacts.create_contact(dict(identifiers=["email:a@b.c"]))  # нет имени
    with pytest.raises(ValueError):
        contacts.create_contact(dict(display_name="x",
                                     identifiers=["ivan"]))  # не email:/handle:
    with pytest.raises(ValueError):
        contacts.create_contact(dict(display_name="x", scope="секрет",
                                     identifiers=["email:a@b.c"]))


def test_same_name_contacts_are_not_merged_automatically(tmp_path, monkeypatch):
    for _ in _prep(tmp_path, monkeypatch):
        pass
    a = contacts.create_contact(dict(display_name="Анна Смирнова",
                                     identifiers=["email:anna1@corp.ru"]))
    b = contacts.create_contact(dict(display_name="Анна Смирнова",
                                     identifiers=["email:anna2@corp.ru"]))
    assert a["id"] != b["id"]
    listed = contacts.list_contacts(q="Анна Смирнова")
    assert len(listed) == 2  # одноимённые остаются двумя контактами
    assert not a.get("merged_into") and not b.get("merged_into")
    assert not a.get("merge_history") and not b.get("merge_history")


# --- ACL / scope ---------------------------------------------------------------

def test_personal_scope_hidden_from_non_owner(tmp_path, monkeypatch):
    for _ in _prep(tmp_path, monkeypatch):
        pass
    c = contacts.create_contact(dict(scope="personal", display_name="Личное",
                                     identifiers=["email:me@home.ru"]),
                                actor="owner")
    assert contacts.get_contact(c["id"], actor="owner") is not None
    assert contacts.get_contact(c["id"], actor="assistant-role") is None
    assert contacts.list_contacts(actor="assistant-role") == []


def test_project_scope_acl(tmp_path, monkeypatch):
    for _ in _prep(tmp_path, monkeypatch):
        pass
    c = contacts.create_contact(dict(scope="project:oms",
                                     display_name="Коллега OMS",
                                     identifiers=["email:col@corp.ru"],
                                     acl=["dev1", "dev2"]))
    assert contacts.get_contact(c["id"], actor="dev1") is not None
    assert contacts.get_contact(c["id"], actor="dev3") is None
    # владелец видит всё
    assert contacts.get_contact(c["id"], actor="owner") is not None
    # контекст тоже закрыт
    with pytest.raises(LookupError):
        contacts.context_card(c["id"], actor="dev3")


# --- факты ---------------------------------------------------------------------

def test_fact_requires_source_ref(tmp_path, monkeypatch):
    for _ in _prep(tmp_path, monkeypatch):
        pass
    c = contacts.create_contact(dict(display_name="Иван",
                                     identifiers=["email:ivan@corp.ru"]))
    cid = c["id"]
    with pytest.raises(ValueError):
        contacts.add_fact(cid, dict(kind="fact", text="без источника"))
    with pytest.raises(ValueError):
        contacts.add_fact(cid, dict(kind="fact", text="x",
                                    source_ref="email://письмо"))  # не task:
    f = contacts.add_fact(cid, dict(kind="commitment", text="отправит отчёт",
                                    source_ref="task:T001"))
    assert f["status"] == "active"


def test_card_shows_only_sourced_facts(tmp_path, monkeypatch):
    for _ in _prep(tmp_path, monkeypatch):
        pass
    c = contacts.create_contact(dict(display_name="Иван",
                                     identifiers=["email:ivan@corp.ru"]))
    cid = c["id"]
    _task_file("T001", "Подготовить отчёт, срок — пятница")
    f = contacts.add_fact(cid, dict(kind="fact", text="Работает в OMS",
                                    source_ref="task:T001"))
    card = contacts.context_card(cid, actor="owner")
    assert len(card["facts"]) == 1
    assert card["facts"][0]["fact_id"] == f["id"]
    assert card["facts"][0]["availability"] == "ok"
    assert card["active_facts"] == card["facts"]
    # source_ref в карточке есть у каждого факта
    for e in card["facts"]:
        assert e["source_ref"].startswith("task:")


def test_stale_fact_marked_not_deleted(tmp_path, monkeypatch):
    for _ in _prep(tmp_path, monkeypatch):
        pass
    c = contacts.create_contact(dict(display_name="Иван",
                                     identifiers=["email:ivan@corp.ru"]))
    cid = c["id"]
    _task_file("T001", "Сделать")
    old = (datetime.now(timezone.utc)
           - timedelta(days=contacts._FACT_TTL_DAYS + 5))
    f = contacts.add_fact(cid, dict(
        kind="commitment", text="старое обещание", source_ref="task:T001",
        observed_at=old.strftime("%Y-%m-%dT%H:%M:%S+00:00")))
    card = contacts.context_card(cid, actor="owner")
    entry = next(e for e in card["facts"] if e["fact_id"] == f["id"])
    assert entry["availability"] == "stale"
    assert entry["status"] == "stale"
    assert f["id"] not in [x["fact_id"] for x in card["active_facts"]]
    # статус сохранён в файле (пометка, не удаление)
    facts = contacts.list_facts(cid, actor="owner")
    assert len(facts) == 1 and facts[0]["status"] == "stale"


def test_removed_source_fact_unavailable(tmp_path, monkeypatch):
    for _ in _prep(tmp_path, monkeypatch):
        pass
    c = contacts.create_contact(dict(display_name="Иван",
                                     identifiers=["email:ivan@corp.ru"]))
    cid = c["id"]
    _task_file("T404", "Источник")
    f = contacts.add_fact(cid, dict(kind="fact", text="факт из задачи",
                                    source_ref="task:T404"))
    assert contacts.context_card(cid, actor="owner")["facts"][0][
        "availability"] == "ok"
    # источник удалён
    (config.TASKS / "T404.md").unlink()
    card = contacts.context_card(cid, actor="owner")
    entry = next(e for e in card["facts"] if e["fact_id"] == f["id"])
    assert entry["availability"] == "unavailable"
    assert f["id"] not in [x["fact_id"] for x in card["active_facts"]]


def test_card_aggregates_commitments_topics_questions(tmp_path, monkeypatch):
    for _ in _prep(tmp_path, monkeypatch):
        pass
    c = contacts.create_contact(dict(display_name="Иван",
                                     identifiers=["email:ivan@corp.ru"]))
    cid = c["id"]
    _task_file("T101", "Написать ivan@corp.ru: отправить документ, срок — вторник")
    _task_file("T102", "ivan@corp.ru: обсудили переезд кластера", status="done")
    _task_file("T103", "ivan@corp.ru: какой дедлайн по отчёту?")
    for tid in ("T101", "T102", "T103"):
        contacts.add_fact(cid, dict(kind="topic", text=f"см. {tid}",
                                    source_ref=f"task:{tid}"))
    card = contacts.context_card(cid, actor="owner")
    assert any(t["task_id"] == "T101" for t in card["commitments"])
    assert any(t["task_id"] == "T102" for t in card["topics"])
    assert any(t["task_id"] == "T103" for t in card["questions"])


# --- merge / split -------------------------------------------------------------

def test_merge_requires_confirm(tmp_path, monkeypatch):
    for _ in _prep(tmp_path, monkeypatch):
        pass
    a = contacts.create_contact(dict(display_name="A",
                                     identifiers=["email:a@x.ru"]))
    b = contacts.create_contact(dict(display_name="B",
                                     identifiers=["email:b@x.ru"]))
    with pytest.raises(ValueError):
        contacts.merge_contacts(a["id"], b["id"], confirm=False)
    # после отказа оба остаются активными
    assert len(contacts.list_contacts()) == 2


def test_merge_moves_identifiers_and_facts_with_audit(tmp_path, monkeypatch):
    for _ in _prep(tmp_path, monkeypatch):
        pass
    primary = contacts.create_contact(dict(display_name="Анна Смирнова",
                                           identifiers=["email:anna1@corp.ru"]))
    other = contacts.create_contact(dict(display_name="Анна Смирнова",
                                         identifiers=["email:anna2@corp.ru"]))
    _task_file("T010", "Задача Анны 2")
    f = contacts.add_fact(other["id"], dict(kind="commitment",
                                            text="обещала помочь",
                                            source_ref="task:T010"))
    merged = contacts.merge_contacts(primary["id"], other["id"],
                                     actor="owner", confirm=True)
    assert "email:anna2@corp.ru" in merged["identifiers"]
    # факты переехали
    assert contacts.list_facts(other["id"], actor="owner") == []
    assert contacts.list_facts(primary["id"], actor="owner")[0]["id"] == f["id"]
    # other скрыт из списка и помечен
    assert contacts.get_contact(other["id"], actor="owner") is not None
    assert contacts.get_contact(other["id"], actor="owner")["merged_into"] == \
        primary["id"]
    listed = contacts.list_contacts(q="Анна Смирнова")
    assert len(listed) == 1 and listed[0]["id"] == primary["id"]
    # аудит в merge_history обеих записей
    assert any(h.get("merged") == other["id"]
               for h in contacts.get_contact(primary["id"], actor="owner")
               ["merge_history"])
    assert any(h.get("merged_into") == primary["id"]
               for h in contacts.get_contact(other["id"], actor="owner")
               ["merge_history"])
    # повторный merge — ошибка 409/ValueError (idempotency)
    with pytest.raises(ValueError):
        contacts.merge_contacts(primary["id"], other["id"],
                                confirm=True)


def test_split_unmerges_with_history(tmp_path, monkeypatch):
    for _ in _prep(tmp_path, monkeypatch):
        pass
    primary = contacts.create_contact(dict(display_name="Анна Смирнова",
                                           identifiers=["email:anna1@corp.ru"]))
    other = contacts.create_contact(dict(display_name="Анна Смирнова",
                                         identifiers=["email:anna2@corp.ru"]))
    contacts.merge_contacts(primary["id"], other["id"], confirm=True)
    with pytest.raises(ValueError):
        contacts.split_contact(primary["id"], ["email:anna2@corp.ru"],
                               confirm=False)  # без подтверждения
    new = contacts.split_contact(primary["id"], ["email:anna2@corp.ru"],
                                 actor="owner", confirm=True)
    assert new["identifiers"] == ["email:anna2@corp.ru"]
    assert any(h.get("split_from") == primary["id"]
               for h in new["merge_history"])
    assert contacts.get_contact(primary["id"], actor="owner")[
        "identifiers"] == ["email:anna1@corp.ru"]
    # split не заново объединяет: два активных контакта
    assert len(contacts.list_contacts()) == 2


def test_split_unknown_identifier_fails(tmp_path, monkeypatch):
    for _ in _prep(tmp_path, monkeypatch):
        pass
    c = contacts.create_contact(dict(display_name="A",
                                     identifiers=["email:a@x.ru"]))
    with pytest.raises(ValueError):
        contacts.split_contact(c["id"], ["email:нет@x.ru"], confirm=True)


# --- интеграция с задачами -----------------------------------------------------

def test_task_matches_by_contacts_field_and_identifiers(tmp_path, monkeypatch):
    for _ in _prep(tmp_path, monkeypatch):
        pass
    c = contacts.create_contact(dict(display_name="Иван Петров",
                                     identifiers=["email:ivan@corp.ru"]))
    # по email в тексте
    _task_file("T201", "Написать на ivan@corp.ru про релиз")
    # по contacts-полю
    p = config.TASKS / "T202.md"
    p.write_text("---\nid: T202\nstatus: open\ncontacts: [\"Иван Петров\"]\n"
                 "---\n\n## Что нужно сделать\n\nСозвон\n", encoding="utf-8")
    matched = contacts._task_matches_contact(
        dict(text="Написать на ivan@corp.ru про релиз", notes=[]), c)
    assert matched
    task2 = contacts._read(p)
    assert contacts._task_matches_contact(task2, c)
    # чужая задача не матчится
    _task_file("T203", "Позвонить Марии")
    assert not contacts._task_matches_contact(
        dict(text="Позвонить Марии", notes=[]), c)


def test_restart_survives_state(tmp_path, monkeypatch):
    """Контакты и факты переживают «перезапуск» — читаются из файлов."""
    for _ in _prep(tmp_path, monkeypatch):
        pass
    c = contacts.create_contact(dict(display_name="Иван",
                                     identifiers=["email:ivan@corp.ru"]))
    _task_file("T301", "Сделать")
    contacts.add_fact(c["id"], dict(kind="fact", text="проверка",
                                    source_ref="task:T301"))
    # файлы на месте и перечитываются заново (эмуляция рестарта)
    listed = contacts.list_contacts()
    assert len(listed) == 1
    card = contacts.context_card(c["id"], actor="owner")
    assert len(card["active_facts"]) == 1


# --- E2E через API (сквозной сценарий промпта, раздел 8) ----------------------

def test_api_e2e_create_task_context_merge_split(tmp_path, monkeypatch):
    """TestClient: создать контакты → задача с обязательством → context →
    merge → split. Один сквозной сценарий с изолированным state."""
    for _ in _prep(tmp_path, monkeypatch):
        pass
    from fastapi.testclient import TestClient
    from server import main

    with TestClient(main.app) as c:
        # два одноимённых контакта — не объединяются автоматически
        r1 = c.post("/api/contacts", json=dict(
            display_name="Анна Смирнова", identifiers=["email:anna1@corp.ru"]))
        r2 = c.post("/api/contacts", json=dict(
            display_name="Анна Смирнова", identifiers=["email:anna2@corp.ru"]))
        assert r1.status_code == 200 and r2.status_code == 200
        id1, id2 = r1.json()["entry"]["id"], r2.json()["entry"]["id"]
        assert id1 != id2

        # список и поиск
        r = c.get("/api/contacts", params={"q": "Анна Смирнова"})
        assert r.status_code == 200 and len(r.json()["entries"]) == 2

        # задача-источник с обязательством и упоминанием email
        _task_file("E201", "Написать anna1@corp.ru: обещала отправить отчёт")

        # факт с source_ref
        r = c.post(f"/api/contacts/{id1}/facts", json=dict(
            kind="commitment", text="обещала отправить отчёт",
            source_ref="task:E201"))
        assert r.status_code == 200

        # карточка контекста
        r = c.get(f"/api/contacts/{id1}/context")
        assert r.status_code == 200
        card = r.json()
        assert card["commitments"] and card["commitments"][0]["task_id"] == "E201"
        assert card["active_facts"]

        # merge только с подтверждением
        r = c.post(f"/api/contacts/{id1}/merge", json=dict(other_id=id2))
        assert r.status_code in (400, 422)
        r = c.post(f"/api/contacts/{id1}/merge",
                   json=dict(other_id=id2, confirm=True))
        assert r.status_code == 200
        assert "email:anna2@corp.ru" in r.json()["entry"]["identifiers"]

        # split возвращает ошибочно объединённое
        r = c.post(f"/api/contacts/{id1}/split", json=dict(
            identifiers=["email:anna2@corp.ru"], confirm=True))
        assert r.status_code == 200
        new_id = r.json()["entry"]["id"]
        assert new_id not in (id1, id2)

        # финальное состояние: два активных контакта
        r = c.get("/api/contacts", params={"q": "Анна Смирнова"})
        assert len(r.json()["entries"]) == 2
