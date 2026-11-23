import json
import shutil

import pytest
from fastapi.testclient import TestClient

from server import checkpoints, config, events, leases, llm, main, runner, store


@pytest.fixture(autouse=True)
def isolated(tmp_path, monkeypatch):
    state = tmp_path / "state"
    monkeypatch.setattr(config, "STATE", state)
    for name in ("TASKS", "META", "RUNTIME", "LEASES", "RESULTS", "ARTIFACTS",
                 "KNOWLEDGE", "CONTEXT", "SKILLS", "INBOX"):
        path = state / name.lower()
        path.mkdir(parents=True, exist_ok=True)
        monkeypatch.setattr(config, name, path)
    monkeypatch.setattr(events, "OUTBOX", config.META / "events.outbox.jsonl")


def claimed():
    task = store.create_task(text="Подготовить сообщение, не отправлять повторно")
    lease = leases.claim(task["id"], "engine")
    return task["id"], lease["run_id"]


def test_verified_effect_survives_new_attempt_and_runtime_cleanup():
    tid, run_id = claimed()
    checkpoints.record(tid, run_id, "publish", phase="before", idempotency_key="one", intention="text")
    checkpoints.record(tid, run_id, "publish", phase="verify", idempotency_key="one",
                       response={"post_id": "proof"}, verified=True, postcondition="Post exists")
    leases.release(tid, "engine", run_id=run_id)
    store.update_task(tid, status="open")
    new = leases.claim(tid, "engine")
    shutil.rmtree(config.RUNTIME)
    context = checkpoints.resume_context(tid)
    assert context["actions"]["verified_count"] == 1
    assert context["actions"]["verified"][0]["response"] == {"post_id": "proof"}
    with pytest.raises(checkpoints.CheckpointConflict, match="уже подтверждено"):
        checkpoints.record(tid, new["run_id"], "publish", phase="before", idempotency_key="one")


def test_unknown_outcome_requires_verification_before_retry():
    tid, run_id = claimed()
    checkpoints.record(tid, run_id, "publish", phase="before", idempotency_key="one", intention="text")
    leases.release(tid, "engine", run_id=run_id)
    store.update_task(tid, status="open")
    new = leases.claim(tid, "engine")
    with pytest.raises(checkpoints.CheckpointConflict, match="Сначала сверьте"):
        checkpoints.record(tid, new["run_id"], "publish", phase="before", idempotency_key="one", intention="text")
    context = checkpoints.resume_context(tid)
    assert context["actions"]["pending_count"] == 1
    assert "Сверить исход" in context["next_step"]
    checkpoints.record(tid, new["run_id"], "publish", phase="verify", idempotency_key="one",
                       verified=False, outcome="not_applied", postcondition="Full thread checked: no post")
    retry = checkpoints.record(tid, new["run_id"], "publish", phase="before", idempotency_key="one", intention="text")
    assert retry["run_id"] == new["run_id"]


def test_checkpoint_request_retry_is_idempotent():
    tid, run_id = claimed()
    args = dict(phase="before", idempotency_key="one", intention="text")
    first = checkpoints.record(tid, run_id, "publish", **args)
    assert checkpoints.record(tid, run_id, "publish", **args) == first
    assert len(checkpoints.list_records(tid)) == 1
    with pytest.raises(checkpoints.CheckpointConflict):
        checkpoints.record(tid, run_id, "publish", phase="before", idempotency_key="one", intention="different")


def test_durable_action_index_keeps_verified_keys_after_history_rotation(monkeypatch):
    tid, run_id = claimed()
    monkeypatch.setattr(checkpoints, "_MAX_RECORDS", 2)
    checkpoints.record(tid, run_id, "publish", phase="verify", idempotency_key="old",
                       verified=True, postcondition="Published")
    for key in ("second", "third"):
        checkpoints.record(tid, run_id, "read", phase="before", idempotency_key=key)
    assert len(checkpoints.list_records(tid)) == 2
    assert checkpoints.summary(tid)["verified_count"] == 1
    with pytest.raises(checkpoints.CheckpointConflict):
        checkpoints.record(tid, run_id, "publish", phase="before", idempotency_key="old")


def test_corrupt_action_index_blocks_blind_repeat():
    tid, run_id = claimed()
    checkpoints.record(tid, run_id, "publish", phase="before", idempotency_key="one")
    path = config.META / "checkpoints" / (tid + ".state.json")
    path.write_text("{unfinished", encoding="utf-8")
    with pytest.raises(checkpoints.CheckpointConflict, match="требуется сверка"):
        checkpoints.record(tid, run_id, "publish", phase="before", idempotency_key="one")


def test_legacy_checkpoint_migrates_on_first_new_write():
    tid, run_id = claimed()
    legacy = config.RUNTIME / "checkpoints" / (tid + ".jsonl")
    legacy.parent.mkdir()
    legacy.write_text(json.dumps({"action": "publish", "phase": "verify", "verified": True,
                                  "postcondition": "Published", "idempotency_key": "old"}) + "\n")
    checkpoints.record(tid, run_id, "read", phase="before", idempotency_key="new")
    assert (config.META / "checkpoints" / (tid + ".jsonl")).exists()
    assert checkpoints.summary(tid)["verified_count"] == 1


@pytest.mark.parametrize("fields", [
    {"verified": "false"}, {"phase": "wrong"},
    {"phase": "before", "verified": True, "postcondition": "Not performed"},
    {"phase": "after", "verified": True},
    {"phase": "verify", "verified": False, "outcome": "not_applied", "postcondition": "   "},
    {"phase": "verify", "verified": False, "outcome": "not_applied", "postcondition": {"x": "y"}},
])
def test_invalid_checkpoint_never_becomes_proof(fields):
    tid, run_id = claimed()
    with pytest.raises(ValueError):
        checkpoints.record(tid, run_id, "publish", **fields)
    assert checkpoints.list_records(tid) == []


def test_stale_engine_does_not_change_new_attempt_or_execute_tools(monkeypatch):
    tid, old = claimed()
    leases.release(tid, "engine", run_id=old)
    store.update_task(tid, status="open")
    new = leases.claim(tid, "engine")
    store.update_task(tid, result="New owner progress")
    def forbidden(*args, **kwargs):
        raise AssertionError("Old worker must not call a model")
    monkeypatch.setattr(llm, "chat_with_fallback", forbidden)
    result = runner.Runner(tid, run_id=old).run()
    assert result["error"] == "lease_lost"
    task = store.read_task(tid)
    assert task["run_id"] == new["run_id"]
    assert task["status"] == "in_progress"
    assert task["result"] == "New owner progress"


def test_lease_transfer_during_model_call_prevents_finish(monkeypatch):
    tid, old = claimed()
    transferred = []
    def chat(*args, **kwargs):
        leases.release(tid, "engine", run_id=old)
        store.update_task(tid, status="open")
        transferred.append(leases.claim(tid, "engine")["run_id"])
        return llm.LLMResponse(calls=[llm.ToolCall("finish", {"ok": True, "result": "wrong"})])
    monkeypatch.setattr(llm, "chat_with_fallback", chat)
    result = runner.Runner(tid, run_id=old).run()
    assert result["error"] == "lease_lost"
    task = store.read_task(tid)
    assert task["run_id"] == transferred[0]
    assert task["status"] == "in_progress"
    assert task.get("result") != "wrong"


def test_api_checkpoint_conflict_and_structured_handoff():
    tid, run_id = claimed()
    store.update_task(tid, intent={"goal": "Prepare text", "constraints": ["Do not publish"]})
    client = TestClient(main.app)
    base = "/api/tasks/" + tid
    before = {"agent": "engine", "run_id": run_id, "action": "write", "phase": "before",
              "idempotency_key": "one", "intention": {"path": "draft"}}
    assert client.post(base + "/checkpoint", json=before).status_code == 200
    verify = {**before, "phase": "verify", "response": {"file": "draft"},
              "verified": True, "postcondition": "File checked"}
    assert client.post(base + "/checkpoint", json=verify).json()["checkpoint"]["response"] == {"file": "draft"}
    assert client.post(base + "/checkpoint", json=before).status_code == 409
    released = client.post(base + "/release", json={"agent": "engine", "run_id": run_id,
        "status": "blocked", "result": "needs review",
        "handoff": {"done": ["Draft written"], "evidence": ["draft"], "unfinished": ["Review"]}})
    assert released.status_code == 200
    context = client.get(base + "/resume").json()
    assert context["constraints"] == ["Do not publish"]
    assert context["handoff"]["done"] == ["Draft written"]
    assert context["actions"]["verified_count"] == 1


def test_replay_lifecycle_does_not_start_background_channels(monkeypatch):
    monkeypatch.setattr(config, "EVAL_REPLAY", True)
    def forbidden(*args, **kwargs):
        raise AssertionError("Replay must not start background channels")
    monkeypatch.setattr(main.notify, "start", forbidden)
    monkeypatch.setattr(main.email_mod, "start_poller", forbidden)
    monkeypatch.setattr(main.watch, "start", forbidden)
    with TestClient(main.app) as client:
        assert client.get("/api/tasks").status_code == 200


def test_missing_index_after_rotation_blocks_repetition():
    tid, run_id = claimed()
    checkpoints.record(tid, run_id, "publish", phase="verify", idempotency_key="one",
                       verified=True, postcondition="Post exists")
    (config.META / "checkpoints" / (tid + ".state.json")).unlink()
    with pytest.raises(checkpoints.CheckpointConflict, match="Индекс"):
        checkpoints.record(tid, run_id, "publish", phase="before", idempotency_key="one")
    assert TestClient(main.app).get("/api/tasks/" + tid + "/resume").status_code == 409


def test_claim_returns_lease_even_when_resume_requires_reconciliation():
    tid, run_id = claimed()
    checkpoints.record(tid, run_id, "publish", phase="before", idempotency_key="one")
    (config.META / "checkpoints" / (tid + ".state.json")).unlink()
    leases.release(tid, "engine", run_id=run_id)
    store.update_task(tid, status="open")
    response = TestClient(main.app).post("/api/tasks/" + tid + "/claim", json={"agent": "codex"})
    assert response.status_code == 200
    payload = response.json()
    assert payload["lease"]["run_id"] == leases.info(tid)["run_id"]
    assert payload["resume"]["error"]["code"] == "checkpoint_state_missing"


def test_invalid_nested_proof_is_never_confirmation():
    tid, run_id = claimed()
    checkpoints.record(tid, run_id, "publish", phase="before", idempotency_key="one")
    path = config.META / "checkpoints" / (tid + ".state.json")
    rows = json.loads(path.read_text())
    rows["one"].update(phase="verify", verified="false", outcome="applied", postcondition="exists")
    path.write_text(json.dumps(rows))
    with pytest.raises(checkpoints.CheckpointConflict):
        checkpoints.assert_complete(tid)


def test_pending_action_blocks_api_and_engine_completion(monkeypatch):
    tid, run_id = claimed()
    checkpoints.record(tid, run_id, "publish", phase="before", idempotency_key="one")
    client = TestClient(main.app)
    response = client.post("/api/tasks/" + tid + "/release", json={
        "agent": "engine", "run_id": run_id, "status": "done", "result": "wrong"})
    assert response.status_code == 409
    assert leases.info(tid)["run_id"] == run_id
    assert store.read_task(tid)["status"] == "in_progress"
    monkeypatch.setattr(llm, "chat_with_fallback", lambda *a, **kw: llm.LLMResponse(calls=[
        llm.ToolCall("finish", {"ok": True, "result": "wrong"})]))
    result = runner.Runner(tid, run_id=run_id).run()
    assert not result["ok"]
    assert result["error"] == "verification_required"
    assert store.read_task(tid)["status"] == "blocked"


def test_finish_without_fence_cannot_close_live_attempt():
    from server.tools import registry
    tid, run_id = claimed()
    result = registry.dispatch("finish", {"ok": True, "result": "wrong"}, ctx={"task_id": tid})
    assert not result["ok"]
    assert leases.info(tid)["run_id"] == run_id
    assert store.read_task(tid)["status"] == "in_progress"
    leases.release(tid, "engine", run_id=run_id)
    store.update_task(tid, status="blocked", result="saved progress")
    result = registry.dispatch("finish", {"ok": True, "result": "wrong"}, ctx={"task_id": tid})
    assert not result["ok"]
    assert store.read_task(tid)["status"] == "blocked"
    assert store.read_task(tid)["result"] == "saved progress"


def test_release_commit_blocks_checkpoint_from_racing_worker(monkeypatch):
    import threading
    tid, run_id = claimed()
    entered, attempting = threading.Event(), threading.Event()
    original = leases.release
    errors = []
    def pause_release(*args, **kwargs):
        entered.set()
        assert attempting.wait(2)
        return original(*args, **kwargs)
    def late_checkpoint():
        assert entered.wait(2)
        attempting.set()
        try:
            checkpoints.record(tid, run_id, "publish", phase="before", idempotency_key="late")
        except leases.LeaseHeld:
            errors.append("fenced")
    monkeypatch.setattr(leases, "release", pause_release)
    thread = threading.Thread(target=late_checkpoint)
    thread.start()
    result = TestClient(main.app).post("/api/tasks/" + tid + "/release", json={
        "agent": "engine", "run_id": run_id, "status": "done", "result": "checked"})
    thread.join(3)
    assert result.status_code == 200
    assert errors == ["fenced"]
    assert checkpoints.summary(tid)["pending_count"] == 0


@pytest.mark.parametrize("status", ["open", "dropped", "done", "blocked", None])
def test_stale_api_release_cannot_mutate_new_attempt(status):
    tid, run_id = claimed()
    leases.release(tid, "engine", run_id=run_id)
    store.update_task(tid, status="open")
    new = leases.claim(tid, "engine")
    store.update_task(tid, result="new attempt progress")
    response = TestClient(main.app).post("/api/tasks/" + tid + "/release", json={
        "agent": "engine", "run_id": run_id, "status": status, "result": "old overwrite"})
    assert response.status_code == 409
    assert store.read_task(tid)["status"] == "in_progress"
    assert store.read_task(tid)["result"] == "new attempt progress"
    assert leases.info(tid)["run_id"] == new["run_id"]


def test_record_holds_lease_fence_until_commit(monkeypatch):
    import threading
    tid, run_id = claimed()
    entered, transfer_attempted, finished = threading.Event(), threading.Event(), threading.Event()
    original = checkpoints._write_json
    def pause_write(*args):
        entered.set()
        assert transfer_attempted.wait(2)
        assert not finished.wait(0.05)
        original(*args)
    monkeypatch.setattr(checkpoints, "_write_json", pause_write)
    errors = []
    def transfer():
        assert entered.wait(2)
        transfer_attempted.set()
        try:
            leases.release(tid, "engine", run_id=run_id)
            store.update_task(tid, status="open")
            leases.claim(tid, "engine")
        except Exception as error:
            errors.append(error)
        finally:
            finished.set()
    thread = threading.Thread(target=transfer)
    thread.start()
    checkpoints.record(tid, run_id, "publish", phase="before", idempotency_key="one")
    thread.join(3)
    assert not errors and finished.is_set()
    with pytest.raises(leases.LeaseHeld):
        checkpoints.record(tid, run_id, "publish", phase="verify", idempotency_key="one",
                           verified=True, postcondition="Old worker claims success")
