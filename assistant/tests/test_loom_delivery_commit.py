"""A completed inbox action survives a lost worker response without another dispatch."""
from datetime import datetime, timezone

import pytest

from server import inbox_collector, inbox_safari, loom, loom_repo as repo, results, store
from tests.test_atomloom import inbox_flow as inbox_flow, local_host as local_host
from tests.test_loom_approval_delivery import delivery as delivery


class Crash(BaseException):
    pass


def _no_replay(*args, **kwargs):
    pytest.fail("recovery called a live adapter or executed the formula again")


def _offline(auto, monkeypatch):
    monkeypatch.setattr(auto, "_dispatch", _no_replay)
    monkeypatch.setattr(inbox_safari, "window", _no_replay)
    monkeypatch.setattr(inbox_collector, "_cz_read", _no_replay)
    monkeypatch.setattr(inbox_collector, "_cz_identity", _no_replay)
    monkeypatch.setattr(loom.LocalEngine, "call", _no_replay)


def _crash_before_processed(auto, monkeypatch):
    save = repo.save

    def save_until_commit(kind, item):
        if kind == "processed":
            raise Crash()
        return save(kind, item)

    with monkeypatch.context() as patch:
        patch.setattr(repo, "save", save_until_commit)
        with pytest.raises(Crash):
            auto.process_one()
    job, = repo.items("incoming")
    assert job["status"] == "started" and not repo.items("processed")
    task = store.read_task(job["task"])
    assert task["status"] == "done" and loom.committed_run(task)
    _offline(auto, monkeypatch)
    return job, task


@pytest.mark.parametrize("inbox_flow", ["fresh"], indirect=True)
@pytest.mark.parametrize("cut", ["before_processed", "after_dispatch", "publish"])
def test_successful_approval_is_recovered_without_browser_or_collector(delivery, monkeypatch, cut):
    auto, state, push = delivery
    assert push()
    if cut == "before_processed":
        job, task = _crash_before_processed(auto, monkeypatch)
        assert auto.process_one()
    elif cut == "after_dispatch":
        dispatch = auto._dispatch

        def lose_response(job):
            assert dispatch(job) == "succeeded"
            raise ConnectionResetError()

        monkeypatch.setattr(auto, "_dispatch", lose_response)
        assert auto.process_one()
    else:
        publish = repo.publish_completion
        attempts = []

        def fail_once(record):
            attempts.append(record["id"])
            if len(attempts) == 1:
                raise OSError("temporary publication error")
            return publish(record)

        monkeypatch.setattr(repo, "publish_completion", fail_once)
        assert auto.process_one()
        assert len(attempts) == 2
    record, = repo.items("processed")
    assert record["status"] == "succeeded" and not record.get("reason")
    assert not repo.items("incoming") and not repo.prepared_ids() and not auto.process_one()
    calls = [action for action, _ in state["calls"]]
    assert calls.count("approve") == calls.count("react") == 1
    assert loom.committed_run(store.read_task(record["task"]))["evidence"]["verified"] is True


@pytest.mark.parametrize("source", ["email", "jira", "calendar", "chatzone"])
def test_recover_pure_formula_with_the_correct_collector_identity(inbox_flow, monkeypatch, source):
    auto, rule, post, state, push = inbox_flow
    auto.save_rule(dict(rule, enabled=False))
    store.ensure_skill("route", context="Read the event")
    doc = dict(schema=1, name="event-id", inputs={"event": "object"}, steps=[
        {"id": "read", "use": "object.get_string@1.0.0", "with": {
            "object": {"ref": "inputs.event"}, "field": {"value": "id"}}}],
        outputs={"id": {"ref": "steps.read"}})
    d = repo.draft(doc, {"event": {"id": "sample"}}, {"id": "sample"}, rev=0)
    for action in ("test", "approve", "publish"):
        d = repo.revise("event-id", 1, d["rev"], action)
    repo.bind("route", "event-id", 1, {"event": "event"}, {}, 0)
    if source == "chatzone":
        auto.save_rule(dict(mode="formula", skill="route", authorize="formula", enabled=True,
                            direct=True, channels=[], repositories=[], rev=0))
        post.update(message="test", create_at=datetime.now(timezone.utc).isoformat())
        state["channel"] = "direct"
        assert push()
    else:
        auto.save_trigger(dict(name="routing", rev=0, source=source, skill="route", action="skill",
                               enabled=True, authorize="enable",
                               groups=[[dict(field="sender", op="equals", value="test")]]))
        assert inbox_collector._deliver(dict(source=source, external_id="example", sender="test",
                                             text="test", title="example"))
    job, task = _crash_before_processed(auto, monkeypatch)
    assert auto.process_one() and not auto.process_one()
    record, = repo.items("processed")
    assert record["status"] == "succeeded" and record["task"] == task["id"]
    assert job["id"] == record["id"] == task["schedule_occurrence"]
    assert not state["calls"]


@pytest.mark.parametrize("changed", ["rule", "event", "item", "occurrence", "attempt", "pin", "receipt", "run"])
def test_incomplete_or_unrelated_proof_does_not_recover_approval(inbox_flow, monkeypatch, changed):
    auto, _, _, state, push = inbox_flow
    assert push()
    job, task = _crash_before_processed(auto, monkeypatch)
    if changed == "rule":
        job["rule"] = "other"
        repo.save("incoming", job)
    elif changed == "event":
        job["event"]["data"]["mention"] = int(job["event"]["data"]["mention"])
        repo.save("incoming", job)
    elif changed == "item":
        job["item_id"] = "other"
        repo.save("incoming", job)
    elif changed == "occurrence":
        store.update_task(task["id"], schedule_occurrence="other")
    elif changed == "attempt":
        store.update_task(task["id"], run_id="other")
    elif changed == "pin":
        store.update_task(task["id"], formula_pin=dict(task["formula_pin"], hash="other"))
    elif changed == "receipt":
        result = results.read_result_full(task["id"])
        result["meta"]["version"] += 1
        results._write_file(task["id"], result)
    else:
        run = repo.get("runs", task["loom_run"])
        run["input"]["event"]["id"] = "other"
        repo.save("runs", run)
    assert auto.process_one() and not auto.process_one()
    processed, = repo.items("processed")
    assert (processed["status"], processed["reason"]) == ("blocked", "interrupted")
    assert len([action for action, _ in state["calls"] if action == "approve"]) == 1
