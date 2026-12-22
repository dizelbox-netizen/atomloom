"""Cross-profile chains through the same private socket as the editor."""
from copy import deepcopy
import json
from pathlib import Path

import pytest

from server import loom_api
from server.loom_client import LocalEngine, LoomError
from tests.test_atomloom import local_host as local_host


def pair():
    root = Path(__file__).resolve().parents[1] / "server"
    review = json.loads((root / "browser_examples/review-merge-request.json").read_bytes())
    chat = json.loads((root / "portable/chatzone-ensure-reaction.json").read_bytes())
    stages = [
        dict(id="s1", profile="browser", document=review["document"], input=review["sample"]),
        dict(id="s2", profile="http-action", document=chat["document"], input=chat["sample"], post=chat["post"],
             gets=[dict(step=r["step"], url=r["url"]) for r in chat["reads"]]),
    ]
    data = dict(s1=review["replay"], s2={r["step"]: r["body"] for r in chat["reads"]})
    return dict(sequence=dict(schema=1, stages=stages), replies=dict(schema=1, stages=data))


def test_sequence_renamed_documents_and_stops(local_host):
    body = pair()
    view = loom_api.dispatch("sequence-plan", dict(sequence=body["sequence"]))["plan"]
    assert [len(s["plan"]["nodes"]) for s in view["stages"]] == [79, 52]
    assert [a["op"] for a in view["stages"][0]["actions"]] == ["open", "get", "get", "button", "get", "click", "get", "get"]
    assert [a["method"] for a in view["stages"][1]["requests"]] == ["GET", "GET", "GET", "POST", "GET"]
    for s in body["sequence"]["stages"]:
        s["document"]["name"] = "renamed"
    trial = loom_api.dispatch("sequence-replay", body)
    assert trial["plan"]["scope_sha256"] != view["scope_sha256"]
    result = trial["result"]
    assert result["verified"] and [r["delivery"] for r in result["stages"]] == ["simulated", "simulated"]
    chat = body["replies"]["stages"]["s2"]
    chat["check"] = "[]"
    result = loom_api.dispatch("sequence-replay", body)["result"]
    assert not result["verified"] and result["stopped_at"] == "s2"
    body["replies"]["stages"]["s1"]["account"] = '{"id":18}'
    result = loom_api.dispatch("sequence-replay", body)["result"]
    assert not result["verified"] and result["stopped_at"] == "s1"
    assert len(result["stages"]) == 1 and result["stages"][0]["delivery"] == "skipped"
    del chat["check"]
    with pytest.raises(LoomError):
        loom_api.dispatch("sequence-replay", body)


def test_no_sequence_authority(local_host):
    body = pair()
    for key in ("driver", "bearer", "token", "access", "operation"):
        with pytest.raises(LoomError):
            loom_api.dispatch("sequence-replay", dict(body, **{key: "secret"}))
        altered = deepcopy(body)
        altered["sequence"]["stages"][0][key] = "secret"
        with pytest.raises(LoomError):
            loom_api.dispatch("sequence-replay", altered)
    for action in ["action_sequence_plan", "action_sequence_replay"]:
        with pytest.raises(LoomError):
            local_host.call(action, document=body["sequence"], input=body["replies"], run="x")
    with pytest.raises(LoomError):
        local_host.call("action_sequence_execute", document=body["sequence"], input=body["replies"])


def test_sequence_mixed_response_rejected(local_host, monkeypatch):
    body = pair()
    data = loom_api.dispatch("sequence-replay", body)
    for part, index, patch in [
        ("plan", 1, {"post": {}}), ("plan", 0, {"actions": []}), ("plan", 0, {"id": "s2"}),
        ("result", 0, {"steps": []}), ("result", 1, {"delivery": "attempted"}),
        ("result", 0, {"checks": {}}), ("result", 1, {"plan_sha256": "c"*64}),
        ("result", 0, {"outputs": {"verified": False}}),
    ]:
        wrong = deepcopy(data)
        wrong[part]["stages"][index].update(patch)
        monkeypatch.setattr(LocalEngine, "call", lambda self, action, **kw:
                            wrong["plan" if action == "action_sequence_plan" else "result"])
        with pytest.raises(LoomError, match="invalid_response"):
            loom_api.dispatch("sequence-replay", body)
