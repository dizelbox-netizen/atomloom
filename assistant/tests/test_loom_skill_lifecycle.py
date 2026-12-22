"""Skill lifecycle and lease races, exercised against a private AtomLoom host."""
from concurrent.futures import ThreadPoolExecutor
from threading import Barrier, Event, current_thread

import pytest

from server import config, inbox_rules, leases, loom, loom_repo as repo, store
from server.loom_client import LoomError
from tests.test_atomloom import fixture, local_host as local_host, publish


def _bind(skill="reviewer", *, question=False):
    store.ensure_skill(skill, context="Проверить данные")
    definition = publish("owner-review" if question else "new-open-items")
    defaults = {"text": "Проверить данные?"} if question else fixture("input")
    return repo.bind(skill, definition["id"], 1, {}, defaults, 0)


def test_busy_skill_keeps_question_and_can_retry_the_same_answer(local_host, monkeypatch):
    _bind(question=True)
    first = store.run_skill("reviewer")
    run = repo.get("runs", first["loom_run"])
    assert first["status"] == "waits_owner" and first["owner_question"]
    with monkeypatch.context() as patch:
        patch.setattr(loom, "_execute", lambda run, version: run)
        second = store.run_skill("reviewer")
    assert second["status"] == "in_progress"
    with pytest.raises(LoomError, match="lease_lost"):
        loom.control(run["id"], run["rev"], "answer", "Да")
    assert store.read_task(first["id"]) == first
    assert not leases.info(first["id"]) and repo.get("runs", run["id"]) == run
    other = repo.get("runs", second["loom_run"])
    loom.control(other["id"], other["rev"], "stop")
    done = loom.control(run["id"], run["rev"], "answer", "Да")
    assert done["status"] == "succeeded" and done["outputs"] == {"answer": "Да"}
    assert store.read_task(first["id"])["status"] == "done"


def test_formula_checkpoints_do_not_exhaust_crash_budget(local_host):
    _bind(question=True)
    first = store.run_skill("reviewer")
    run = repo.get("runs", first["loom_run"])
    for agent, rid in (("fastpath", "other"), ("codex", run["id"]), ("fastpath", None)):
        with pytest.raises(leases.LeaseHeld):
            leases.claim(first["id"], agent, resume_formula=rid)
    for _ in range(config.LEASE_MAX_ATTEMPTS + 1):
        paused = loom.control(run["id"], run["rev"], "pause")
        run = loom.control(paused["id"], paused["rev"], "resume")
        assert run["status"] == "waiting"
        assert store.read_task(first["id"])["attempts"] == first["attempts"]
    done = loom.control(run["id"], run["rev"], "answer", "Да")
    assert done["status"] == "succeeded"


def test_two_preflights_reserve_one_slot_without_an_unclaimable_task(local_host, monkeypatch):
    _bind()
    rendezvous = Barrier(2)
    prepare = loom.prepare_binding

    def synchronized(*args):
        pin = prepare(*args)
        rendezvous.wait(timeout=5)
        return pin

    monkeypatch.setattr(loom, "prepare_binding", synchronized)
    monkeypatch.setattr(loom, "_execute", lambda run, version: run)
    with ThreadPoolExecutor(max_workers=2) as workers:
        jobs = [workers.submit(store.run_skill, "reviewer") for _ in range(2)]
        errors = [err for job in jobs if (err := job.exception(timeout=10))]
    assert len(errors) == 1 and isinstance(errors[0], ValueError) and "active task" in str(errors[0])
    task, = store.list_tasks()
    assert task["status"] == "in_progress" and leases.info(task["id"])
    run, = repo.items("runs")
    assert run["task"] == task["id"]


def test_edit_before_claim_does_not_leave_an_unclaimable_pinned_task(local_host, monkeypatch):
    _bind()
    start = loom.start

    def edited(*args, **kwargs):
        store.update_task(kwargs["task_id"], text="Проверьте обновлённое условие")
        return start(*args, **kwargs)

    monkeypatch.setattr(loom, "start", edited)
    task = store.run_skill("reviewer")
    assert task["status"] == "blocked" and not leases.info(task["id"])
    assert not repo.items("runs")


@pytest.mark.parametrize("change", ["binding", "template"])
def test_change_between_selection_and_claim_never_runs_old_inputs(local_host, monkeypatch, change):
    binding = _bind()
    start = loom.start

    def changed(*args, **kwargs):
        if change == "binding":
            repo.bind("reviewer", binding["name"], 1, {}, {"before": [], "now": []}, binding["rev"])
        else:
            store.update_skill("reviewer", enabled=False)
        return start(*args, **kwargs)

    monkeypatch.setattr(loom, "start", changed)
    task = store.run_skill("reviewer")
    assert task["status"] == "blocked" and not leases.info(task["id"])
    assert not repo.items("runs")


def test_rename_preserves_binding_schedule_and_releases_old_name(local_host):
    binding = _bind("before")
    task = store.run_skill("before", trigger="schedule", schedule_occurrence="test")
    assert task["status"] == "done"
    store.rename_skill("before", "after")
    current, = repo.items("skills")
    assert current["skill"] == "after" and current["id"] == repo.key("after")
    for field in ("name", "version", "hash", "mapping", "defaults", "outputs"):
        assert current[field] == binding[field]
    scheduled = store.run_skill("after", trigger="schedule", schedule_occurrence="test")
    assert scheduled["id"] == task["id"] and scheduled["skill"] == "after"
    assert store.run_skill("after")["status"] == "done"
    store.ensure_skill("before", context="Другое поручение")
    assert not repo.get("skills", repo.key("before"), optional=True)
    assert not store.run_skill("before").get("formula_pin")


@pytest.mark.parametrize("mode", ["create", "clone", "import"])
def test_reusing_a_removed_skill_name_does_not_inherit_the_formula(local_host, mode):
    binding = _bind("removed")
    store.ensure_skill("source", context="Новое поручение")
    (config.SKILLS / "removed").rename(config.SKILLS / "backup")
    if mode == "create":
        store.ensure_skill("removed", context="Заменить")
    elif mode == "clone":
        store.clone_skill("source", "removed")
    else:
        pack = store.export_skill("source")
        pack["manifest"]["name"] = "removed"
        store.import_skill(pack)
    assert not repo.items("skills")
    assert not store.run_skill("removed").get("formula_pin")
    assert list(repo.path("skills", binding["id"]).parent.glob("*.retired-*"))


def test_replace_or_rename_never_transfers_authority_to_another_skill(local_host):
    binding = _bind("original")
    store.ensure_skill("source", context="Новое поручение")
    pack = store.export_skill("source")
    pack["manifest"]["name"] = "original"
    with pytest.raises(ValueError, match="формула"):
        store.import_skill(pack, replace=True)
    with pytest.raises(ValueError, match="Защищённый"):
        store.rename_skill("original", "oms-mr-approve")
    store.ensure_skill("oms-mr-approve", context="Защищённый скил")
    with pytest.raises(ValueError, match="Защищённый"):
        store.rename_skill("oms-mr-approve", "ordinary")
    inbox_rules._save([{"id": "route", "enabled": True, "action": "skill", "skill": "original"}])
    with pytest.raises(ValueError, match="правила входящих"):
        store.rename_skill("original", "ordinary")
    assert repo.items("skills") == [binding] and not store.read_skill("ordinary")


def test_rename_write_failure_preserves_original_binding(local_host, monkeypatch):
    binding = _bind("before")
    write = store.atomic_write_text

    def fail(path, *args, **kwargs):
        if path == config.SKILLS / "after" / "skill.md":
            raise OSError("cannot write template")
        return write(path, *args, **kwargs)

    monkeypatch.setattr(store, "atomic_write_text", fail)
    with pytest.raises(OSError, match="cannot write template"):
        store.rename_skill("before", "after")
    assert repo.items("skills") == [binding]
    assert store.read_skill("before") and not store.read_skill("after")


def test_bind_rechecks_existence_after_a_concurrent_rename(local_host, monkeypatch):
    definition = publish()
    store.ensure_skill("before", context="Проверить данные")
    main = current_thread()
    waiting = Event()
    lock = repo.LOCK

    class ObservedLock:
        def __enter__(self):
            if current_thread() != main:
                waiting.set()
            return lock.__enter__()

        def __exit__(self, *args):
            return lock.__exit__(*args)

    monkeypatch.setattr(repo, "LOCK", ObservedLock())
    with ThreadPoolExecutor(max_workers=1) as workers:
        with lock:
            job = workers.submit(repo.bind, "before", definition["id"], 1, {}, fixture("input"), 0)
            assert waiting.wait(5)
            store.rename_skill("before", "after")
        with pytest.raises(LoomError, match="missing_skill"):
            job.result(timeout=5)
    assert not repo.items("skills")


def test_disconnect_preserves_past_runs_and_fences_stale_clients(local_host):
    from fastapi.testclient import TestClient
    from server.main import app

    client = TestClient(app, base_url="http://127.0.0.1")
    binding = _bind()
    task = store.run_skill("reviewer")
    saved = repo.get("runs", task["loom_run"])
    assert task["status"] == "done"
    url = "/api/atomloom/"
    command = dict(skill="reviewer", rev=binding["rev"])
    assert client.post(url + "detach", json=command, headers={"x-assistant-agent": "codex"}).status_code == 403
    assert client.post(url + "detach", json=dict(command, rev=0)).status_code == 409
    removed = client.post(url + "detach", json=command).json()
    assert removed["detached"] and removed["rev"] == binding["rev"] + 1
    assert not repo.items("skills") and not client.get("/api/atomloom").json()["bindings"]
    assert not client.get(url + "saved/skills/reviewer").json()
    assert client.get(url + "saved/runs/" + saved["id"]).json()["hash"] == saved["hash"]
    assert loom.prepare_binding("reviewer", {}) is None
    assert repo.get("runs", saved["id"]) == saved
    options = client.get(url + "binding-options/reviewer").json()
    assert not options["binding"] and options["binding_rev"] == removed["rev"]
    decision = client.post(url + "select-execution",
                           json=dict(skill="reviewer", rev=removed["rev"], inputs={})).json()
    assert decision["mode"] == "agent"
    reconnect = {k: binding[k] for k in ("skill", "name", "version", "mapping", "defaults")}
    for stale in (0, binding["rev"]):
        assert client.post(url + "bind", json=dict(reconnect, rev=stale)).status_code == 409
    assert client.post(url + "bind", json=dict(reconnect, rev=removed["rev"])).json()["rev"] == 3
    assert client.post(url + "detach", json=command).status_code == 409
    assert store.run_skill("reviewer")["status"] == "done"


def test_disconnect_never_converts_active_automation_to_an_agent(local_host):
    binding = _bind()
    store.update_skill("reviewer", run_mode="schedule", schedule_text="*/5 * * * *")
    with pytest.raises(LoomError, match="schedule_enabled"):
        repo.detach("reviewer", binding["rev"])
    store.update_skill("reviewer", run_mode="manual")
    inbox_rules._save([{"id": "rule", "enabled": True, "action": "skill", "skill": "reviewer"}])
    with pytest.raises(LoomError, match="rules_enabled"):
        repo.detach("reviewer", binding["rev"])
    assert repo.items("skills") == [binding]
