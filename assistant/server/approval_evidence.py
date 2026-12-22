"""Private write intentions and a read-only inspection of an interrupted delivery."""
from __future__ import annotations

import hashlib
import re

from server import config, inbox, inbox_safari, loom_repo as repo, store
from server.approval_skill import ACTIONS, NAME, SOURCE
from server.loom_client import LoomError


def _require(condition, code="stale"):
    if not condition:
        raise LoomError(code)


def _identity(owner):
    return repo.key(owner["user_id"], owner["username"])


def _reservation(event, run):
    ident = repo.key(NAME, event["source"], event["id"])
    saved = repo.get("effects", ident, optional=True)
    _require(saved and saved["run"] == run["id"] and saved["task"] == run["task"])
    return ident


def intent(job, run, owner, raw, action, sha):
    event = job["event"]
    sha = sha or run["evidence"].get("sha")
    _require(action in ACTIONS and isinstance(sha, str) and re.fullmatch(r"[0-9a-f]{40}|[0-9a-f]{64}", sha))
    reservation = _reservation(event, run)
    return dict(action=action, run=run["id"], attempt=run["attempt"], task=run["task"],
                plan=run["hash"], version=run["version"], rule=job["rule"], rule_rev=job["rule_rev"],
                event=repo.key(event), owner=_identity(owner), body=hashlib.sha256(raw.encode()).hexdigest(),
                sha=sha, key=repo.key(reservation, action), at=store.now_iso())


def available(run):
    return bool(run.get("managed") and run.get("origin") == "inbox" and run.get("name") == NAME
                and run.get("status") in ("failed", "stale") and run.get("write_intents")
                and not config.EVAL_REPLAY and not config.DEMO_FORMULA_SKILLS)


def _snapshot(ident, revision):
    run = repo.get("runs", ident)
    repo.check_rev(run, revision)
    _require(available(run), "policy_denied")
    event = run["input"]["event"]
    task = store.read_task(run["task"])
    pin = dict(formula=NAME, version=run["version"], hash=run["hash"])
    _require(task and task["status"] == "blocked" and task.get("loom_run") == run["id"]
             and task.get("run_id") == run["attempt"] and task.get("formula_pin") == pin
             and task.get("inbox_event") == event and event["source"] == SOURCE)
    reservation = _reservation(event, run)
    job = repo.get("processed", task["schedule_occurrence"])
    _require(job["task"] == run["task"] and job["item_id"] == event["data"]["item_id"])
    entries = run["write_intents"]
    first = next(iter(entries.values()))
    for action, item in entries.items():
        _require(action in ACTIONS and item["action"] == action and item["run"] == ident
                 and item["attempt"] == run["attempt"] and item["plan"] == pin["hash"]
                 and item["task"] == run["task"] and item["version"] == pin["version"]
                 and item["rule"] == job["rule"] and item["rule_rev"] == job["rule_rev"]
                 and item["key"] == repo.key(reservation, action) and item["event"] == repo.key(event)
                 and all(item[k] == first[k] for k in ("body", "sha", "owner")))
    return event, first, task["rev"]


def inspect(body):
    """Read current state only. No continuation, mutation, lease or new run."""
    from server.inbox_automation import _fresh, envelope
    from server.inbox_collector import _cz_identity

    _require(set(body) == {"id", "rev"}, "invalid_input")
    with repo.LOCK:
        event, first, revision = _snapshot(body["id"], body["rev"])
    owner = _cz_identity()
    _require(owner.get("user_id") and owner.get("username") and _identity(owner) == first["owner"], "wrong_account")
    item = inbox.get(event["data"]["item_id"])
    _require(item and envelope(item, NAME) == event, "message_changed")
    raw = _fresh(event, item, owner)
    _require(hashlib.sha256(raw.encode()).hexdigest() == first["body"], "message_changed")
    with inbox_safari.ApprovalBrowser(event, owner, raw) as browser:
        browser.inspect_post()
        browser.open_mr()
        mr = browser.read_mr()
        rows = browser.list_reactions()
    with repo.LOCK:
        _require(_snapshot(body["id"], body["rev"]) == (event, first, revision))
    same = mr["sha"] == first["sha"]
    opened = mr["state"] == "opened" and mr["draft"] is False
    _require(re.fullmatch("[1-9][0-9]*", mr["viewer"]), "invalid_response")
    reaction = dict(post_id=event["id"], user_id=owner["user_id"], emoji_name="approved")
    return dict(id=body["id"], rev=body["rev"], checked_at=store.now_iso(), same_commit=same,
                open=opened, approved=same and opened and mr["viewer"] in mr["approvers"],
                reacted=reaction in rows)
