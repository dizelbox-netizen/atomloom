"""Plan display uses compiler output, never a connector lookup or a replay."""
from copy import deepcopy

import pytest

from server import loom_api, loom_http, loom_repo, store
from server.loom_client import LocalEngine, LoomError
from tests.test_atomloom import local_host as local_host


def candidate(workspace):
    body = dict(document=workspace["document"], input=workspace["sample"],
                gets=[{"step": row["step"], "url": row["url"]} for row in workspace["reads"]])
    if "post" in workspace:
        body["post"] = workspace["post"]
    return body


def test_static_request_order_matches_execution_for_every_workspace(local_host):
    documents = loom_http.examples()
    assert len(documents) >= 6
    for item in documents:
        body = candidate(item)
        result = loom_api.dispatch("http-plan", body)
        assert set(result) == {"mode", "inputs_checked", "plan", "requests"}
        assert result["mode"] == "plan" and result["inputs_checked"] is True
        trial = dict(document=item["document"], input=item["sample"], reads=item["reads"])
        if "post" in item:
            trial["post"] = item["post"]
        receipt = loom_http.replay_sequence(trial, action="post" in item)
        assert [node["id"] for node in result["plan"]["nodes"]] == receipt["steps"]
        assert result["plan"]["hash"] == receipt["hash"]
        assert result["plan"]["outputs"].keys() == receipt["outputs"].keys()
        if "post" in item:
            assert result["requests"][-2] == dict(step=item["post"]["step"], method="POST", conditional=True)
            assert result["requests"][-1]["method"] == "GET"
    assert not store.list_tasks() and not loom_repo.items("effects") and not loom_repo.items("runs")


def test_plan_for_arbitrary_system_does_not_need_a_response_or_infer_actions(local_host, monkeypatch):
    url = "https://example.invalid/inventory"
    doc = dict(schema=1, name="inventory", inputs={"target": "string"},
               steps=[dict(id="check", use="http.get@1.0.0", **{"with": {"url": {"ref": "inputs.target"}}})],
               outputs={"message": {"ref": "steps.check"}})
    body = dict(document=doc, input={"target": url}, gets=[dict(step="check", url=url)])
    reply = local_host.call("http_plan", document=doc, input={"input": body["input"], "gets": body["gets"]})
    assert loom_http.plan(body)["requests"] == [dict(step="check", method="GET", conditional=False)]
    for patch in (dict(input={"target": False}), dict(input={}), dict(live=True), dict(bearer="no"),
                  dict(gets=[dict(step="other", url=url)]), dict(gets=[dict(step="check", url=url, body="x")]),
                  dict(gets=[dict(step="check", url="http://example.invalid")]), dict(post=None)):
        with pytest.raises(LoomError):
            loom_http.plan(dict(body, **patch))
    for field, value in (("plan_sha256", "a" * 64), ("steps", ["other"]), ("inputs_checked", False),
                         ("requests", [dict(step="check", method="POST", conditional=True)]),
                         ("requests", [dict(step="check", method="GET", conditional=True)])):
        monkeypatch.setattr(LocalEngine, "call", lambda *a, **kw: {**reply, field: value})
        with pytest.raises(LoomError, match="invalid_response"):
            loom_http.plan(body)
    wrong = deepcopy(reply)
    wrong["plan"]["nodes"][0]["atom"]["version"] = "2.0.0"
    monkeypatch.setattr(LocalEngine, "call", lambda *a, **kw: wrong)
    with pytest.raises(LoomError, match="invalid_response"):
        loom_http.plan(body)


def test_http_versions_roundtrip_all_workspaces_without_network_or_skill_side_effects(local_host):
    import uuid
    for source in loom_http.examples():
        fields = {k: source[k] for k in ("document", "presentation", "sample", "expected")}
        fixtures = {k: source[k] for k in ("reads", "post") if k in source}
        payload = dict(fields, http=fixtures, rev=0, save_id=str(uuid.uuid4()))
        definition = loom_api.dispatch("draft", payload)
        assert definition["versions"][0]["http"] == fixtures
        assert loom_api.dispatch("draft", payload) == definition
        altered = deepcopy(payload)
        altered["http"]["reads"][0]["body"] += " "
        with pytest.raises(LoomError, match="conflict"):
            loom_api.dispatch("draft", altered)
        tested = loom_api.dispatch("version", dict(action="test", name=definition["id"], version=1,
                                                   rev=definition["rev"]))
        assert tested["versions"][0]["status"] == "tested"
        for extra in ({"bearer": "synthetic"}, {"live": True}, {"operation": "injected"}, {"scope": {}}):
            with pytest.raises(LoomError):
                loom_api.dispatch("draft", dict(fields, rev=tested["rev"], http={**fixtures, **extra}))
        assert len(loom_repo.get("definitions", definition["id"])["versions"]) == 1
    assert not store.list_tasks() and not loom_repo.items("runs") and not loom_repo.items("skills")
