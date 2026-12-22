"""Crash boundaries of the local formula/queue commit, with no live services."""
import json

import pytest

from server import config, leases, loom, loom_repo as repo, queue_service, results, store


class Crash(BaseException):
    pass


def stop(*args, **kwargs):
    raise Crash()


@pytest.fixture
def execute(tmp_path, monkeypatch):
    for name in ("STATE", "TASKS", "LEASES", "META", "LOGS", "AUDIT", "RUNTIME",
                 "SKILLS", "ARTIFACTS", "RESULTS"):
        path = tmp_path / name.lower()
        path.mkdir(exist_ok=True)
        monkeypatch.setattr(config, name, path)
    monkeypatch.setenv("ASSISTANT_ATOMLOOM", "1")
    monkeypatch.setattr(loom.LocalEngine, "check_plan", lambda *args: None)
    version = dict(version=1, document={}, status="published", scope=[], inputs={}, sample={},
                   expected={"value": "ok"}, hybrid=False, plan=dict(hash="plan", outputs={"value": "string"},
                   nodes=[dict(id="read", atom={"name": "text.trim"})]))
    repo.save("definitions", dict(id="example", versions=[version], active=1, paused=False))
    calls = []

    def reply(engine, operation, **params):
        assert operation == "run"
        calls.append(params["run"])
        return dict(status="succeeded", hash="plan", completed=1, total=1, outputs={"value": "ok"})

    monkeypatch.setattr(loom.LocalEngine, "call", reply)

    def launch():
        return loom.start("example", 1, {}, "delivery")

    launch.calls = calls
    return launch


def _task():
    item, = store.list_tasks()
    return item


@pytest.mark.parametrize("state", ["in_progress", "open", "blocked"])
def test_invisible_until_commit_and_retry_after_interrupted_cleanup(execute, monkeypatch, state):
    with monkeypatch.context() as patch:
        patch.setattr(queue_service, "finish_formula", stop)
        with pytest.raises(Crash):
            execute()
    task = _task()
    tid = task["id"]
    assert task["status"] == "in_progress" and not task.get("loom_commit")
    assert repo.prepared_completion(task["loom_run"])["status"] == "succeeded"
    assert not results.read_result(tid) and not results.registry()
    assert execute()["status"] == "running" and not loom.committed_run(task)
    assert leases.release(tid, "fastpath", run_id=task["run_id"])
    if state != "in_progress":
        store.update_task(tid, status=state)
    with monkeypatch.context() as patch:
        patch.setattr(results, "reject_interrupted_attempt", stop)
        with pytest.raises(Crash):
            queue_service.sweep()
    assert _task()["status"] == "blocked" and not results.read_result(tid)
    assert queue_service.sweep() == [tid]
    finished = _task()
    assert finished["status"] == "blocked" and not repo.prepared_ids()
    assert results.read_result(tid)["status"] == "blocked"
    run = execute()
    assert run["status"] == "stale" and not run["verified"] and "outputs" not in run
    assert not queue_service.sweep() and _task() == finished
    assert execute.calls == [run["id"]]


@pytest.mark.parametrize("cut", ["release", "publish", "unlink"])
def test_recover_exact_committed_run_once(execute, monkeypatch, cut):
    with monkeypatch.context() as patch:
        if cut == "release":
            patch.setattr(leases, "release", stop)
        elif cut == "publish":
            patch.setattr(repo, "publish_completion", stop)
        else:
            def publish_without_cleanup(prepared):
                store.atomic_write_text(repo.path("runs", prepared["id"]), json.dumps(prepared))
                raise Crash()
            patch.setattr(repo, "publish_completion", publish_without_cleanup)
        with pytest.raises(Crash):
            execute()
    task = _task()
    tid = task["id"]
    assert task["status"] == "done" and task["loom_commit"]
    expected = repo.prepared_completion(task["loom_run"])
    assert expected["checksum"] == task["loom_commit"] and expected["task_rev"] == task["rev"]
    assert results.read_result(tid)["attempt_id"] == expected["attempt"]
    if cut == "publish":
        assert loom.committed_run(task) == expected
    else:
        assert queue_service.sweep() == [tid]
    assert not leases.info(tid) and not repo.prepared_ids()
    assert loom.committed_run(task) == expected == execute()
    assert not queue_service.sweep() and _task() == task
    assert execute.calls == [expected["id"]]


@pytest.mark.parametrize("change", ["receipt", "meta", "attempt", "revision", "run", "foreign_lease"])
def test_never_publish_on_mismatched_proof(execute, monkeypatch, change):
    with monkeypatch.context() as patch:
        patch.setattr(repo, "publish_completion", stop)
        with pytest.raises(Crash):
            execute()
    task = _task()
    tid = task["id"]
    if change in ("receipt", "meta"):
        record = results.read_result_full(tid)
        if change == "receipt":
            record["result"]["summary"] = "edited"
        else:
            record["meta"]["version"] += 1
        results._write_file(tid, record)
        assert not results.read_result(tid) and not results.registry()
    elif change == "attempt":
        store.update_task(tid, run_id="different")
    elif change == "revision":
        store.update_task(tid, text="new owner instruction")
    elif change == "foreign_lease":
        leases._write_owner(tid, {"agent": "fastpath", "run_id": "different",
                                  "lease_until": "2099-01-01T00:00:00+00:00"})
    else:
        prepared = repo.prepared_completion(task["loom_run"])
        prepared["outputs"]["value"] = "changed"
        prepared.pop("checksum")
        prepared["checksum"] = repo.key(prepared)
        store.atomic_write_text(repo.prepared_path(task["loom_run"]), json.dumps(prepared))
    assert not loom.committed_run(task) and not loom.committed_run(_task())
    assert not queue_service.sweep()
    assert execute()["status"] == "running" and len(execute.calls) == 1
    if change == "foreign_lease":
        assert leases.info(tid)["run_id"] == "different"


def test_waiting_checkpoint_survives_crash_after_queue_write(execute, monkeypatch):
    with monkeypatch.context() as patch:
        patch.setattr(loom.LocalEngine, "call", lambda *args, **kwargs: dict(
            status="waiting", hash="plan", completed=0, total=1, checkpoint={"step": "read"},
            question=dict(op="assistant.owner", step="read", request="Продолжить?")))
        patch.setattr(repo, "publish_completion", stop)
        with pytest.raises(Crash):
            execute()
    task = _task()
    assert task["status"] == "waits_owner" and task["owner_question"] == "Продолжить?"
    assert queue_service.sweep() == [task["id"]]
    run = execute()
    assert run["status"] == "waiting" and run["checkpoint"] == {"step": "read"}
    assert loom.control(run["id"], run["rev"], "answer", "Да")["status"] == "succeeded"
    assert loom.committed_run(_task())["attempt"] != run["attempt"]


def test_save_failure_does_not_advance_revision_in_memory(execute, monkeypatch):
    definition = repo.get("definitions", "example")
    before = dict(definition)
    with monkeypatch.context() as patch:
        def fail(*args, **kwargs):
            raise OSError("full")
        patch.setattr(store, "atomic_write_text", fail)
        with pytest.raises(OSError):
            repo.save("definitions", definition)
    assert definition == before
    assert repo.save("definitions", definition)["rev"] == before["rev"] + 1


@pytest.mark.parametrize("change", ["same_attempt", "other_attempt", "prepared", "missing"])
def test_queue_rechecks_the_exact_stored_payload_before_commit(execute, monkeypatch, change):
    finish = queue_service.finish_formula
    replacement = []

    def changed(tid, *args, **kwargs):
        prepared = kwargs["prepared"]
        if change == "prepared":
            modified = dict(prepared, outputs={"value": "edited"})
            modified.pop("checksum")
            modified["checksum"] = repo.key(modified)
            store.atomic_write_text(repo.prepared_path(prepared["id"]), json.dumps(modified))
        elif change == "missing":
            repo.prepared_path(prepared["id"]).unlink()
        else:
            record = json.loads(results._result_path(tid).read_text())
            record["result"]["summary"] = "another result"
            if change == "other_attempt":
                record["meta"]["attempt_id"] = record["result"]["attempt_id"] = "another"
            results._write_file(tid, record)
            replacement.append(record)
        return finish(tid, *args, **kwargs)

    monkeypatch.setattr(queue_service, "finish_formula", changed)
    run = execute()
    task = _task()
    assert task["status"] == "blocked" and not task.get("loom_commit")
    assert run["status"] == "failed" and not run["verified"] and "outputs" not in run
    assert not loom.committed_run(task) and not repo.prepared_ids()
    if replacement:
        assert json.loads(results._result_path(task["id"]).read_text()) == replacement[0]
    else:
        assert results.read_result(task["id"])["status"] == "blocked"


def test_recovery_never_releases_a_new_attempt(execute, monkeypatch):
    with monkeypatch.context() as patch:
        patch.setattr(queue_service, "finish_formula", stop)
        with pytest.raises(Crash):
            execute()
    task = _task()
    tid = task["id"]
    assert leases.release(tid, "fastpath", run_id=task["run_id"])
    store.update_task(tid, status="open")
    replacement = leases.claim(tid, "fastpath")
    current = _task()
    assert not queue_service.sweep() and _task() == current
    assert leases.info(tid)["run_id"] == replacement["run_id"]
    assert execute()["status"] == "running" and len(execute.calls) == 1
