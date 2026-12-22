import pytest

from server import agents, config, leases, store


def test_dot_flag_is_independent_and_opt_in(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "META", tmp_path)
    agents.set_enabled("codex", False)
    assert not agents.is_enabled("dot")
    agents.set_enabled("dot", True)
    assert agents.is_enabled("dot")
    assert not agents.is_enabled("dot#1")
    assert not agents.is_enabled("codex")
    assert not agents.is_enabled("codex#dot")
    agents.set_enabled("dot", False)
    assert not agents.is_enabled("dot")


def test_dot_accepts_only_codex_and_respects_caps_and_atomloom():
    for runner in ("any", "", "claude", "opencode", "engine", "fastpath", "dot"):
        assert not leases.eligible({"runner": runner}, "dot", {"files"})
    task = {"runner": "codex", "needs": ["files"]}
    assert leases.eligible(task, "dot", {"files"})
    assert not leases.eligible(task, "dot", {"bash"})
    assert not leases.eligible(task, "dot#1", {"files"})
    assert not leases.eligible({**task, "formula_pin": "protected"}, "dot", {"files"})


def test_dot_one_lease_and_owner_fencing(tmp_path, monkeypatch):
    for key in ("TASKS", "META", "RUNTIME", "LEASES"):
        dest = tmp_path / key.lower()
        dest.mkdir()
        monkeypatch.setattr(config, key, dest)
    first = store.create_task(text="Dot test 1", runner="codex")
    second = store.create_task(text="Dot test 2", runner="codex")
    with pytest.raises(leases.LeaseHeld):
        leases.claim(first["id"], "dot", caps=set(), managed_loop=True)
    lease = leases.claim(first["id"], "dot", caps=set())
    assert lease["agent"] == "dot"
    assert store.read_task(first["id"])["runner"] == "codex"
    with pytest.raises(leases.LeaseHeld, match="живую аренду"):
        leases.claim(second["id"], "dot", caps=set())
    assert not leases.release(first["id"], "codex", run_id=lease["run_id"])
    leases.heartbeat(first["id"], "dot", run_id=lease["run_id"])
    assert leases.release(first["id"], "dot", run_id=lease["run_id"])
