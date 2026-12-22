"""Disposable demo routes and the explicit manual-only replay exception."""
import runpy

import pytest

from server import config, loom, loom_repo as repo, store
from tests.test_atomloom import fixture, local_host as local_host, publish


def test_demo_http_allowlist():
    demo = runpy.run_path(str(config.ROOT / "scripts" / "demo-atomloom.py"))
    allowed = demo["allowed"]
    for skill in demo["SKILLS"]:
        assert allowed("POST", f"/api/skills/{skill}/run")
        assert allowed("GET", f"/api/atomloom/binding-options/{skill}")
        assert not allowed("PATCH", f"/api/skills/{skill}")
    assert allowed("GET", "/api/atomloom/blocks")
    assert allowed("GET", "/api/atomloom/templates/oms-mr-approve-v4")
    for op in ("draft", "version", "validate", "simulate", "bind", "try-binding", "save-block"):
        assert allowed("POST", "/api/atomloom/" + op)
    for base in ("skills", "atomloom/saved/skills", "atomloom/binding-options"):
        assert allowed("GET", f"/api/{base}/oms-mr-approve")
    assert "oms-mr-approve" not in demo["SKILLS"]
    assert not allowed("POST", "/api/skills/oms-mr-approve/run")
    assert not allowed("POST", "/api/atomloom/select-approval")
    for path in ("atomloom/install-inbox", "atomloom/inbox-rule", "atomloom/inbox-parameters",
                 "atomloom/inbox-preview", "atomloom/run", "atomloom/event", "atomloom/propose",
                 "atomloom/control", "inbox/triggers", "inbox/ingest", "skills/other/run",
                 "skills/letters/run/extra", "settings/notify", "bridge/mcp", "tasks"):
        assert not allowed("POST", "/api/" + path)
    assert not allowed("GET", "/api/inbox/chatzone/login")


def test_replay_opt_in_is_limited_to_manual_demo_skills(local_host, monkeypatch):
    monkeypatch.setattr(config, "EVAL_REPLAY", True)
    store.ensure_skill("inquiries", context="Local demo")
    store.ensure_skill("other", context="Ordinary replay")
    assert not config.DEMO_FORMULA_SKILLS
    monkeypatch.setattr(config, "DEMO_FORMULA_SKILLS", frozenset({"inquiries"}))
    with pytest.raises(ValueError, match="Сначала подключите формулу"):
        store.run_skill("inquiries")
    assert not store.list_tasks()
    d = publish()
    repo.bind("inquiries", d["id"], 1, {}, fixture("input"), 0)
    t = store.run_skill("inquiries")
    assert t["status"] == "done"
    assert repo.get("runs", t["loom_run"])["outputs"] == fixture("expected")
    monkeypatch.setattr(loom, "prepare_binding", lambda *a: pytest.fail("escaped the demo opt-in"))
    store.run_skill("inquiries", trigger="schedule", schedule_occurrence="fixture")
    store.run_skill("other")
    assert len(repo.items("runs")) == 1
