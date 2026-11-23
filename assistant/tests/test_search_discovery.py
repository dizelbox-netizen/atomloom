"""Historical UX regressions: find saved outcomes and the task that produced them."""
import threading

import pytest
from fastapi.testclient import TestClient

from server import config, context, events, main, search_index, store, watch


@pytest.fixture()
def isolated(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "ROOT", tmp_path)
    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    for name in ("TASKS", "META", "RUNTIME", "LEASES", "RESULTS", "ARTIFACTS",
                 "KNOWLEDGE", "CONTEXT", "SKILLS", "INBOX"):
        path = config.STATE / name.lower()
        path.mkdir(parents=True)
        monkeypatch.setattr(config, name, path)
    monkeypatch.setattr(config, "CACHE_DB", config.META / "cache.db")
    monkeypatch.setattr(search_index, "DB", config.META / "tasks.index.db")
    monkeypatch.setattr(events, "OUTBOX", config.META / "events.outbox.jsonl")
    monkeypatch.setattr(context, "_DOC_CACHE", dict(fp=None, docs=None, built=0,
                        stems_tf=None, stems=None, stem_tokens=None))
    monkeypatch.setattr(context, "_UNIT_CACHE", {})
    monkeypatch.setattr(context, "_CACHE_REBUILD_GAP_S", 3600)
    return TestClient(main.app)


def ids(query, **kwargs):
    return [row["id"] for row in search_index.search(query, **kwargs)]


def test_fts_finds_short_id_custom_title_result_and_real_journal(isolated):
    task = store.create_task(text="Нейтральная постановка")
    tid = task["id"]
    store.update_task(tid, title="TITLEFIND917", result="RESULTFIND917")
    store.append_log(tid, "Подтверждение OMS-987654321")
    store.archive_log(tid)
    for query in (tid.rsplit("-", 1)[-1], "TITLEFIND917", "RESULTFIND917", "OMS-987654321"):
        assert tid in ids(query), query
    # Rebuilding uses the same content contract as incremental writes.
    search_index.rebuild()
    assert tid in ids("OMS-987654321")
    hits = isolated.get("/api/context/search", params={"q": "OMS-987654321"}).json()
    assert hits[0]["task_id"] == tid
    assert "OMS-987654321" in hits[0]["snippet"]


def test_note_append_edit_delete_refresh_fts_without_restart(isolated):
    tid = store.create_task(text="Заметки поиска")["id"]
    store.append_note(tid, "BEFOREFIND917")
    assert tid in ids("BEFOREFIND917")
    store.edit_note(tid, 0, "AFTERFIND917")
    assert tid not in ids("BEFOREFIND917")
    assert tid in ids("AFTERFIND917")
    store.delete_note(tid, 0)
    assert tid not in ids("AFTERFIND917")


def test_cached_empty_search_and_lazy_old_hit_do_not_hide_owner_changes(isolated):
    tid = store.create_task(text="Свежесть поиска")["id"]
    assert isolated.get("/api/tasks/search", params={"q": "BEFOREFIND917"}).json() == []
    assert isolated.get("/api/context/search", params={"q": "BEFOREFIND917"}).json() == []
    store.append_note(tid, "BEFOREFIND917")
    assert isolated.get("/api/tasks/search", params={"q": "BEFOREFIND917"}).json()[0]["id"] == tid
    context._DOC_CACHE.update(fp=None, docs=None)
    assert isolated.get("/api/context/search", params={"q": "BEFOREFIND917"}).json()[0]["task_id"] == tid
    store.edit_note(tid, 0, "AFTERFIND917")
    assert isolated.get("/api/context/search", params={"q": "BEFOREFIND917"}).json() == []
    assert isolated.get("/api/context/search", params={"q": "AFTERFIND917"}).json()[0]["task_id"] == tid
    store.delete_note(tid, 0)
    assert isolated.get("/api/context/search", params={"q": "AFTERFIND917"}).json() == []


def test_status_filter_applies_before_limit(isolated):
    for i in range(3):
        store.create_task(text="STATUSFIND917 " * (4 - i))
    done = store.create_task(text="STATUSFIND917 готовая задача")
    store.update_task(done["id"], status="done")
    assert ids("STATUSFIND917", status="done", limit=1) == [done["id"]]


def test_context_search_honors_limit_for_exact_task_matches(isolated):
    for i in range(6):
        store.create_task(text="LIMITFIND917 " + str(i), allow_duplicate=True)
    assert len(isolated.get("/api/context/search", params={"q": "LIMITFIND917", "limit": 1}).json()) == 1


def test_journal_extraction_does_not_treat_fenced_example_as_real_log(isolated):
    task = store.create_task(text="Example:\n```markdown\n## Журнал\nEXAMPLEFIND917\n```\nПостановка")
    store.append_log(task["id"], "REALFIND917")
    store.archive_log(task["id"])
    text = search_index.searchable_text(store.read_task(task["id"]))
    assert text.count("EXAMPLEFIND917") == 1
    assert "REALFIND917" in text


def test_rebuild_and_new_result_publish_in_source_write_order(isolated, monkeypatch):
    task = store.create_task(text="Проверка конкурентной пересборки")
    tid = task["id"]
    store.update_task(tid, result="OLDRACE917")
    snapshot_taken = threading.Event()
    allow_publish = threading.Event()
    writer_started = threading.Event()
    writer_done = threading.Event()
    errors = []
    original_list = store.list_tasks

    def paused_snapshot(*args, **kwargs):
        snapshot = original_list(*args, **kwargs)
        snapshot_taken.set()
        if not allow_publish.wait(3):
            raise TimeoutError("test rebuild barrier")
        return snapshot

    def rebuild():
        try:
            search_index.rebuild()
        except Exception as error:
            errors.append(error)

    def update():
        writer_started.set()
        try:
            store.update_task(tid, result="NEWRACE917")
        except Exception as error:
            errors.append(error)
        finally:
            writer_done.set()

    monkeypatch.setattr(store, "list_tasks", paused_snapshot)
    rebuilding = threading.Thread(target=rebuild)
    writing = threading.Thread(target=update)
    rebuilding.start()
    try:
        assert snapshot_taken.wait(3)
        writing.start()
        assert writer_started.wait(3)
        assert not writer_done.wait(0.05), "source write must wait for snapshot publication"
    finally:
        allow_publish.set()
        rebuilding.join(3)
        if writing.ident is not None:
            writing.join(3)
    assert not errors
    assert not rebuilding.is_alive() and not writing.is_alive()
    assert store.read_task(tid)["result"] == "NEWRACE917"
    assert tid in ids("NEWRACE917")
    assert tid not in ids("OLDRACE917")


def test_watcher_updates_legacy_file_search_and_removes_deleted_index_entry(isolated):
    task = store.create_task(text="Прямая legacy правка")
    tid = task["id"]
    store.update_task(tid, result="OLDLEGACY917")
    state = watch.make_state()
    path = store._task_path(tid)
    store.atomic_write_text(path, path.read_text().replace("OLDLEGACY917", "NEWLEGACY917"))
    messages = []
    watch.tick(messages.append, state)
    assert tid in ids("NEWLEGACY917") and tid not in ids("OLDLEGACY917")
    assert any(event["type"] == "task:updated" for event in messages)
    path.unlink()
    watch.tick(messages.append, state)
    with search_index._db() as connection:
        assert connection.execute("select count(*) from tasks_fts where id=?", (tid,)).fetchone()[0] == 0


def test_watcher_indexes_new_legacy_task_without_api_create(isolated):
    state = watch.make_state()
    tid = "2026-11-17-T9008"
    path = store._task_path(tid)
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(store._dump_frontmatter({"id": tid, "status": "done", "result": "NEWFILE917"})
                    + "\n## Что нужно сделать\nСтарый импорт\n")
    watch.tick(lambda event: None, state)
    assert tid in ids("NEWFILE917")


def test_live_validation_bounds_tokenization_and_keeps_deep_exact_match(isolated, monkeypatch):
    task = {"id": "T-large", "text": "обычный текст " * 80_000 + "DEEPFIND917", "notes": []}
    monkeypatch.setattr(store, "read_task", lambda task_id: task)
    original_tokens = context._tokens
    tokenized_lengths = []

    def bounded_tokens(text):
        tokenized_lengths.append(len(text))
        return original_tokens(text)

    monkeypatch.setattr(context, "_tokens", bounded_tokens)
    hits = context.current_task_hits([{"task_id": "T-large", "snippet": "старый текст"}], "DEEPFIND917")
    assert len(hits) == 1 and "DEEPFIND917" in hits[0]["snippet"]
    assert max(tokenized_lengths) <= 4096
    task["text"] = "обычный текст " * 80_000
    assert context.current_task_hits(hits, "DEEPFIND917") == []


def test_unchanged_candidate_reuses_corpus_fingerprint_without_stemming(isolated, monkeypatch):
    task = {"id": "T-cached", "text": "CACHEDFIND917", "notes": []}
    _, doc = context._task_unit(task)
    monkeypatch.setattr(store, "read_task", lambda task_id: task)
    hit = {"task_id": task["id"], "task_fingerprint": doc["task_fingerprint"], "snippet": "valid snippet"}
    monkeypatch.setattr(context, "_stem", lambda value: value if value == "cachedfind917" else pytest.fail("document re-stemmed"))
    assert context.current_task_hits([hit], "CACHEDFIND917") == [hit]


def test_bounded_validation_keeps_shorter_document_prefix_at_end(isolated, monkeypatch):
    task = {"id": "T-prefix", "text": "результаты " * 5000 + " редиз", "notes": []}
    monkeypatch.setattr(store, "read_task", lambda task_id: task)
    hits = context.current_task_hits([{"task_id": task["id"]}], "редизайн")
    assert len(hits) == 1
    assert "редиз" in hits[0]["snippet"]
