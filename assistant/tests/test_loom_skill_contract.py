"""End-to-end skill execution against a temporary AtomLoom host and store."""
import json
from contextlib import contextmanager
from datetime import timedelta

import pytest

from server import config, inbox, inbox_safari, leases, loom, loom_api, loom_client
from server import loom_repo as repo, results, scheduler, store
from tests.test_atomloom import fixture, inbox_flow as inbox_flow, local_host as local_host, publish


def _scheduled_skill(defaults):
    definition = publish()
    store.ensure_skill("changes", context="Compare snapshots")
    skill = store.update_skill("changes", run_mode="schedule", schedule_text="*/5 * * * *")
    loom_api.save_binding(dict(skill="changes", name=definition["id"], version=1, rev=0,
                               mapping={}, defaults=defaults))
    return skill


@pytest.mark.parametrize("destination", ["result", "run"])
def test_result_write_failure_cannot_complete_a_skill(local_host, monkeypatch, destination):
    _scheduled_skill(fixture("input"))
    write = store.atomic_write_text

    def fail_one_destination(path, content, *args, **kwargs):
        if destination == "result" and path.parent == config.RESULTS:
            raise OSError("cannot store result")
        if (destination == "run" and path.parent == repo.path("runs", "probe").parent
                and json.loads(content)["status"] == "succeeded"):
            raise OSError("cannot store run")
        return write(path, content, *args, **kwargs)

    monkeypatch.setattr(store, "atomic_write_text", fail_one_destination)
    task = store.run_skill("changes")
    run = repo.get("runs", task["loom_run"])
    assert (task["status"], run["status"]) == ("blocked", "failed")
    assert run["reason"] == "result_unavailable" and "outputs" not in run
    assert not run["verified"] and not leases.info(task["id"])
    if destination == "result":
        assert not results.read_result(task["id"])
    else:
        receipt = results.read_result(task["id"])
        assert receipt["status"] == "blocked" and receipt["outcome"] == "needs_rework"


def test_interrupted_queue_commit_cannot_leave_a_verified_formula(local_host, monkeypatch):
    from server import queue_service

    _scheduled_skill(fixture("input"))

    def crash(*args, **kwargs):
        raise SystemExit("interrupted before queue commit")

    monkeypatch.setattr(queue_service, "finish_formula", crash)
    with pytest.raises(SystemExit):
        store.run_skill("changes")
    task, = store.list_tasks()
    tid = task["id"]
    assert leases.release(tid, "fastpath", run_id=task["run_id"])
    assert loom.reconcile_interruption(store.read_task(tid))
    run, = repo.items("runs")
    assert run["status"] == "stale" and not run["verified"] and "outputs" not in run
    assert results.read_result(tid)["status"] == "blocked"
    assert store.read_task(tid)["status"] == "blocked"


def test_atom_failure_keeps_the_schedule_occurrence_terminal(local_host):
    # A record with no key is structurally valid input but cannot be compared.
    skill = _scheduled_skill({"before": [], "now": [{"status": "open"}]})
    occurrence = skill["schedule_next"]
    now = store.parse_dt(occurrence) + timedelta(seconds=1)
    assert "changes" in scheduler.tick(now)
    task, = store.list_tasks()
    run, = repo.items("runs")
    assert task["status"] == "blocked" and not leases.info(task["id"])
    assert run["status"] == "failed" and not run["verified"] and "outputs" not in run
    assert not results.read_result(task["id"])
    assert not scheduler.tick(now)
    replay = store.run_skill("changes", trigger="schedule", schedule_occurrence=occurrence)
    assert replay["id"] == task["id"] and replay["status"] == "blocked"
    assert repo.items("runs") == [run]


def test_manual_skill_rejects_wrong_value_even_if_the_type_matches(local_host, monkeypatch):
    _scheduled_skill(fixture("input"))
    call = loom_client.LocalEngine.call

    def change_count(engine, action, **kwargs):
        result = call(engine, action, **kwargs)
        if action == "run":
            result["outputs"]["count"] += 1
        return result

    monkeypatch.setattr(loom_client.LocalEngine, "call", change_count)
    task = store.run_skill("changes")
    run, = repo.items("runs")
    assert run["reason"] == "verification_failed" and run["status"] == "failed"
    assert task["status"] == "blocked" and not leases.info(task["id"])
    assert "outputs" not in run and not run["verified"] and not results.read_result(task["id"])
    assert loom.metrics()["wrong_result_share"] == 1


def test_inbox_changed_sha_after_click_stops_approval_chain(inbox_flow, monkeypatch):
    auto, _, post, state, push = inbox_flow
    fake_window = inbox_safari.window

    @contextmanager
    def changed_commit(url):
        with fake_window(url) as call:
            def js(action, **fields):
                response = call(action, **fields)
                if action == "approve":
                    response["sha"] = "b" * 40
                return response
            yield js

    monkeypatch.setattr(inbox_safari, "window", changed_commit)
    assert push() and auto.process_one()
    assert not push() and not auto.process_one()
    job, = repo.items("processed")
    task, = store.list_tasks()
    run, = repo.items("runs")
    assert task["id"] == job["task"] == run["task"]
    assert task["status"] == "blocked" and not leases.info(task["id"])
    assert run["reason"] == "review_changed" and not run["verified"]
    assert not run.get("receipt") and not results.read_result(task["id"])
    assert inbox.get(job["item_id"])["processing_status"] == "new"
    assert ("open", "https://gitlab.ozon.ru/sample/project/-/merge_requests/7") in state["calls"]
    assert ("open", "https://chatzone.o3t.ru/ozon/pl/" + post["id"]) in state["calls"]
    assert [args["sha"] for step, args in state["calls"] if step == "approve"] == ["a" * 40]
    assert not any(step == "react" for step, _ in state["calls"])


@pytest.fixture
def mapped_records(local_host):
    from fastapi.testclient import TestClient
    from server.main import app

    client = TestClient(app, base_url="http://127.0.0.1")
    definition = publish()
    store.ensure_skill("snapshot", context="Find new items")
    field = dict(name="rows", type="string", default=json.dumps(fixture("input")["now"]))
    skill = store.update_skill("snapshot", inputs=[field], run_mode="schedule",
                               schedule_text="*/5 * * * *")
    body = dict(skill="snapshot", name=definition["id"], version=1, rev=0,
                mapping={"now": "rows"}, defaults={"before": fixture("input")["before"]})
    assert client.post("/api/atomloom/bind", json=body).status_code == 422
    binding = client.post("/api/atomloom/bind", json=dict(body, json_inputs=["now"]))
    assert binding.status_code == 200
    request = dict(skill="snapshot", rev=binding.json()["rev"], inputs={})
    return client, request, skill


def test_json_binding_preview_and_schedule_use_the_same_typed_inputs(mapped_records):
    client, request, skill = mapped_records
    for value in ('[{"id":1,"id":2}]', '[{"id":2.5}]', '[{"id":9223372036854775808}]',
                  '[{"id":NaN}]', '[1]', '{}', 'null', ''):
        bad = dict(request, inputs={"rows": value})
        assert client.post("/api/atomloom/try-binding", json=bad).status_code == 422
        with pytest.raises(ValueError):
            store.run_skill("snapshot", inputs=bad["inputs"])
    preview = client.post("/api/atomloom/try-binding", json=request)
    assert preview.status_code == 200
    assert preview.json()["inputs"] == fixture("input")
    assert not store.list_tasks() and not repo.items("runs")
    assert "snapshot" in scheduler.tick(store.parse_dt(skill["schedule_next"]) + timedelta(seconds=1))
    task, = store.list_tasks()
    run, = repo.items("runs")
    assert run["input"] == preview.json()["inputs"]
    assert run["outputs"] == preview.json()["outputs"] == fixture("expected")
    assert run["hash"] == task["formula_pin"]["hash"] == preview.json()["hash"]
    assert task["status"] == "done" and results.read_result(task["id"])["attempt_id"] == run["attempt"]


def test_binding_preview_rejects_a_changed_skill_default(mapped_records, monkeypatch):
    client, request, _ = mapped_records
    call = loom_client.LocalEngine.call

    def change_default(engine, action, **kwargs):
        result = call(engine, action, **kwargs)
        if action == "simulate":
            store.update_skill("snapshot", inputs=[dict(name="rows", type="string", default="[]")])
        return result

    monkeypatch.setattr(loom_client.LocalEngine, "call", change_default)
    response = client.post("/api/atomloom/try-binding", json=request)
    assert response.status_code == 409 and response.json()["detail"]["code"] == "stale"
    assert not store.list_tasks() and not repo.items("runs")
