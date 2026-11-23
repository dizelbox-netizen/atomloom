"""Регрессии диалога из T674/T788/T1058/T1100 без рабочей очереди."""
import json
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

from server import clarify, config, events, leases, main, note_kind, search_index, store

CASES = json.loads((Path(__file__).parents[1] / "web/src/testFixtures/clarifyPending.json").read_text())


@pytest.mark.parametrize("case", CASES, ids=lambda case: case["case"])
def test_shared_pending_contract(case):
    block = clarify.pending_text(case["notes"])
    payload = json.loads(block.split("\n", 1)[1].rsplit("\n", 1)[0]) if block else None
    assert (payload.get("title") if payload else None) == case["pending_title"]


@pytest.mark.parametrize("value", [None, [], {"questions": [None]},
    {"title": 1, "questions": [{"text": "Q"}]}, {"questions": [{"text": " "}]},
    {"questions": [{"text": "Q", "options": [None]}]},
    {"questions": [{"text": "Q", "optional": "false"}]},
    {"questions": [{"text": "Q", "type": "unsupported"}]},
])
def test_invalid_payload_never_waits_for_owner(value):
    assert clarify.parse_payload(json.dumps(value)) is None


@pytest.fixture()
def client(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "STATE", tmp_path)
    for name in ("TASKS", "META", "RUNTIME", "LEASES", "RESULTS", "ARTIFACTS",
                 "KNOWLEDGE", "CONTEXT", "SKILLS", "INBOX"):
        path = tmp_path / name.lower()
        path.mkdir()
        monkeypatch.setattr(config, name, path)
    monkeypatch.setattr(events, "OUTBOX", config.META / "events.outbox.jsonl")
    monkeypatch.setattr(search_index, "DB", config.META / "tasks.index.db")
    return TestClient(main.app)


def _task_with_card():
    task = store.create_task(text="Подготовить внутренний черновик", allow_duplicate=True)
    store.update_task(task["id"], intent={"goal": "Подготовить черновик", "constraints": ["Не публиковать"]})
    payload = {"title": "Апрув", "questions": [{"text": "Какой вариант?"}]}
    store.append_note(task["id"], "[агент] ```clarify\n" + json.dumps(payload) + "\n```")
    return task["id"]


def test_status_ping_keeps_real_question_and_does_not_change_scope(client):
    tid = _task_with_card()
    store.update_task(tid, status="waits_owner")
    response = client.post(f"/api/tasks/{tid}/note", json={"text": "Что там?"})
    assert response.status_code == 200
    current = store.read_task(tid)
    assert current["status"] == "waits_owner"
    assert store.has_pending_clarify(tid)
    assert current["intent"]["constraints"] == ["Не публиковать"]
    assert not current.get("plan")


def test_scope_change_supersedes_question_but_keeps_original_restriction(client):
    tid = _task_with_card()
    store.update_task(tid, status="waits_owner")
    response = client.post(f"/api/tasks/{tid}/note", json={
        "text": "Вместо статьи подготовь только внутренний файл с фактами", "kind": "scope"})
    assert response.status_code == 200
    current = store.read_task(tid)
    assert current["status"] == "open"
    assert not store.has_pending_clarify(tid)
    assert current["intent"]["constraints"] == ["Не публиковать"]
    assert any("внутренний файл" in value for value in current["intent"]["requirements"])
    assert current["intent"].get("mode") != "execute"


def test_answered_card_in_final_report_does_not_turn_done_into_waits_owner(client):
    tid = _task_with_card()
    store.append_note(tid, "Апрув\n1. Какой вариант? — Сначала показать дифф целиком")
    card = store.read_task(tid)["notes"][0]
    store.append_note(tid, "[агент] Итоговый ответ\n```clarify" + card.split("```clarify", 1)[1])
    run_id = leases.claim(tid, "engine")["run_id"]
    response = client.post(f"/api/tasks/{tid}/release", json={
        "agent": "engine", "run_id": run_id, "status": "done", "result": "Дифф подготовлен"})
    assert response.status_code == 200
    assert not store.has_pending_clarify(tid)
    assert store.read_task(tid)["status"] != "waits_owner"


def test_system_rework_not_added_as_owner_requirement():
    task = {"text": "Исходная цель", "notes": [
        "2026-11-17T10:00:00: [rework] Автоматическое ревью",
        "2026-11-17T10:01:00: [registry:final-answer] Автоматический итог",
        "2026-11-17T10:02:00: Не публиковать без согласования"]}
    updates = note_kind.owner_updates(task)
    assert [row["text"] for row in updates] == ["Не публиковать без согласования"]


def test_window_and_ws_use_full_history_and_keep_new_round_separate(client, monkeypatch):
    tid = _task_with_card()
    first = clarify.pending_view(store.read_task(tid)["notes"], tid)
    raw = first["json"]
    store.append_note(tid, "Апрув\n1. Какой вариант? — Сначала показать дифф")
    for index in range(45):
        store.append_note(tid, f"[агент] Статусное сообщение {index}")
    store.append_note(tid, "[агент] Итоговый ответ\n```clarify\n" + raw + "\n```\n[registry:final-answer]")
    full = client.get(f"/api/tasks/{tid}").json()
    assert "pending_clarify" not in full
    window = client.get(f"/api/tasks/{tid}?notes_limit=40")
    assert window.json()["notes_offset"] > 1
    assert window.json()["pending_clarify"] is None
    assert not any("1. Какой вариант? — " in note for note in window.json()["notes"])
    sent = []
    monkeypatch.setattr(main.notify, "on_task_event", lambda event: sent.append(event["task"]))
    main._post_event(None, {"type": "task:updated", "task": store.read_task(tid)})
    assert sent[-1]["pending_clarify"] is None

    # Тот же вопрос после ответа — новый раунд, не старое разрешение.
    store.append_note(tid, "[агент] ```clarify\n" + raw + "\n```")
    fresh = client.get(f"/api/tasks/{tid}?notes_limit=40",
                       headers={"If-None-Match": window.headers["ETag"]})
    assert fresh.status_code == 200
    pending = fresh.json()["pending_clarify"]
    assert pending["json"] == raw
    assert pending["key"] != first["key"]
    assert pending["note_index"] == len(store.read_task(tid)["notes"]) - 1
    main._post_event(None, {"type": "task:updated", "task": store.read_task(tid)})
    assert sent[-1]["pending_clarify"] == pending
    assert len(sent[-1]["notes_tail"]) == main._BRIEF_NOTES_TAIL
    assert "pending_clarify" not in main._list_brief(store.read_task(tid))


def test_pending_question_outside_window_stays_available(client):
    tid = _task_with_card()
    for index in range(45):
        store.append_note(tid, f"[агент] Ход работы {index}")
    response = client.get(f"/api/tasks/{tid}?notes_limit=40").json()
    assert response["notes_offset"] > 0
    assert response["pending_clarify"]["note_index"] == 0
    assert json.loads(response["pending_clarify"]["json"])["title"] == "Апрув"
    assert not any("```clarify" in note for note in response["notes"])
