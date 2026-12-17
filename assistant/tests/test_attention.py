"""Центр «Нужен ты» (промпт 09/30, T1505): агрегатор блокирующих решений.

Обязательные кейсы промпта (раздел 7):
- одно действие в двух источниках → одна карточка (стабильный attention_id);
- повторный approve не отправляет решение повторно (идемпотентность act);
- устаревшая версия объекта требует обновления (409 по expected_revision);
- нет прав → действие отклоняется (act от имени агента — 403);
- снятый блокер исчезает из pending.

Плюс негативные сценарии, snooze, digest и счётчик.
"""
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

from server import attention, config, main, policy, quality, store


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "RESULTS", tmp_path / "results")
    monkeypatch.setattr(config, "ARTIFACTS", tmp_path / "artifacts")
    monkeypatch.setattr(config, "CLAIMS", tmp_path / "claims")
    monkeypatch.setattr(config, "UNCERTAINTY", tmp_path / "uncertainty")
    monkeypatch.setattr(config, "ATTENTION", tmp_path / "attention")
    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    monkeypatch.setattr(config, "ROOT", tmp_path)
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS, config.LEASES, config.RESULTS, config.ARTIFACTS,
              config.CLAIMS, config.UNCERTAINTY, config.ATTENTION):
        d.mkdir(parents=True, exist_ok=True)


@pytest.fixture()
def client(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    return TestClient(main.app)


def _clarify_task():
    t = store.create_task(text="Задача с вопросом")
    card = dict(title="Нужны уточнения",
                questions=[dict(text="Какой вариант?", type="single")])
    note = "[агент] Нужен ваш ответ.\n\n" + store.CLARIFY_FENCE + "\n" \
        + __import__("json").dumps(card, ensure_ascii=False) + "\n```"
    store.append_note(t["id"], note)
    store.update_task(t["id"], status="waits_owner")
    return store.read_task(t["id"])


def _blocked_task():
    t = store.create_task(text="Заблокированная задача")
    store.update_task(t["id"], status="blocked", result="внешний сервис недоступен")
    return store.read_task(t["id"])


def _gated_task():
    t = store.create_task(text="Задача с гейтом")
    quality.add_check(t["id"], dict(type="human", title="Ручная сверка"))
    return store.read_task(t["id"])


# --- агрегация источников -----------------------------------------------------

def test_clarify_task_becomes_single_card(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = _clarify_task()
    one = attention.list_items()
    assert one["count"] == 1
    item = one["items"][0]
    assert item["origin_type"] == "task_clarify"
    assert item["task_id"] == t["id"]
    assert "Какой вариант" in item["reason"]
    # повторное чтение — та же карточка, без дублей (стабильный id)
    again = attention.list_items()
    assert again["items"][0]["attention_id"] == item["attention_id"]


def test_clarify_reason_is_human_readable(tmp_path, monkeypatch):
    """T3272 (владелец 04.12): в «Нужен ты» вопросы формы видны строками
    с вариантами, а не сырым фенсом clarify с JSON."""
    _prep(tmp_path, monkeypatch)
    card = dict(title="Группировка доработок",
                questions=[dict(text="Согласовать порядок?", type="single",
                                options=["Согласовать", "Изменить"]),
                           dict(text="Комментарий", type="text", optional=True)])
    note = "[агент] Нужен ваш ответ.\n\n" + store.CLARIFY_FENCE + "\n" \
        + __import__("json").dumps(card, ensure_ascii=False) + "\n```"
    t = store.create_task(text="Задача с формой")
    store.append_note(t["id"], note)
    store.update_task(t["id"], status="waits_owner")
    item = attention.list_items()["items"][0]
    assert item["origin_type"] == "task_clarify"
    assert "```" not in item["reason"]
    assert "Группировка доработок" in item["reason"]
    assert "1. Согласовать порядок? (варианты: Согласовать / Изменить)" in item["reason"]
    assert "2. Комментарий (необязательно)" in item["reason"]


def test_two_sources_two_distinct_cards_and_count(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _clarify_task()
    _blocked_task()
    out = attention.list_items()
    kinds = dict((i["origin_type"], i) for i in out["items"])
    assert set(kinds) == dict(task_clarify=1, task_blocked=1).keys() \
        or set(kinds) == {"task_clarify", "task_blocked"}
    c = attention.count()
    assert c["pending"] == 2
    assert c["by_origin"]["task_clarify"] == 1
    assert c["by_origin"]["task_blocked"] == 1


def test_quality_gate_and_grant_aggregated(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = _gated_task()
    policy.request_grant(op=policy.GRANT_OP_PUBLISH, task_id=t["id"],
                         agent="claude", tool="chatzone_send",
                         summary="анонс в чатзон")
    out = attention.list_items()
    kinds = dict((i["origin_type"], i) for i in out["items"])
    assert set(kinds) == {"quality_gate", "policy_grant"}
    assert kinds["quality_gate"]["task_id"] == t["id"]
    # urgent-фильтр: grant высокий риск/блокировка, гейт — нет
    urgent = attention.list_items(filter="urgent")
    assert [i["origin_type"] for i in urgent["items"]] == ["policy_grant"]


def test_grouping_by_task(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = _gated_task()
    store.update_task(t["id"], status="blocked")
    out = attention.list_items(group_by="task")
    assert len(out["groups"]) == 1
    assert out["groups"][0]["task_id"] == t["id"]
    assert out["groups"][0]["count"] == 2


def test_ranking_is_transparent(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _clarify_task()
    item = attention.list_items()["items"][0]
    r = item["ranking"]
    assert r["base"] == 30 and r["blocking"] == 20 and r["risk"] == 5
    assert r["score"] == r["base"] + r["blocking"] + r["risk"] + r["wait"]
    assert "urgency=" in r["explanation"]


# --- действия: идемпотентность, ревизии, права ---------------------------------

def test_repeated_act_does_not_repeat_effect(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = _gated_task()
    policy.request_grant(op=policy.GRANT_OP_PUBLISH, task_id=t["id"],
                         agent="claude", tool="chatzone_send",
                         summary="анонс")
    item = next(i for i in attention.list_items()["items"]
                if i["origin_type"] == "policy_grant")
    first = attention.act(item["attention_id"], "approve", by="owner")
    assert first["repeated"] is False
    assert first["decision"]["effect"]["kind"] == "grant_granted"
    # грант решён — решение владельца зафиксировано один раз
    assert policy.grant_state(item["origin_id"])["status"] == "granted"
    second = attention.act(item["attention_id"], "approve", by="owner")
    assert second["repeated"] is True
    assert second["decision"]["at"] == first["decision"]["at"]
    # решённый пункт исчез из живого индекса
    assert all(i["attention_id"] != item["attention_id"]
               for i in attention.list_items()["items"])


def test_stale_revision_rejected(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = _blocked_task()
    item = attention.list_items()["items"][0]
    fresh_rev = int(t["rev"])
    store.append_note(t["id"], "уточнение — ревизия выросла")
    with pytest.raises(store.RevisionConflict):
        attention.act(item["attention_id"], "resume", by="owner",
                      expected_revision=fresh_rev)
    # актуальная ревизия проходит
    out = attention.act(item["attention_id"], "resume", by="owner",
                        expected_revision=int(store.read_task(t["id"])["rev"]))
    assert out["repeated"] is False


def test_act_denied_for_agent(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _gated_task()
    item = attention.list_items()["items"][0]
    with pytest.raises(PermissionError):
        attention.act(item["attention_id"], "waive", by="claude", note="хочу")
    with pytest.raises(PermissionError):
        attention.snooze(item["attention_id"], 3600, by="claude")


def test_answer_appends_owner_note_and_clears_card(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = _clarify_task()
    item = attention.list_items()["items"][0]
    out = attention.act(item["attention_id"], "answer", by="owner",
                        note="1. Какой вариант? — Вариант Б")
    assert out["decision"]["effect"]["kind"] == "note_appended"
    # ответ владельца снял вопрос: карточка исчезла из pending
    assert attention.count()["pending"] == 0
    task = store.read_task(t["id"])
    assert any("Вариант Б" in n for n in task.get("notes") or [])


def test_waive_requires_reason(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _gated_task()
    item = attention.list_items()["items"][0]
    with pytest.raises(ValueError):
        attention.act(item["attention_id"], "waive", by="owner", note="")
    out = attention.act(item["attention_id"], "waive", by="owner",
                        note="проверка неактуальна")
    assert out["decision"]["effect"]["kind"] == "check_waived"
    assert attention.count()["pending"] == 0


def test_blocked_resume_and_drop(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = _blocked_task()
    item = attention.list_items()["items"][0]
    attention.act(item["attention_id"], "resume", by="owner")
    assert store.read_task(t["id"])["status"] == "open"
    assert attention.count()["pending"] == 0
    store.update_task(t["id"], status="blocked")
    item2 = attention.list_items()["items"][0]
    attention.act(item2["attention_id"], "drop", by="owner")
    assert store.read_task(t["id"])["status"] == "dropped"


# --- snooze и дайджест ----------------------------------------------------------

def test_snooze_hides_item_until_expiry(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = _clarify_task()
    item = attention.list_items()["items"][0]
    attention.snooze(item["attention_id"], until_s=3600, by="owner")
    assert attention.count()["pending"] == 0
    assert attention.list_items()["count"] == 0
    # срок вышел — пункт вернулся
    snoozes = attention._read_snoozes()
    snoozes[item["attention_id"]]["until"] = "2000-01-01T00:00:00+00:00"
    attention._write_snoozes(snoozes)
    assert attention.count()["pending"] == 1
    # решение снимает snooze
    attention.act(item["attention_id"], "answer", by="owner", note="ответ")
    assert item["attention_id"] not in attention._read_snoozes()


def test_snooze_validation(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _clarify_task()
    item = attention.list_items()["items"][0]
    with pytest.raises(ValueError):
        attention.snooze(item["attention_id"], until_s=10, by="owner")
    with pytest.raises(KeyError):
        attention.snooze("a-unknown", until_s=3600, by="owner")


def test_digest_lists_pending_grouped(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _clarify_task()
    _blocked_task()
    d = attention.digest()
    assert d["count"] == 2
    assert "Ждут ответа" in d["text"] and "Приостановлены" in d["text"]
    empty = attention.list_items()  # digest не меняет состояние
    assert empty["count"] == 2


# --- API -------------------------------------------------------------------------

def test_api_filters_validation_and_errors(client):
    r = client.get("/api/attention", params=dict(filter="bogus"))
    assert r.status_code == 400
    r = client.get("/api/attention/count")
    assert r.status_code == 200 and r.json()["pending"] == 0
    r = client.post("/api/attention/a-unknown/act",
                    json=dict(choice="approve", by="owner"))
    assert r.status_code == 404
    r = client.post("/api/attention/a-unknown/snooze", json=dict(until_s=3600))
    assert r.status_code == 404


def test_api_act_permission_and_flow(client):
    t = _gated_task()
    item = attention.list_items()["items"][0]
    # действие от имени агента отклоняется на уровне API
    r = client.post("/api/attention/%s/act" % item["attention_id"],
                    json=dict(choice="waive", by="claude", note="нет"))
    assert r.status_code == 403
    # идемпотентный повтор через API
    r1 = client.post("/api/attention/%s/act" % item["attention_id"],
                     json=dict(choice="waive", by="owner", note="неактуально"))
    assert r1.status_code == 200 and r1.json()["repeated"] is False
    r2 = client.post("/api/attention/%s/act" % item["attention_id"],
                     json=dict(choice="waive", by="owner", note="неактуально"))
    assert r2.status_code == 200 and r2.json()["repeated"] is True
    assert attention.count()["pending"] == 0


def test_api_snooze_and_digest(client):
    _clarify_task()
    item = attention.list_items()["items"][0]
    r = client.post("/api/attention/%s/snooze" % item["attention_id"],
                    json=dict(until_s=3600))
    assert r.status_code == 200
    assert client.get("/api/attention/count").json()["pending"] == 0
    d = client.get("/api/attention/digest")
    assert d.status_code == 200 and d.json()["count"] == 0
    assert "пусто" in d.json()["text"]


# --- ревью T1505: серверная проверка владельца и краевые случаи ------------------

def test_api_agent_header_rejected_even_without_by(client):
    """Находка ревью #1: агентский вызов (заголовок X-Assistant-Agent) без
    поля by отклоняется на СЕРВЕРЕ, а не считается владельцем."""
    _gated_task()
    item = attention.list_items()["items"][0]
    headers = {"X-Assistant-Agent": "claude"}
    r = client.post("/api/attention/%s/act" % item["attention_id"],
                    json=dict(choice="waive", note="хочу"), headers=headers)
    assert r.status_code == 403
    r = client.post("/api/attention/%s/snooze" % item["attention_id"],
                    json=dict(until_s=3600), headers=headers)
    assert r.status_code == 403
    assert attention.count()["pending"] == 1


def test_api_snooze_zero_is_not_silent_hour(client):
    """Находка ревью #5: until_s=0 — явная ошибка 400, а не тихие 3600."""
    _clarify_task()
    item = attention.list_items()["items"][0]
    r = client.post("/api/attention/%s/snooze" % item["attention_id"],
                    json=dict(until_s=0))
    assert r.status_code == 400


def test_digest_clip_never_splits_line(tmp_path, monkeypatch):
    """Находка ревью #5: обрезка дайджеста по лимиту не режет строку."""
    _prep(tmp_path, monkeypatch)
    text = "\n".join("строка %d" % i for i in range(50))
    clipped = attention._clip_lines(text, limit=40)
    assert len(clipped) <= 40
    assert clipped == "\n".join(text.splitlines()[:len(clipped.splitlines())])
    for line in clipped.splitlines():
        assert line == "строка %d" % text.splitlines().index(line)

def test_digest_clip_single_long_line_not_empty(tmp_path, monkeypatch):
    """Находка 2-го кросс-ревью (T1607, info): одиночная строка длиннее
    лимита не оставляет дайджест пустым — строка режется по лимиту."""
    _prep(tmp_path, monkeypatch)
    text = "очень длинная строка " * 300
    clipped = attention._clip_lines(text, limit=40)
    assert 0 < len(clipped) <= 40
    assert clipped == text[:40]
