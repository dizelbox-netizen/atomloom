"""Exercise the v3 formula on a real, private Go host. No external adapters run."""
import pytest

from server import approval_skill, loom, loom_api, loom_repo as repo, store
from server.loom_client import LoomError
from tests.test_atomloom import local_host as local_host


def _steps(case):
    return {step["id"]: step for step in case["document"]["steps"]}


def _example(case, name):
    return _steps(case)[name]["with"]["example"]["value"]


def _simulate(engine, case):
    doc = case["document"]
    plan = engine.validate(doc, inputs=case["sample"])["plan"]
    result = engine.call("simulate", document=doc, input=case["sample"],
                         run=repo.key("test-v3", doc, case["sample"]), expect_plan=plan["hash"])
    assert result["mode"] == "simulate" and result["status"] == "succeeded"
    assert result["completed"] == result["total"] == len(doc["steps"])
    assert result["step_values"].keys() == _steps(case).keys()
    assert not repo.items("effects") and not repo.items("runs") and not store.list_tasks()
    return result["outputs"], result["step_values"]


def _stopped(outputs, values):
    assert outputs["actions"] == []
    assert outputs["confirmed"] is outputs["reacted"] is False
    assert values["react_approved"] is values["resolve_inbox"] is False


def test_v3_example_compiles_and_reports_every_catalog_atom(local_host):
    case = approval_skill.template_v3()
    steps = _steps(case)
    v = repo.draft(**case, rev=0)["versions"][0]
    assert approval_skill.generation(v) == 3 and not approval_skill.connection_issue(v)
    assert v["scope"] == sorted(approval_skill.INTEGRATIONS)
    assert steps.keys() == case["presentation"]["steps"].keys()
    atoms = {atom["name"] for atom in local_host.catalog()["atoms"]}
    assert len(v["plan"]["nodes"]) == len(steps) == len(case["document"]["steps"])
    for node in v["plan"]["nodes"]:
        name = node["atom"]["name"]
        assert name in atoms and not name.startswith("assistant.")
        assert steps[node["id"]]["use"] == name + "@1.0.0"
    assert {k: steps[k]["use"] for k in approval_skill.PORTS} == {
        "inspect_post": "messaging.check_post@1.0.0", "open_mr": "browser.open@1.0.0",
        "find_approve": "browser.find_button@1.0.0", "click_approve": "browser.click_once@1.0.0",
        "read_mr": "gitlab.read_merge_request@1.0.0", "react_approved": "messaging.ensure_reaction@1.0.0",
        "resolve_inbox": "inbox.archive@1.0.0",
    }
    outputs, values = _simulate(local_host, case)
    assert repo.key(outputs) == repo.key(case["expected"])
    assert values["url"] == values["canonical"] == case["sample"]["event"]["data"]["url"]
    assert values["find_approve"] == _example(case, "find_approve")
    assert values["click_approve"] == "approved" and values["read_mr"] == _example(case, "read_mr")
    assert all(values[key] is True for key in (
        "allowed", "inspect_post", "open_mr", "ready", "same_commit", "approved_by_me",
        "confirmed", "react_approved", "resolve_inbox",
    ))


@pytest.mark.parametrize("response", [
    {"sha": "b" * 40}, {"approvers": ["17"]}, {"approvers": []},
    {"draft": True}, {"state": "closed"}, {"state": "merged"},
    {"viewer": "", "approvers": [""]},
])
def test_unconfirmed_gitlab_response_cannot_trigger_chat_or_archive(local_host, response):
    case = approval_skill.template_v3()
    _example(case, "read_mr").update(response)
    outputs, values = _simulate(local_host, case)
    assert values["click_approve"] == "approved"
    assert values["read_mr"] == _example(case, "read_mr")
    _stopped(outputs, values)


@pytest.mark.parametrize("sha", ["", "x" * 40, "a" * 39])
def test_equal_but_invalid_commit_ids_are_not_confirmation(local_host, sha):
    case = approval_skill.template_v3()
    for step in ("find_approve", "read_mr"):
        _example(case, step)["sha"] = sha
    _stopped(*_simulate(local_host, case))


@pytest.mark.parametrize("button", ["existing", "no_button"])
def test_click_is_not_requested_if_button_is_not_ready(local_host, button):
    case = approval_skill.template_v3()
    _example(case, "find_approve")["button"] = button
    outputs, values = _simulate(local_host, case)
    assert values["ready"] is False and values["click_approve"] == "skipped"
    assert outputs["button"] == button
    if button == "existing":
        assert outputs["clicked"] == "existing" and values["check_needed"] is True
        assert values["read_mr"] == _example(case, "read_mr")
        assert outputs["confirmed"] is outputs["reacted"] is values["resolve_inbox"] is True
    else:
        assert outputs["clicked"] == "skipped" and values["check_needed"] is False
        _stopped(outputs, values)


@pytest.mark.parametrize("target,changes,gate", [
    ("event", {"source": "urn:assistant:email"}, "channel"),
    ("event", {"type": "inbox.deleted.v1"}, "channel"),
    ("data", {"sender": "outsider"}, "sender"),
    ("data", {"channel": "unlisted"}, "channel"),
    ("data", {"channel_type": "group"}, "channel"),
    ("data", {"scope": "personal"}, "channel"),
    ("data", {"request": False}, "repository"),
    ("data", {"url": "https://example.invalid/sample/project/-/merge_requests/42"}, "repository"),
    ("data", {"url": "https://gitlab.ozon.ru/sample/project/-/merge_requests/43"}, "repository"),
    ("data", {"repository": "other/project",
              "url": "https://gitlab.ozon.ru/other/project/-/merge_requests/42"}, "repository"),
    ("data", {"iid": "0", "url": "https://gitlab.ozon.ru/sample/project/-/merge_requests/0"}, "repository"),
    ("policy", {"owner_id": "user1"}, "sender"),
    ("policy", {"team": "other"}, "sender"),
    ("policy", {"member_ids": []}, "sender"),
    ("policy", {"channels": []}, "channel"),
    ("policy", {"repositories": []}, "repository"),
])
def test_rejected_incoming_message_skips_all_integrations(local_host, target, changes, gate):
    case = approval_skill.template_v3()
    sample = case["sample"]
    (sample["event"]["data"] if target == "data" else sample[target]).update(changes)
    outputs, values = _simulate(local_host, case)
    assert outputs[gate] is False and values["allowed"] is False
    assert outputs["inspected"] is outputs["opened"] is False
    assert _example(case, "find_approve")["button"] == "ready"
    assert values["find_approve"] == {"button": "skipped", "sha": ""}
    assert values["ready"] is values["check_needed"] is False
    assert not values["read_mr"]["approvers"]
    assert outputs["button"] == outputs["clicked"] == values["click_approve"] == "skipped"
    _stopped(outputs, values)


def test_empty_sender_cannot_match_an_empty_membership_entry(local_host):
    case = approval_skill.template_v3()
    case["sample"]["event"]["data"]["sender"] = ""
    case["sample"]["policy"]["member_ids"] = [""]
    outputs, values = _simulate(local_host, case)
    assert outputs["sender"] is outputs["inspected"] is False
    _stopped(outputs, values)


@pytest.mark.parametrize("scope,direct,allowed", [
    ("personal", True, True), ("personal", False, False), ("work", True, False),
])
def test_private_message_requires_personal_scope_and_explicit_permission(local_host, scope, direct, allowed):
    case = approval_skill.template_v3()
    case["sample"]["event"]["data"].update(channel="", channel_type="direct", scope=scope)
    case["sample"]["policy"].update(direct=direct, channels=[])
    outputs, values = _simulate(local_host, case)
    assert values["dm_ok"] is outputs["channel"] is allowed
    if allowed:
        assert outputs == case["expected"]
    else:
        assert values["click_approve"] == "skipped" and not outputs["opened"]
        _stopped(outputs, values)


def test_alternate_name_does_not_authorize_adapter_calls(local_host):
    case = approval_skill.template_v3()
    case["document"]["name"] = "other-recipe"
    d = repo.draft(**case, rev=0)
    v = d["versions"][0]
    assert approval_skill.is_managed(d["id"], v)
    with pytest.raises(LoomError, match="policy_denied"):
        approval_skill.generation(v)
    with pytest.raises(LoomError, match="policy_denied"):
        loom_api.dispatch("version", dict(name=d["id"], version=1, rev=d["rev"], action="publish"))
    # Even a pre-existing published copy cannot be run via the general API.
    for action in ("test", "approve", "publish"):
        d = repo.revise(d["id"], 1, d["rev"], action)
    with pytest.raises(LoomError, match="inbox_event_required"):
        loom.start(d["id"], 1, case["sample"], "manual-alias")
    assert not repo.items("runs") and not repo.items("effects") and not store.list_tasks()


@pytest.mark.parametrize("change", [
    "v2_open", "v3_open", "match_channel", "match_sender", "match_repository", "approval_plan",
])
def test_legacy_and_integration_atoms_cannot_be_mixed_in_a_managed_recipe(local_host, change):
    case, other = approval_skill.template_v3(), approval_skill.template_v2()
    if change == "v3_open":
        case, other = other, case
    if change in ("v2_open", "v3_open"):
        _steps(case)["open_mr"].update(_steps(other)["open_mr"])
    elif change.startswith("match_"):
        case["document"]["steps"].append(dict(_steps(other)[change.removeprefix("match_")], id="legacy_check"))
    else:
        case["document"]["steps"].append({
            "id": "legacy_plan", "use": "assistant.approval_plan@1.0.0",
            "with": {k: {"ref": "steps." + k} for k in ("channel", "sender", "repository")},
        })
    v = repo.draft(**case, rev=0)["versions"][0]
    assert approval_skill.connection_issue(v)
    with pytest.raises(LoomError, match="policy_denied"):
        approval_skill.generation(v)
    assert not repo.items("effects") and not store.list_tasks()
