"""Legacy журнал — данные: операции чата не редактируют вложенный исходник."""
import pytest
from fastapi.testclient import TestClient

from server import config, events, main, store, task_sections


@pytest.fixture()
def card(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "STATE", tmp_path)
    for name in ("TASKS", "META", "RUNTIME", "LEASES", "RESULTS", "ARTIFACTS",
                 "KNOWLEDGE", "CONTEXT", "SKILLS", "INBOX"):
        path = tmp_path / name.lower()
        path.mkdir()
        monkeypatch.setattr(config, name, path)
    monkeypatch.setattr(store, "_index_upsert", lambda _task: None)
    monkeypatch.setattr(events, "OUTBOX", config.META / "events.outbox.jsonl")
    monkeypatch.setattr(main.notify, "on_task_event", lambda _event: None)
    task = store.create_task(text="Исходная цель", allow_duplicate=True)
    path = store._task_path(task["id"])
    meta, _ = store._parse_frontmatter(path.read_text())

    def write(body):
        path.write_text(store._dump_frontmatter(meta) + "\n" + body)
        return task["id"], path
    return write


def _journal(raw):
    _, body = store._parse_frontmatter(raw, preserve_body=True)
    section = next(section for section in task_sections.sections(body) if section.heading == "## Журнал")
    return body[section.start:]


def test_T583_terminal_notes_after_unfenced_source_are_recovered(card):
    body = ("## Что нужно сделать\nИсходная цель\n\n## План\n- [x] Свой шаг\n\n"
            "## Журнал\nВывод инструмента\n## Что нужно сделать\nЧужая исходная задача\n"
            "## План\n- [ ] Чужой шаг\n→ конец вывода\n"
            "## Уточнения\n- 2026-11-07T09:10:58: [агент] Реальный итог\n  Продолжение\n")
    tid, path = card(body)
    assert [note.split(": ", 1)[1] for note in store.read_task(tid)["notes"]] == ["[агент] Реальный итог\nПродолжение"]
    journal = _journal(path.read_text())
    store.edit_note(tid, 0, "Исправленный итог")
    assert _journal(path.read_text()) == journal
    store.delete_note(tid, 0)
    assert store.read_task(tid)["notes"] == []
    assert _journal(path.read_text()) == journal


def test_T761_self_copy_notes_are_recovered_without_using_foreign_card(card):
    tid, path = card("## Что нужно сделать\nИсходная цель\n## Журнал\n")
    header = store._dump_frontmatter({"id": tid, "status": "in_progress"})
    body = ("## Что нужно сделать\nИсходная цель\n## План\n- [x] Свой шаг\n"
            "## Журнал" + header + "\n## Что нужно сделать\nВложенная своя копия\n"
            "## Уточнения\n- 2026-11-12T21:47:08: Своё уточнение\n"
            "## Журнал\nИсторический лог  \n\n\n")
    tid, path = card(body)
    assert store.read_task(tid)["notes"] == ["2026-11-12T21:47:08: Своё уточнение"]
    journal = _journal(path.read_text())
    store.append_note(tid, "Новое уточнение")
    assert len(store.read_task(tid)["notes"]) == 2
    assert _journal(path.read_text()) == journal
    store.delete_note(tid, 0)
    assert len(store.read_task(tid)["notes"]) == 1
    assert "Новое уточнение" in store.read_task(tid)["notes"][0]
    assert _journal(path.read_text()) == journal


def test_foreign_complete_card_is_not_current_dialogue(card):
    foreign = store._dump_frontmatter({"id": "2026-01-01-T999", "status": "open"})
    tid, path = card("## Что нужно сделать\nИсходная цель\n## Журнал\n" + foreign
                     + "\n## Что нужно сделать\nЧужая задача\n## Уточнения\n"
                     "- 2026-01-01T10:00:00: Чужое уточнение\n")
    assert store.read_task(tid)["notes"] == []
    journal = _journal(path.read_text())
    store.append_note(tid, "Настоящее новое сообщение")
    assert len(store.read_task(tid)["notes"]) == 1
    assert "Чужое уточнение" not in store.read_task(tid)["notes"][0]
    assert _journal(path.read_text()) == journal


def test_real_next_notes_after_embedded_source_do_not_disappear(card):
    tid, path = card("## Что нужно сделать\nИсходная цель\n"
        "## Уточнения\n- 2026-01-01T10:00:00: Первое настоящее\n"
        "## Журнал\nВывод инструмента\n## Что нужно сделать\nИсходник другой задачи\n"
        "## Уточнения\n- Чужая копия\n## План\n- [ ] чужой шаг\n"
        "→ конец вывода\n## Уточнения\n- 2026-01-01T11:00:00: Второе настоящее\n")
    assert [note.split(": ", 1)[1] for note in store.read_task(tid)["notes"]] == ["Первое настоящее", "Второе настоящее"]
    journal = _journal(path.read_text())
    store.edit_note(tid, 1, "Второе исправлено")
    assert _journal(path.read_text()) == journal
    store.delete_note(tid, 0)
    assert len(store.read_task(tid)["notes"]) == 1
    assert "Второе исправлено" in store.read_task(tid)["notes"][0]
    assert _journal(path.read_text()) == journal


def test_trace_tail_outside_journal_is_preserved_on_edit_and_delete(card):
    tail = "▶ Начало архивного лога\n🔧 Вывод инструмента\n"
    tid, path = card("## Что нужно сделать\nЦель\n## Уточнения\n"
                     "- 2026-01-01T10:00:00: Сообщение\n" + tail + "## Журнал\nЛог  \n\n")
    journal = _journal(path.read_text())
    store.edit_note(tid, 0, "Исправлено")
    assert tail in path.read_text() and _journal(path.read_text()) == journal
    store.delete_note(tid, 0)
    assert tail in path.read_text() and _journal(path.read_text()) == journal
    assert store.read_task(tid)["notes"] == []


def test_identical_messages_in_the_same_second_are_separate_sources(card):
    note = "2026-01-01T10:00:00: Нужен CSV"
    tid, _ = card("## Что нужно сделать\nЦель\n## Уточнения\n- " + note + "\n- " + note
                  + "\n## Журнал\nИстория\n")
    assert store.read_task(tid)["notes"] == [note, note]
    store.delete_note(tid, 0)
    assert store.read_task(tid)["notes"] == [note]


def test_crlf_journal_is_preserved_byte_for_byte(card):
    tid, path = card("## Что нужно сделать\r\nЦель\r\n## Уточнения\r\n"
                     "- 2026-01-01T10:00:00: Сообщение\r\n## Журнал\r\nЛог  \r\n\r\n")
    original = path.read_bytes().split("## Журнал".encode(), 1)[1]
    store.edit_note(tid, 0, "Исправлено")
    assert path.read_bytes().split("## Журнал".encode(), 1)[1] == original
    store.delete_note(tid, 0)
    assert path.read_bytes().split("## Журнал".encode(), 1)[1] == original


def test_metadata_statement_and_plan_writes_preserve_journal(card):
    tid, path = card("## Что нужно сделать\r\nЦель\r\n## Уточнения\r\n"
        "- 2026-01-01T10:00:00: Сообщение\r\n## Журнал\r\nЛог  \r\n\r\n")
    original = path.read_bytes().split("## Журнал".encode(), 1)[1]
    actions = [
        lambda: store.update_task(tid, result="Метаданные обновлены"),
        lambda: store.set_task_text(tid, "Новая формулировка цели"),
        lambda: store.set_plan(tid, [{"text": "Шаг", "done": False}]),
        lambda: store.toggle_plan(tid, [0], True),
        lambda: store.append_plan_item(tid, "Второй шаг"),
        lambda: store.complete_plan_items(tid, ["Второй шаг"]),
    ]
    for action in actions:
        action()
        assert path.read_bytes().split("## Журнал".encode(), 1)[1] == original
        assert len(store.read_task(tid)["notes"]) == 1


def test_api_edit_and_delete_preserve_journal_after_intent_update(card):
    tid, path = card("## Что нужно сделать\nЦель\n## Уточнения\n"
        "- 2026-01-01T10:00:00: Сообщение\n## Журнал\nЛог  \n\n\n")
    original = _journal(path.read_text())
    client = TestClient(main.app)
    response = client.patch(f"/api/tasks/{tid}/note/0", json={"text": "Точное требование"})
    assert response.status_code == 200
    assert _journal(path.read_text()) == original
    assert client.delete(f"/api/tasks/{tid}/note/0").status_code == 200
    assert _journal(path.read_text()) == original
    assert store.read_task(tid)["notes"] == []
