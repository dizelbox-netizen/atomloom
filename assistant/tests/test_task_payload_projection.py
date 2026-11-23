"""A notes window must not transfer old chat again through text/body."""
import json

import pytest
from fastapi.testclient import TestClient

from server import config, events, main, search_index, store


@pytest.fixture()
def task_file(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "STATE", tmp_path)
    for name in ("TASKS", "META", "RUNTIME", "LEASES", "RESULTS", "ARTIFACTS",
                 "KNOWLEDGE", "CONTEXT", "SKILLS", "INBOX"):
        path = tmp_path / name.lower()
        path.mkdir()
        monkeypatch.setattr(config, name, path)
    monkeypatch.setattr(search_index, "DB", config.META / "tasks.index.db")
    monkeypatch.setattr(events, "OUTBOX", config.META / "events.outbox.jsonl")
    task_id = "2026-11-17-T9000"
    path = store._task_path(task_id)
    path.parent.mkdir(parents=True)
    meta = {"id": task_id, "status": "open", "updated": "2026-11-17T19:00:00",
            "intent": {"goal": "Подготовить текст", "constraints": ["Не публиковать"]}}

    def write(body):
        path.write_text(store._dump_frontmatter(meta) + "\n" + body, encoding="utf-8")
        return task_id, path, TestClient(main.app)

    return write


def test_notes_window_reduces_payload_without_mutating_full_task(task_file):
    statement = "Подготовить отчёт.\n\n## Критерии\nПроверить все ссылки.\n\n## Ограничения\nНе отправлять без решения владельца."
    old = "2026-11-17T18:00:00: OLD_NOTE_" + "x" * 250_000
    latest = "2026-11-17T19:00:00: Последнее уточнение"
    task_id, path, client = task_file("## Что нужно сделать\n" + statement
        + "\n\n## Уточнения\n" + store._fmt_note(old) + "\n" + store._fmt_note(latest)
        + "\n\n## Журнал\nслужебная запись\n")
    raw = path.read_bytes()
    original = store.read_task(task_id)
    full_before = client.get("/api/tasks/" + task_id).json()
    response = client.get("/api/tasks/" + task_id + "?notes_limit=1")
    window = response.json()
    assert window["notes"] == [latest]
    assert window["notes_offset"] == 1 and window["notes_total"] == 2
    assert window["text"] == statement and window["body"] == statement
    assert window["intent"] == full_before["intent"]
    assert "OLD_NOTE_" not in response.text
    assert len(response.content) < 3000
    assert len(json.dumps(full_before)) > 750_000
    assert client.get("/api/tasks/" + task_id + "/notes?before=1&limit=1").json()["notes"] == [old]
    assert client.get("/api/tasks/" + task_id).json() == full_before
    assert store.read_task(task_id) == original
    assert path.read_bytes() == raw


def test_full_and_window_variants_have_distinct_etags_even_when_all_notes_fit(task_file):
    task_id, _, client = task_file("## Что нужно сделать\nПостановка\n\n## Уточнения\n- legacy note\n")
    full = client.get("/api/tasks/" + task_id)
    window = client.get("/api/tasks/" + task_id + "?notes_limit=10")
    assert window.json()["notes"] == full.json()["notes"]
    assert window.json()["text"] == "Постановка"
    assert full.headers["ETag"] != window.headers["ETag"]
    assert client.get("/api/tasks/" + task_id, headers={"If-None-Match": window.headers["ETag"]}).status_code == 200
    assert client.get("/api/tasks/" + task_id + "?notes_limit=10", headers={"If-None-Match": window.headers["ETag"]}).status_code == 304
    assert client.get("/api/tasks/" + task_id + "?notes_limit=-1").json() == full.json()
    empty = client.get("/api/tasks/" + task_id + "?notes_limit=0").json()
    assert empty["notes"] == [] and empty["text"] == "Постановка"


def test_legacy_repeated_notes_sections_do_not_hide_following_criteria(task_file):
    task_id, path, client = task_file("## Что нужно сделать\nИсходная постановка\n\n"
        "## Уточнения\n- old legacy note\nпродолжение старой заметки\n\n"
        "## Критерии\nСохранить этот критерий дословно.\n\n"
        "## Уточнения\n- duplicate legacy note\n\n"
        "## Ограничения\nСохранить этот запрет дословно.\n")
    raw = path.read_bytes()
    full = client.get("/api/tasks/" + task_id).json()
    window = client.get("/api/tasks/" + task_id + "?notes_limit=1").json()
    assert "old legacy note" not in window["text"]
    assert "duplicate legacy note" not in window["text"]
    assert "Сохранить этот критерий дословно." in window["text"]
    assert "Сохранить этот запрет дословно." in window["body"]
    assert window["notes"] == full["notes"][-1:]
    assert window["notes_total"] == len(full["notes"])
    assert "duplicate legacy note" in full["text"]
    assert path.read_bytes() == raw


@pytest.mark.parametrize("fence", ["```", "~~~~", "  ```"])
def test_projection_keeps_literal_note_headings_inside_fenced_examples(fence):
    literal = "Постановка: inline ## Уточнения сохраняется.\n\n" + fence + "markdown\n## Уточнения\nпример, а не чат\n" + fence + "\n"
    text = literal + "\n## Уточнения\n- real note\n\n## Критерии\nСохранить критерий.\n"
    projected = store.task_statement_view(text)
    assert literal in projected
    assert "real note" not in projected
    assert "## Критерии\nСохранить критерий." in projected


def test_projection_is_exact_for_legacy_task_without_note_section():
    text = "Постановка.\r\n\r\n## Критерии\r\nНе терять текст и формат.\r\n"
    assert store.task_statement_view(text) == text


def test_projection_keeps_statement_trailing_spaces_used_by_markdown():
    text = "Сохранить форматирование.  \n\n## Уточнения\n- old note\n"
    assert store.task_statement_view(text) == "Сохранить форматирование.  "
