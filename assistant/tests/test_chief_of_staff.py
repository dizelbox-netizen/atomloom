from concurrent.futures import ThreadPoolExecutor
from datetime import date, datetime, timedelta, timezone

import pytest
from fastapi.testclient import TestClient

from server import chief_day_plan, chief_of_staff as chief
from server import config, email, leases, notify, queue_service, results, review, store, workflow
from server.main import app

API = "/api/chief-of-staff"
OWNER = {"x-assistant-token": "chief-test-owner"}


@pytest.fixture
def client(tmp_path, monkeypatch):
    for attr in ("META", "TASKS", "KNOWLEDGE", "SKILLS", "RUNTIME", "LEASES", "RESULTS", "ARTIFACTS"):
        monkeypatch.setattr(config, attr, tmp_path / attr.lower())
    monkeypatch.setattr(config, "KNOWLEDGE_ENGINE_ENABLED", True)
    monkeypatch.setattr(config, "BRIDGE_API_TOKEN", OWNER["x-assistant-token"])
    monkeypatch.setattr(notify, "on_task_event", lambda *_: None)
    return TestClient(app, base_url="http://localhost", client=("127.0.0.1", 5001))


DAY = date(2026, 11, 20)
DAY_PLAN = f"{API}/day-plans/{DAY}"


def save_day_plan(client, text="Сверить цифры\nПодготовить сводку", revision=0):
    response = client.put(DAY_PLAN, json={"text": text, "revision": revision})
    assert response.is_success, response.text
    return response.json()


def control_day_plan(client, plan, action):
    response = client.post(DAY_PLAN, json={"action": action, "revision": plan["revision"]})
    assert response.is_success, response.text
    return response.json()


def test_day_plan_accepts_pasted_list_and_preserves_area_and_revision(client):
    plan = save_day_plan(client, "1.  Сверить цифры\r\n\r\n- [ ] Подготовить сводку\n• Проверить сводку")
    assert [step["text"] for step in plan["steps"]] == [
        "Сверить цифры", "Подготовить сводку", "Проверить сводку",
    ]
    assert client.get(DAY_PLAN).json() == plan
    assert client.get(f"{API}/day-plans/2026-11-21").json()["steps"] == []
    assert client.get(DAY_PLAN + "?area=personal").json()["steps"] == []
    assert client.put(DAY_PLAN, json={"text": "Устаревшие правки", "revision": 0}).status_code == 409
    assert client.put(DAY_PLAN, json={"text": "- [ ]", "revision": 1}).status_code == 400
    assert client.put(DAY_PLAN, json={"text": "я" * 32001, "revision": 1}).status_code == 422
    assert client.get(DAY_PLAN).json() == plan
    assert store.list_tasks() == []


def test_day_plan_dispatches_next_task_after_release_and_pause(client, monkeypatch):
    monkeypatch.setattr(config, "REVIEW_ENABLED", False)
    plan = save_day_plan(client)
    running = control_day_plan(client, plan, "start")
    first, second = running["steps"]
    first_id = first["task_id"]
    assert first_id and second["task_id"] is None
    assert [task["id"] for task in queue_service.ready_tasks()] == [first_id]
    assert client.post(DAY_PLAN, json={"action": "start", "revision": plan["revision"]}).status_code == 409
    assert client.put(DAY_PLAN, json={"text": "Сменить пункт", "revision": running["revision"]}).status_code == 409
    assert chief.tick()[0] == []

    claim = client.post(f"/api/tasks/{first_id}/claim", json={"agent": "codex"})
    assert claim.is_success, claim.text
    run_id = claim.json()["lease"]["run_id"]
    assert chief.tick()[0] == []
    paused = control_day_plan(client, running, "pause")
    completed = client.post(f"/api/tasks/{first_id}/release", json={
        "agent": "codex", "run_id": run_id, "status": "done", "result": "Цифры сверены",
    })
    assert completed.is_success, completed.text
    store.update_task(first_id, status="archived")
    assert chief.tick()[0] == []
    assert client.get(DAY_PLAN).json()["steps"][0]["status"] == "DONE"

    resumed = control_day_plan(client, paused, "resume")
    second_id = resumed["steps"][1]["task_id"]
    assert [task["id"] for task in queue_service.ready_tasks()] == [second_id]
    assert first_id in store.read_task(second_id)["text"]
    store.update_task(second_id, status="done", result="Сводка готова")
    assert chief.tick()[0] == []
    assert client.get(DAY_PLAN).json()["state"] == "done"
    assert len(store.list_tasks()) == 2


def test_day_plan_waits_for_existing_task_gates_and_current_review(client, monkeypatch):
    monkeypatch.setattr(config, "REVIEW_ENABLED", True)
    plan = control_day_plan(client, save_day_plan(client), "start")
    task_id = plan["steps"][0]["task_id"]
    for task_status, plan_status in [
        ("waits_owner", "WAITING_OWNER"), ("blocked", "NEEDS_CLARIFICATION"),
        ("review", "VERIFYING"), ("beta", "WAITING_OWNER"), ("dropped", "CANCELLED"),
    ]:
        store.update_task(task_id, status=task_status)
        assert chief.tick()[0] == []
        assert client.get(DAY_PLAN).json()["steps"][0]["status"] == plan_status
    store.update_task(task_id, status="done", run_id="current", importance="high", result="Цифры сверены")
    assert review.requires_review(store.read_task(task_id))
    results.save_cli_result(task_id, {"result": "Цифры сверены"}, agent="codex", run_id="previous")
    results.mark_completed_unverified(task_id)
    assert chief.tick()[0] == []
    results.save_cli_result(task_id, {"result": "Цифры сверены"}, agent="codex", run_id="current")
    assert chief.tick()[0] == []
    results.mark_completed_unverified(task_id)
    store.update_task(task_id, quality=[{"status": "pending"}])
    assert chief.tick()[0] == []
    assert client.get(DAY_PLAN).json()["steps"][0]["status"] == "VERIFYING"
    store.update_task(task_id, quality=[{"status": "passed"}])
    assert len(chief.tick()[0]) == 1


def test_day_plan_recovers_dispatch_after_partial_write_and_concurrent_ticks(client, monkeypatch):
    plan = save_day_plan(client)
    chief_day_plan.control("work", DAY, plan["revision"], "start")
    save = chief_day_plan._save

    def fail_checkpoint(*_args):
        raise OSError("Запись прервалась после постановки задачи")

    with monkeypatch.context() as patch:
        patch.setattr(chief_day_plan, "_save", fail_checkpoint)
        with pytest.raises(OSError):
            chief_day_plan.advance("work", DAY)
    first_id = store.list_tasks()[0]["id"]
    assert client.get(DAY_PLAN).json()["steps"][0]["task_id"] is None
    assert chief_day_plan._save is save
    with ThreadPoolExecutor(max_workers=4) as pool:
        list(pool.map(lambda _: chief_day_plan.tick(), range(8)))
    assert client.get(DAY_PLAN).json()["steps"][0]["task_id"] == first_id
    assert [task["id"] for task in store.list_tasks()] == [first_id]


def test_day_plan_agent_cannot_approve_and_personal_stays_draft(client):
    endpoint = DAY_PLAN + "?area=personal"
    plan = client.put(endpoint, json={"text": "Личное дело", "revision": 0}).json()
    action = {"action": "start", "revision": plan["revision"]}
    assert client.post(endpoint, json=action).status_code == 403
    assert client.post(DAY_PLAN, json=action, headers={"X-Assistant-Agent": "codex"}).status_code == 403
    assert client.get(endpoint).json() == plan
    assert chief.tick()[0] == []


def capture(client, **fields):
    payload = dict(area="work", title="Проверить отчёт", event_id="event-1")
    payload.update(fields)
    res = client.post(API + "/events", json=payload)
    assert res.status_code == 200, res.text
    return res.json()["entry"]


def decide(client, row, decision="approve", headers=None):
    return client.post(f"{API}/entries/{row['id']}/decision", headers=headers,
                       json={"revision": row["revision"], "decision": decision})


def entry(client, row):
    return client.get(f"{API}/entries/{row['id']}").json()


def task_proposal(client, **fields):
    return capture(client, type="Task", next_action="Сверить отчёт с журналом",
                   action="internal_task", **fields)


def policy(client, *, paused=False, **levels):
    revision = client.get(API).json()["policy"]["revision"]
    result = client.put(API + "/policy", headers=OWNER,
                        json={"paused": paused, "levels": levels, "revision": revision})
    assert result.is_success, result.text
    return result.json()


def test_existing_task_is_linked_and_sources_are_merged(client):
    task = store.create_task(text="Поручение уже в работе")
    first = capture(client, type="Task", task_id=task["id"], source="email",
                    source_url="https://example.test/email/1")
    second = capture(client, type="Task", task_id=task["id"], source="chatzone",
                     source_url="https://example.test/thread/1")
    assert second["id"] == first["id"]
    assert len(second["sources"]) == 2
    assert [t["id"] for t in store.list_tasks()] == [task["id"]]


def test_idea_does_not_create_task_or_project(client):
    row = capture(client, title="Есть мысль сделать инструмент", type="Idea")
    confirmed = decide(client, row).json()
    assert confirmed["type"] == "Idea"
    assert confirmed["status"] == "PLANNED"
    assert len(client.get(API).json()["entries"]) == 1
    assert store.list_tasks() == []


def test_feedback_keeps_draft_and_correction(client):
    draft = dict(account="", to="pilot@example.test", subject="Сроки", body="Прежний текст")
    row = capture(client, draft=draft, type="Decision")
    res = client.post(f"{API}/entries/{row['id']}/feedback", json=dict(
        revision=row["revision"], outcome="edited", corrected="Исправленный текст",
        reason="Короткая формулировка", repeatable=True))
    assert res.is_success, res.text
    item = entry(client, row)["history"][-1]
    assert item["proposal"] == draft["body"]
    assert item["corrected"] == "Исправленный текст"
    assert item["repeatable"]
    assert client.get(API + "/rules").json()["rules"] == []


def test_validated_rule_applies_only_to_matching_recurrence(client):
    rule = dict(area="work", category="draft", title="Краткий ответ", body="Две строки",
                source="Решение владельца по письму 22")
    result = client.post(API + "/rules", json=rule)
    assert result.is_success, result.text
    assert client.get(API + "/rules?category=draft").json()["rules"][0]["body"] == "Две строки"
    assert client.get(API + "/rules?category=classify").json()["rules"] == []
    assert client.get(API + "/rules?area=personal&category=draft").json()["rules"] == []


def mail_record(client, **fields):
    return capture(client, action="email_send", type="Decision", draft={
        "account": "example", "to": "lead@example.test", "subject": "Решение",
        "body": "Рассмотрим изменение срока после проверки",
    }, **fields)


def test_sensitive_email_stays_a_draft_without_owner_policy_or_token(client, monkeypatch):
    sent = []
    monkeypatch.setattr(email, "_smtp_send", lambda *args: sent.append(args))
    monkeypatch.setattr(email, "chief_smtp_account", lambda _: {})
    row = mail_record(client)
    assert decide(client, row, headers={"X-Assistant-Agent": "codex"}).status_code == 403
    assert decide(client, row, headers=OWNER).status_code == 403
    policy(client, email_send=2)
    assert decide(client, row).status_code == 403
    assert not sent


def test_delegation_only_starts_confirmed_owner_internal_task(client):
    policy(client, internal_task=3)
    allowed = task_proposal(client, event_id="manual-confirmed", confirmed=True)
    assert allowed["task_id"]
    suggestion = task_proposal(client, event_id="from-mail", confirmed=True, source="email")
    assert suggestion["status"] == "WAITING_OWNER"
    assert suggestion["task_id"] is None
    assert len(store.list_tasks()) == 1


def test_waiting_for_reply_changes_to_verifying(client):
    row = capture(client, type="WaitingFor", confirmed=True, source="chatzone",
                  source_url="https://example.test/posts/1", assignee="Коллега")
    reply = capture(client, event_id="post-2", event_kind="reply", related_id=row["id"],
                    source="chatzone", source_url="https://example.test/posts/2")
    assert reply["id"] == row["id"] and reply["status"] == "VERIFYING"
    assert reply["sources"][-1]["url"].endswith("/2")
    assert decide(client, reply).json()["status"] == "DONE"


def test_duplicate_event_and_concurrent_approval_create_one_task(client):
    payload = chief.Entry(area="work", type="Task", title="Проверка", event_id="concurrent",
                          next_action="Сверить значения", action="internal_task")
    with ThreadPoolExecutor(4) as pool:
        results = list(pool.map(lambda _: chief.ingest(payload, "owner", owner=True), range(8)))
    assert sum(not r["duplicate"] for r in results) == 1
    row = results[0]["entry"]
    with ThreadPoolExecutor(2) as pool:
        decisions = list(pool.map(lambda _: decide(client, row).status_code, range(2)))
    assert sorted(decisions) == [200, 409]
    assert len(store.list_tasks()) == 1


def test_waiting_approval_and_work_survive_new_api_client(client):
    row = task_proposal(client)
    with TestClient(app, base_url="http://localhost", client=("127.0.0.1", 5002)) as second:
        detail = entry(second, row)
        assert detail["entry"]["status"] == "WAITING_OWNER"
        task_id = decide(second, row).json()["task_id"]
        assert task_id
    lease = leases.claim(task_id, "codex")
    released = client.post(f"/api/tasks/{task_id}/release", json={
        "agent": "codex", "run_id": lease["run_id"], "status": "done",
        "result": "Отчёт сверен с журналом",
    })
    assert released.is_success, released.text
    chief.tick()
    current = client.get(API).json()["entries"][0]
    assert current["status"] == "DONE"
    assert entry(client, row)["history"][-1]["observed"] == "DONE"


def test_delegation_starts_the_selected_skill_workflow(client, monkeypatch):
    monkeypatch.setattr(config, "WORKFLOW_ENABLED", True)
    store.ensure_skill("chief-test-check", context="Проверить работу")
    store.save_skill_workflow("chief-test-check", {"nodes": [
        {"name": "read", "text": "Сверить исходные данные"},
        {"name": "review", "text": "Проверить выводы", "deps": ["read"]},
    ]})
    row = task_proposal(client, skill="chief-test-check")
    answer = decide(client, row)
    assert answer.is_success, answer.text
    task_id = answer.json()["task_id"]
    assert store.read_task(task_id)["skill"] == "chief-test-check"
    assert {stage["stage_name"] for stage in workflow.stages(task_id)} == {"read", "review"}


def test_revoked_policy_stops_pending_delegated_action(client):
    policy(client, internal_task=3)
    row = chief.ingest(chief.Entry(area="work", type="Task", title="Проверка",
                                  event_id="delegated", next_action="Сверить отчёт",
                                  action="internal_task", confirmed=True),
                       "owner", owner=True)["entry"]
    assert row["status"] == "IN_PROGRESS"
    policy(client, paused=True, internal_task=1)
    chief.tick()
    assert entry(client, row)["entry"]["status"] == "WAITING_OWNER"
    assert store.list_tasks() == []


def test_conflicting_rules_are_held_until_owner_retires_one(client):
    data = dict(area="work", category="draft", title="Тон", body="Кратко", source="Пример 1")
    first = client.post(API + "/rules", json=data).json()
    assert client.post(API + "/rules", json=dict(data, body="Подробно", source="Пример 2")).is_success
    current = client.get(API + "/rules?category=draft").json()
    assert current["conflicts"] == ["Тон"] and current["rules"] == []
    assert client.post(API + "/rules", json=dict(data, id=first["id"], version=first["version"],
                                                retire=True)).is_success
    assert client.get(API + "/rules?category=draft").json()["rules"][0]["body"] == "Подробно"


def test_board_keeps_live_statuses_area_and_source(client):
    waiting = capture(client, type="WaitingFor", confirmed=True, source="email",
                      source_url="https://example.test/mail/4")
    capture(client, type="Idea", area="personal", title="Личная идея")
    task = store.create_task(text="В исполнении")
    store.update_task(task["id"], status="in_progress")
    capture(client, event_id="task-2", type="Task", task_id=task["id"])
    work = client.get(API + "?area=work").json()["entries"]
    assert {e["status"] for e in work} == {"IN_PROGRESS", "WAITING_EXTERNAL"}
    assert next(e for e in work if e["id"] == waiting["id"])["sources"][0]["url"].endswith("/4")
    personal = client.get(API + "?area=personal").json()["entries"]
    assert [e["title"] for e in personal] == ["Личная идея"]
    assert client.post(API + "/events", json=dict(area="personal", title="Перекрёстная ссылка",
                       event_id="bad-link", task_id=task["id"])).status_code == 403


def test_email_transport_uncertainty_is_not_retried(client, monkeypatch):
    attempts = []
    def transport(*args):
        attempts.append(args)
        raise TimeoutError
    monkeypatch.setattr(email, "_smtp_send", transport)
    monkeypatch.setattr(email, "chief_smtp_account", lambda _: {"id": "example"})
    policy(client, email_send=2)
    row = mail_record(client)
    result = decide(client, row, headers=OWNER).json()
    assert result["status"] == "VERIFYING"
    assert result["dispatch"] == "unknown"
    assert decide(client, row, headers=OWNER).status_code == 409
    assert decide(client, result, headers=OWNER).status_code == 409
    assert len(attempts) == 1
    verified = client.post(f"{API}/entries/{row['id']}/email-evidence", headers=OWNER, json={
        "revision": result["revision"], "accepted": False, "evidence": "SMTP-журнал не содержит приёма",
    })
    assert verified.json()["status"] == "CANCELLED"


def test_smtp_acceptance_preserves_approved_text_and_records_result(client, monkeypatch):
    sent = []
    monkeypatch.setattr(email, "_smtp_send", lambda *args: sent.append(args[1:]))
    monkeypatch.setattr(email, "chief_smtp_account", lambda _: {"id": "example"})
    policy(client, email_send=2)
    row = mail_record(client)
    response = decide(client, row, headers=OWNER)
    assert response.is_success, response.text
    assert response.json()["dispatch"] == "accepted"
    draft = row["draft"]
    assert sent == [(draft["to"], draft["subject"], draft["body"])]
    assert client.get(API + "/metrics").json()["smtp_accepted"] == 1


def test_approval_revision_changes_after_draft_edit(client):
    row = mail_record(client)
    edited = client.patch(f"{API}/entries/{row['id']}", json={
        "revision": row["revision"], "fields": {"draft": dict(row["draft"], body="Новый текст")},
    })
    assert edited.is_success, edited.text
    assert decide(client, row, "reject").status_code == 409


def test_agent_ingest_requires_matching_lease_scope_and_flags(client):
    task = store.create_task(text="Разобрать сообщения пилота", kind="skill", skill=chief.SKILL)
    task = store.update_task(task["id"], skill_inputs=dict(
        area="work", register_suggestions=True, allow_review=True, allow_triage=True,
        use_pilot_sources=True))
    lease = leases.claim(task["id"], "codex#2")
    headers = {"X-Assistant-Agent": "codex#2", "X-Assistant-Task": task["id"],
               "X-Assistant-Run": lease["run_id"]}
    payload = dict(area="work", title="Идея улучшения", source="chatzone", type="Idea",
                   event_id="thread-17")
    assert client.post(API + "/events", headers=headers, json=payload).is_success
    assert client.post(API + "/events", headers=headers, json=dict(payload, area="personal")).status_code == 403
    assert client.post(API + "/events", headers=dict(headers, **{"X-Assistant-Run": "old"}),
                       json=payload).status_code == 403
    assert client.post(API + "/sync", headers=headers, json={
        "area": "work", "reports": {"email": "partial", "jit": "ok"},
    }).is_success
    assert client.get(API).json()["sync"]["email"]["status"] == "partial"


def test_snoozed_schedule_recovers_once_and_skips_empty_reviews(client, monkeypatch):
    now = datetime(2026, 11, 18, 6, 0, tzinfo=timezone.utc)
    monkeypatch.setattr(chief, "_now", lambda: now)
    policy(client)
    assert client.put(API + "/schedule", json={
        "times": {"morning": "09:30"}, "zone": "Europe/Moscow",
    }).is_success
    assert chief.tick(now + timedelta(hours=1))[1] == []
    capture(client, due_at="2026-11-18T08:00:00+03:00", type="Commitment")
    assert chief.tick(now + timedelta(days=1, hours=2))[1][0]["counts"]["overdue"] == 1
    assert chief.tick(now + timedelta(days=1, hours=3))[1] == []
    assert chief.tick(now + timedelta(days=2, hours=2))[1] == []


def test_telegram_uses_owner_registry_and_deduplicates_message(client, monkeypatch):
    import asyncio
    from unittest.mock import AsyncMock

    from server.telegram import router

    monkeypatch.setattr(router.auth, "is_allowed", lambda *_: True)
    monkeypatch.setattr(router.auth, "_tg_section", lambda: {"chat_id": "42"})
    messenger = AsyncMock()
    message = {"chat": {"id": "42", "type": "private"}, "from": {"id": "42"},
               "message_id": 7, "text": "/affair Идея проверить сводки"}
    asyncio.run(router.handle_message(message, messenger))
    asyncio.run(router.handle_message(message, messenger))
    assert len(client.get(API).json()["entries"]) == 1
    message["text"] = "/affairs decisions"
    asyncio.run(router.handle_message(message, messenger))
    args = messenger.send_message.await_args.args
    assert "/affair_decide" in args[1]


def test_periodic_read_only_pilot_uses_existing_skill_schedule_and_latest_slot(client, monkeypatch):
    now = datetime(2026, 11, 18, 6, 0, tzinfo=timezone.utc)
    monkeypatch.setattr(chief, "_now", lambda: now)
    store.ensure_skill(chief.SKILL, context="Читать разрешённые рабочие источники")
    store.update_skill(chief.SKILL, inputs=[
        dict(name="area", type="string", default="work"),
        dict(name="use_pilot_sources", type="boolean", default=False),
        dict(name="register_suggestions", type="boolean", default=False),
    ])
    policy(client)
    schedule = dict(times={}, zone="Europe/Moscow", pilot_minutes=30)
    assert client.put(API + "/schedule", json=schedule).status_code == 403
    assert client.put(API + "/schedule", headers=OWNER, json=schedule).is_success
    tasks, _ = chief.tick(now + timedelta(hours=3, minutes=4))
    assert len(tasks) == 1
    assert tasks[0]["skill_inputs"] == dict(area="work", use_pilot_sources=True, register_suggestions=True)
    assert chief.tick(now + timedelta(hours=3, minutes=5))[0] == []
    assert len(store.list_tasks()) == 1


def test_unlinked_projection_reads_the_existing_queue(client):
    task = store.create_task(text="Текущая задача очереди")
    assert [t["id"] for t in client.get(API + "/unlinked-tasks").json()] == [task["id"]]
    capture(client, type="Task", task_id=task["id"])
    assert client.get(API + "/unlinked-tasks").json() == []


def test_thread_reply_reuses_the_waiting_entry_and_keeps_evidence(client):
    waiting = capture(client, type="WaitingFor", source="email", source_thread="thread-1",
                      description="Ирина проверит цифры", confirmed=True)
    capture(client, type="WaitingFor", area="personal", source="email", source_thread="thread-1",
            event_id="personal-1", confirmed=True)
    payload = dict(area="work", source="email", title="Ответ Ирины", event_id="reply-1",
                   event_kind="reply", source_thread="thread-1", description="Сверено с выгрузкой")
    response = client.post(API + "/events", json=payload)
    assert response.is_success, response.text
    row = response.json()["entry"]
    assert (row["id"], row["status"], row["description"]) == (
        waiting["id"], "VERIFYING", "Ирина проверит цифры")
    assert client.post(API + "/events", json=payload).json()["duplicate"]
    assert entry(client, row)["history"][-1]["evidence"] == "Сверено с выгрузкой"
    assert decide(client, row).json()["status"] == "DONE"
    assert client.get(API + "?area=personal").json()["entries"][0]["status"] == "WAITING_EXTERNAL"


def test_ambiguous_thread_does_not_close_an_arbitrary_wait(client):
    for key in ("waiting-1", "waiting-2"):
        capture(client, event_id=key, source_thread="thread-1", type="WaitingFor", confirmed=True)
    response = client.post(API + "/events", json=dict(
        area="work", title="Получен ответ", event_id="reply", event_kind="reply",
        source_thread="thread-1"))
    assert response.status_code == 409
    assert {row["status"] for row in client.get(API).json()["entries"]} == {"WAITING_EXTERNAL"}


def test_context_has_approved_task_links_and_obeys_area_and_pause(client):
    linked = store.create_task(text="Рабочее поручение")
    capture(client, type="Task", task_id=linked["id"], source="email")
    personal = capture(client, area="personal", title="Личное ожидание", source="note")
    capture(client, type="WaitingFor", event_id="chatzone-1", source="chatzone",
            source_thread="thread-1", confirmed=True)
    store.ensure_skill(chief.SKILL, context="Разобрать входящие")
    store.update_skill(chief.SKILL, inputs=[
        dict(name=name, type="boolean", default=True) for name in
        ("allow_review", "allow_triage", "use_pilot_sources", "register_suggestions")
    ] + [dict(name="area", type="string", default="work")])
    task = store.run_skill(chief.SKILL, schedule_occurrence="2026-11-20T05:00:00+00:00")
    lease = leases.claim(task["id"], "codex")
    headers = {"X-Assistant-Agent": "codex", "X-Assistant-Task": task["id"],
               "X-Assistant-Run": lease["run_id"]}

    assert client.get(API + "/pilot/access", headers=headers).status_code == 403
    policy(client)
    assert client.get(API + "/pilot/access", headers=headers).is_success
    response = client.get(API + "/context", headers=headers)
    assert response.is_success, response.text
    data = response.json()
    assert {row["id"] for row in data["tasks"]} == {linked["id"]}
    assert any(s.get("thread") == "thread-1" for row in data["entries"] for s in row["sources"])
    assert personal["id"] not in {row["id"] for row in data["entries"]}
    assert client.get(API + "/context?area=personal", headers=headers).status_code == 403
    result = client.post(API + "/events", headers=headers, json=dict(
        area="work", title="Ещё рабочий источник", type="Task", task_id=linked["id"],
        source="chatzone", event_id="new-1"))
    assert result.is_success, result.text
    assert len(result.json()["entry"]["sources"]) == 2
    policy(client, paused=True)
    assert client.get(API + "/context", headers=headers).status_code == 403
    assert client.get(API + "/pilot/access", headers=headers).status_code == 403


def test_task_review_is_visible_and_cannot_be_bypassed_from_registry(client):
    task = store.create_task(text="Результат проверяет штатное ревью")
    row = capture(client, type="Task", task_id=task["id"])
    store.update_task(task["id"], status="review")
    assert entry(client, row)["entry"]["status"] == "VERIFYING"
    assert client.get(API).json()["entries"][0]["status"] == "VERIFYING"
    assert decide(client, row).status_code == 409


def test_history_and_unlinked_task_titles_stay_in_their_area(client):
    work = store.create_task(text="Рабочая задача")
    personal = store.create_task(text="Личная задача", context_links=["chief-area:personal"])
    work_entry = capture(client, title="Рабочее дело")
    personal_entry = capture(client, area="personal", title="Личное дело")
    for area, task, row in (("work", work, work_entry), ("personal", personal, personal_entry)):
        assert [r["id"] for r in client.get(API + "/unlinked-tasks", params={"area": area}).json()] == [task["id"]]
        assert [r["entry_id"] for r in client.get(API + "/history", params={"area": area}).json()] == [row["id"]]


def test_telegram_previews_full_email_draft_but_cannot_approve_sending(client, monkeypatch):
    import asyncio
    from unittest.mock import AsyncMock
    from server.telegram import router

    monkeypatch.setattr(router.auth, "is_allowed", lambda *_: True)
    monkeypatch.setattr(router.auth, "_tg_section", lambda: {
        "chat_id": "42", "owner_user": "42", "allowed_users": ["42", "43"],
    })
    messenger = AsyncMock()
    row = mail_record(client)
    message = {"chat": {"id": "42", "type": "private"}, "from": {"id": "42"},
               "message_id": 7, "text": "/affair_status " + row["id"]}
    asyncio.run(router.handle_message(message, messenger))
    preview, body = messenger.send_message.await_args_list
    assert row["draft"]["to"] in preview.args[1]
    assert body.args[1] == router.views.esc(row["draft"]["body"])
    message["text"] = f"/affair_decide {row['id']} {row['revision']} approve"
    asyncio.run(router.handle_message(message, messenger))
    assert entry(client, row)["entry"]["status"] == "WAITING_OWNER"
    messenger.reset_mock()
    message.update(chat={"id": "43", "type": "private"}, **{"from": {"id": "43"}})
    message["text"] = "/affair_status " + row["id"]
    asyncio.run(router.handle_message(message, messenger))
    assert messenger.send_message.await_args.args[1] == "Раздел «Мои дела» доступен владельцу."


def test_urgent_decisions_produce_one_notice_without_message_content(client, monkeypatch):
    now = datetime(2026, 11, 19, 6, 0, tzinfo=timezone.utc)
    monkeypatch.setattr(chief, "_now", lambda: now)
    policy(client)
    chief.set_schedule({}, "Europe/Moscow", telegram=True)
    row = task_proposal(client, priority="urgent")
    task_proposal(client, priority="urgent", area="personal", event_id="urgent-personal")
    _, notices = chief.tick(now + timedelta(minutes=1))
    assert [notice["chief_entry_id"] for notice in notices] == [row["id"]]
    assert "Проверить отчёт" not in str(notices)
    assert chief.tick(now + timedelta(minutes=2))[1] == []


def test_editing_a_draft_records_original_text_and_updates_metrics(client):
    row = mail_record(client)
    revised = row["draft"] | {"body": "Правка владельца"}
    result = client.patch(f"{API}/entries/{row['id']}", json={
        "revision": row["revision"], "fields": {"draft": revised},
    })
    assert result.is_success, result.text
    feedback = entry(client, row)["history"][-1]
    assert feedback["proposal"] == row["draft"]["body"]
    assert feedback["corrected"] == revised["body"]
    metrics = client.get(API + "/metrics").json()
    assert metrics["corrected_entries"] == metrics["entries_requiring_owner"] == 1


def test_pilot_checks_open_waits_in_older_threads_in_configured_channels(monkeypatch):
    import importlib.util
    from pathlib import Path

    script = Path(__file__).resolve().parents[1] / (
        "state/skills/chief-of-staff/scripts/pilot_snapshot.py")
    spec = importlib.util.spec_from_file_location("chief_pilot_snapshot", script)
    pilot = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(pilot)
    channel, older, newest = "a" * 26, "b" * 26, "c" * 26
    calls = []

    def mcp(headers, server, tool, args):
        calls.append((tool, args))
        if tool == "get_channel_posts":
            return {"channel_id": channel, "posts": [{"id": newest}]}
        assert (tool, args["thread_id"]) == ("get_thread", older)
        return {"root_post": {"id": older, "channel_id": channel, "reply_count": 1},
                "posts": [{"id": "d" * 26, "root_id": older, "message": "Ответ в старом треде"}]}

    monkeypatch.setattr(pilot, "mcp", mcp)
    context = {"entries": [{"status": "WAITING_EXTERNAL", "sources": [
        {"source": "chatzone", "channel": channel, "thread": older},
        {"source": "chatzone", "channel": "unauthorized-channel", "thread": "z" * 26},
    ]}]}
    watched = pilot.waiting_threads(context, {channel})
    result = pilot.chat_channel({}, "Рабочий канал", channel, "owner", watched[channel])
    assert [thread["root"]["id"] for thread in result["threads"]] == [newest, older]
    assert result["threads"][1]["replies"][0]["text"] == "Ответ в старом треде"
    assert len(calls) == 2


def test_agent_product_moves_entry_to_waiting_owner_and_rework_returns_it(client):
    task = store.create_task(text="Разобрать поручения", kind="skill", skill=chief.SKILL)
    task = store.update_task(task["id"], skill_inputs=dict(
        area="work", register_suggestions=True, allow_review=True, allow_triage=True))
    lease = leases.claim(task["id"], "codex#2")
    agent = {"X-Assistant-Agent": "codex#2", "X-Assistant-Task": task["id"],
             "X-Assistant-Run": lease["run_id"]}
    row = capture(client, type="Task", action="none", event_id="product-1")
    assert row["status"] == "INBOX"
    product = f"{API}/entries/{row['id']}/product"
    assert client.post(product, json={"plan": "", "answer": ""}).status_code == 403
    assert client.post(product, headers=agent, json={"plan": "", "answer": ""}).status_code == 400
    assert client.post(product, headers=agent, json={
        "plan": "1. Сверить строки", "review": {"verdict": "fail", "note": ""},
    }).status_code == 400
    res = client.post(product, headers=agent, json={
        "plan": "1. Сверить строки\n2. Свести отчёт", "answer": "Ответ готов",
        "review": {"verdict": "ok", "note": "цифры сверены"}})
    assert res.is_success, res.text
    ready = res.json()
    assert ready["status"] == "WAITING_OWNER"
    assert ready["plan"].startswith("1. Сверить")
    assert ready["answer"] == "Ответ готов"
    assert ready["review"]["verdict"] == "ok" and ready["review"]["by"] == "codex#2"
    assert client.get(API + "/attention", headers=OWNER).json()["work"] >= 1
    # ревью «fail» возвращает дело агенту
    res = client.post(product, headers=agent, json={
        "answer": "Ответ v2", "review": {"verdict": "fail", "note": "нет ссылки на источник"}})
    assert res.is_success
    failed = res.json()
    assert failed["status"] == "INBOX"
    assert failed["review"]["verdict"] == "fail"
    # переформулировать может только владелец, по свежей ревизии
    assert client.post(f"{API}/entries/{row['id']}/rework", headers=agent, json={
        "revision": failed["revision"], "reason": "x"}).status_code == 403
    stale = dict(revision=failed["revision"] - 1, reason="добавь проверку")
    assert client.post(f"{API}/entries/{row['id']}/rework", headers=OWNER, json=stale).status_code == 409
    res = client.post(f"{API}/entries/{row['id']}/rework", headers=OWNER,
                      json={"revision": failed["revision"], "reason": "добавь проверку"})
    assert res.is_success, res.text
    reworked = res.json()
    assert reworked["status"] == "INBOX"
    assert reworked["rework"]["reason"] == "добавь проверку"
    assert client.post(f"{API}/entries/{row['id']}/rework", headers=OWNER, json={
        "revision": reworked["revision"], "reason": "ещё раз"}).status_code == 409


def test_new_waiting_entry_sends_one_decision_notice_per_revision(client, monkeypatch):
    now = datetime(2026, 11, 20, 12, 0, tzinfo=timezone.utc)
    monkeypatch.setattr(chief, "_now", lambda: now)
    policy(client)
    chief.set_schedule({}, "Europe/Moscow", telegram=True)
    row = task_proposal(client)
    _, notices = chief.tick(now + timedelta(minutes=1))
    decision = [notice for notice in notices if notice["kind"] == "decision"]
    assert [notice["chief_entry_id"] for notice in decision] == [row["id"]]
    assert all("Проверить отчёт" not in str(notice) for notice in decision)
    assert chief.tick(now + timedelta(minutes=2))[1] == []
    # правка карточки повышает ревизию — сигнал повторяется один раз
    revision = row["revision"]
    res = client.patch(f"{API}/entries/{row['id']}", headers=OWNER,
                       json={"revision": revision, "fields": {"next_action": "Сверить и приложить проверку"}})
    assert res.is_success, res.text
    _, notices = chief.tick(now + timedelta(minutes=3))
    decision = [notice for notice in notices if notice["kind"] == "decision"]
    assert [notice["chief_entry_id"] for notice in decision] == [row["id"]]
    assert chief.tick(now + timedelta(minutes=4))[1] == []
