"""The private host can preview a public browser document but cannot attach a driver."""
from copy import deepcopy
import json

import pytest

from server import loom_api, loom_browser
from server.loom_client import LocalEngine, LoomError
from tests.test_atomloom import local_host as local_host


def browser_case(name="finish-item"):
    info = loom_browser.profiles()
    example, = (e for e in info["examples"] if e["document"]["name"] == name)
    return dict(document=example["document"], input=example["sample"], replay=example["replay"])


def test_private_browser_profile(local_host):
    case = browser_case()
    atoms = loom_browser.profiles()["atoms"]
    doc = case["document"]
    keys = {a["name"] + "@" + a["version"] for a in atoms}
    assert {s["use"] for s in doc["steps"]} | {"http.get@1.0.0"} == keys
    assert not keys.intersection(a["name"] + "@" + a["version"] for a in local_host.catalog()["atoms"])
    with pytest.raises(LoomError):
        local_host.validate(doc)
    trial = loom_api.dispatch("browser-replay", case)
    replay = case.pop("replay")
    plan = loom_api.dispatch("browser-plan", case)
    assert plan["mode"] == "plan" and "result" not in plan
    assert [(a["op"], a.get("selector"), a.get("text")) for a in plan["actions"]] == [
        ("open", None, None), ("button", "#finish", "Finish"), ("click", "#finish", "Finish"),
        ("matches", "#state", "Done")]
    assert plan["plan"] == trial["plan"] and plan["scope_sha256"] == trial["scope_sha256"]
    assert trial["result"]["outputs"] == dict(verified=True, delivery="simulated")
    for ready, check in [(False, True), (True, False), (False, False)]:
        replay.update(ready=ready, check=check)
        result = loom_browser.inspect(dict(case, replay=replay), replay=True)["result"]
        assert result["outputs"] == dict(verified=check, delivery="simulated" if ready else "skipped")
    case["input"]["label"] = "Send"
    changed = loom_browser.inspect(case, replay=False)
    assert changed["scope_sha256"] != plan["scope_sha256"] and changed["actions"][2]["text"] == "Send"


def test_browser_api_evidence(local_host, monkeypatch):
    case = browser_case("finish-item-api")
    trial = loom_api.dispatch("browser-replay", case)
    assert [a["op"] for a in trial["actions"]] == ["open", "get", "button", "click", "get"]
    assert [a["url"] for a in trial["actions"] if a["op"] == "get"] == [case["input"]["api"]] * 2
    assert trial["result"]["outputs"] == {"verified": True, "delivery": "simulated"}
    for key, value, verified, delivery in [
        ("before", '{"state":"open","revision":"rev-2"}', True, "skipped"),
        ("after", '{"state":"done","revision":"rev-2"}', False, "simulated"),
        ("after", case["replay"]["before"], False, "simulated"),
        ("ready", False, True, "skipped"),
    ]:
        altered = dict(case, replay={**case["replay"], key: value})
        replay = loom_api.dispatch("browser-replay", altered)
        assert replay["scope_sha256"] == trial["scope_sha256"]
        assert replay["result"]["outputs"] == {"verified": verified, "delivery": delivery}
    for patch in [{"after": True}, {"ready": "true"}, {"before": []}, {"before": "wrong"},
                  {"extra": "unused"}, {"after": "x" * ((1 << 20) + 1)}]:
        with pytest.raises(LoomError):
            loom_browser.inspect(dict(case, replay={**case["replay"], **patch}), replay=True)
    for url in ["http://127.0.0.1:12345/api/item", "https://example.invalid/api/item"]:
        with pytest.raises(LoomError):
            loom_browser.inspect(dict(case, input=dict(case["input"], api=url)), replay=True)
    plan = {k: v for k, v in trial.items() if k not in {"mode", "result"}}
    plan["operations"] = loom_browser.profiles()["operations"]
    answer = deepcopy(trial["result"])
    monkeypatch.setattr(LocalEngine, "call", lambda self, op, **kw: plan if op == "browser_plan" else answer)
    answer["outputs"]["verified"] = False
    with pytest.raises(LoomError, match="invalid_response"):
        loom_browser.inspect(case, replay=True)
    plan["actions"][-1]["url"] += "/wrong"
    plan["scope_sha256"] = loom_browser._scope(plan["plan"]["hash"], case["input"], plan["actions"])
    with pytest.raises(LoomError, match="invalid_response"):
        loom_browser.inspect({k: case[k] for k in ("input", "document")}, replay=False)


def test_browser_bridge_no_live_fields(local_host):
    case = browser_case()
    doc = case.pop("document")
    for fields in [{"driver": "file"}, {"scope": "x"}, {"operation": "try"}, {"store": "data"},
                   {"replay": {}}, {"replay": {"ready": 1, "check": True}}, {"replay": {"ready": False}}]:
        payload = {**case, **fields}
        with pytest.raises(LoomError):
            loom_browser.inspect(dict(payload, document=doc), replay=True)
        with pytest.raises(LoomError):
            local_host.call("browser_replay", document=doc, input=payload)
    for extra in [dict(run="live"), dict(key="driver"), dict(statuses=[]), dict(config={})]:
        with pytest.raises(LoomError):
            local_host.call("browser_replay", document=doc, input=case, **extra)
    with pytest.raises(LoomError):
        local_host.call("browser_execute", document=doc, input=case)


def test_review_document_uses_only_profile_atoms_and_real_data_links(local_host):
    case = browser_case("review-merge-request")
    trial = loom_browser.inspect(case, replay=True)
    assert trial["result"]["outputs"] == dict(verified=True, eligible=True, already_approved=False, delivery="simulated")
    assert [(a["step"], a["op"]) for a in trial["actions"]] == [
        ("page", "open"), ("account", "get"), ("previous", "get"), ("ready", "button"),
        ("before", "get"), ("submit", "click"), ("approval", "get"), ("after", "get")]
    assert all(node["atom"]["effect"] == "pure" or node["atom"]["name"] in {
        "browser.open_page", "browser.button_ready", "browser.click_if", "http.get"} for node in trial["plan"]["nodes"])
    def preview(payload=None, **replies):
        result = loom_browser.inspect(dict(case, input={**case["input"], **(payload or {})},
                                         replay={**case["replay"], **replies}), replay=True)
        return result["result"]["outputs"]

    prior = preview(previous=case["replay"]["approval"])
    assert prior == dict(verified=True, eligible=False, already_approved=True, delivery="skipped")
    for bad in ({"sha": "b"*40}, {"state": "closed"}, {"draft": True}, {"work_in_progress": True},
                {"project_id": 222}, {"iid": 7}, {"web_url": "https://example.invalid"}):
        record = json.dumps({**json.loads(case["replay"]["before"]), **bad})
        assert preview(before=record)["delivery"] == "skipped"
        assert preview(after=record)["verified"] is False
    for args in (dict(payload={"allowed": False}), dict(account='{"id":18}'),
                 dict(payload={"approvals_url": case["input"]["account_url"]})):
        out = preview(**args)
        assert out["delivery"] == "skipped" and out["verified"] is False
    for ids in [[], [{"user": {"id": 18}}]]:
        out = preview(approval=json.dumps({"approved_by": ids}))
        assert out["delivery"] == "simulated" and out["verified"] is False
    assert preview(ready=False)["delivery"] == "skipped"


def test_browser_rejects_stale_and_fabricated_result(local_host, monkeypatch):
    case = browser_case()
    call = LocalEngine.call
    for patch in [dict(steps=[]), dict(scope_sha256="f"*64), dict(plan_sha256="f"*64), dict(mode="live"),
                  dict(checks={}), dict(checks={"ready": 1, "check": True}),
                  dict(checks={"ready": False, "check": True}), dict(delivery="attempted"), dict(recheck=True), dict(delivery="skipped"),
                  dict(outputs={"verified": False, "delivery": "simulated"}), dict(outputs={"verified": 1, "delivery": "simulated"})]:
        def corrupt(self, op, **kw):
            result = deepcopy(call(self, op, **kw))
            if op == "browser_replay":
                result.update(patch)
            return result
        monkeypatch.setattr(LocalEngine, "call", corrupt)
        with pytest.raises(LoomError, match="invalid_response"):
            loom_browser.inspect(case, replay=True)


def test_browser_gate_and_inputs(local_host):
    case = browser_case()
    doc = case["document"]
    doc["inputs"]["allow"] = "bool"
    case["input"].update(allow=False, label="Put <a> & <b>")
    # The target text must be printable, but any unused input is pinned too.
    case["input"].update(expected="Ready", extra={"z": ["a\u2028b"], "a": "<a>&"})
    doc["inputs"]["extra"] = "object"
    doc["steps"].insert(2, {"id": "gate", "use": "logic.and@1.0.0",
                            "with": {"a": {"ref": "steps.ready"}, "b": {"ref": "inputs.allow"}}})
    doc["steps"][3]["with"]["enabled"]["ref"] = "steps.gate"
    trial = loom_browser.inspect(case, replay=True)
    assert trial["result"]["steps"] == ["page", "ready", "gate", "submit", "check"]
    assert trial["result"]["delivery"] == "skipped"
    assert trial["result"]["checks"] == dict(ready=True, gate=False, check=True)
    case["input"]["allow"] = True
    other = loom_browser.inspect(case, replay=True)
    assert other["scope_sha256"] != trial["scope_sha256"]
    assert other["result"]["delivery"] == "simulated"


def test_browser_action_details_must_come_from_current_inputs(local_host, monkeypatch):
    case = browser_case()
    call = LocalEngine.call
    for patch in [dict(url="https://example.invalid/"), dict(selector=".other"), dict(text="Other"), dict(op="matches")]:
        def corrupt(self, op, **kw):
            result = deepcopy(call(self, op, **kw))
            if op == "browser_plan":
                result["actions"][1].update(patch)
            return result
        monkeypatch.setattr(LocalEngine, "call", corrupt)
        with pytest.raises(LoomError, match="invalid_response"):
            loom_browser.inspect(case, replay=True)
    monkeypatch.setattr(LocalEngine, "call", call)
    previous = loom_browser.inspect(case, replay=True)
    previous.pop("mode")
    previous["operations"] = loom_browser.profiles()["operations"]
    result = previous.pop("result")
    monkeypatch.setattr(LocalEngine, "call", lambda self, op, **kw: previous if op == "browser_plan" else result)
    case["input"]["label"] = "Changed"
    with pytest.raises(LoomError, match="invalid_response"):
        loom_browser.inspect(case, replay=True)


def test_browser_profile_is_supplied_by_the_current_host(local_host, monkeypatch):
    case = browser_case()
    profile = local_host.call("browser_profiles")
    plan = local_host.call("browser_plan", document=case["document"], input={"input": case["input"]})
    assert profile["operations"] == plan["operations"]
    action = plan["actions"][1]
    old = action["atom"]
    new = "sample.inspect@2.1.7"
    case["document"]["steps"][1]["use"] = action["atom"] = new
    for table in (profile, plan):
        table["operations"][new] = table["operations"].pop(old)
    node = plan["plan"]["nodes"][1]["atom"]
    definition = next(a for a in profile["atoms"] if loom_browser._key(a) == old)
    for spec in (definition, node):
        spec.update(name="sample.inspect", version="2.1.7")
    plan["scope_sha256"] = loom_browser._scope(plan["plan"]["hash"], case["input"], plan["actions"])
    monkeypatch.setattr(LocalEngine, "call", lambda self, op, **kw: profile if op == "browser_profiles" else plan)
    assert loom_browser.profiles()["operations"][new] == "button"
    body = {k: case[k] for k in ("input", "document")}
    assert loom_browser.inspect(body, replay=False)["actions"][1]["atom"] == new
    # Button and text inspection have identical ports and capabilities.
    # Even a matching scope cannot turn one into the other.
    action["op"] = "matches"
    plan["scope_sha256"] = loom_browser._scope(plan["plan"]["hash"], case["input"], plan["actions"])
    with pytest.raises(LoomError, match="invalid_response"):
        loom_browser.inspect(body, replay=False)
    for patch in ({"operations": {}}, {"operations": {**profile["operations"], new: "click"}},
                  {"operations": {**profile["operations"], new: "unknown"}}):
        profile.update(patch)
        with pytest.raises(LoomError, match="invalid_response"):
            loom_browser.profiles()
