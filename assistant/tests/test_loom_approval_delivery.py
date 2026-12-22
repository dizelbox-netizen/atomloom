"""Run the full atom graph against the real service with an isolated browser."""
from contextlib import contextmanager
from datetime import datetime, timezone

import pytest

from server import approval_skill, inbox, inbox_safari as safari, loom_api, loom_repo as repo, store
from server.loom_client import LocalEngine, LoomError
from tests.test_atomloom import inbox_flow as inbox_flow, local_host as local_host
from tests.test_loom_approval_steps import binding, definition, selection


def test_clean_profile_starts_with_expanded_formula_and_paused_rule(local_host):
    from server import inbox_automation as auto

    rule, = loom_api.dispatch("install-inbox", {})["rules"]
    assert not rule["enabled"] and not auto._active()
    first, = definition()["versions"]
    assert first["status"] == "published"
    assert binding()["hash"] == first["plan"]["hash"]
    case = loom_api.example(auto.SKILL)
    assert case == approval_skill.template_v4()
    assert all(first[k] == value for k, value in case.items())
    assert len(first["document"]["steps"]) > 82 and first["scope"] == []
    info, = loom_api.summary()["managed_templates"]
    assert info["expanded_version"] == 1 and info["expanded"]
    initial = binding(), definition()
    assert auto.install()["rules"] == [rule]
    assert (binding(), definition()) == initial
    assert not repo.items("runs") and not repo.items("effects") and not store.list_tasks()


def _switch_legacy(auto, rule, post):
    info, = loom_api.summary()["managed_templates"]
    target = dict(template="oms-mr-approve-v3", skill=auto.SKILL)
    case = approval_skill.template_v3()
    assert len(info["ports"]) == 7 and info["expanded_version"] is None
    before = binding()
    body = dict(target, action="prepare", rev=definition()["rev"])
    prepared = loom_api.dispatch("managed-template", body)
    assert prepared == loom_api.dispatch("managed-template", body)
    v = prepared["version"]
    assert definition()["versions"][v-1]["document"] == case["document"]
    assert auto._load(rule["id"])["enabled"] and binding() == before
    repo.revise(auto.SKILL, v, prepared["rev"], "test")
    with pytest.raises(LoomError, match="rules_enabled"):
        auto.select_approval(selection(v))
    paused = auto.save_trigger(dict(id=rule["id"], rev=rule["rev"], operation="pause"))
    loom_api.dispatch("managed-template", dict(target, action="select", **selection(v)))
    info, = loom_api.summary()["managed_templates"]
    assert info["current"] and info["editor_version"] == v and not info["connection_issues"]
    assert not info["expanded"] and info["editor_template"] == "oms-mr-approve-v4"
    auto.save_trigger(dict(paused, enabled=True, authorize="external"))
    post["create_at"] = datetime.now(timezone.utc).isoformat()


@pytest.fixture
def delivery(inbox_flow, monkeypatch):
    auto, rule, post, state, push = inbox_flow
    if approval_skill.generation(definition()["versions"][0]) == 1:
        _switch_legacy(auto, rule, post)
    original = safari.window

    @contextmanager
    def window(url):
        with original(url) as page:
            def respond(action, **args):
                if action == "read_mr":
                    state["calls"].append((action, args))
                    row = dict(viewer="17", approvers=["2", "17"], sha="a"*40, state="opened", draft=False)
                    row.update(state.get("snapshot", {}))
                    return dict(status="snapshot", snapshot=row)
                return page(action, **args)
            yield respond

    monkeypatch.setattr(safari, "window", window)
    call = LocalEngine.call
    state["requests"] = []

    def observe(self, action, **args):
        response = call(self, action, **args)
        if action == "run" and "question" in response:
            q = response["question"]
            state["requests"].append(q["op"])
            if q["op"] == state.get("tamper"):
                q["args"]["url"] = "https://example.invalid/"
        return response

    monkeypatch.setattr(LocalEngine, "call", observe)
    return auto, state, push


@pytest.mark.parametrize("inbox_flow", ["legacy", "fresh"], indirect=True)
@pytest.mark.parametrize("button", ["ready", "approved"])
def test_runner_waits_for_the_authenticated_result_before_each_effect(delivery, button):
    auto, state, push = delivery
    state["button"] = button
    assert push() and auto.process_one() and not push() and not auto.process_one()
    run, = repo.items("runs")
    task, = store.list_tasks()
    assert run["status"] == "succeeded", run.get("reason")
    assert run["verified"] and task["status"] == "done" and run["models"] == 0
    assert run["completed"] == run["total"] == len(approval_skill.template_v3()["document"]["steps"])
    assert run["evidence"]["verified"] is True
    assert run.get("skipped", {}) == ({"click_approve": "existing"} if button == "approved" else {})
    assert run["outputs"]["confirmed"] and run["outputs"]["clicked"] == ("existing" if button == "approved" else "approved")
    assert state["requests"] == [op for op in approval_skill.PORTS.values()
                                 if button == "ready" or op != "browser.click_once"]
    calls = [action for action, _ in state["calls"]]
    args = dict(state["calls"])["inspect_mr"]
    assert args["labels"] == ["Approve", "Одобрить"] and "button.js-approve-button" in args["selector"]
    assert calls.count("approve") == int(button == "ready")
    assert calls.count("react") == 1 and calls.index("read_mr") < calls.index("react")
    assert inbox.get(run["evidence"]["item_id"])["processing_status"] == "archived"


@pytest.mark.parametrize("changes,clicks", [
    ({"snapshot":{"sha":"b"*40}},1), ({"snapshot":{"approvers":["2"]}},1),
    ({"snapshot":{"draft":True}},1), ({"snapshot":{"state":"closed"}},1),
    ({"snapshot":{"viewer":""}},1), ({"button":"no_button"},0),
    ({"tamper":"browser.open"},0), ({"tamper":"browser.click_once"},0),
    ({"tamper":"gitlab.read_merge_request"},1), ({"tamper":"messaging.ensure_reaction"},1),
])
def test_rejected_or_unverified_delivery_never_reacts_or_retries(delivery, changes, clicks):
    auto, state, push = delivery
    state.update(changes)
    assert push() and auto.process_one() and not push() and not auto.process_one()
    run, = repo.items("runs")
    assert run["status"] == "failed" and not run["verified"]
    assert store.read_task(run["task"])["status"] == "blocked"
    assert inbox.get(run["evidence"]["item_id"])["processing_status"] == "new"
    calls = [action for action, _ in state["calls"]]
    assert calls.count("approve") == clicks and "react" not in calls


@pytest.fixture
def comparison(inbox_flow):
    auto, rule, post, state, _ = inbox_flow
    info, = loom_api.summary()["managed_templates"]
    available = info["message_preview"]
    assert available["source"] == "chatzone"
    row, = available["rules"]
    assert row["id"] == rule["id"] and row["rev"] == rule["rev"] and row["enabled"]
    assert set(row) == {"id", "name", "rev", "enabled"}
    draft = auto.prepare_approval(dict(rev=definition()["rev"]), recipe=approval_skill.template_v3)
    v = repo.version_of(definition(), draft["version"])
    target = dict(name=auto.SKILL, version=v["version"], hash=v["plan"]["hash"])
    body = dict(rule_id=rule["id"], rev=rule["rev"], post_url="https://chatzone.o3t.ru/ozon/pl/"+post["id"],
                candidate=target)
    return auto, post, state, body


def test_compare_saved_version_and_pin_without_delivery(comparison, monkeypatch):
    from server import inbox_collector as collector
    auto, post, state, body = comparison
    before = binding()
    repo.revise(auto.SKILL, body["candidate"]["version"], definition()["rev"], "test")
    saved = definition()
    monkeypatch.setattr(collector, "_deliver", lambda *_: pytest.fail("preview delivered"))
    monkeypatch.setattr(safari, "simulate", lambda *_: pytest.fail("separate legacy simulation"))
    result = auto.preview(body)
    assert result["matched"] and not result["own"] and result["group"] in (1, 2)
    assert result["working"]["version"] == before["version"] == 1
    assert result["candidate"]["version"] == body["candidate"]["version"]
    for key, count in (("working", 4), ("candidate", 82)):
        row = result[key]
        assert row["completed"] == row["total"] == count
        assert row["allowed"] and row["channel"] and row["sender"] and row["repository"]
        assert set(row) == {"hash", "version", "completed", "total", "allowed", "channel", "sender", "repository"}
    assert post["id"] not in str(result) and post["author_id"] not in str(result)
    assert "sample/project" not in str(result)
    post["author_id"] = "o"*26
    denied = auto.preview(body)
    assert denied["own"] and not denied["candidate"]["allowed"] and not denied["working"]["allowed"]
    post["message"] = post["message"].replace("sample/project", "other/project")
    monkeypatch.setattr(LocalEngine, "call", lambda *_a, **_k: pytest.fail("should not run"))
    miss = auto.preview(body)
    assert not miss["matched"] and miss["group"] is None
    assert miss["candidate"]["completed"] == miss["working"]["completed"] == 0
    assert saved == definition() and binding() == before and not state["calls"]
    assert not inbox.list_items()["items"] and not store.list_tasks()
    assert all(not repo.items(k) for k in ("incoming", "processed", "runs", "effects"))


def test_compare_rejects_draft_or_untrusted_plan_before_read(comparison, monkeypatch):
    from server import inbox_collector as collector
    auto, _, _, body = comparison
    monkeypatch.setattr(collector, "_cz_identity", lambda: pytest.fail("premature external read"))
    with pytest.raises(LoomError, match="verification_required"):
        auto.preview(body)
    chosen = body["candidate"]
    repo.revise(auto.SKILL, chosen["version"], definition()["rev"], "test")
    for bad in (None, [], {}, dict(chosen, hash="wrong"), dict(chosen, name="other"),
                dict(chosen, version=True), dict(chosen, document={})):
        with pytest.raises(LoomError):
            auto.preview(dict(body, candidate=bad))
    with pytest.raises(LoomError, match="invalid_input"):
        auto.preview(dict(body, policy={}))
    with pytest.raises(LoomError, match="invalid_input"):
        auto.preview(dict(candidate=chosen, item_id="inb-"+"a"*10))
    monkeypatch.setattr(auto.config, "EVAL_REPLAY", True)
    with pytest.raises(LoomError, match="policy_denied"):
        auto.preview(body)
    assert loom_api.summary()["managed_templates"][0]["message_preview"] is None


def test_compare_rechecks_candidate_after_simulation(comparison, monkeypatch):
    auto, _, _, body = comparison
    version = body["candidate"]["version"]
    repo.revise(auto.SKILL, version, definition()["rev"], "test")
    compare = auto._compare_message

    def archive(*args):
        result = compare(*args)
        repo.revise(auto.SKILL, version, definition()["rev"], "archive")
        return result

    monkeypatch.setattr(auto, "_compare_message", archive)
    with pytest.raises(LoomError, match="verification_required"):
        auto.preview(body)


def test_historical_match_explains_why_delivery_would_not_repeat(comparison, monkeypatch):
    from server import inbox_collector
    auto, post, state, body = comparison
    repo.revise(auto.SKILL, body["candidate"]["version"], definition()["rev"], "test")
    post["create_at"] = "2020-01-02T12:00:00+00:00"
    monkeypatch.setattr(inbox_collector, "config", lambda: {"enabled": False, "chatzone": {"enabled": True}})
    result = auto.preview(body)
    assert result["candidate"]["allowed"] and result["working"]["allowed"]
    assert set(result["delivery_limits"]) == {"source_disabled", "before_activation", "expired"}
    from_rule = auto.preview({k: v for k, v in body.items() if k != "candidate"})
    assert from_rule["delivery_limits"] == result["delivery_limits"]
    assert not state["calls"] and not repo.items("incoming") and not repo.items("effects")


def test_comparison_shows_other_version_if_one_step_fails(comparison, monkeypatch):
    auto, post, state, body = comparison
    repo.revise(auto.SKILL, body["candidate"]["version"], definition()["rev"], "test")
    call = LocalEngine.call

    def fail_one(self, action, **fields):
        if action == "simulate" and fields["expect_plan"] == body["candidate"]["hash"]:
            raise LoomError("invalid_input", "approved_by_me", message=post["message"])
        return call(self, action, **fields)

    monkeypatch.setattr(LocalEngine, "call", fail_one)
    result = auto.preview(body)
    assert result["working"]["allowed"] and not result["candidate"]["allowed"]
    assert result["candidate"]["failed_step"] == 72 and post["message"] not in str(result)
    assert not state["calls"] and not store.list_tasks()


def test_v3_preview_in_rule_does_not_run_legacy_safari_walk(delivery, inbox_flow, monkeypatch):
    auto, state, _ = delivery
    _, _, post, _, _ = inbox_flow
    rule, = auto._active()
    monkeypatch.setattr(safari, "simulate", lambda *_: pytest.fail("legacy walk"))
    result = auto.preview(dict(rule_id=rule["id"], rev=rule["rev"],
                               post_url="https://chatzone.o3t.ru/ozon/pl/"+post["id"]))
    assert result["confirmed"] and result["matched"] and "scenarios" not in result
    assert not state["calls"] and not store.list_tasks()
