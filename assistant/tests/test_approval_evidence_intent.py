"""Чистая часть approval_evidence: намерения записи (intent), снимок прерванной
доставки (_snapshot) и read-only разбор (inspect). Все внешние эффекты
(ChatZone, Safari, inbox) подменены через monkeypatch — тесты не ходят в сеть.
"""
import hashlib

import pytest

from server import approval_evidence, approval_skill, config, inbox, inbox_safari
from server import inbox_collector, loom_repo as repo, store
from server import inbox_automation as auto
from server.approval_skill import ACTIONS, NAME as SKILL, SOURCE
from server.loom_client import LoomError

SHA40 = "b" * 40
SHA64 = "c" * 64
RAW = "сырой пост одобрения"
BODY = hashlib.sha256(RAW.encode()).hexdigest()
PIN = "a" * 64
RUN_ID = "r" + "1" * 39
TASK = "task-1"
OWNER = dict(user_id="o" * 26, username="owner")
OWNER_KEY = repo.key(OWNER["user_id"], OWNER["username"])
EVENT = dict(source=SOURCE, id="p" * 26, data=dict(item_id="item-1"))
EKEY = repo.key(EVENT)
RESERVATION = repo.key(SKILL, EVENT["source"], EVENT["id"])


def _entry(action):
    return dict(action=action, run=RUN_ID, attempt="att1", task=TASK, plan=PIN,
                version=1, rule="rule-1", rule_rev=3, key=repo.key(RESERVATION, action),
                event=EKEY, body=BODY, sha=SHA40, owner=OWNER_KEY)


def _write_intents():
    return dict((a, _entry(a)) for a in ACTIONS)


def _prep(tmp_path, monkeypatch, *, status="failed", rev=0, run_over=None, task_over=None):
    state = tmp_path / "state"
    state.mkdir(parents=True, exist_ok=True)
    monkeypatch.setattr(config, "STATE", state)
    run = dict(id=RUN_ID, rev=rev, managed=True, origin="inbox", name=SKILL,
               status=status, version=1, hash=PIN, task=TASK, attempt="att1",
               input=dict(event=EVENT), evidence=dict(),
               write_intents=_write_intents())
    run.update(run_over or dict())
    repo.save("runs", run)
    repo.save("effects", dict(id=RESERVATION, run=RUN_ID, task=TASK))
    repo.save("processed", dict(id="occ1", task=TASK, item_id="item-1",
                                rule="rule-1", rule_rev=3))
    task = dict(id=TASK, status="blocked", loom_run=RUN_ID, run_id="att1",
                formula_pin=dict(formula=SKILL, version=1, hash=PIN),
                inbox_event=EVENT, schedule_occurrence="occ1", rev=7)
    task.update(task_over or dict())
    monkeypatch.setattr(store, "read_task", lambda tid: dict(task))
    return run


# --- _identity / _reservation ---------------------------------------------------

def test_identity_keys_owner():
    assert approval_evidence._identity(OWNER) == OWNER_KEY


def test_reservation_ok_and_stale(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    run = repo.get("runs", RUN_ID)
    assert approval_evidence._reservation(EVENT, run) == RESERVATION
    saved = repo.get("effects", RESERVATION)
    repo.save("effects", dict(saved, run="other-run"))
    with pytest.raises(LoomError):
        approval_evidence._reservation(EVENT, run)
    import os
    os.remove(repo.path("effects", RESERVATION))
    with pytest.raises(LoomError):
        approval_evidence._reservation(EVENT, run)


# --- intent ---------------------------------------------------------------------

def _job():
    return dict(event=EVENT, rule="rule-1", rule_rev=3)


def _run_min(**over):
    run = dict(id=RUN_ID, attempt="att1", task=TASK, hash=PIN, version=1,
               rule="rule-1", rule_rev=3, evidence=dict(sha=SHA40))
    run.update(over)
    return run


def test_intent_builds_signed_intention(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    item = approval_evidence.intent(_job(), _run_min(), OWNER, RAW, "safari.approve", SHA64)
    assert item["action"] == "safari.approve"
    assert item["run"] == RUN_ID and item["attempt"] == "att1" and item["task"] == TASK
    assert item["plan"] == PIN and item["version"] == 1
    assert item["sha"] == SHA64 and item["body"] == BODY and item["owner"] == OWNER_KEY
    assert item["key"] == repo.key(RESERVATION, "safari.approve")
    assert item["event"] == EKEY and item["at"]
    item2 = approval_evidence.intent(_job(), _run_min(), OWNER, RAW, "chatzone.approved", None)
    assert item2["sha"] == SHA40


def test_intent_rejects_bad_action_and_sha(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    with pytest.raises(LoomError):
        approval_evidence.intent(_job(), _run_min(), OWNER, RAW, "rm -rf", SHA40)
    with pytest.raises(LoomError):
        approval_evidence.intent(_job(), _run_min(), OWNER, RAW, "safari.approve", "zz")
    with pytest.raises(LoomError):
        approval_evidence.intent(_job(), _run_min(evidence=dict()), OWNER, RAW,
                                 "safari.approve", None)
    saved = repo.get("effects", RESERVATION)
    repo.save("effects", dict(saved, run="other"))
    with pytest.raises(LoomError):
        approval_evidence.intent(_job(), _run_min(), OWNER, RAW, "safari.approve", SHA40)


# --- _snapshot ------------------------------------------------------------------

def test_snapshot_returns_event_first_and_rev(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    event, first, rev = approval_evidence._snapshot(RUN_ID, 1)
    assert event == EVENT and rev == 7
    assert first["action"] == list(ACTIONS)[0]
    assert first["body"] == BODY and first["sha"] == SHA40 and first["owner"] == OWNER_KEY


def test_snapshot_stale_rev(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    with pytest.raises(LoomError):
        approval_evidence._snapshot(RUN_ID, 2)


def test_snapshot_policy_denied_for_done_run(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch, status="done")
    with pytest.raises(LoomError):
        approval_evidence._snapshot(RUN_ID, 1)


def test_snapshot_rejects_mismatched_task(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch, task_over=dict(status="open"))
    with pytest.raises(LoomError):
        approval_evidence._snapshot(RUN_ID, 1)


def test_snapshot_rejects_foreign_processed_job(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    saved = repo.get("processed", "occ1")
    repo.save("processed", dict(saved, task="other-task", item_id="item-9"))
    with pytest.raises(LoomError):
        approval_evidence._snapshot(RUN_ID, 1)


def test_snapshot_rejects_unknown_intent_action(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch, run_over=dict(
        write_intents=dict(bogus=dict(action="bogus"))))
    with pytest.raises(LoomError):
        approval_evidence._snapshot(RUN_ID, 1)


def test_snapshot_rejects_divergent_shared_fields(tmp_path, monkeypatch):
    intents = _write_intents()
    second = list(ACTIONS)[1]
    intents[second] = dict(intents[second], body="d" * 64)
    _prep(tmp_path, monkeypatch, run_over=dict(write_intents=intents))
    with pytest.raises(LoomError):
        approval_evidence._snapshot(RUN_ID, 1)


# --- inspect --------------------------------------------------------------------

class _Browser:
    sha = SHA40
    mr = dict(state="opened", sha=SHA40, draft=False, viewer="17", approvers=["17"])
    reactions = [dict(post_id=EVENT["id"], user_id=OWNER["user_id"], emoji_name="approved")]

    def __init__(self, *a, **k):
        pass

    def __enter__(self):
        return self

    def __exit__(self, *exc):
        return False

    def inspect_post(self):
        return "ok"

    def open_mr(self):
        return "ok"

    def read_mr(self):
        return dict(self.mr)

    def list_reactions(self):
        return list(self.reactions)


def _patch_inspect(monkeypatch, *, raw=RAW, envelope=None, identity=None, browser=_Browser):
    monkeypatch.setattr(auto, "_fresh", lambda *a, **k: raw)
    monkeypatch.setattr(auto, "envelope",
                        envelope if envelope is not None else (lambda item, skill: EVENT))
    monkeypatch.setattr(inbox_collector, "_cz_identity",
                        identity if identity is not None else (lambda: dict(OWNER)))
    monkeypatch.setattr(inbox, "get", lambda iid: dict(item_id=iid))
    monkeypatch.setattr(inbox_safari, "ApprovalBrowser", browser)


def test_inspect_reports_state(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _patch_inspect(monkeypatch)
    out = approval_evidence.inspect(dict(id=RUN_ID, rev=1))
    assert out["id"] == RUN_ID and out["rev"] == 1
    assert out["same_commit"] is True and out["open"] is True
    assert out["approved"] is True and out["reacted"] is True
    assert out["checked_at"]


def test_inspect_requires_exact_body(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    with pytest.raises(LoomError):
        approval_evidence.inspect(dict(id=RUN_ID))
    with pytest.raises(LoomError):
        approval_evidence.inspect(dict(id=RUN_ID, rev=1, extra=1))


def test_inspect_wrong_account(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _patch_inspect(monkeypatch, identity=lambda: dict(user_id="x", username="y"))
    with pytest.raises(LoomError):
        approval_evidence.inspect(dict(id=RUN_ID, rev=1))


def test_inspect_message_changed_envelope(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _patch_inspect(monkeypatch, envelope=lambda item, skill: dict(EVENT, id="other"))
    with pytest.raises(LoomError):
        approval_evidence.inspect(dict(id=RUN_ID, rev=1))


def test_inspect_message_changed_body(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    _patch_inspect(monkeypatch, raw="другой текст")
    with pytest.raises(LoomError):
        approval_evidence.inspect(dict(id=RUN_ID, rev=1))


def test_inspect_invalid_viewer(tmp_path, monkeypatch):
    class _Bad(_Browser):
        mr = dict(state="opened", sha=SHA40, draft=False, viewer="", approvers=[])
    _prep(tmp_path, monkeypatch)
    _patch_inspect(monkeypatch, browser=_Bad)
    with pytest.raises(LoomError):
        approval_evidence.inspect(dict(id=RUN_ID, rev=1))


def test_inspect_not_approved(tmp_path, monkeypatch):
    class _Draft(_Browser):
        mr = dict(state="merged", sha="e" * 40, draft=True, viewer="17", approvers=[])
        reactions = []
    _prep(tmp_path, monkeypatch)
    _patch_inspect(monkeypatch, browser=_Draft)
    out = approval_evidence.inspect(dict(id=RUN_ID, rev=1))
    assert out["same_commit"] is False and out["open"] is False
    assert out["approved"] is False and out["reacted"] is False
