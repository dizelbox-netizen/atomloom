"""Сценарии ретроспективы — те же точки входа, которыми пользуется интерфейс."""
from fastapi.testclient import TestClient
import pytest

from server import config, main, store


@pytest.fixture
def task(tmp_path, monkeypatch):
    for name in ("TASKS", "RUNTIME", "META", "RESULTS", "ARTIFACTS", "LEASES"):
        monkeypatch.setattr(config, name, tmp_path / name.lower())
    return store.create_task(text="Исходная постановка")["id"]


def test_legacy_card_with_missing_outer_id(task):
    path = store._task_path(task)
    path.write_text(store._dump_frontmatter({"status": "done", "result": "Итог"}) + "\n"
                    + "Запись исполнителя\n" + store._dump_frontmatter({
                        "id": task, "created": "2026-11-11T00:00:00", "status": "in_progress",
                        "assignee": "former"}) + "\n## Что нужно сделать\nИсходная\n")
    before = path.read_bytes()
    client = TestClient(main.app)
    card = client.get("/api/tasks/" + task + "?notes_limit=40").json()
    assert (card["id"], card["status"], card["text"]) == (task, "done", "Исходная")
    assert not card.get("assignee")
    assert path.read_bytes() == before


def test_edit_instruction_preserves_owner_notes_plan_and_examples(task):
    instruction = ("Пример с упоминанием «## Журнал» в строке.\n"
                   "```md\n## Уточнения\n- пример\n## План\n- [ ] пример\n## Журнал\n```")
    store.set_task_text(task, instruction)
    store.append_note(task, "Проверить срок")
    store.set_plan(task, [{"text": "Проверить срок", "done": False}])
    store.append_log(task, "итоговый отчёт")
    store.merge_log(task)
    actual = store.read_task(task)
    assert instruction in actual["text"]
    assert len(actual["notes"]) == 1 and actual["notes"][0].endswith("Проверить срок")
    before_revision = actual["rev"]
    updated = store.set_task_text(task, "Изменённая постановка")
    assert updated["plan"] == actual["plan"] and updated["notes"] == actual["notes"]
    assert updated["rev"] == before_revision + 1 and "пример" not in updated["text"]
    assert "итоговый отчёт" in store._task_path(task).read_text()


def test_log_with_another_card_does_not_change_current_dialogue(task):
    store.append_note(task, "Настоящее уточнение")
    store.append_log(task, "## Что нужно сделать\nЧужая задача\n## Уточнения\n- Чужой выбор\n## План\n- [x] чужой шаг")
    store.merge_log(task)
    store.append_note(task, "Второе уточнение")
    store.edit_note(task, 1, "Правка")
    store.delete_note(task, 0)
    loaded = store.read_task(task)
    assert len(loaded["notes"]) == 1 and "Правка" in loaded["notes"][0]
    assert loaded["plan"] == []
    assert "Чужой выбор" in store._task_path(task).read_text()


def test_conditional_get_distinguishes_same_second_edits(task, monkeypatch):
    monkeypatch.setattr(store, "now_iso", lambda: "2026-11-17T19:00:00")
    store.append_note(task, "Первый срок")
    client = TestClient(main.app)
    urls = ["/api/tasks?brief=1", "/api/tasks/" + task + "?notes_limit=1"]
    tags = [client.get(u).headers["etag"] for u in urls]
    store.edit_note(task, 0, "Новый срок")
    for u, tag in zip(urls, tags):
        changed = client.get(u, headers={"If-None-Match": tag})
        assert changed.status_code == 200
        latest = changed.headers["etag"]
        assert latest != tag and latest.endswith('"')
        cached = client.get(u, headers={"If-None-Match": latest})
        assert cached.status_code == 304 and cached.headers["etag"] == latest


def test_conditional_get_sees_direct_markdown_edit(task):
    import os
    store.append_note(task, "Ответ А")
    path = store._task_path(task)
    previous = path.stat()
    client = TestClient(main.app)
    urls = ["/api/tasks?brief=1", f"/api/tasks/{task}?notes_limit=1"]
    tags = [client.get(url).headers["etag"] for url in urls]
    path.write_text(path.read_text().replace("Ответ А", "Ответ Б"))
    os.utime(path, ns=(previous.st_atime_ns, previous.st_mtime_ns))
    for url, tag in zip(urls, tags):
        response = client.get(url, headers={"If-None-Match": tag})
        assert response.status_code == 200 and response.headers["etag"] != tag
        assert "_file_version" not in response.text
    assert response.json()["notes"][0].endswith("Ответ Б")


def test_board_changes_and_fallback(task):
    client = TestClient(main.app)
    url = "/api/tasks?brief=1&changes=1"
    other = store.create_task(text="Не меняется")["id"]
    first = client.get(url)
    tag = first.headers["etag"]
    assert first.headers["cache-control"] == "no-store"
    assert {t["id"] for t in first.json()} == {task, other}
    assert client.get(url, headers={"If-None-Match": tag}).status_code == 304
    path = store._task_path(task)
    path.write_text(path.read_text().replace("Исходная постановка", "Правка без rev"))
    delta = client.get(url, headers={"If-None-Match": tag})
    assert delta.json()["base"] == tag
    assert delta.json()["removed"] == []
    assert [t["text"] for t in delta.json()["changed"]] == ["Правка без rev"]
    assert "_file_version" not in delta.text
    path.unlink()
    added = store.create_task(text="Добавлена")["id"]
    change = client.get(url, headers={"If-None-Match": delta.headers["etag"]}).json()
    assert change["removed"] == [task]
    assert [t["id"] for t in change["changed"]] == [added]
    for target, base in [(url, 'W/"missing"'), ("/api/tasks?brief=1", tag)]:
        assert {t["id"] for t in client.get(target, headers={"If-None-Match": base}).json()} == {other, added}


def test_board_gzip_and_unchanged_queue_order(task, monkeypatch):
    for i in range(10):
        store.create_task(text=f"{i} " + "Длинная задача " * 60)
    monkeypatch.setattr(store.scoring, "compute_score", lambda _: pytest.fail("лишний скоринг"))
    client = TestClient(main.app)
    url = "/api/tasks?brief=1&changes=1"
    plain = client.get(url, headers={"Accept-Encoding": "gzip;q=0"})
    packed = client.get(url, headers={"Accept-Encoding": "br,gzip"})
    assert "content-encoding" not in plain.headers
    assert packed.headers["content-encoding"] == "gzip"
    assert packed.json() == plain.json() and len(packed.json()) == 11


def test_health_checks_active_and_open_tasks_in_one_scan(task, monkeypatch):
    store.update_task(task, status="in_progress")
    pending = store.create_task(text="Ждёт повторной попытки")["id"]
    store.update_task(pending, attempts=4)
    calls = []
    original = store.list_tasks

    def scan(*args, **kwargs):
        calls.append(kwargs)
        return original(*args, **kwargs)

    monkeypatch.setattr(store, "list_tasks", scan)
    monkeypatch.setattr(main, "_health_heavy_cache", {"stuck": None})
    stuck, status = main._health_heavy(1)
    assert calls == [{"queue_order": False}]
    assert status["open_tasks"] == 1
    assert stuck["no_lease"] == [task] and stuck["backoff"] == [pending]
    assert task not in stuck["starved"]
