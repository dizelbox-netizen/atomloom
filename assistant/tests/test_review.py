"""Тесты автоматического кросс-агентного ревью (T727, решение владельца
12.11): eligibility, хук release done, антицикл, выбор ревьюера.

Первоисточники: T725 (инцидент), T726 (вариант Б), T727 (постановка)."""
import asyncio
import json
import pathlib
import time

import pytest
from fastapi.testclient import TestClient

from server import agents, config, main, results, review, store


@pytest.fixture(autouse=True)
def _iso_meta(tmp_path, monkeypatch):
    """Реестр дублей и runtime-пути — в tmp (иначе тесты пишут в живой
    state/meta/dupes.json и находят дубли несуществующих задач)."""
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "RESULTS", tmp_path / "results")
    monkeypatch.setattr(config, "ARTIFACTS", tmp_path / "artifacts")
    for d in (config.META, config.RUNTIME, config.RESULTS, config.ARTIFACTS):
        d.mkdir(parents=True, exist_ok=True)


@pytest.fixture()
def client(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "KNOWLEDGE", tmp_path / "knowledge")
    monkeypatch.setattr(config, "CONTEXT", tmp_path / "context")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "RESULTS", tmp_path / "results")
    monkeypatch.setattr(config, "ARTIFACTS", tmp_path / "artifacts")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.LEASES, config.KNOWLEDGE, config.CONTEXT, config.SKILLS,
              config.RESULTS, config.ARTIFACTS):
        d.mkdir(parents=True, exist_ok=True)
    return TestClient(main.app)


def _review_tasks(client):
    return [t for t in client.get("/api/tasks").json()
            if t.get("source") == "review"]


def _wait_review_task(client, timeout_s=3.0):
    end = time.time() + timeout_s
    while time.time() < end:
        rts = _review_tasks(client)
        if rts:
            return rts[0]
        time.sleep(0.05)
    return None


# --- eligibility (критерий охвата: хотя бы один из трёх признаков) ---------

def test_is_eligible_at_least_one_sign():
    assert review.is_eligible({"tags": ["research"]})
    assert review.is_eligible({"tags": ["аудит"]})
    assert review.is_eligible({"tags": ["quality", "отчёт"]})
    assert review.is_eligible({"tags": ["исследование market"]})
    assert review.is_eligible({"importance": "high"})
    # цифры (2+ знаков) в result
    assert review.is_eligible({"result": "Найдено 34 пути в 12 файлах"})
    # markdown-таблица в result
    assert review.is_eligible({"result": "| a | b |\n|---|---|\n| 1 | 2 |"})


def test_is_eligible_negative():
    assert not review.is_eligible({})
    assert not review.is_eligible({"importance": "normal", "tags": [],
                                   "result": "готово"})
    assert not review.is_eligible({"tags": ["напоминание"],
                                   "importance": "low", "result": ""})


# --- выбор ревьюера (другой включённый агент) ------------------------------

def test_pick_reviewer_excludes_author(monkeypatch):
    # флаги агентов изолируем: живой state/meta/agents.json может выключать
    # агентов владельцем (T365), тест не должен от него зависеть
    monkeypatch.setattr(agents, "read_flags", lambda: {})
    assert review.pick_reviewer("claude#1") in ("opencode", "codex")
    assert review.pick_reviewer("opencode") != "opencode"
    # выключены все, кроме автора — ревьюер не назначается
    monkeypatch.setattr(agents, "read_flags", lambda: {"codex": False})
    assert review.pick_reviewer("claude") == "opencode"
    monkeypatch.setattr(agents, "read_flags",
                        lambda: {"codex": False, "opencode": False})
    assert review.pick_reviewer("claude") == ""


# --- maybe_auto_review: юнит -----------------------------------------------

def _mk_parent(**kw):
    fields = {"text": "аудит кода"}
    fields.update(kw)
    return store.create_task(**fields)


def test_maybe_auto_review_creates_task(monkeypatch):
    t = _mk_parent(tags=["audit"])
    store.update_task(t["id"], status="done",
                      result="Разобрано, 34 пути в 12 файлах")
    rt = review.maybe_auto_review(store.read_task(t["id"]), "claude#1")
    assert rt is not None
    assert rt["source"] == "review"
    assert rt["runner"] != "claude"          # ревьюер — не автор
    assert rt["review_of"] == t["id"]
    assert t["id"] in rt["text"]
    parent = store.read_task(t["id"])
    assert parent["auto_review_count"] == 1


def test_maybe_auto_review_skips_review_tasks():
    rt = _mk_parent(text="ревью", source="review", tags=["review"],
                    allow_duplicate=True)
    store.update_task(rt["id"], status="done", result="проверено 12 пунктов")
    assert review.maybe_auto_review(store.read_task(rt["id"]), "codex") is None


def test_maybe_auto_review_max_iterations():
    t = _mk_parent(tags=["audit"])
    store.update_task(t["id"], status="done", auto_review_count=2)
    assert review.maybe_auto_review(store.read_task(t["id"]), "opencode") is None


def test_maybe_auto_review_allows_one_rework_iteration():
    t = _mk_parent(tags=["audit"])
    store.update_task(t["id"], status="done", auto_review_count=1)
    rt = review.maybe_auto_review(store.read_task(t["id"]), "opencode")
    assert rt is not None  # повторное ревью после rework — ровно 1 итерация
    assert store.read_task(t["id"])["auto_review_count"] == 2


def test_maybe_auto_review_not_eligible_and_stages():
    t = _mk_parent(text="что-то простое")
    store.update_task(t["id"], status="done", result="готово")
    assert review.maybe_auto_review(store.read_task(t["id"]), "opencode") is None
    # этап workflow не ревьюится — агрегируется родителем
    t2 = _mk_parent(text="этап", tags=["audit"])
    store.update_task(t2["id"], status="done", stage_name="Разбор")
    assert review.maybe_auto_review(store.read_task(t2["id"]), "opencode") is None


def test_maybe_auto_review_disabled(monkeypatch):
    monkeypatch.setattr(config, "REVIEW_ENABLED", False)
    t = _mk_parent(tags=["audit"])
    store.update_task(t["id"], status="done")
    assert review.maybe_auto_review(store.read_task(t["id"]), "opencode") is None


def test_maybe_auto_review_note_marked_as_agent():
    """T420: заметка хука с маркером [агент] — иначе цикл читает её как
    уточнение владельца и реоупенит done-задачу."""
    t = _mk_parent(tags=["audit"])
    store.update_task(t["id"], status="done")
    review.maybe_auto_review(store.read_task(t["id"]), "opencode")
    import pathlib
    fp = next(pathlib.Path(config.TASKS).rglob(t["id"] + ".md"))
    body = fp.read_text(encoding="utf-8")
    assert "[агент] [review]" in body


# --- интеграция: хук на release done (main.py) ------------------------------

def test_release_done_creates_review_task(client):
    tid = client.post("/api/tasks", json={"text": "аудит отчёта по коду",
                                          "tags": ["audit"]}).json()["id"]
    # fencing (assistant-006): release обязан предъявить run_id из claim
    lease = client.post(f"/api/tasks/{tid}/claim",
                        json={"agent": "opencode"}).json()["lease"]
    r = client.post(f"/api/tasks/{tid}/release",
                    json={"agent": "opencode", "status": "done",
                          "result": "готово, 12 находок",
                          "run_id": lease["run_id"]})
    assert r.status_code == 200
    rt = _wait_review_task(client)
    assert rt, "задача-ревью не создана на release done"
    assert rt["runner"] != "opencode"
    assert rt["review_of"] == tid
    # maybe_auto_review работает в фоновом потоке: счётчик может появиться
    # чуть позже самой задачи-ревью — ждём его, а не ловим гонку
    parent = client.get(f"/api/tasks/{tid}").json()
    for _ in range(60):
        if parent.get("auto_review_count"):
            break
        time.sleep(0.05)
        parent = client.get(f"/api/tasks/{tid}").json()
    assert parent["auto_review_count"] == 1


def test_release_done_non_eligible_no_review(client):
    tid = client.post("/api/tasks", json={"text": "что-то простое"}).json()["id"]
    lease = client.post(f"/api/tasks/{tid}/claim",
                        json={"agent": "opencode"}).json()["lease"]
    r = client.post(f"/api/tasks/{tid}/release",
                    json={"agent": "opencode", "status": "done",
                          "result": "готово", "run_id": lease["run_id"]})
    assert r.status_code == 200
    time.sleep(0.5)
    assert not _review_tasks(client), "неподходящая задача получила ревью"


def test_release_open_blocked_no_review(client):
    """Ревью только на done: open/blocked не порождают задач."""
    tid = client.post("/api/tasks", json={"text": "аудит",
                                          "tags": ["audit"]}).json()["id"]
    lease = client.post(f"/api/tasks/{tid}/claim",
                        json={"agent": "opencode"}).json()["lease"]
    r = client.post(f"/api/tasks/{tid}/release",
                    json={"agent": "opencode", "status": "blocked",
                          "result": "нужен доступ",
                          "run_id": lease["run_id"]})
    assert r.status_code == 200
    time.sleep(0.5)
    assert not _review_tasks(client)


# --- связь ревью с версией результата (assistant-004) -----------------------

def test_review_text_links_result_version():
    """Ревью связано с версией результата: attempt_id в тексте, инструкции
    адресного rework по finding_id."""
    t = _mk_parent(tags=["audit"])
    store.update_task(t["id"], status="done", result="34 пути")
    results.save_result(t["id"], dict(
        schema_version="1.0", task_id=t["id"], attempt_id="run-002",
        status="completed", outcome="verification_pending",
        summary="разобрано"))
    text = review._review_text(store.read_task(t["id"]), "claude#1")
    assert "attempt_id=run-002" in text
    assert "review-findings" in text
    assert "/rework" in text


def test_maybe_auto_review_reviewer_unavailable_note(monkeypatch):
    """assistant-004 (шаг 4): недоступность ревью — явно в чат задачи
    (маркер [агент] обязателен, T420), не только в журнал."""
    monkeypatch.setattr(agents, "read_flags",
                        lambda: dict(codex=False, opencode=False))
    t = _mk_parent(tags=["audit"])
    store.update_task(t["id"], status="done", result="12 находок")
    assert review.maybe_auto_review(store.read_task(t["id"]), "claude") is None
    import pathlib
    fp = next(pathlib.Path(config.TASKS).rglob(t["id"] + ".md"))
    body = fp.read_text(encoding="utf-8")
    assert "ревью недоступно" in body
    assert "[агент] [review]" in body


# --- финализация: один итоговый ответ и одно уведомление (T960, 14.11) ------

def _mk_result(tid, outcome="verification_pending", version=1):
    results.save_result(tid, dict(
        schema_version="1.0", task_id=tid, attempt_id="run-00%d" % version,
        status="completed", outcome=outcome, summary="итоговый отчёт"))
    return results.read_result_full(tid)


def _bound_review(monkeypatch):
    monkeypatch.setattr(review, "pick_reviewer", lambda _: "codex")
    t = _mk_parent(tags=["audit"])
    store.update_task(t["id"], status="done", result="12 выводов")
    results.save_result(t["id"], {"summary": "итог"}, by="claude#1", attempt_id="attempt-1")
    rt = review.maybe_auto_review(store.read_task(t["id"]), "claude#1")
    return t["id"], rt


def test_unavailable_review_preserves_final_answer_without_verified(monkeypatch):
    from server import notify
    sent = []
    monkeypatch.setattr(notify, "notify_final_answer", lambda t: sent.append(t["id"]))
    monkeypatch.setattr(review, "pick_reviewer", lambda _: "")
    t = _mk_parent(tags=["audit"])
    store.update_task(t["id"], status="done", result="12 выводов")
    _mk_result(t["id"])
    for _ in range(2):
        review.maybe_auto_review(store.read_task(t["id"]), "claude")
    assert results.get_outcome(t["id"]) == "completed_unverified"
    assert store.read_task(t["id"])["verification"] == "completed_unverified"
    assert sent == [t["id"]]
    notes = "\n".join(store.read_task(t["id"])["notes"])
    assert notes.count("[registry:final-answer]") == 1
    assert "независимая проверка текущей версии не подтверждена" in notes
    assert "все проверки, ревью и доработки завершены" not in notes


def test_review_is_bound_to_result_version_and_attempt(monkeypatch):
    tid, rt = _bound_review(monkeypatch)
    assert rt["review_attempt_id"] == "attempt-1"
    assert rt["review_result_version"] == 1
    assert "expected_version=1" in rt["text"]
    assert "expected_attempt_id=attempt-1" in rt["text"]
    # Та же попытка может сохранить новую редакцию: одного attempt_id мало.
    results.save_result(tid, {"summary": "новый итог"}, by="claude#1", attempt_id="attempt-1")
    assert review.on_review_done(rt, "codex") is None
    assert review.on_review_blocked(rt, "codex", "старое замечание") is None
    assert results.get_outcome(tid) == "verification_pending"
    assert store.read_task(tid)["status"] == "review"
    assert not any("Итоговый ответ" in n for n in store.read_task(tid)["notes"])


def test_same_agent_slots_are_not_independent_reviewers(monkeypatch):
    tid, rt = _bound_review(monkeypatch)
    # T3441 (08.12): ревью того же агента (другой слот) — не независимая
    # проверка; чтобы задача не висела в review вечно, финализируется
    # честно как completed_unverified.
    finalized = review.on_review_done(rt, "claude#2")
    assert finalized is not None and finalized["status"] == "done"
    assert results.get_outcome(tid) == "completed_unverified"
    with pytest.raises(ValueError, match="совпадать"):
        results.request_independent_review(tid, reviewer="claude#2")


def test_duplicate_review_hooks_notify_once_and_keep_proof(monkeypatch):
    from concurrent.futures import ThreadPoolExecutor
    from server import notify
    sent = []
    monkeypatch.setattr(notify, "notify_final_answer", lambda t: sent.append(t["id"]))
    tid, rt = _bound_review(monkeypatch)
    with ThreadPoolExecutor(max_workers=2) as executor:
        list(executor.map(lambda _: review.on_review_done(rt, "codex"), range(2)))
    full = results.read_result_full(tid)
    assert full["result"]["outcome"] == "verified"
    assert full["meta"]["reviewed_version"] == 1
    assert full["meta"]["reviewed_attempt_id"] == "attempt-1"
    assert full["meta"]["review_task_id"] == rt["id"]
    assert results.verification(tid)["independent_review"] is True
    assert sent == [tid]


def test_new_result_does_not_inherit_or_self_declare_verified(monkeypatch):
    from server import notify
    monkeypatch.setattr(notify, "notify_final_answer", lambda _: None)
    tid, rt = _bound_review(monkeypatch)
    review.on_review_done(rt, "codex")
    results.save_result(tid, {"summary": "новая версия", "outcome": "verified"},
                        by="claude#1", attempt_id="attempt-2")
    full = results.read_result_full(tid)
    assert full["result"]["outcome"] == "verification_pending"
    assert "verification_method" not in full["meta"]
    assert results.verification(tid)["independent_review"] is False


@pytest.mark.parametrize("review_disabled,review_task", [(True, False), (False, True), (False, False)])
def test_no_scheduled_review_is_completed_without_independent_verification(monkeypatch, review_disabled, review_task):
    monkeypatch.setattr(config, "REVIEW_ENABLED", not review_disabled)
    t = _mk_parent(tags=["review"] if review_task else [],
                   source="review" if review_task else "web")
    r = results.save_result(t["id"], {"summary": "готово"}, by="claude")
    assert r["outcome"] == "completed_unverified"
    assert store.read_task(t["id"])["verification"] == "completed_unverified"


def test_legacy_system_verified_is_read_only_unverified_in_registry(client):
    t = _mk_parent(tags=["audit"])
    _mk_result(t["id"])
    full = results.read_result_full(t["id"])
    full["result"]["outcome"] = "verified"
    full["meta"].update(verified_by="system", verified_note="лимит итераций ревью (2) исчерпан")
    results._write_file(t["id"], full)
    store.update_task(t["id"], verification="verified")
    p = results._result_path(t["id"])
    before = p.read_bytes()
    assert results.get_outcome(t["id"]) == "completed_unverified"
    api = client.get(f"/api/tasks/{t['id']}/result").json()
    assert api["result"]["outcome"] == "completed_unverified"
    assert api["meta"]["stored_outcome"] == "verified"
    assert api["verification"]["independent_review"] is False
    assert client.get(f"/api/tasks/{t['id']}").json()["verification"] == "completed_unverified"
    assert client.get("/api/tasks").json()[0]["verification"] == "completed_unverified"
    assert client.get("/api/tasks?brief=true").json()[0]["verification"] == "completed_unverified"
    assert client.get("/api/results?outcome=verified").json()["results"] == []
    assert len(client.get("/api/results?outcome=completed_unverified").json()["results"]) == 1
    assert p.read_bytes() == before


def test_legacy_real_review_keeps_verified_without_new_metadata(client):
    t = _mk_parent(tags=["audit"])
    _mk_result(t["id"], version=1)
    _mk_result(t["id"], version=2)
    full = results.read_result_full(t["id"])
    rt = _mk_parent(text="Ревью версии attempt_id=run-002)", source="review", tags=["review"], allow_duplicate=True)
    store.update_task(rt["id"], review_of=t["id"], status="done", runner="codex")
    full["result"]["outcome"] = "verified"
    full["meta"].update(verified_by="review", verified_at=store.now_iso(),
                        verified_note="ревью " + rt["id"] + " без замечаний")
    results._write_file(t["id"], full)
    p = results._result_path(t["id"])
    before = p.read_bytes()
    assert results.get_outcome(t["id"]) == "verified"
    assert results.read_result_full(t["id"])["meta"]["legacy_review_evidence"] is True
    assert len(client.get("/api/results?outcome=verified").json()["results"]) == 1
    assert p.read_bytes() == before


def test_legacy_verification_change_invalidates_detail_etag_without_task_rev(client):
    t = _mk_parent(tags=["audit"])
    _mk_result(t["id"])
    store.update_task(t["id"], verification="verified")
    full = results.read_result_full(t["id"])
    full["result"]["outcome"] = "verified"
    full["meta"].update(verified_by="system")
    results._write_file(t["id"], full)
    response = client.get(f"/api/tasks/{t['id']}")
    assert response.json()["verification"] == "completed_unverified"
    task_before = store._task_path(t["id"]).read_bytes()
    full["meta"].update(verification_method="independent_review", verified_by="codex",
                        reviewed_version=full["meta"]["version"],
                        reviewed_attempt_id=full["meta"]["attempt_id"])
    results._write_file(t["id"], full)
    changed = client.get(f"/api/tasks/{t['id']}", headers={"If-None-Match": response.headers["ETag"]})
    assert changed.status_code == 200
    assert changed.json()["verification"] == "verified"
    assert changed.headers["ETag"] != response.headers["ETag"]
    assert store._task_path(t["id"]).read_bytes() == task_before


def test_brief_list_normalizes_verification_once_per_task(client, monkeypatch):
    t = _mk_parent(tags=["audit"])
    _mk_result(t["id"])
    original = results.task_verification_view
    calls = []

    def tracked(task):
        calls.append(task["id"])
        return original(task)

    monkeypatch.setattr(results, "task_verification_view", tracked)
    response = client.get("/api/tasks?brief=true")
    assert response.status_code == 200
    assert calls == [t["id"]]


def test_replay_release_cleanup_never_invokes_owner_browser_tools(monkeypatch):
    import subprocess
    monkeypatch.setattr(config, "EVAL_REPLAY", True)
    monkeypatch.setattr(subprocess, "run", lambda *a, **kw: pytest.fail("browser cleanup in replay"))
    main._cleanup_browser_tabs()


def test_stale_review_mutations_return_409_without_changing_result(client, monkeypatch):
    tid, rt = _bound_review(monkeypatch)
    results.save_result(tid, {"summary": "новая версия", "findings": [dict(title="новая находка")]},
                        by="claude#1", attempt_id="attempt-2")
    p = results._result_path(tid)
    before = p.read_bytes()
    guard = dict(expected_version=rt["review_result_version"], expected_attempt_id=rt["review_attempt_id"])
    r = client.post(f"/api/tasks/{tid}/review-findings", json=dict(guard, findings=[dict(title="старое замечание")]))
    assert r.status_code == 409
    r = client.post(f"/api/tasks/{tid}/rework", json=dict(guard, finding_ids=["F001"]))
    assert r.status_code == 409
    assert p.read_bytes() == before


def test_late_review_does_not_finalize_owner_reopened_task(monkeypatch):
    tid, rt = _bound_review(monkeypatch)
    store.update_task(tid, status="open")
    assert review.on_review_done(rt, "codex") is None
    assert results.get_outcome(tid) == "verification_pending"
    assert store.read_task(tid)["status"] == "open"


def test_save_between_review_and_finalization_does_not_publish_new_version(monkeypatch):
    tid, rt = _bound_review(monkeypatch)
    original = results.mark_verified

    def replace_after_verification(*args, **kwargs):
        r = original(*args, **kwargs)
        results.save_result(tid, {"summary": "новая версия"}, by="claude#1", attempt_id="attempt-2")
        return r

    monkeypatch.setattr(results, "mark_verified", replace_after_verification)
    review.on_review_done(rt, "codex")
    assert results.get_outcome(tid) == "verification_pending"
    assert store.read_task(tid)["status"] == "review"
    assert not any("Итоговый ответ" in n for n in store.read_task(tid)["notes"])


def test_on_review_done_finalizes_without_rework(tmp_path, monkeypatch):
    """Ревью без rework → результат verified, в чате один итоговый ответ,
    задача помечена verification=verified."""
    from server import notify
    sent = []
    monkeypatch.setattr(notify, "tg_send",
                        lambda text: sent.append(text) or asyncio.sleep(0))
    t = _mk_parent(tags=["audit"], source="telegram")
    store.update_task(t["id"], status="done", result="34 пути")
    _mk_result(t["id"])
    rt = _mk_parent(text="ревью", source="review", tags=["review"],
                    allow_duplicate=True)
    store.update_task(rt["id"], review_of=t["id"])
    out = review.on_review_done(store.read_task(rt["id"]), "opencode")
    assert out is not None
    assert out["verification"] == "verified"
    full = results.read_result_full(t["id"])
    assert full["result"]["outcome"] == "verified"
    import pathlib
    body = next(pathlib.Path(config.TASKS).rglob(t["id"] + ".md")).read_text("utf-8")
    assert "Итоговый ответ" in body
    assert "[registry:final-answer]" in body
    assert sent, "итоговое уведомление не отправлено"


def test_on_review_done_skips_when_rework_requested(tmp_path):
    """Ревью вернуло rework → needs_rework: финализации нет, автор доработает."""
    t = _mk_parent(tags=["audit"])
    store.update_task(t["id"], status="done", result="34 пути")
    _mk_result(t["id"])
    data = results.read_result_full(t["id"])
    data["result"]["outcome"] = "needs_rework"
    results._write_file(t["id"], data)
    rt = _mk_parent(text="ревью", source="review", tags=["review"],
                    allow_duplicate=True)
    store.update_task(rt["id"], review_of=t["id"])
    assert review.on_review_done(store.read_task(rt["id"]), "opencode") is None
    assert results.get_outcome(t["id"]) == "needs_rework"
    # ждём доработку: verification остаётся pending, финализации не было
    assert store.read_task(t["id"]).get("verification") == "pending"


def test_on_review_done_idempotent(tmp_path):
    """Повторный вызов (гонка хуков) не публикует второй итоговый ответ."""
    t = _mk_parent(tags=["audit"])
    store.update_task(t["id"], status="done", result="34 пути")
    _mk_result(t["id"])
    rt = _mk_parent(text="ревью", source="review", tags=["review"],
                    allow_duplicate=True)
    store.update_task(rt["id"], review_of=t["id"])
    review.on_review_done(store.read_task(rt["id"]), "opencode")
    review.on_review_done(store.read_task(rt["id"]), "opencode")
    import pathlib
    body = next(pathlib.Path(config.TASKS).rglob(t["id"] + ".md")).read_text("utf-8")
    assert body.count("[registry:final-answer]") == 1


def test_finalize_strips_clarify_blocks_from_report(tmp_path):
    """Уточнение владельца 17.11 (T788): исполненные clarify-карточки из
    отчёта не едут внутри «Итогового ответа» — на выполненной задаче форм
    с ручным действием быть не должно. Хвост отчёта сохраняется."""
    t = _mk_parent(tags=["audit"])
    store.update_task(t["id"], status="done", result="итог")
    _mk_result(t["id"])
    report = pathlib.Path(config.RUNTIME) / (t["id"] + "-report.md")
    report.write_text('# Отчёт\n\nТекст анализа.\n\n```clarify\n{"title": "Старая карточка", "questions": []}\n```\n\nХвост отчёта.\n',
        encoding="utf-8")
    rt = _mk_parent(text="ревью", source="review", tags=["review"],
                    allow_duplicate=True)
    store.update_task(rt["id"], review_of=t["id"])
    review.on_review_done(store.read_task(rt["id"]), "opencode")
    body = next(pathlib.Path(config.TASKS).rglob(t["id"] + ".md")).read_text("utf-8")
    assert "Старая карточка" not in body
    assert chr(96) * 3 + "clarify" not in body
    assert "Хвост отчёта" in body
    assert "Текст анализа" in body


def test_maybe_auto_review_limit_exhausted_finalizes(tmp_path, monkeypatch):
    """Лмит итераций исчерпан → результат финализируется: владелец получает
    итоговый ответ и уведомление, а не тишину (T960)."""
    from server import notify
    monkeypatch.setattr(notify, "tg_send", lambda text: asyncio.sleep(0))
    t = _mk_parent(tags=["audit"])
    store.update_task(t["id"], status="done", auto_review_count=2,
                      result="34 пути")
    _mk_result(t["id"])
    assert review.maybe_auto_review(store.read_task(t["id"]), "opencode") is None
    assert results.get_outcome(t["id"]) == "completed_unverified"
    assert store.read_task(t["id"])["verification"] == "completed_unverified"


def test_save_result_resets_verification_pending(tmp_path):
    """Новое сохранение после rework — снова верификация pending
    (новая итерация ревью)."""
    t = _mk_parent(tags=["audit"])
    store.update_task(t["id"], status="done", verification="verified",
                      result="34 пути")
    _mk_result(t["id"])
    assert store.read_task(t["id"])["verification"] == "pending"


def test_report_text_prefers_runtime_report(tmp_path):
    """Итоговый ответ берётся из state/runtime/<id>-report.md (актуальная
    версия автора), фолбэк — result задачи."""
    t = _mk_parent(tags=["audit"])
    store.update_task(t["id"], status="done", result="краткий результат")
    rp = pathlib.Path(config.RUNTIME) / (t["id"] + "-report.md")
    rp.write_text("# Финальный отчёт\nтаблица", encoding="utf-8")
    assert review._report_text(t["id"]).startswith("# Финальный отчёт")
    rp.unlink()
    assert review._report_text(t["id"]) == "краткий результат"


def test_full_cycle_finalizes_after_review_done(client, monkeypatch):
    """Интеграция (T960): release done → задача-ревью → release ревью без
    замечаний → результат исходной задачи verified, один итоговый ответ
    в чате. Промежуточный done уведомлений не создаёт (проверка канала —
    в test_notify)."""
    from server import notify
    monkeypatch.setattr(notify, "tg_send", lambda text: asyncio.sleep(0))
    tid = client.post("/api/tasks", json={"text": "аудит отчёта",
                                          "tags": ["audit"],
                                          "source": "telegram"}).json()["id"]
    lease = client.post(f"/api/tasks/{tid}/claim",
                        json={"agent": "opencode"}).json()["lease"]
    client.post(f"/api/tasks/{tid}/release",
                json={"agent": "opencode", "status": "done",
                      "result": "готово, 12 находок",
                      "run_id": lease["run_id"]})
    rt = _wait_review_task(client)
    assert rt, "задача-ревью не создана"
    parent = client.get(f"/api/tasks/{tid}").json()
    assert parent["verification"] == "pending"
    # ревьюер завершает release done (без rework)
    rlease = client.post(f"/api/tasks/{rt['id']}/claim",
                         json={"agent": "claude"}).json()["lease"]
    time.sleep(0.3)  # фоновый maybe_auto_review мог ещё писать
    client.post(f"/api/tasks/{rt['id']}/release",
                json={"agent": "claude", "status": "done",
                      "result": "замечаний нет",
                      "run_id": rlease["run_id"]})
    time.sleep(0.5)  # фоновый on_review_done
    parent = client.get(f"/api/tasks/{tid}").json()
    assert parent["verification"] == "verified"
    full = results.read_result_full(tid)
    assert full["result"]["outcome"] == "verified"
    body = next(pathlib.Path(config.TASKS).rglob(tid + ".md")).read_text("utf-8")
    assert "Итоговый ответ" in body


def test_on_review_blocked_notifies_and_does_not_finalize(tmp_path, monkeypatch):
    """F001 (T960): blocked задачи-ревью — владелец не остаётся в тишине:
    заметка в чате исходной задачи, уведомление по её каналам, НО результат
    не финализируется (ревью его не подтвердило)."""
    from server import notify
    sent = []
    monkeypatch.setattr(notify, "tg_send",
                        lambda text: sent.append(text) or asyncio.sleep(0))
    t = _mk_parent(tags=["audit"], source="telegram")
    store.update_task(t["id"], status="done", result="34 пути")
    _mk_result(t["id"])
    rt = _mk_parent(text="ревью", source="review", tags=["review"],
                    allow_duplicate=True)
    store.update_task(rt["id"], review_of=t["id"])
    out = review.on_review_blocked(store.read_task(rt["id"]), "opencode",
                                   reason="нужен доступ к логам")
    assert out is not None
    # результат ждёт ревью: финализации нет
    assert results.get_outcome(t["id"]) == "verification_pending"
    assert store.read_task(t["id"]).get("verification") == "pending"
    # владелец информирован: заметка с маркером + уведомление в ТГ
    import pathlib as pl
    body = next(pl.Path(config.TASKS).rglob(t["id"] + ".md")).read_text("utf-8")
    assert "завершена блокировкой" in body
    assert "[агент] [review]" in body
    assert "Итоговый ответ" not in body
    assert sent and "не завершено" in sent[0]


def test_on_review_blocked_skips_when_verified(tmp_path):
    """Уже финализировано (другая итерация ревью) — блокировка второй
    задачи-ревью ничего не меняет."""
    t = _mk_parent(tags=["audit"])
    store.update_task(t["id"], status="done", result="34 пути")
    _mk_result(t["id"])
    results.mark_verified(t["id"], by="review", note="первое ревью")
    rt = _mk_parent(text="ревью", source="review", tags=["review"],
                    allow_duplicate=True)
    store.update_task(rt["id"], review_of=t["id"])
    assert review.on_review_blocked(store.read_task(rt["id"]), "opencode") is None
    import pathlib
    body = next(pathlib.Path(config.TASKS).rglob(t["id"] + ".md")).read_text("utf-8")
    assert "завершена блокировкой" not in body


# --- T1046: статусы review / waits_owner (владелец 16.11) --------------------

def test_maybe_auto_review_sets_review_status():
    """R1: release done с запущенным ревью — исходная задача «Под ревью»,
    а не «Выполнена»; в done её вернёт финализация."""
    t = _mk_parent(tags=["audit"])
    store.update_task(t["id"], status="done", result="Разобрано, 34 пути")
    rt = review.maybe_auto_review(store.read_task(t["id"]), "claude#1")
    assert rt is not None
    assert store.read_task(t["id"])["status"] == "review"


def test_maybe_auto_review_skips_waits_owner():
    """Задача в waits_owner (неотвеченный clarify) ревью не получает —
    сначала должен ответить владелец."""
    t = _mk_parent(tags=["audit"])
    store.update_task(t["id"], status="waits_owner", result="34 пути")
    assert review.maybe_auto_review(store.read_task(t["id"]), "opencode") is None


def test_maybe_auto_review_stale_done_snapshot_skipped():
    """Гонка release/фон: снимок агента ещё done, файл уже waits_owner —
    ревью по неактуальному снимку не запускается."""
    t = _mk_parent(tags=["audit"])
    store.update_task(t["id"], status="done", result="34 пути")
    snapshot = store.read_task(t["id"])
    store.update_task(t["id"], status="waits_owner")
    assert review.maybe_auto_review(snapshot, "opencode") is None


def test_on_review_done_returns_review_to_done(tmp_path):
    """Финализация после ревью — статус review возвращается в done."""
    t = _mk_parent(tags=["audit"])
    parent = _mk_parent(text="Главная задача", allow_duplicate=True)
    store.update_task(parent["id"], children=[t["id"]])
    store.update_task(t["id"], parent=parent["id"], status="review", result="34 пути")
    _mk_result(t["id"])
    rt = _mk_parent(text="ревью", source="review", tags=["review"],
                    allow_duplicate=True)
    store.update_task(rt["id"], review_of=t["id"])
    review.on_review_done(store.read_task(rt["id"]), "opencode")
    assert store.read_task(t["id"])["status"] == "done"
    assert store.read_task(parent["id"])["status"] == "done"


def test_final_answer_keeps_pending_clarify_visible():
    """T1092: «Итоговый ответ» не перекрывает неотвеченную clarify-карточку —
    блок карточки добавляется в конец итогового сообщения."""
    t = _mk_parent(tags=["audit"])
    block = json.dumps(dict(title="Нужны уточнения",
                            questions=[dict(text="Вариант?")]),
                       ensure_ascii=False)
    store.append_note(t["id"], "[агент] Нужны уточнения\n\n"
                      + store.CLARIFY_FENCE + "\n" + block
                      + "\n" + chr(96) * 3)
    store.update_task(t["id"], status="review", result="34 пути")
    _mk_result(t["id"])
    rt = _mk_parent(text="ревью", source="review", tags=["review"],
                    allow_duplicate=True)
    store.update_task(rt["id"], review_of=t["id"])
    review.on_review_done(store.read_task(rt["id"]), "opencode")
    notes = store.read_task(t["id"])["notes"]
    final = notes[-1]
    assert "Итоговый ответ" in final
    # карточка — в самом конце итогового ответа (после него только тег
    # реестра), форма видна владельцу
    body = final.replace("[registry:final-answer]", "").rstrip()
    assert body.endswith(chr(96) * 3)
    assert "Вариант?" in body
    assert store.has_pending_clarify(t["id"])


def test_on_review_blocked_sets_waits_owner():
    """Ревью завершилось блокировкой — исходная задача «Требует действия
    владельца», а не «Выполнена» (решение за владельцем)."""
    t = _mk_parent(tags=["audit"])
    store.update_task(t["id"], status="review", result="34 пути")
    rt = _mk_parent(text="ревью", source="review", tags=["review"],
                    allow_duplicate=True)
    store.update_task(rt["id"], review_of=t["id"])
    review.on_review_blocked(store.read_task(rt["id"]), "opencode", "нет доступа")
    assert store.read_task(t["id"])["status"] == "waits_owner"


def test_has_pending_clarify():
    """R3: неотвеченная clarify-форма — агентская заметка с блоком вопросов;
    ответ владельца снимает признак."""
    t = _mk_parent()
    assert not store.has_pending_clarify(t["id"])
    store.append_note(t["id"], "[агент] Отчёт готов")
    assert not store.has_pending_clarify(t["id"])
    block = json.dumps(dict(title="Нужны уточнения",
                            questions=[dict(text="Вариант?")]))
    store.append_note(t["id"], "[агент] Нужны уточнения\n\n"
                      + store.CLARIFY_FENCE + "\n" + block
                      + "\n" + chr(96) * 3)
    assert store.has_pending_clarify(t["id"])
    store.append_note(t["id"], "Ответы на уточнения: 1. Вариант? — А")
    assert not store.has_pending_clarify(t["id"])


def test_has_pending_clarify_not_hidden_by_agent_note():
    """T1092: заметки агента поверх карточки («Итоговый ответ», статус
    ревью) форму не прячут — инцидент T788 16.11: карточка 14:40 была
    перекрыта «Итоговым ответом» 14:41, владелец не видел вопрос.
    Снимает признак только ответ владельца."""
    t = _mk_parent()
    block = json.dumps(dict(title="Нужны уточнения",
                            questions=[dict(text="Вариант?")]),
                       ensure_ascii=False)
    store.append_note(t["id"], "[агент] Нужны уточнения\n\n"
                      + store.CLARIFY_FENCE + "\n" + block
                      + "\n" + chr(96) * 3)
    store.append_note(t["id"], "[агент] [review] Автоматическое ревью: "
                      "создана задача R1 (ревьюер: opencode)")
    store.append_note(t["id"], "[агент] [review] ✅ **Итоговый ответ** — "
                      "задача выполнена")
    assert store.has_pending_clarify(t["id"])
    # блок карточки извлекается целиком (с ограждениями) — финализация
    # добавляет его в конец «Итогового ответа»
    txt = store.pending_clarify_text(t["id"])
    assert txt is not None
    assert txt.startswith(store.CLARIFY_FENCE)
    assert txt.endswith(chr(96) * 3)
    assert "Вариант?" in txt
    store.append_note(t["id"], "Ответы на уточнения: 1. Вариант? — А")
    assert not store.has_pending_clarify(t["id"])
    assert store.pending_clarify_text(t["id"]) is None

def test_has_pending_clarify_ignores_inline_fence_mention():
    """T1092 (уточнение владельца 17.11): inline-упоминание фенса в тексте
    отчёта («цитатой ```clarify внутри другой агентской заметки») — НЕ
    карточка: «Итоговый ответ» о самом механизме clarify не должен
    открывать диалог «Требуется действие» на done-задаче. Реальный кейс —
    заметка 10:11:30 в самой задаче T1092."""
    t = _mk_parent()
    store.append_note(t["id"], "[агент] [review] ✅ **Итоговый ответ** — "
                      "задача выполнена\n\n### Риски и ограничения\n\n"
                      "- Карточка, «перекрытая» цитатой "
                      + store.CLARIFY_FENCE + " внутри другой агентской "
                      "заметки (не настоящая форма), теоретически может "
                      "дать ложный диалог")
    assert not store.has_pending_clarify(t["id"])
    assert store.pending_clarify_text(t["id"]) is None
    # фенс сразу после маркера «[агент] » (заметка начинается с блока,
    # T674) — по-прежнему карточка
    block = json.dumps(dict(title="Нужны уточнения",
                            questions=[dict(text="Вариант?")]),
                       ensure_ascii=False)
    store.append_note(t["id"], "[агент] " + store.CLARIFY_FENCE + "\n"
                      + block + "\n" + chr(96) * 3)
    assert store.has_pending_clarify(t["id"])
    assert store.pending_clarify_text(t["id"]) is not None


def test_pending_clarify_text_none_without_clarify():
    """Без карточки в чате блок не извлекается."""
    t = _mk_parent()
    store.append_note(t["id"], "[агент] Отчёт готов, 34 пути")
    assert store.pending_clarify_text(t["id"]) is None


def test_release_done_pending_clarify_waits_owner(client):
    """R3: release done при неотвеченной clarify — waits_owner вместо done;
    ревью не запускается, ответ владельца возвращает задачу в работу."""
    tid = client.post("/api/tasks", json=dict(text="аудит",
                                              tags=["audit"])).json()["id"]
    block = json.dumps(dict(questions=[dict(text="Вариант?")]))
    store.append_note(tid, "[агент] Нужны уточнения\n\n"
                      + store.CLARIFY_FENCE + "\n" + block
                      + "\n" + chr(96) * 3)
    lease = client.post("/api/tasks/" + tid + "/claim",
                        json=dict(agent="opencode")).json()["lease"]
    r = client.post("/api/tasks/" + tid + "/release",
                    json=dict(agent="opencode", status="done",
                              result="готово, 12 находок",
                              run_id=lease["run_id"]))
    assert r.status_code == 200
    time.sleep(0.5)
    parent = client.get("/api/tasks/" + tid).json()
    assert parent["status"] == "waits_owner"
    assert not _review_tasks(client)
    client.post("/api/tasks/" + tid + "/note",
                json=dict(text="Ответы на уточнения: 1. Вариант? — А"))
    assert client.get("/api/tasks/" + tid).json()["status"] == "open"


def test_release_done_after_owner_answer_is_done(client):
    """Ответ владельца после clarify — обычный done (ревью по цифрам может
    запуститься в фоне), waits_owner не ставится."""
    tid = client.post("/api/tasks", json=dict(text="аудит",
                                              tags=["audit"])).json()["id"]
    block = json.dumps(dict(questions=[dict(text="Вариант?")]))
    store.append_note(tid, "[агент] Нужны уточнения\n\n"
                      + store.CLARIFY_FENCE + "\n" + block
                      + "\n" + chr(96) * 3)
    store.append_note(tid, "Ответы на уточнения: 1. Вариант? — А")
    lease = client.post("/api/tasks/" + tid + "/claim",
                        json=dict(agent="opencode")).json()["lease"]
    r = client.post("/api/tasks/" + tid + "/release",
                    json=dict(agent="opencode", status="done",
                              result="готово, 34 пути",
                              run_id=lease["run_id"]))
    assert r.status_code == 200
    parent = client.get("/api/tasks/" + tid).json()
    assert parent["status"] in ("done", "review")


# --- дедлок ревью (инцидент 07.12, T3349): свободный ревьюер + сторож -------

def test_pick_reviewer_prefers_free_agent(monkeypatch):
    """Ревьюер не должен пиниться на занятого агента, если есть свободный:
    занятый ревьюер — единственный кандидат на ревью задачи, которую держит
    его слот, — замыкал дедлок (T3349)."""
    monkeypatch.setattr(agents, "read_flags", lambda: {})
    monkeypatch.setattr(config, "AGENT_LOOP_AGENTS",
                        ["opencode", "claude", "codex"])
    monkeypatch.setattr(store, "list_tasks",
                        lambda *a, **kw: [{"id": "p1", "status": "in_progress",
                                           "assignee": "opencode"}])
    assert review.pick_reviewer("claude") == "codex"
    # все кандидаты заняты — назначаем первого по порядку (не "")
    monkeypatch.setattr(store, "list_tasks",
                        lambda *a, **kw: [
                            {"id": "p1", "status": "in_progress",
                             "assignee": "opencode"},
                            {"id": "p2", "status": "in_progress",
                             "assignee": "codex"}])
    assert review.pick_reviewer("claude") in ("opencode", "codex")
    monkeypatch.setattr(store, "list_tasks", lambda *a, **kw: [])
    assert review.pick_reviewer("claude") == "opencode"


def test_desired_replicas_pinned_review_gets_slot():
    """Пинованная открытая задача (кросс-ревью) даёт агенту допслот, даже
    если очередь почти пуста — иначе задача вечно ждёт слот, занятый
    родителем, который ждёт её же (T3349)."""
    from server import orchestrator
    assert orchestrator.desired_replicas(0, 1, pinned=0) == 1
    assert orchestrator.desired_replicas(1, 1, pinned=1) == 2
    # лимит реплик уважается
    assert orchestrator.desired_replicas(50, 3, pinned=1) == 3


def _mk_review_stall(monkeypatch, final_s):
    """Родитель (audit) + его авто-ревью в статусе open."""
    monkeypatch.setattr(config, "REVIEW_STALL_UNPIN_S", 0)
    monkeypatch.setattr(config, "REVIEW_STALL_FINAL_S", final_s)
    monkeypatch.setattr(agents, "read_flags", lambda: {})
    t = _mk_parent(tags=["audit"])
    store.update_task(t["id"], status="done",
                      result="Разобрано, 34 пути в 12 файлах")
    rt = review.maybe_auto_review(store.read_task(t["id"]), "claude")
    assert rt is not None
    assert store.read_task(t["id"])["status"] == "review"
    return t, rt


def test_sweep_stalled_unpins_runner(monkeypatch):
    """Залипшее ревью: пин runner снимается, ревью становится доступно
    любому агенту; проверяемая задача остаётся в review (финализация —
    только по жёсткому таймауту)."""
    t, rt = _mk_review_stall(monkeypatch, final_s=3600)
    assert store.read_task(rt["id"]).get("runner")  # пин был
    touched = review.sweep_stalled()
    assert rt["id"] in touched
    assert store.read_task(rt["id"]).get("runner") == ""
    assert store.read_task(t["id"])["status"] == "review"


def test_sweep_stalled_finalizes_after_hard_timeout(monkeypatch):
    """Ревью недоступно совсем (жёсткий таймаут) — результат проверяемой
    задачи финализируется как completed_unverified, цепочка не висит вечно."""
    t, rt = _mk_review_stall(monkeypatch, final_s=0)
    touched = review.sweep_stalled()
    assert t["id"] in touched
    t2 = store.read_task(t["id"])
    assert t2["status"] == "done"
    # структурированного результата в тесте нет — исход виден в карточке
    assert t2.get("verification") == "completed_unverified"


# --- T3657 rework F002: ветка отключённого ревью ----------------------------

def test_maybe_auto_review_disabled_replay_keeps_verification(monkeypatch):
    """T3657 F002 (б): повторный release уже финализированной задачи при
    отключённом ревью НЕ перезаписывает верификацию — дедуп по ключу
    срабатывает до mark_completed_unverified."""
    monkeypatch.setattr(config, "REVIEW_ENABLED", False)
    t = _mk_parent(tags=["audit"])
    store.update_task(t["id"], status="done", result="готово")
    _mk_result(t["id"])
    assert review.maybe_auto_review(store.read_task(t["id"]), "opencode") is None
    assert store.read_task(t["id"])["final_answer_key"]
    # независимая верификация (например, ревью прошло до отключения настройки)
    results.mark_verified(t["id"], by="codex", note="подтверждено")
    # повторный release той же версии: ключ совпал — верификация остаётся
    assert review.maybe_auto_review(store.read_task(t["id"]), "opencode") is None
    assert results.read_result_full(t["id"])["result"]["outcome"] == "verified"


def test_maybe_auto_review_disabled_skips_review_tasks(monkeypatch):
    """T3657 F002 (а): при отключённом ревью завершённая задача-ревью сама
    не финализируется — «Итоговый ответ» не уходит в её чат."""
    monkeypatch.setattr(config, "REVIEW_ENABLED", False)
    rt = _mk_parent(text="ревью", source="review", tags=["review"],
                    allow_duplicate=True)
    store.update_task(rt["id"], status="done", result="проверено")
    _mk_result(rt["id"])
    assert review.maybe_auto_review(store.read_task(rt["id"]), "codex") is None
    assert not store.read_task(rt["id"]).get("final_answer_key")


def test_maybe_auto_review_disabled_rereads_owner_reopened_task(monkeypatch):
    """T3657 F002: ветка отключённого ревью перечитывает задачу (T1046) —
    уточнение владельца, вернувшее задачу в работу до фонового хука,
    не получает финализацию по устаревшему снимку."""
    monkeypatch.setattr(config, "REVIEW_ENABLED", False)
    t = _mk_parent(tags=["audit"])
    store.update_task(t["id"], status="done", result="готово")
    snapshot = store.read_task(t["id"])
    store.update_task(t["id"], status="open")  # владелец вернул уточнением
    assert review.maybe_auto_review(snapshot, "opencode") is None
    assert not store.read_task(t["id"]).get("final_answer_key")
