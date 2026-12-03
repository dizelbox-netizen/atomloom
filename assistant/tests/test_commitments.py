"""Диспетчер обязательств (промпт 07/30, задача T1506): реестр обязательств,
сроки и статусы ожидания.

Обязательные кейсы промпта (раздел 7):
- «когда-нибудь посмотрю» — не обязательство со сроком;
- два harvest одного письма → одна запись;
- получен релевантный ответ — статус обновляется после проверки;
- временные зоны корректны при переходе через полночь;
- запрещённое отправление не происходит (черновик напоминания, роута
  отправки нет).
Плюс негативные сценарии: 409 по ревизии, 403 агенту, snooze,
перезапуск (состояние в файлах), пустые входы.
"""
import json
from datetime import datetime, timedelta, timezone
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

from server import commitments, config, main, store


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


def _spec_payload(**over):
    payload = dict(
        subject="Прислать спецификацию фичи 07",
        other_party="email:ivanov@example.com",
        owner="owner",
        due_at="2026-12-03T18:00:00+03:00",
        time_zone="Europe/Moscow",
        scope="global",
        source_refs=[dict(kind="message", ref="chat:thread-123",
                          at="2026-11-30T12:00:00+03:00")],
        confidence="high",
        body="Исходное сообщение:\n> пришлю спецификацию до четверга")
    payload.update(over)
    return payload


# --- извлечение ----------------------------------------------------------------

def test_vague_phrase_is_not_commitment(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    now = datetime(2026, 11, 30, 12, 0, tzinfo=timezone.utc)
    # «когда-нибудь» не превращается в срок — предложение без дедлайна
    p = commitments.extract_proposal(
        "обещаю посмотреть код когда-нибудь", other_party="Иван",
        now=now)
    assert p["due_at"] is None
    assert p["confidence"] == "low"
    assert p["status"] == "proposed"
    assert p["reviewed"] is False
    # без лексики обязательства предложение не создаётся вовсе
    with pytest.raises(ValueError):
        commitments.extract_proposal("привет, как дела", now=now)


def test_extract_explicit_deadline_and_weekday(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    now = datetime(2026, 11, 30, 12, 0, tzinfo=timezone.utc)  # понедельник
    p = commitments.extract_proposal(
        "пришлю спецификацию до четверга", other_party="Иван", now=now)
    assert p["due_at"] is not None
    assert p["confidence"] == "high"
    dt = datetime.fromisoformat(p["due_at"])
    assert dt.weekday() == 3  # четверг


# --- дедупликация и merge --------------------------------------------------------

def test_two_harvests_of_same_message_one_record(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    a = commitments.propose(dict(
        subject="Прислать спецификацию", other_party="Иван",
        source_refs=[dict(kind="message", ref="mail:1", at="2026-11-30T10:00:00+00:00")]))
    b = commitments.propose(dict(
        subject="прислать спецификацию", other_party="иван",
        source_refs=[dict(kind="message", ref="mail:2", at="2026-11-30T11:00:00+00:00")]))
    assert a["commitment"]["commitment_id"] == b["commitment"]["commitment_id"]
    assert b["merged"] is True
    assert len(commitments.list_commitments()["items"]) == 1
    refs = b["commitment"]["source_refs"]
    assert {r["ref"] for r in refs} == {"mail:1", "mail:2"}


def test_reschedule_keeps_history(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    a = commitments.propose(dict(
        subject="Прислать спецификацию", other_party="Иван",
        due_at="2026-12-03T18:00:00+00:00",
        source_refs=[dict(kind="message", ref="mail:1")]))
    cid = a["commitment"]["commitment_id"]
    b = commitments.propose(dict(
        subject="Прислать спецификацию", other_party="Иван",
        due_at="2026-12-05T18:00:00+00:00",
        reschedule_reason="коллега попросил до пятницы",
        source_refs=[dict(kind="message", ref="mail:2")]))
    entry = b["commitment"]
    assert entry["due_at"] == "2026-12-05T18:00:00+00:00"
    actions = [h["action"] for h in entry["history"]]
    assert "rescheduled" in actions
    rescheduled = [h for h in entry["history"] if h["action"] == "rescheduled"][0]
    assert rescheduled["was"] == "2026-12-03T18:00:00+00:00"
    assert "пятницы" in rescheduled["reason"]
    assert a["commitment"]["version"] == 1 and entry["version"] == 3


# --- ожидание ответа и статусы ----------------------------------------------------

def test_reply_match_updates_status_owner_closes(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    a = commitments.propose(dict(
        subject="Спецификация фичи 07", other_party="email:ivanov@x.ru",
        source_refs=[dict(kind="message", ref="mail:1")]))
    cid = a["commitment"]["commitment_id"]
    commitments.confirm(cid)
    assert commitments.get(cid)["status"] == "waiting"
    # нерелевантный ответ: статус не меняется, автозакрытия нет
    out = commitments.match_reply(cid, subject="Обед?", sender="email:ivanov@x.ru",
                                  text="идём обедать")
    assert out["matched"] is False
    assert commitments.get(cid)["status"] == "waiting"
    # релевантный ответ → reply_detected, но НЕ resolved
    out = commitments.match_reply(
        cid, subject="Спецификация фичи 07 — отправил",
        sender="email:ivanov@x.ru", text="Спецификация фичи 07 готова, вот ссылка",
        source_ref="mail:9")
    assert out["matched"] is True
    assert commitments.get(cid)["status"] == "reply_detected"
    # закрытие — только владелец
    with pytest.raises(PermissionError):
        commitments.resolve(cid, actor="agent")
    commitments.resolve(cid, actor="owner", note="получено")
    assert commitments.get(cid)["status"] == "resolved"


def test_vague_reply_does_not_close(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    a = commitments.propose(dict(
        subject="Смета проекта Альфа", other_party="email:petrov@x.ru",
        source_refs=[dict(kind="message", ref="mail:1")]))
    cid = a["commitment"]["commitment_id"]
    commitments.confirm(cid)
    # посторонний отправитель, тема не совпадает
    out = commitments.match_reply(cid, subject="Совещание в 15:00",
                                  sender="email:sidorov@x.ru",
                                  text="не забудьте про смету позже")
    assert out["matched"] is False
    entry = commitments.get(cid)
    assert entry["status"] == "waiting"
    assert any(h["action"] == "reply_unmatched" for h in entry["history"])


# --- таймзоны и просрочка ----------------------------------------------------------

def test_overdue_across_midnight_with_timezone(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    a = commitments.propose(dict(
        subject="Прислать отчёт", other_party="Иван",
        due_at="2026-12-01T00:30:00+03:00",  # 30.11 21:30 UTC
        source_refs=[dict(kind="message", ref="mail:1")]))
    cid = a["commitment"]["commitment_id"]
    commitments.confirm(cid)
    before = datetime(2026, 11, 30, 21, 29, tzinfo=timezone.utc)
    after = datetime(2026, 11, 30, 21, 31, tzinfo=timezone.utc)
    assert commitments.list_commitments("overdue", now=before)["count"] == 0
    page = commitments.list_commitments("overdue", now=after)
    assert page["count"] == 1
    assert page["items"][0]["commitment_id"] == cid
    assert commitments.list_commitments("overdue",
                                        now=datetime(2026, 11, 30, 20, 0,
                                                     tzinfo=timezone.utc))["count"] == 0


def test_naive_due_treated_as_utc(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    a = commitments.propose(dict(
        subject="Задача без зоны", other_party="Иван",
        due_at="2026-12-01T10:00:00",
        source_refs=[dict(kind="message", ref="mail:1")]))
    assert a["commitment"]["due_at"] == "2026-12-01T10:00:00"
    cid = a["commitment"]["commitment_id"]
    commitments.confirm(cid)
    entry = commitments.get(cid)
    after = datetime(2026, 12, 1, 10, 1, tzinfo=timezone.utc)
    before = datetime(2026, 12, 1, 9, 59, tzinfo=timezone.utc)
    assert commitments.list_commitments("overdue", now=before)["count"] == 0
    assert commitments.list_commitments("overdue", now=after)["count"] == 1


# --- напоминания: только черновик ---------------------------------------------------

def test_reminder_is_draft_no_send_route(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    a = commitments.propose(dict(
        subject="Прислать спецификацию", other_party="email:ivanov@x.ru",
        due_at="2026-11-29T18:00:00+00:00",
        source_refs=[dict(kind="message", ref="mail:1")]))
    cid = a["commitment"]["commitment_id"]
    out = commitments.propose_reminder(cid)
    draft = out["commitment"]["reminder_draft"]
    assert draft["to"] == "email:ivanov@x.ru"
    assert "спецификацию" in draft["text"]
    assert "mail:1" in draft["text"]
    assert out["repeated"] is False
    # идемпотентность: тот же черновик, без дубля
    out2 = commitments.propose_reminder(cid)
    assert out2["repeated"] is True
    assert out2["commitment"]["reminder_draft"] == draft
    # отправка не предусмотрена: нет роута send/notify по обязательству
    paths = [getattr(r, "path", "") for r in main.app.routes]
    assert not any("send" in p for p in paths if p.startswith("/api/commitments")), \
        sorted(p for p in paths if p.startswith("/api/commitments"))


def test_owner_actions_require_owner_via_api(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    client = TestClient(main.app)
    r = client.post("/api/commitments", json=dict(
        subject="Прислать спецификацию", other_party="Иван",
        source_refs=[dict(kind="message", ref="mail:1")]))
    assert r.status_code == 200
    cid = r.json()["commitment"]["commitment_id"]
    # агент не может подтвердить
    r_agent = client.post("/api/commitments/%s/confirm" % cid, json={},
                          headers={"X-Assistant-Agent": "opencode"})
    assert r_agent.status_code == 403
    # владелец (loopback не-агент) — может
    r_ok = client.post("/api/commitments/%s/confirm" % cid, json={})
    assert r_ok.status_code == 200
    assert r_ok.json()["commitment"]["status"] == "waiting"
    # resolve агенту тоже запрещён
    r_res = client.post("/api/commitments/%s/resolve" % cid, json={},
                        headers={"X-Assistant-Agent": "opencode"})
    assert r_res.status_code == 403


# --- ревизии, snooze, перезапуск ------------------------------------------------------

def test_patch_expected_revision_conflict(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    a = commitments.propose(dict(
        subject="Прислать спецификацию", other_party="Иван",
        due_at="2026-12-03T18:00:00+00:00",
        source_refs=[dict(kind="message", ref="mail:1")]))
    cid = a["commitment"]["commitment_id"]
    from server.store import RevisionConflict
    with pytest.raises(RevisionConflict):
        commitments.patch(cid, dict(due_at="2026-12-04T18:00:00+00:00"),
                          expected_revision=99)
    out = commitments.patch(cid, dict(due_at="2026-12-04T18:00:00+00:00"),
                            expected_revision=1)
    assert out["commitment"]["due_at"] == "2026-12-04T18:00:00+00:00"
    # повтор тех же значений — no-op
    out2 = commitments.patch(cid, dict(due_at="2026-12-04T18:00:00+00:00"),
                             expected_revision=out["commitment"]["version"])
    assert out2["repeated"] is True


def test_snooze_and_due_sweep(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    a = commitments.propose(dict(
        subject="Прислать спецификацию", other_party="Иван",
        due_at="2026-11-29T18:00:00+00:00", next_check="2026-11-28T18:00:00+00:00",
        source_refs=[dict(kind="message", ref="mail:1")]))
    cid = a["commitment"]["commitment_id"]
    commitments.confirm(cid)
    now = datetime(2026, 11, 30, 12, 0, tzinfo=timezone.utc)
    escalated = commitments.due_sweep(now=now)
    assert [e["commitment_id"] for e in escalated] == [cid]
    draft = commitments.get(cid)["reminder_draft"]
    assert draft is not None
    # повторный sweep до нового next_check — без дублей
    assert commitments.due_sweep(now=now + timedelta(minutes=5)) == []
    # snooze откладывает контроль
    commitments.snooze(cid, 3600)
    snoozed = commitments.get(cid)
    check = commitments._parse_ts(snoozed["next_check"])
    assert check > now


def test_state_survives_restart(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    a = commitments.propose(dict(
        subject="Прислать спецификацию", other_party="Иван",
        source_refs=[dict(kind="message", ref="mail:1")]))
    cid = a["commitment"]["commitment_id"]
    commitments.confirm(cid)
    # «перезапуск»: свежее чтение из файлов тем же API (без кэша в памяти)
    files = list((Path(config.STATE) / "commitments").glob("*.md"))
    assert len(files) == 1
    raw = files[0].read_text(encoding="utf-8")
    assert raw.startswith("---")
    meta, _ = store._parse_frontmatter(raw)
    assert meta["status"] == "waiting"
    assert meta["schema_version"] == 1
    assert commitments.get(cid)["status"] == "waiting"
    assert commitments.count()["waiting"] == 1


# --- API -----------------------------------------------------------------------------

def test_api_validation_and_filters(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    client = TestClient(main.app)
    # пустой subject — 400
    r = client.post("/api/commitments", json=dict(other_party="Иван",
                                                  source_refs=[dict(ref="x")]))
    assert r.status_code == 400
    # без источника — 400
    r = client.post("/api/commitments", json=dict(subject="S", other_party="И"))
    assert r.status_code == 400
    # создание
    r = client.post("/api/commitments", json=dict(
        subject="Прислать спецификацию", other_party="Иван",
        due_at="2026-12-03T18:00:00+03:00",
        source_refs=[dict(ref="chat:thread-123")]))
    assert r.status_code == 200
    cid = r.json()["commitment"]["commitment_id"]
    # дедуп через API
    r2 = client.post("/api/commitments", json=dict(
        subject="прислать спецификацию", other_party="иван",
        source_refs=[dict(ref="chat:thread-999")]))
    assert r2.json()["merged"] is True
    # фильтры и waiting
    assert client.get("/api/commitments").json()["count"] == 1
    waiting = client.get("/api/commitments/waiting").json()
    assert waiting["count"] == 0  # ещё proposed
    assert client.get("/api/commitments/count").json()["proposed"] == 1
    # 404
    assert client.get("/api/commitments/cm-nope").status_code == 404
    # extract-подсказка
    r3 = client.get("/api/commitments/extract",
                    params=dict(text="обещаю прислать смету завтра"))
    assert r3.status_code == 200
    assert r3.json()["due_at"] is not None
    # неверный фильтр
    assert client.get("/api/commitments", params=dict(filter="bogus")).status_code == 400
