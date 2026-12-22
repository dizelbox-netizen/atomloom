"""Exercise the v4 decision against synthetic receipts, with no browser or network."""
from copy import deepcopy
from itertools import groupby

import pytest

from server import approval_formula as formula, approval_skill, loom_repo as repo
from server.loom_client import LoomError
from server.loom_connector_examples import examples
from tests.test_atomloom import local_host as local_host


SHA = "a" * 40
REACTION = {"post_id": "example", "user_id": "owner", "emoji_name": "approved"}


def _confirmed():
    return dict(formula.initial_observations(), inspected=True, opened=True,
                target={"button": "ready", "sha": SHA}, clicked="approved", read=True,
                mr={"state": "opened", "sha": SHA, "draft": False, "viewer": "42", "approvers": ["42"]})


@pytest.fixture
def decide(local_host):
    case = formula.template()
    doc = case["document"]
    plan = local_host.call("explain", document=doc)["plan"]

    def run(observations=None, *, event=None, policy=None, data=None):
        sample = deepcopy(case["sample"])
        sample["event"].update(event or {})
        sample["event"]["data"].update(data or {})
        sample["policy"].update(policy or {})
        sample["observations"].update(observations or {})
        response = local_host.call("run", document=doc, input=sample,
                                   run=repo.key("v4", sample), expect_plan=plan["hash"])
        assert response["status"] == "succeeded"
        out = response["outputs"]
        assert out.keys() == case["expected"].keys()
        return out

    return run


def test_approval_is_an_independent_public_document(local_host):
    case = formula.template()
    doc = case["document"]
    v3 = approval_skill.template_v3()
    assert doc["steps"][:51] == v3["document"]["steps"][:51]
    assert case["sample"]["observations"] == formula.initial_observations()
    assert doc["inputs"] == {"event": "object", "policy": "object", "observations": "object"}
    preview = local_host.call("explain", document=doc)
    repo._check_presentation(case["presentation"], preview)
    assert not preview["capabilities"]
    assert case["presentation"]["steps"].keys() == {step["id"] for step in doc["steps"]}
    labels = case["presentation"]["steps"]
    groups = [name for name, _ in groupby(labels[s["id"]]["group"] for s in doc["steps"])]
    assert len(groups) == len(set(groups)) == 13
    assert labels["ready"]["group"] == labels["find_approve"]["group"] != labels["click_approve"]["group"]
    assert labels["item"]["group"] == labels["resolve_inbox"]["group"]
    for node in preview["plan"]["nodes"]:
        for atom in (node["atom"], *node["targets"].values()):
            assert atom["effect"] == "pure" and not atom.get("capabilities")
            assert not atom["name"].startswith("assistant.")
    steps = {step["id"]: step for step in doc["steps"]}
    library = {x["name"]: x for x in examples()}
    for prefix, name in (("cz_get_", "chatzone-get-post"), ("gl_get_", "gitlab-get-mr"),
                         ("cz_has_", "chatzone-has-reaction"), ("cz_post_", "chatzone-post-reaction")):
        for src in library["demo-" + name]["document"]["steps"]:
            assert steps[prefix + src["id"]]["use"] == src["use"]
    case["sample"]["observations"]["reactions"].append(REACTION)
    assert not formula.template()["sample"]["observations"]["reactions"]
    assert approval_skill.template_v3() == v3


def test_each_pass_returns_one_explicit_request(decide):
    case = formula.template()
    o = formula.initial_observations()
    url = case["sample"]["event"]["data"]["url"]
    assert decide(o) == case["expected"]
    assert decide(o)["request"] == {"step": "inspect_post", "method": "GET", "path": "/api/v4/posts/example"}
    o.update(inspected=True)
    assert decide(o)["request"] == {"step": "open_mr", "browser": "Safari", "url": url}
    o.update(opened=True)
    query = next(s["with"] for s in approval_skill.template_v3()["document"]["steps"] if s["id"] == "find_approve")
    assert decide(o)["request"] == {"step": "find_approve", "url": url, "labels": query["labels"]["value"],
                                    "selector": query["selector"]["value"]}
    o.update(target=dict(button="ready", sha=SHA))
    assert decide(o)["request"] == {"step": "click_approve", "url": url, "target": o["target"]}
    o.update(clicked="approved")
    assert decide(o)["request"] == {"step": "read_mr", "method": "GET",
                                    "path": "/api/v4/projects/sample%2Fproject/merge_requests/42"}
    o.update(read=True, mr=_confirmed()["mr"])
    read_reactions = {"method": "GET", "path": "/api/v4/posts/example/reactions"}
    out = decide(o)
    assert out["confirmed"] and not out["reacted"] and out["request"] == dict(read_reactions, step="list_reactions")
    o.update(listed=True)
    assert decide(o)["request"] == {"step": "react_approved", "method": "POST",
                                    "path": "/api/v4/reactions", "body": REACTION}
    o.update(submitted=True)
    assert decide(o)["request"] == dict(read_reactions, step="verify_reaction")
    o.update(checked=True, reactions=[REACTION])
    out = decide(o)
    assert out["reacted"] and not out["resolved"]
    assert out["request"] == {"step": "resolve_inbox", "item": "example-item"}
    o.update(resolved=True)
    out = decide(o)
    assert out["request"] == {} and out["resolved"] and out["reacted"] and out["confirmed"]
    assert not any(repo.items(k) for k in ("effects", "runs", "incoming", "definitions"))


def test_approval_and_reaction_already_present_are_not_repeated(decide):
    for button, clicked in (("existing", ""), ("existing", "existing"), ("ready", "existing")):
        o = dict(_confirmed(), target={"button": button, "sha": SHA}, clicked=clicked, read=False)
        assert decide(o)["request"]["step"] == "read_mr"
        o.update(read=True, listed=True, reactions=[REACTION])
        out = decide(o)
        assert out["confirmed"] and out["reacted"] and out["request"]["step"] == "resolve_inbox"
    o = dict(_confirmed(), listed=True, submitted=True, reactions=[REACTION])
    assert decide(o)["request"]["step"] == "verify_reaction"
    o.update(checked=True, reactions=[dict(REACTION, post_id="other"), dict(REACTION, user_id="other"),
                                     dict(REACTION, emoji_name="eyes")])
    out = decide(o)
    assert not out["reacted"] and not out["resolved"] and out["request"] == {}
    o.update(submitted=False, checked=False)
    assert decide(o, policy={"owner_id": "new-owner"})["request"]["body"]["user_id"] == "new-owner"


def test_refusals_never_authorize_a_followup(decide):
    for patch in ({"event": {"source": "unknown"}}, {"data": {"channel": "other"}},
                  {"data": {"sender": "owner"}}, {"data": {"sender": "unknown"}},
                  {"policy": {"team": "other"}}, {"policy": {"repositories": []}},
                  {"data": {"iid": "invalid"}}, {"data": {"url": "https://example.invalid/"}},
                  {"data": {"request": False}}, {"policy": {"owner_id": ""}}):
        out = decide(_confirmed(), **patch)
        assert not out["allowed"] and not out["confirmed"] and out["request"] == {}, patch
    with pytest.raises(LoomError):
        decide(policy={"owner_id": 42})
    for target, clicked in (({"button": "ready", "sha": ""}, ""),
                            ({"button": "missing", "sha": SHA}, ""),
                            ({"button": "ready", "sha": SHA}, "unknown")):
        out = decide(dict(inspected=True, opened=True, target=target, clicked=clicked))
        assert out["request"] == {} and not out["confirmed"]
    for patch in ({"sha": "b" * 40}, {"draft": True}, {"state": "closed"}, {"viewer": ""},
                  {"viewer": "7"}, {"approvers": []}, {"approvers": [42]}):
        o = _confirmed()
        o["mr"].update(patch)
        out = decide(o)
        assert out["request"] == {} and not out["confirmed"] and not out["reacted"] and not out["resolved"]


def test_reinstall_keeps_original_archived_groups(local_host):
    from server import approval_blocks, inbox_automation as auto
    case = formula.template(original_groups=True)
    case["connectors"] = approval_blocks.legacy_references(case["document"]["steps"])
    repo.draft(**case, rev=0)
    rules = auto.install()["rules"]
    saved = repo.get("definitions", auto.SKILL)
    assert auto.install()["rules"] == rules
    assert repo.get("definitions", auto.SKILL) == saved
    first, = saved["versions"]
    assert first["connectors"] == case["connectors"]
    assert first["presentation"] == case["presentation"]
