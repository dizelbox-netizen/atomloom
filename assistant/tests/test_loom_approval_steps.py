"""Opt-in approval v2. Real pinned host and inbox worker, no browser or network."""
from contextlib import contextmanager
from datetime import datetime, timezone
from pathlib import Path

import pytest

from server import approval_skill, inbox, inbox_safari as safari, loom, loom_repo as repo, store
from server.loom_client import LocalEngine, LoomError
from tests.test_atomloom import inbox_flow as inbox_flow, local_host as local_host


def definition():
    return repo.get("definitions", approval_skill.NAME)


def binding():
    return repo.get("skills", repo.key(approval_skill.NAME))


def selection(version):
    return dict(rev=definition()["rev"], binding_rev=binding()["rev"], version=version)


@pytest.mark.parametrize("recipe,registry", [
    (approval_skill.template_v2, approval_skill.capabilities),
    (approval_skill.template_v3, approval_skill.ports),
])
def test_adapter_registry_does_not_export_recipe_captions(recipe, registry):
    steps = {s["id"]: s["use"] for s in recipe()["document"]["steps"]}
    for item in registry():
        assert set(item) == {"step", "atom", "action", "effect"}
        assert item["atom"] == steps[item["step"]]
        assert item["effect"] in {"read", "external", "write"}


def test_prepare_and_select_are_separate_owner_actions(inbox_flow):
    from fastapi.testclient import TestClient
    from server.main import app

    auto, rule, _, state, _ = inbox_flow
    client = TestClient(app, base_url="http://127.0.0.1")
    base = "/api/atomloom/"
    case = client.get(base + "templates/oms-mr-approve-v2").json()
    assert case == approval_skill.template_v2()
    old, previous = definition(), binding()
    template, = client.get("/api/atomloom").json()["managed_templates"]
    assert not template["current"] and len(template["operations"]) == 7
    target = dict(skill=template["skill"], template=template["template"])
    prepare = dict(target, action="prepare", rev=old["rev"])
    for invalid in (dict(prepare, skill="other"), dict(prepare, action="example"),
                    dict(prepare, template="other")):
        assert client.post(base + "managed-template", json=invalid).status_code == 403
    assert old["active"] == previous["version"] == 1
    body = dict(rev=old["rev"])
    for headers in ({"x-assistant-agent": "codex"}, {"origin": "https://other.invalid"}):
        assert client.post(base + "prepare-approval", json=body, headers=headers).status_code == 403
        assert client.post(base + "select-approval", json=selection(1), headers=headers).status_code == 403
    assert client.post(base + "prepare-approval", json=dict(body, force=True)).status_code == 422
    prepared = client.post(base + "prepare-approval", json=body).json()
    assert prepared == dict(name=auto.SKILL, version=2, rev=old["rev"] + 1, status="draft")
    assert client.post(base + "prepare-approval", json=body).json() == prepared
    assert client.post(base + "managed-template", json=prepare).json() == prepared
    assert len(definition()["versions"]) == 2 and definition()["active"] == 1
    assert previous == binding() and auto._load(rule["id"])["enabled"]
    assert client.post(base + "select-approval", json=selection(2)).json()["detail"]["code"] == "rules_enabled"
    auto.save_trigger(dict(id=rule["id"], rev=rule["rev"], operation="pause"))
    assert client.post(base + "select-approval", json=selection(2)).json()["detail"]["code"] == "verification_required"
    repo.revise(auto.SKILL, 2, prepared["rev"], "test")
    stale = dict(selection(2), binding_rev=0)
    assert client.post(base + "select-approval", json=stale).status_code == 409
    assert definition()["active"] == 1 and binding() == previous
    selected = client.post(base + "select-approval", json=selection(2))
    assert selected.status_code == 200 and binding()["version"] == definition()["active"] == 2
    assert selected.json() == dict(name=auto.SKILL, **selection(2))
    assert not auto._active()
    updated, = client.get("/api/atomloom").json()["managed_templates"]
    assert updated["current"]
    rollback = dict(target, action="select", **selection(1))
    assert client.post(base + "managed-template", json=rollback).json()["version"] == 1
    assert auto._pin(auto.SKILL)["version"] == 1 and not auto._active()
    assert not store.list_tasks() and not state["calls"] and not repo.items("effects")


@pytest.fixture
def approved_flow(inbox_flow, monkeypatch):
    auto, rule, post, state, push = inbox_flow
    prepared = auto.prepare_approval(dict(rev=definition()["rev"]))
    paused = auto.save_trigger(dict(id=rule["id"], rev=rule["rev"], operation="pause"))
    repo.revise(auto.SKILL, 2, prepared["rev"], "test")
    auto.select_approval(selection(2))
    rule = auto.save_trigger(dict(paused, enabled=True, authorize="external"))
    post["create_at"] = datetime.now(timezone.utc).isoformat()
    events = []
    original = safari.window

    @contextmanager
    def tab(url):
        with original(url) as page:
            def perform(action, **args):
                if action == "verify_approval":
                    state["calls"].append((action, args))
                    return dict(status="approved", sha=state.get("verify_sha", "a"*40))
                answer = page(action, **args)
                if action == "approve" and state.get("pause"):
                    auto.save_trigger(dict(id=rule["id"], rev=rule["rev"], operation="pause"))
                return answer
            yield perform

    engine_call = LocalEngine.call

    def track(engine, action, **fields):
        reply = engine_call(engine, action, **fields)
        if action == "run":
            question = reply.get("question", {})
            step = question.get("step")
            events.append((step, reply["completed"]))
            if state.get("abort_at") == step and step:
                raise LoomError("host_unavailable")
            if state.get("tamper") == step and step:
                if step == "open_mr":
                    question["url"] += "/other"
                elif step == "find_approve":
                    question["op"] = "assistant.click_approve"
                else:
                    reply["checkpoint"]["results"][0] = False
        return reply

    state["events"] = events
    monkeypatch.setattr(safari, "window", tab)
    monkeypatch.setattr(LocalEngine, "call", track)
    return auto, rule, post, state, push


@pytest.mark.parametrize("button", ["ready", "approved", "no_button"])
def test_pending_operations_execute_once_and_follow_the_pinned_formula(approved_flow, button):
    auto, _, post, state, push = approved_flow
    state["button"] = button
    assert push() and auto.process_one() and not auto.process_one()
    assert not push()
    run, = repo.items("runs")
    task, = store.list_tasks()
    effect, = repo.items("effects")
    assert run["version"] == 2 and run["id"] == task["loom_run"] == effect["run"]
    events = list(zip(approval_skill.STEPS, range(5, 12)))
    calls = [name for name, _ in state["calls"]]
    assert calls[:4] == ["open", "inspect_post", "open", "inspect_mr"]
    assert state["calls"][2][1] == "https://gitlab.ozon.ru/sample/project/-/merge_requests/7"
    assert calls.count("approve") == (button == "ready")
    assert calls.count("close") == 2
    history = [row.get("step") for row in run["history"] if row.get("step")]
    if button == "no_button":
        assert task["status"] == "blocked" and run["reason"] == "no_button"
        assert state["events"] == events[:3] and history[-1] == "find_approve"
        assert "react" not in calls and "verify_approval" not in calls
        assert inbox.get(effect_item(run))["processing_status"] == "new"
        return
    assert state["events"] == events + [(None, 12)]
    assert list(dict.fromkeys(history)) == list(approval_skill.STEPS)
    assert task["status"] == "done" and run["verified"] and run["status"] == "succeeded"
    assert calls.count("verify_approval") == calls.count("react") == 1
    assert calls.index("verify_approval") < calls.index("react")
    assert state["calls"][-2][1]["post"] == post["id"]
    assert run["evidence"]["sha"] == "a"*40
    assert all(run["evidence"][k] for k in ("verified", "reaction", "resolved"))
    assert run["outputs"]["clicked"] == ("approved" if button == "ready" else "existing")
    assert inbox.get(effect_item(run))["processing_status"] == "archived"


def effect_item(run):
    return run["evidence"]["item_id"]


@pytest.mark.parametrize("changes,reason,clicks", [
    ({"tamper": "open_mr"}, "invalid_response", 0),
    ({"tamper": "find_approve"}, "invalid_response", 0),
    ({"tamper": "click_approve"}, "invalid_response", 0),
    ({"abort_at": "confirm_approval"}, "host_unavailable", 1),
    ({"verify_sha": "b"*40}, "review_changed", 1),
    ({"pause": True}, "rule_changed", 1),
])
def test_bad_checkpoint_or_lost_reply_never_replays_external_action(approved_flow, changes, reason, clicks):
    auto, _, _, state, push = approved_flow
    state.update(changes)
    assert push() and auto.process_one()
    run, = repo.items("runs")
    assert run["reason"] == reason and not run["verified"]
    assert store.read_task(run["task"])["status"] == "blocked"
    assert inbox.get(effect_item(run))["processing_status"] == "new"
    if clicks:
        assert run["evidence"]["approval"] == "approved"
    assert not push() and not auto.process_one()
    calls = [name for name, _ in state["calls"]]
    assert calls.count("approve") == clicks and "react" not in calls


def test_rejected_source_and_alias_cannot_grant_authority(approved_flow):
    auto, rule, _, state, _ = approved_flow
    for example in ("outsider", "other_project"):
        response = auto.preview(dict(group=0, rule_id=rule["id"], rev=rule["rev"], example=example))
        assert not response["matched"] and response["outputs"]["actions"] == []
        assert response["outputs"]["clicked"] == "skipped"
    case = approval_skill.template_v2()
    case["document"]["name"] = "alias"
    d = repo.draft(**case, rev=0)
    for action in ("test", "approve", "publish"):
        d = repo.revise("alias", 1, d["rev"], action)
    with pytest.raises(LoomError, match="inbox_event_required"):
        loom.start("alias", 1, case["sample"], "manual")
    assert not state["calls"] and not store.list_tasks() and not repo.items("effects")


def test_poll_same_javascript_slot_beyond_two_seconds_without_resubmission(monkeypatch):
    calls = []
    now = [0.0]

    def tab(action, key, arg):
        if action == "js":
            code = Path(arg).read_text()
            calls.append(code)
            if len(calls) == 1:
                return "waiting"
            return '{"status":"waiting"}' if now[0] < 4 else '{"status":"approved"}'
        return "NAV ok"

    monkeypatch.setattr(safari, "_tab", tab)
    from types import SimpleNamespace
    monkeypatch.setattr(safari, "time", SimpleNamespace(
        monotonic=lambda: now[0], sleep=lambda delay: now.__setitem__(0, now[0] + delay)))
    with safari.window("https://example.invalid") as page:
        assert page("approve")["status"] == "approved"
    assert now[0] == 4 and len(set(calls[1:])) == 1 and calls[1].startswith("JSON.stringify(")
