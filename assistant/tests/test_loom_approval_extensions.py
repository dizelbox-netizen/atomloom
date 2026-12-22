"""Real AtomLoom plans with an isolated collector, Safari and ChatZone."""
from copy import deepcopy
from datetime import datetime, timezone

import pytest

from server import approval_skill, inbox, loom_api, loom_repo as repo, store
from server.loom_client import LocalEngine, LoomError
from tests.test_atomloom import inbox_flow as inbox_flow, local_host as local_host
from tests.test_loom_approval_steps import approved_flow as approved_flow, binding, definition, selection


def _expanded(*, late_url=False):
    case = approval_skill.template_v2()
    doc = case["document"]
    steps = doc["steps"]
    if late_url:
        # Reading the post needs the three policy checks but not the MR URL.
        # Order is determined by dependencies, not by positions in the source.
        steps.append({"id": "after_post", "use": "text.trim@1.0.0",
                      "with": {"text": {"value": " inspected "}}, "depends_on": ["inspect_post"]})
        next(s for s in steps if s["id"] == "data")["depends_on"] = ["after_post"]
    click = next(s for s in steps if s["id"] == "click_approve")
    steps.insert(steps.index(click), {
        "id": "clean_url", "use": "text.trim@1.0.0",
        "with": {"text": {"ref": "steps.url"}}, "depends_on": ["find_approve"],
    })
    click["depends_on"] = ["clean_url"]
    doc["outputs"]["clean_link"] = {"ref": "steps.clean_url"}
    case["expected"]["clean_link"] = case["sample"]["event"]["data"]["url"]
    return case


def _draft(case):
    doc = loom_api.dispatch("draft", dict(case, rev=definition()["rev"]))
    return doc["versions"][-1]


def _summary():
    info, = loom_api.summary()["managed_templates"]
    return info


def _select(version):
    return loom_api.dispatch("managed-template", dict(
        skill=approval_skill.NAME, template="oms-mr-approve-v2", action="select", **selection(version)))


def _activate(flow, case):
    auto, rule, post, state, _ = flow
    before = binding()
    v = _draft(case)
    assert v["version"] == 3 and not approval_skill.connection_issue(v)
    assert _summary()["editor_version"] == 3 and _summary()["current"]
    loom_api.dispatch("version", dict(name=auto.SKILL, version=3, rev=definition()["rev"], action="test"))
    with pytest.raises(LoomError, match="rules_enabled"):
        _select(3)
    assert binding() == before and definition()["active"] == 2
    assert auto._load(rule["id"])["enabled"] and not state["calls"]
    paused = auto.save_trigger(dict(id=rule["id"], rev=rule["rev"], operation="pause"))
    assert _select(3)["version"] == 3 and not auto._active()
    assert binding()["version"] == definition()["active"] == 3
    assert binding()["hash"] == v["plan"]["hash"]
    auto.save_trigger(dict(paused, enabled=True, authorize="external"))
    post["create_at"] = datetime.now(timezone.utc).isoformat()
    return v


@pytest.mark.parametrize("late_url", [False, True])
def test_extended_recipe_uses_pinned_plan_and_confirms_each_effect_once(approved_flow, late_url):
    auto, _, post, state, push = approved_flow
    v = _activate(approved_flow, _expanded(late_url=late_url))
    ids = [node["id"] for node in v["plan"]["nodes"]]
    assert len(ids) == (14 if late_url else 13)
    assert ids.index("find_approve") < ids.index("clean_url") < ids.index("click_approve")
    if late_url:
        assert ids.index("inspect_post") < ids.index("data") < ids.index("url") < ids.index("open_mr")
    assert push() and auto.process_one() and not push() and not auto.process_one()
    run, = repo.items("runs")
    task, = store.list_tasks()
    assert run["status"] == "succeeded", run.get("reason")
    effect, = repo.items("effects")
    assert run["version"] == 3 and run["id"] == effect["run"] == task["loom_run"]
    assert run["steps"] == ids and run["total"] == run["completed"] == len(ids)
    assert run["hash"] == v["plan"]["hash"] == task["formula_pin"]["hash"]
    assert run["verified"] and task["status"] == "done"
    assert state["events"] == [(step, ids.index(step)) for step in approval_skill.STEPS] + [(None, len(ids))]
    assert run["outputs"]["clean_link"] == "https://gitlab.ozon.ru/sample/project/-/merge_requests/7"
    assert run["outputs"]["clicked"] == "approved" and run["outputs"]["confirmed"] is True
    calls = [name for name, _ in state["calls"]]
    assert calls.count("approve") == calls.count("verify_approval") == calls.count("react") == 1
    assert calls.index("approve") < calls.index("verify_approval") < calls.index("react")
    assert state["calls"][calls.index("react")][1]["post"] == post["id"]
    assert all(run["evidence"][key] for key in ("verified", "reaction", "resolved"))
    assert inbox.get(run["evidence"]["item_id"])["processing_status"] == "archived"


@pytest.mark.parametrize("change", [
    "input", "button", "fixed_url", "operation", "output", "additional_click", "additional_read",
])
def test_compiled_edit_cannot_replace_protected_inputs_or_add_effects(approved_flow, change):
    auto, rule, _, state, _ = approved_flow
    case = _expanded()
    doc = case["document"]
    steps = {step["id"]: step for step in doc["steps"]}
    if change == "input":
        doc["inputs"]["extra"] = "string"
        case["sample"]["extra"] = "test"
    elif change == "button":
        steps["click_approve"]["with"]["button"] = {"value": "ready"}
    elif change == "fixed_url":
        steps["open_mr"]["with"]["url"] = {"value": case["sample"]["event"]["data"]["url"]}
    elif change == "operation":
        steps["react_approved"].update(deepcopy(steps["confirm_approval"]), id="react_approved")
    elif change == "output":
        doc["outputs"]["confirmed"] = {"ref": "steps.channel"}
    elif change == "additional_click":
        doc["steps"].append(dict(deepcopy(steps["click_approve"]), id="again"))
    else:
        doc["steps"].append({"id": "read_tasks", "use": "assistant.statuses@1.0.0", "with": {}})
    v = _draft(case)
    assert approval_skill.connection_issue(v)
    info = _summary()
    assert info["connection_issues"][3] and info["editor_version"] == 2
    auto.save_trigger(dict(id=rule["id"], rev=rule["rev"], operation="pause"))
    with pytest.raises(LoomError, match="policy_denied"):
        _select(3)
    assert binding()["version"] == definition()["active"] == 2
    assert not repo.items("effects") and not state["calls"] and not store.list_tasks()


@pytest.mark.parametrize("section", ["expected", "sample"])
def test_integer_one_cannot_substitute_for_a_boolean_in_a_managed_example(approved_flow, section):
    auto, rule, _, state, _ = approved_flow
    case = approval_skill.template_v2()
    if section == "expected":
        case["expected"]["confirmed"] = 1
    else:
        case["sample"]["event"]["data"]["request"] = 1
    v = _draft(case)
    assert approval_skill.connection_issue(v)
    assert _summary()["connection_issues"][3]
    assert auto.prepare_approval({"rev": definition()["rev"]})["version"] == 2
    auto.save_trigger(dict(id=rule["id"], rev=rule["rev"], operation="pause"))
    with pytest.raises(LoomError, match="policy_denied"):
        _select(3)
    assert binding()["version"] == 2 and not state["calls"] and not repo.items("effects")


def test_modified_pure_result_in_a_later_checkpoint_stops_before_reaction(approved_flow, monkeypatch):
    auto, _, _, state, push = approved_flow
    v = _activate(approved_flow, _expanded())
    index = [node["id"] for node in v["plan"]["nodes"]].index("clean_url")
    original = LocalEngine.call

    def tampered(engine, action, **fields):
        reply = original(engine, action, **fields)
        if action == "run" and reply.get("question", {}).get("step") == "confirm_approval":
            reply["checkpoint"]["results"][index] = "altered"
        return reply

    monkeypatch.setattr(LocalEngine, "call", tampered)
    assert push() and auto.process_one() and not push() and not auto.process_one()
    run, = repo.items("runs")
    assert run["status"] == "failed" and run["reason"] == "invalid_response"
    assert store.read_task(run["task"])["status"] == "blocked"
    calls = [name for name, _ in state["calls"]]
    assert calls.count("approve") == 1 and "react" not in calls
