"""Протоколы встреч (промпт 10/30, T1511): парсинг стенограммы, подтверждение,
ревизии, создание поручений, права доступа.

Обязательные кейсы промпта: «может быть сделаем» не становится обязательством;
повторный import не создаёт новые действия; недоступное STT объясняется явно;
незнакомый участник не получает доступ к записи; модификация после approve
создаёт новую ревизию. Плюс негативные сценарии и идемпотентность.
"""
import pytest
from fastapi.testclient import TestClient

from server import config, main, meetings, store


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
    monkeypatch.setattr(config, "MEETINGS", tmp_path / "meetings")
    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    monkeypatch.setattr(config, "ROOT", tmp_path)
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS, config.LEASES, config.RESULTS, config.ARTIFACTS,
              config.CLAIMS, config.MEETINGS):
        d.mkdir(parents=True)


TRANSCRIPT = """[09:00] Анна: Начнём. Повестка: релиз и дежурство.
[09:02] Анна: Решили: релиз выкатываем в четверг.
[09:03] Борис: Я подготовлю план выкатки к пятнице.
[09:04] Борис: Может быть сделаем автотесты на выкатку.
[09:05] Анна: Кто отвечает за мониторинг после релиза?
[09:06] Сергей: сделает смоук-проверки
"""


@pytest.fixture()
def client(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    with TestClient(main.app) as c:
        yield c


# --- парсер --------------------------------------------------------------------


def test_hedged_phrase_is_not_obligation(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    rec, created = meetings.import_meeting(TRANSCRIPT, title="Релиз")
    assert created
    actions = [f for f in rec["minutes"]["findings"] if f["kind"] == "action"]
    texts = [f["text"] for f in actions]
    assert all("автотесты" not in t for t in texts)
    # хедж-фраза попала в открытые вопросы, а не в поручения
    questions = [f for f in rec["minutes"]["findings"] if f["kind"] == "open_question"]
    assert any("автотесты" in f["text"] for f in questions)


def test_parser_extracts_decisions_actions_with_spans(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    rec, _ = meetings.import_meeting(TRANSCRIPT, title="Релиз",
                                     occurred_at="2026-11-30T09:00:00")
    findings = rec["minutes"]["findings"]
    decisions = [f for f in findings if f["kind"] == "decision"]
    assert any("релиз выкатываем в четверг" in f["text"] for f in decisions)
    actions = {f["owner"]: f for f in findings if f["kind"] == "action"}
    # «Я подготовлю план выкатки к пятнице» — спикер Борис, срок к ближайшей пятнице
    assert actions["Борис"]["due_at"] is not None
    assert actions["Борис"]["source_span"]["line_start"] == 3
    assert actions["Борис"]["timestamp"] == "09:03"
    # «сделает смоук-проверки» без определённого исполнителя → unknown + подтверждение
    unknown = [f for f in findings if f["kind"] == "action" and f["owner"] == "unknown"]
    assert unknown and all(f["verification"] == "pending" for f in unknown)


# --- импорт и идемпотентность ----------------------------------------------------


def test_reimport_does_not_duplicate(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    rec, created = meetings.import_meeting(TRANSCRIPT, title="Релиз")
    assert created
    boris = [f for f in rec["minutes"]["findings"]
             if f["kind"] == "action" and f["owner"] == "Борис"]
    assert boris
    meetings.update_findings(rec["meeting_id"],
                             [{"finding_id": boris[0]["finding_id"],
                               "verification": "confirmed"}])
    meetings.approve_minutes(rec["meeting_id"])
    created_tasks = meetings.create_actions(rec["meeting_id"])
    assert created_tasks
    # повторный импорт той же стенограммы: ни новой встречи, ни новых действий
    rec2, created2 = meetings.import_meeting(TRANSCRIPT, title="Релиз (копия)")
    assert not created2
    assert rec2["meeting_id"] == rec["meeting_id"]
    more = meetings.create_actions(rec["meeting_id"])
    assert more == []


def test_import_validates_input(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    with pytest.raises(ValueError, match="стенограмма пуста"):
        meetings.import_meeting("   ")
    with pytest.raises(ValueError, match="длиннее"):
        meetings.import_meeting("x" * (meetings._MAX_TRANSCRIPT + 1))


# --- API: доступ и STT ------------------------------------------------------------


def test_api_rejects_audio_with_explicit_stt_error(client):
    r = client.post("/api/meetings/import",
                    json={"audio_base64": "AAAA", "title": "звонок"})
    assert r.status_code == 422
    assert "STT недоступен" in r.json()["detail"]


def test_api_unknown_participant_gets_no_access(client):
    r = client.post("/api/meetings/import",
                    json={"transcript_text": TRANSCRIPT, "title": "Релиз",
                          "participants": ["Анна", "Борис"]})
    mid = r.json()["meeting_id"]
    ok = client.get("/api/meetings/%s" % mid, params={"viewer": "Анна"})
    assert ok.status_code == 200
    denied = client.get("/api/meetings/%s" % mid, params={"viewer": "Маллорим对抗"})
    assert denied.status_code == 403
    assert "ограничен" in denied.json()["detail"]
    # экспорт и список: экспорт закрыт так же, список не содержит содержимого
    assert client.get("/api/meetings/%s/minutes.md" % mid,
                      params={"viewer": "Маллорим"}).status_code == 403
    owner = client.get("/api/meetings/%s" % mid)
    assert owner.status_code == 200


def test_api_import_and_full_flow(client):
    r = client.post("/api/meetings/import",
                    json={"transcript_text": TRANSCRIPT, "title": "Релиз",
                          "occurred_at": "2026-11-30T09:00:00",
                          "participants": ["Анна", "Борис"]})
    assert r.status_code == 200
    mid = r.json()["meeting_id"]
    assert r.json()["created"] is True
    # протокол-черновик: create-actions до approve запрещён
    r409 = client.post("/api/meetings/%s/create-actions" % mid)
    assert r409.status_code == 409
    # подтверждаем одно поручение (edited: правка текста), одно отклоняем
    rec = client.get("/api/meetings/%s" % mid).json()
    actions = [f for f in rec["minutes"]["findings"] if f["kind"] == "action"]
    upd = [{"finding_id": f["finding_id"], "verification": "confirmed"}
           for f in actions if f["owner"] == "Борис"]
    upd += [{"finding_id": f["finding_id"], "verification": "rejected"}
            for f in actions if f["owner"] == "unknown"]
    r = client.post("/api/meetings/%s/minutes" % mid, json={"findings": upd})
    assert r.status_code == 200
    # approve + create-actions: только подтверждённые
    r = client.post("/api/meetings/%s/minutes/approve" % mid,
                    json={"approved_by": "Анна"})
    assert r.json()["minutes"]["status"] == "approved"
    r = client.post("/api/meetings/%s/create-actions" % mid)
    body = r.json()
    assert body["created_count"] == 1
    assert body["created"][0]["owner"] == "Борис"
    # повторный вызов — без дублей
    assert client.post("/api/meetings/%s/create-actions" % mid).json()["created_count"] == 0
    # задача создана и связана тегом
    task = store.read_task(body["created"][0]["task_id"])
    assert task and "meeting" in (task.get("tags") or [])
    # markdown-экспорт содержит секции
    md = client.get("/api/meetings/%s/minutes.md" % mid).text
    assert "# Релиз" in md and "## Поручения" in md and "## Решения" in md


# --- ревизии -----------------------------------------------------------------------


def test_edit_after_approve_creates_new_revision(client):
    r = client.post("/api/meetings/import",
                    json={"transcript_text": TRANSCRIPT, "title": "Релиз"})
    mid = r.json()["meeting_id"]
    rec = client.get("/api/meetings/%s" % mid).json()
    findings = rec["minutes"]["findings"]
    client.post("/api/meetings/%s/minutes" % mid, json={
        "findings": [{"finding_id": findings[0]["finding_id"],
                      "verification": "confirmed"}]})
    r = client.post("/api/meetings/%s/minutes/approve" % mid)
    assert r.json()["minutes"]["version"] == 1
    # правка после approve → новая ревизия (draft), старая сохранена
    r = client.post("/api/meetings/%s/minutes" % mid, json={
        "findings": [{"finding_id": findings[0]["finding_id"],
                      "text": "уточнённая формулировка"}]})
    body = r.json()
    assert body["minutes"]["status"] == "draft"
    assert body["minutes"]["version"] == 2
    assert body["status"] == "draft"
    # правка черновика (до approve) ревизию не плодит
    r = client.post("/api/meetings/%s/minutes" % mid, json={
        "findings": [{"finding_id": findings[0]["finding_id"],
                      "verification": "confirmed"}]})
    assert r.json()["minutes"]["version"] == 2


# --- негативные ----------------------------------------------------------------------


def test_approve_and_create_actions_negative(client):
    r = client.post("/api/meetings/import", json={"transcript_text": TRANSCRIPT})
    mid = r.json()["meeting_id"]
    assert client.post("/api/meetings/no-such/minutes/approve").status_code == 404
    assert client.post("/api/meetings/no-such/create-actions").status_code == 404
    assert client.get("/api/meetings/no-such").status_code == 404
    # правка несуществующего пункта — 400
    bad = client.post("/api/meetings/%s/minutes" % mid,
                      json={"findings": [{"finding_id": "F999"}]})
    assert bad.status_code == 400
    # verification вне словаря — 400
    rec = client.get("/api/meetings/%s" % mid).json()
    fid = rec["minutes"]["findings"][0]["finding_id"]
    bad = client.post("/api/meetings/%s/minutes" % mid, json={
        "findings": [{"finding_id": fid, "verification": "guess"}]})
    assert bad.status_code == 400
    # approve идемпотентен
    assert client.post("/api/meetings/%s/minutes/approve" % mid).json()["changed"] is True
    assert client.post("/api/meetings/%s/minutes/approve" % mid).json()["changed"] is False
