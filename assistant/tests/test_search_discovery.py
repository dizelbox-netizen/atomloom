"""Historical UX regressions: find saved outcomes and the task that produced them."""
import json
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


def test_lease_refresh_updates_metadata_without_rewriting_fts(isolated, monkeypatch):
    tid = store.create_task(text="STABLETEXT917")["id"]
    search_index.rebuild()
    statements = []
    connect = search_index._connect

    def traced():
        conn = connect()
        conn.set_trace_callback(statements.append)
        return conn

    monkeypatch.setattr(search_index, "_connect", traced)
    store.update_task(tid, lease_until="2099-01-01T00:00:00", status="in_progress")
    assert not any(sql.lower().startswith(("delete from tasks_fts", "insert into tasks_fts"))
                   for sql in statements)
    assert ids("STABLETEXT917", status="in_progress") == [tid]
    store.update_task(tid, result="NEWOUTCOME917")
    assert ids("NEWOUTCOME917") == [tid]


def test_legacy_fts_rowid_collision_preserves_both_tasks(isolated):
    first = store.create_task(text="BEFORELEGACY917")["id"]
    other = store.create_task(text="KEEPOTHER917")["id"]
    with search_index._db() as conn:
        rows = conn.execute("select rowid,id,text,tags from tasks_fts order by rowid").fetchall()
        assert len(rows) == 2
        conn.execute("delete from tasks_fts")
        conn.executemany("insert into tasks_fts(rowid,id,text,tags) values(?,?,?,?)",
                         [(rows[1-i][0], *row[1:]) for i, row in enumerate(rows)])
    store.set_task_text(first, "AFTERLEGACY917")
    assert ids("BEFORELEGACY917") == []
    assert ids("AFTERLEGACY917") == [first]
    assert ids("KEEPOTHER917") == [other]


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


def test_rebuild_retries_on_database_locked(isolated, monkeypatch):
    """07.12: «database is locked» на rebuild при старте (двойной спавн uvicorn
    в одну секунду) не должен срывать весь старт — ретрай после освобождения."""
    import sqlite3 as _sq

    calls = {"n": 0}
    real_rebuild = search_index._rebuild_locked

    def flaky_rebuild():
        calls["n"] += 1
        if calls["n"] == 1:
            raise _sq.OperationalError("database is locked")
        return real_rebuild()

    monkeypatch.setattr(search_index, "_rebuild_locked", flaky_rebuild)
    tid = store.create_task(text="LOCKEDRETRY917")["id"]
    n = search_index.rebuild(attempts=3)
    assert n >= 1
    assert tid in ids("LOCKEDRETRY917")
    assert calls["n"] == 2


def test_search_pages_filter_before_pagination_and_prioritize_direct_id(isolated):
    first = store.create_task(text="docindex отчёт первого агента")
    second = store.create_task(text="Проверить docindex второй раз")
    store.update_task(second["id"], result="Итог по docindex")
    search_index.rebuild()

    def browse(**options):
        params = dict(q="docindex", browse=True, limit=1, **options)
        response = isolated.get("/api/context/search", params=params)
        assert response.status_code == 200
        return response.json()

    page = browse(kind="task")
    assert page["counts"]["task"] == 2 and page["next_offset"] == 1
    assert page["items"][0]["task_id"] == first["id"]
    next_page = browse(kind="task", offset=1)
    assert next_page["items"][0]["task_id"] == second["id"] and next_page["next_offset"] is None
    other = browse(kind="knowledge")
    assert other["items"] == [] and other["counts"] == page["counts"]
    direct = context.search_page(second["id"].split("-")[-1])
    assert direct["items"][0]["task_id"] == second["id"]
    assert isolated.get("/api/context/search", params=dict(q="docindex", browse=True, offset=-1)).status_code == 400


def test_search_newest_uses_time_within_the_same_day(isolated, monkeypatch):
    old = store.create_task(text="docindex")
    new = store.create_task(text="последний ответ про docindex")
    monkeypatch.setattr(search_index, "search_refs", lambda *_a, **_kw: [
        (old["id"], "2026-12-14T08:00:00"), (new["id"], "2026-12-14T22:00:00")])
    result = context.search_page("docindex", kind="task", order="newest")
    assert [hit["task_id"] for hit in result["items"]] == [new["id"], old["id"]]


def test_browse_counts_only_live_matches_before_paging(isolated):
    old = store.create_task(text="Текст, который будет исправлен")
    store.append_note(old["id"], "UPDATEFIND917")
    assert context.search_page("UPDATEFIND917")["counts"] == {"task": 1}
    store.edit_note(old["id"], 0, "Новая формулировка")
    assert context.search_page("UPDATEFIND917") == {"counts": {}, "items": [], "next_offset": None}

    # The full-text index cannot match a truncated token. The live document
    # must be visible before the next background rebuild even in this case.
    fresh = store.create_task(text="Новый результат updatefindword")
    page = context.search_page("updatefindw", limit=1)
    assert page["counts"] == {"task": 1} and page["next_offset"] is None
    assert page["items"][0]["task_id"] == fresh["id"]
    assert "updatefindword" in page["items"][0]["snippet"]
    assert context.search_page("формулировка")["items"][0]["task_id"] == old["id"]
    store.delete_task(fresh["id"])
    assert context.search_page("updatefindw")["counts"] == {}


def test_rebuild_reuses_unchanged_fts_and_repairs_offline_changes(isolated, monkeypatch):
    keep = store.create_task(text="STILLHERE917")["id"]
    changed = store.create_task(text="OLDVALUE917")["id"]
    removed = store.create_task(text="REMOVED917")["id"]
    search_index.rebuild()
    statements = []
    connect = search_index._connect

    def traced():
        conn = connect()
        conn.set_trace_callback(statements.append)
        return conn

    monkeypatch.setattr(search_index, "_connect", traced)
    assert search_index.rebuild() == 3
    assert not any(s.lower().startswith(("delete from tasks_fts", "insert into tasks_fts"))
                   for s in statements)
    path = store._task_path(changed)
    path.write_text(path.read_text().replace("OLDVALUE917", "NEWVALUE917"))
    store._task_path(removed).unlink()
    with search_index._db() as conn:
        conn.execute("insert into tasks_fts(id,text,tags) values(?,?,?)", (keep, "ORPHAN917", ""))
    assert search_index.rebuild() == 2
    assert ids("STILLHERE917") == [keep]
    assert ids("NEWVALUE917") == [changed]
    assert not ids("OLDVALUE917") and not ids("ORPHAN917")
    with search_index._db() as conn:
        assert conn.execute("select count(*) from tasks").fetchone() == (2,)
        assert conn.execute("select count(*) from tasks_fts").fetchone() == (2,)
        assert conn.execute("select count(*) from tasks t join tasks_fts f "
                            "on t.rowid=f.rowid and t.id=f.id").fetchone() == (2,)


def test_rebuild_rolls_back_partial_refresh(isolated, monkeypatch):
    one = store.create_task(text="FIRST917")["id"]
    store.create_task(text="LAST917")
    store._task_path(one).unlink()
    with monkeypatch.context() as scoped:
        def fail(*args, **kwargs):
            raise RuntimeError("interrupted")

        scoped.setattr(search_index, "_sync_task", fail)
        with pytest.raises(RuntimeError, match="interrupted"):
            search_index.rebuild()
    assert [tid for tid, _ in search_index.search_refs("FIRST917")] == [one]


def test_preview_cleans_only_matching_window_and_skips_unneeded_log(isolated, monkeypatch):
    body = "Длинный текст. " * 8000 + " **DOCINDEX** и [итоги](https://example.org)"
    clean = context._clean_md
    sizes = []

    def bounded(text):
        sizes.append(len(text))
        return clean(text)

    monkeypatch.setattr(context, "_clean_md", bounded)
    monkeypatch.setattr(type(config.TASKS), "read_text",
                        lambda *args, **kwargs: pytest.fail("journal re-read"))
    hit = context._fts_hits([{"id": "T777", "text": "Отчёт", "result": body}], "docindex")[0]
    assert "DOCINDEX и итоги" in hit["snippet"]
    assert len(hit["snippet"]) <= 421
    assert max(sizes) < 4096


def test_background_reconcile_handles_direct_edits_and_deletion(isolated, monkeypatch):
    t = store.create_task(text="violetalpha")["id"]
    stop = threading.Event()
    search_index.refresh_startup(stop)
    assert "violetalpha" in search_index.page_texts([t])[t]
    seen = []
    original = search_index._sync_task
    def counted(*args, **kwargs):
        seen.append(args[1]["id"])
        return original(*args, **kwargs)
    monkeypatch.setattr(search_index, "_sync_task", counted)
    search_index.refresh_startup(stop)
    assert not seen
    path = store._task_path(t)
    path.write_text(path.read_text().replace("violetalpha", "yellowbravo").replace("Violetalpha", "Yellowbravo"))
    search_index.refresh_startup(stop)
    assert seen == [t] and ids("yellowbravo") == [t] and not ids("violetalpha")
    path.unlink()
    search_index.refresh_startup(stop)
    assert not search_index.page_texts([t])


def test_cached_board_uses_persisted_briefs_and_refreshes_versions(isolated, monkeypatch):
    from server import board_cache
    t = store.create_task(text="карточка один")["id"]
    store.append_note(t, "тест")
    url = "/api/tasks?brief=1&changes=1"
    initial = isolated.get(url)
    assert initial.json()[0]["notes_count"] == 1
    monkeypatch.setattr(board_cache, "_root", None)
    with monkeypatch.context() as patch:
        patch.setattr(store, "_parse_task_cached", lambda *_a, **_kw: pytest.fail("cache miss"))
        assert isolated.get(url).json() == initial.json()
    path = store._task_path(t)
    path.write_text(path.read_text().replace("карточка один", "карточка два"))
    delta = isolated.get(url, headers={"If-None-Match": initial.headers["etag"]})
    assert delta.json()["changed"][0]["text"] == "карточка два"
    path.unlink()
    assert isolated.get(url, headers={"If-None-Match": delta.headers["etag"]}).json()["removed"] == [t]


def test_board_detects_new_verification_without_markdown_change(isolated):
    tid = store.create_task(text="Проверка результата")["id"]
    store.update_task(tid, verification="verified")
    url = "/api/tasks?brief=1&changes=1"
    initial = isolated.get(url)
    # Без независимого результата старый флаг карточки сам по себе не доказательство.
    assert initial.json()[0]["verification"] == "completed_unverified"
    (config.RESULTS / (tid + ".json")).write_text(json.dumps({
        "task_id": tid, "result": {"outcome": "verification_pending"}, "meta": {}
    }))
    delta = isolated.get(url, headers={"If-None-Match": initial.headers["etag"]})
    assert delta.status_code == 200
    assert delta.json()["changed"][0]["verification"] == "pending"


def test_browse_only_reads_journals_for_non_brief_matches(isolated, monkeypatch):
    first = store.create_task(text="SAMPLE719 письмо")["id"]
    second = store.create_task(text="Отчёт")["id"]
    path = store._task_path(second)
    path.write_text(path.read_text() + "\n## Журнал\n\nSAMPLE719 ответ\n")
    search_index.rebuild()
    called = []
    read_texts = search_index.page_texts

    def traced(keys):
        called.append(keys)
        return read_texts(keys)

    monkeypatch.setattr(search_index, "page_texts", traced)
    hits = context.search_page("SAMPLE719")["items"]
    assert {hit["task_id"] for hit in hits} == {first, second}
    assert all("SAMPLE719" in hit["snippet"] for hit in hits)
    assert called == [[second]]


def test_health_does_not_wait_for_fts_reconciliation(isolated, monkeypatch):
    assert not search_index.startup_stats()["by_status"]
    store.create_task(text="Очередь")
    monkeypatch.setitem(main._index_state, "status", "warming")
    monkeypatch.setattr(search_index, "stats", lambda: pytest.fail("full stats while warming"))
    response = isolated.get("/api/health").json()
    assert response["search_index"]["status"] == "warming"
    assert response["open_tasks"] == 1


def test_shared_catalog_invalidates_on_local_write_and_delete(isolated, monkeypatch):
    from server import board_cache
    tid = store.create_task(text="BEFORECATALOG917")["id"]
    state = watch.make_state()
    project = lambda t: {"id": t["id"], "text": t["text"]}
    with monkeypatch.context() as patch:
        patch.setattr(store, "task_files", lambda: pytest.fail("repeated scan"))
        assert store.list_tasks(use_snapshot=True)[0]["id"] == tid
        assert context._fingerprint()[1] is state["tasks"]
        assert board_cache.read(project, reuse=True)[0][0]["text"] == "BEFORECATALOG917"
    store.set_task_text(tid, "AFTERCATALOG917")
    assert store.observed_tasks() is None
    assert board_cache.read(project, reuse=True)[0][0]["text"] == "AFTERCATALOG917"
    watch.tick(lambda _: None, state)
    assert store.observed_tasks().versions == state["tasks"]
    store.delete_task(tid)
    assert store.observed_tasks() is None
    assert board_cache.read(project, reuse=True)[0] == []


def test_catalog_expires_without_watcher_and_queue_always_reads_live(isolated, monkeypatch):
    import dataclasses
    tid = store.create_task(text="OLDSNAPSHOT917")["id"]
    watch.make_state()
    catalog = store.observed_tasks()
    path = store._task_path(tid)
    path.write_text(path.read_text().replace("OLDSNAPSHOT917", "NEWSNAPSHOT917"))
    assert store.list_tasks()[0]["text"] == "NEWSNAPSHOT917"
    monkeypatch.setattr(store, "_catalog", dataclasses.replace(catalog, observed_at=catalog.observed_at - 3))
    assert store.observed_tasks() is None
    assert store.list_tasks(use_snapshot=True)[0]["text"] == "NEWSNAPSHOT917"


def test_concurrent_write_prevents_stale_catalog_publication(isolated, monkeypatch):
    tid = store.create_task(text="BEFOREWRITE917")["id"]
    scan = store.task_files

    def interrupted():
        yield from scan()
        store.set_task_text(tid, "AFTERWRITE917")

    with monkeypatch.context() as patch:
        patch.setattr(store, "task_files", interrupted)
        store.observe_task_files()
    assert store.observed_tasks() is None
    assert store.list_tasks(use_snapshot=True)[0]["text"] == "AFTERWRITE917"


def test_reconciled_index_uses_rowid_after_startup_insert_and_delete(isolated, monkeypatch):
    tid = store.create_task(text="FIRSTMATCH917")["id"]
    search_index.refresh_startup(threading.Event())
    statements = []
    connect = search_index._connect

    def traced():
        conn = connect()
        conn.set_trace_callback(statements.append)
        return conn

    monkeypatch.setattr(search_index, "_connect", traced)
    reader = search_index._reader

    def traced_reader():
        conn = reader()
        conn.set_trace_callback(statements.append)
        return conn

    monkeypatch.setattr(search_index, "_reader", traced_reader)
    other = store.create_task(text="WORD917 unrelated SECOND917")["id"]
    store.update_task(other, status="done")
    assert ids("WORD917 SECOND917", status="done") == [other]
    search_index.remove_task(tid)
    assert not ids("FIRSTMATCH917")
    assert ids("WORD917") == [other]
    joins = [s for s in statements if "where tasks_fts match" in s]
    assert joins and all("tasks.rowid=tasks_fts.rowid" in s for s in joins)
    assert not any("delete from tasks_fts where id=" in s for s in statements)


def test_stats_read_last_commit_while_writer_is_busy(isolated):
    from concurrent.futures import ThreadPoolExecutor
    store.create_task(text="Stats")
    with ThreadPoolExecutor(max_workers=1) as pool:
        with search_index._LOCK, search_index._db() as conn:
            conn.execute("update tasks set status='done'")
            assert pool.submit(search_index.stats).result(timeout=2)["by_status"] == {"open": 1}
    assert search_index.stats()["by_status"] == {"done": 1}


def test_replaced_knowledge_same_size_and_mtime_updates_search(isolated):
    import os
    p = config.KNOWLEDGE / "note.md"
    p.write_text("OLDSOURCE917")
    original = p.stat()
    assert context.search_page("OLDSOURCE917")["counts"] == {"knowledge": 1}
    tmp = p.with_suffix(".tmp")
    tmp.write_text("NEWSOURCE917")
    os.utime(tmp, ns=(original.st_atime_ns, original.st_mtime_ns))
    tmp.replace(p)
    assert context.search_page("NEWSOURCE917")["counts"] == {"knowledge": 1}
    assert context.search_page("OLDSOURCE917")["counts"] == {}


def test_digest_counts_all_recent_but_formats_only_six_newest(isolated, monkeypatch):
    from datetime import datetime, timedelta, timezone
    now = datetime.now(timezone.utc)
    rows = [dict(id=f"T{i}", status="done", text=f"Задача {i}",
                 updated=(now - timedelta(hours=i)).isoformat()) for i in (49, 7, 6, 5, 4, 3, 2, 1)]
    rows.extend([dict(status="done", updated="bad"), dict(status="scheduled"),
                 dict(id="T9", status="blocked", updated="bad", text="Проверить")])
    monkeypatch.setattr(store, "list_tasks", lambda **kw: rows)
    body = store.activity_digest()["body"]
    assert "Сделано за 48 ч · 7" in body and body.count("✅") == 6
    assert body.index("Задача 1") < body.index("Задача 6")
    assert "Задача 7" not in body and "Задача 49" not in body
    assert "Проверить" in body and "По расписанию · 1" in body


def test_wal_search_after_concurrent_reader_keeps_fast_path(isolated):
    from contextlib import closing
    tid = store.create_task(text="STABLEWAL917")["id"]
    search_index.rebuild()
    with closing(search_index._reader()) as reader:
        reader.execute("begin")
        assert reader.execute("select count(*) from tasks").fetchone() == (1,)
        store.update_task(tid, result="NEWWAL917")
    before = search_index.revision()
    assert ids("NEWWAL917") == [tid]
    assert "NEWWAL917" in search_index.page_texts([tid])[tid]
    assert search_index.revision() == before == search_index._aligned_revision


def test_concurrent_browse_builds_one_page_and_retries_failures(isolated, monkeypatch):
    from concurrent.futures import ThreadPoolExecutor
    calls, started, release = [], threading.Event(), threading.Event()

    def page(query, **kwargs):
        calls.append(query)
        if query == "failure" and calls.count(query) == 1:
            raise ValueError("temporary")
        started.set()
        assert release.wait(3)
        return {"items": [], "counts": {}, "next_offset": None}

    monkeypatch.setattr(context, "search_page", page)
    with ThreadPoolExecutor(max_workers=6) as pool:
        requests = [pool.submit(main.search_context, "parallel", browse=True) for _ in range(6)]
        assert started.wait(3)
        release.set()
        assert all(req.result(timeout=3)["items"] == [] for req in requests)
    assert calls == ["parallel"]
    with pytest.raises(ValueError):
        main.search_context("failure", browse=True)
    assert main.search_context("failure", browse=True)["items"] == []
    assert calls.count("failure") == 2


def test_incremental_search_updates_only_changed_documents(isolated, monkeypatch):
    unchanged = store.create_task(text="KEEPDOCUMENT917")["id"]
    old = store.create_task(text="REMOVEDOCUMENT917")["id"]
    edited = store.create_task(text="BEFOREDOCUMENT917")["id"]
    before = context._docs_cached()
    versions = context._DOC_CACHE["fp"][1]
    store.delete_task(old)
    store.set_task_text(edited, "AFTERDOCUMENT917")
    added = store.create_task(text="NEWDOCUMENT917")["id"]
    updated = context._fingerprint()[1]
    with monkeypatch.context() as patch:
        patch.setattr(store, "list_tasks", lambda **kw: pytest.fail("full catalog rebuild"))
        after = context._live_corpus(before, versions, updated, publish=True)
    docs = {doc["task_id"]: doc for doc in after[0]}
    assert set(docs) == {unchanged, edited, added}
    assert docs[unchanged] is next(d for d in before[0] if d["task_id"] == unchanged)
    assert "AFTERDOCUMENT917" in docs[edited]["body"]
    assert "NEWDOCUMENT917" in docs[added]["body"]
    assert all(len(part) == 3 for part in after)


def test_board_reuses_verified_markers_until_result_replaced(isolated, monkeypatch):
    from server import board_cache
    tid = store.create_task(text="Независимый результат")["id"]
    store.update_task(tid, verification="verified")
    watch.make_state()
    def project(task):
        return main._list_brief(task)
    original = board_cache.read(project, reuse=True)
    with monkeypatch.context() as patch:
        patch.setattr(board_cache, "_verification_stamp", lambda _: pytest.fail("repeated stat"))
        assert board_cache.read(project, reuse=True) is original
    assert original[0][0]["verification"] == "completed_unverified"
    store.atomic_write_text(config.RESULTS / (tid + ".json"), json.dumps({
        "task_id": tid, "result": {"outcome": "verification_pending"}, "meta": {}
    }))
    assert board_cache.read(project, reuse=True)[0][0]["verification"] == "pending"
