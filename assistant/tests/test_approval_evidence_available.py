"""Чистая часть approval_evidence (server/approval_evidence.py): политика
доступности разбора прерванной доставки (available).
"""
import pytest

from server import approval_evidence, config
from server.loom_client import LoomError


def _run(**over):
    run = dict(managed=True, origin="inbox", name="oms-mr-approve",
               status="failed", write_intents=dict(click_approve=dict()))
    run.update(over)
    return run


def test_available_requires_managed_inbox_run():
    assert approval_evidence.available(_run()) is True
    assert not approval_evidence.available(_run(managed=False))
    assert not approval_evidence.available(_run(origin="telegram"))
    assert not approval_evidence.available(_run(name="other-skill"))
    assert not approval_evidence.available(_run(status="done"))
    assert not approval_evidence.available(_run(write_intents=None))


def test_available_closed_in_replay_and_demo(monkeypatch):
    monkeypatch.setattr(config, "EVAL_REPLAY", True)
    assert not approval_evidence.available(_run())
    monkeypatch.setattr(config, "EVAL_REPLAY", False)
    monkeypatch.setattr(config, "DEMO_FORMULA_SKILLS", True)
    assert not approval_evidence.available(_run())


def test_require_raises_stale():
    with pytest.raises(LoomError):
        approval_evidence._require(False)
