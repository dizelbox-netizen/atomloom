"""Real AtomLoom bridge with no outbound HTTP. The CLI has its own TLS acceptance check."""
from copy import deepcopy
import json

import pytest

from server import loom_api, loom_http, loom_repo as repo, store
from server.loom_client import LocalEngine, LoomError
from tests.test_atomloom import local_host as local_host


def example(name):
    matches = [item for item in loom_http.examples() if item["document"]["name"] == name]
    assert len(matches) == 1
    return matches[0]


@pytest.fixture
def offline_profiles(monkeypatch):
    specs = {
        "get": {"name": "http.get", "version": "1.0.0", "effect": "read",
                "inputs": {"url": "string"}, "output": "string"},
        "post": {"name": "http.post_json_if", "version": "1.0.0", "effect": "external",
                 "inputs": {"url": "string", "body": "object", "enabled": "bool"}, "output": "string"},
    }

    def call(self, operation):
        assert operation == "http_profiles"
        return specs

    monkeypatch.setattr(LocalEngine, "call", call)
    return specs


def test_examples_are_independent_importable_workspaces(offline_profiles):
    items = loom_http.examples()
    names = [item["document"]["name"] for item in items]
    assert names == sorted(set(names)) and len(names) == 6
    for item in items:
        required = {"document", "presentation", "sample", "expected", "reads"}
        assert item.keys() in (required, required | {"post"})
        assert not {"atom", "post_atom", "bindings", "description"}.intersection(item)
    assert sorted(len(row["reads"]) for row in items) == [1, 1, 1, 3, 4, 4]
    assert sum("post" in row for row in items) == 1
    disk = [json.loads(file.read_text()) for file in loom_http._DOCUMENTS.glob("[a-z]*.json")]
    assert items == sorted(disk, key=lambda row: row["document"]["name"])


def test_example_uses_only_document_name_and_excludes_ambiguous_names(offline_profiles, tmp_path, monkeypatch):
    read = example("chatzone-read-post")
    action = example("chatzone-ensure-reaction")
    action["document"]["name"] = "new-operation_73"
    monkeypatch.setattr(loom_http, "_DOCUMENTS", tmp_path)
    (tmp_path / "z.json").write_text(json.dumps(read))
    (tmp_path / "a.json").write_text(json.dumps(action))
    assert loom_http.examples() == [read, action]
    (tmp_path / "renamed.json").write_text(json.dumps(dict(action, expected={})))
    assert loom_http.examples() == [read]
    (tmp_path / "third.json").write_text(json.dumps(action))
    assert loom_http.examples() == [read]


def test_example_requires_the_installed_http_profile(offline_profiles):
    specs = offline_profiles
    valid = deepcopy(specs)
    for key, change, count in (("post", {"version": "9.0.0"}, 5), ("post", {"effect": "read"}, 5),
                               ("post", {"name": "http.other"}, 5), ("get", {"version": "9.0.0"}, 0),
                               ("get", {"effect": "external"}, 0), ("get", {"name": "http.other"}, 0)):
        specs[key] = dict(valid[key], **change)
        assert len(loom_http.examples()) == count
        specs[key] = valid[key]
    del specs["post"]
    assert len(loom_http.examples()) == 5
    specs.clear()
    assert loom_http.examples() == []


def sample(name="chatzone-read-post"):
    item = example(name)
    read, = item["reads"]
    return item, dict(document=item["document"], input=item["sample"], url=read["url"], body=read["body"])


@pytest.mark.parametrize("name", ["chatzone-read-post", "chatzone-list-reactions", "gitlab-read-mr"])
def test_portable_get_runs_as_a_formula(local_host, name):
    item, request = sample(name)
    doc = item["document"]
    assert [s["id"] for s in doc["steps"] if s["use"] == "http.get@1.0.0"] == ["get"]
    assert doc["inputs"].keys() == item["sample"].keys() == item["presentation"]["inputs"].keys()
    assert doc["outputs"].keys() == item["expected"].keys() == item["presentation"]["outputs"].keys()
    result = loom_api.dispatch("http-replay", request)
    assert result["outputs"] == item["expected"]
    assert result["url"] == request["url"] and result["mode"] == "replay"
    assert set(result["steps"]) == item["presentation"]["steps"].keys()
    assert result["steps"].index("url") < result["steps"].index("get")
    if "reaction" in name:
        assert loom_http.replay(dict(request, body=" null "))["outputs"] == {"count": 0, "reactions": []}
    if name == "gitlab-read-mr":
        with pytest.raises(LoomError):
            loom_http.replay(dict(request, body=json.dumps(dict(item["expected"], iid=99))))
    # A normal skill cannot acquire network access from a portable document.
    with pytest.raises(LoomError):
        local_host.validate(doc)
    assert not store.list_tasks() and not repo.items("effects") and not repo.items("runs")


def test_post_returns_response_fields_or_stops(local_host):
    item, request = sample()
    record = json.loads(request["body"])
    body = json.dumps(dict(record, message="Новое значение"))
    assert loom_http.replay(dict(request, body=body))["outputs"]["message"] == "Новое значение"
    for override in (dict(id="z"*26), dict(delete_at=1), dict(message=4), dict(user_id=None)):
        with pytest.raises(LoomError):
            loom_http.replay(dict(request, body=json.dumps(dict(record, **override))))
    for override in (dict(input=dict(item["sample"], post_id="../wrong")),
                     dict(url=request["url"] + "/reactions"), dict(body="not json"),
                     dict(body=None), dict(body=""), dict(mode="live"), dict(bearer="invalid"),
                     dict(authorization="invalid"), dict(body="x"*524289)):
        with pytest.raises(LoomError):
            loom_http.replay(dict(request, **override))
    for use in ("assistant.statuses@1.0.0", "host.network@1.0.0", "http.post@1.0.0"):
        document = deepcopy(item["document"])
        document["steps"][5]["use"] = use
        with pytest.raises(LoomError):
            loom_http.replay(dict(request, document=document))


def test_replay_checks_all_step_ids_and_rejects_live_receipt(local_host, monkeypatch):
    item, request = sample()
    original = loom_http.replay(request)
    for patch in (dict(mode="run"), dict(url="https://other.invalid"), dict(hash="missing"),
                  dict(outputs={}), dict(steps=original["steps"][:-1]),
                  dict(steps=["get"] * len(original["steps"]))):
        monkeypatch.setattr(LocalEngine, "call", lambda *a, **kw: dict(original, **patch))
        with pytest.raises(LoomError, match="invalid_response"):
            loom_http.replay(request)


def sequence_case(name):
    data = example(name)
    return data, dict(document=data["document"], input=data["sample"], reads=data["reads"])


@pytest.mark.parametrize("name", ["chatzone-inspect", "gitlab-inspect"])
def test_full_reads_match_the_inspected_api_and_return_data(local_host, name):
    data, request = sequence_case(name)
    base = "https://gitlab.ozon.ru/api/v4/projects/sample%2Fproject/merge_requests/42"
    post = "https://chatzone.o3t.ru/api/v4/posts/" + "a"*26
    paths = (["https://gitlab.ozon.ru/api/v4/user", base, base + "/approvals", base]
             if name == "gitlab-inspect" else ["https://chatzone.o3t.ru/api/v4/users/me", post, post + "/reactions"])
    assert paths == [r["url"] for r in data["reads"]]
    result = loom_api.dispatch("http-sequence-replay", request)
    assert result["mode"] == "replay" and result["outputs"] == data["expected"]
    assert set(result["steps"]) == set(data["presentation"]["steps"])
    assert result["gets"] == [dict(step=r["step"], url=r["url"]) for r in request["reads"]]
    assert [k for k in result["steps"] if k in {r["step"] for r in result["gets"]}] == [
        r["step"] for r in result["gets"]]
    assert not store.list_tasks() and not repo.items("effects") and not repo.items("runs")
    with pytest.raises(LoomError):
        local_host.validate(request["document"])


def test_response_identity_and_snapshot_consistency(local_host):
    def change(req, i, **fields):
        req = deepcopy(req)
        row = req["reads"][i]
        row["body"] = json.dumps(dict(json.loads(row["body"]), **fields))
        return req
    _, chat = sequence_case("chatzone-inspect")
    _, git = sequence_case("gitlab-inspect")
    for req in (change(chat, 0, id="a"*26), change(chat, 1, message="edited"),
                change(chat, 1, user_id="x"*26), change(chat, 1, channel_id="x"*26),
                change(chat, 1, delete_at=1), change(chat, 1, type="system"),
                change(git, 0, username="other"), change(git, 1, iid=100),
                change(git, 2, approved_by=[{"other": "field"}]), change(git, 3, sha="b"*40),
                change(git, 3, web_url="https://example.invalid/")):
        with pytest.raises(LoomError):
            loom_http.replay_sequence(req)
    chat["reads"][-1]["body"] = "null"
    assert loom_http.replay_sequence(chat)["outputs"]["reactions"] == []
    assert loom_http.replay_sequence(change(git, 2, approved_by=[]))["outputs"]["approved"] is False
    assert loom_http.replay_sequence(change(git, 3, work_in_progress=True))["outputs"]["draft"] is True


def test_sequence_rejects_wrong_grant_order_bodies_or_receipts(local_host, monkeypatch):
    _, req = sequence_case("chatzone-inspect")
    reads = req["reads"]
    for changed in ([], reads[:1], reads[::-1], reads*3, [dict(reads[0], body=None), *reads[1:]],
                    [dict(reads[0], url=reads[1]["url"]), *reads[1:]], [dict(reads[0], bearer="x"), *reads[1:]]):
        with pytest.raises(LoomError):
            loom_http.replay_sequence(dict(req, reads=changed))
    with pytest.raises(LoomError):
        loom_http.replay_sequence(dict(req, live=True))
    result = loom_http.replay_sequence(req)
    for patch in (dict(steps=result["steps"][::-1]), dict(gets=result["gets"][::-1]), dict(mode="run")):
        monkeypatch.setattr(LocalEngine, "call", lambda *a, **kw: dict(result, **patch))
        with pytest.raises(LoomError, match="invalid_response"):
            loom_http.replay_sequence(req)


def action_case():
    item = example("chatzone-ensure-reaction")
    return item, dict(document=item["document"], input=item["sample"], reads=item["reads"], post=item["post"])


def test_conditional_write_is_a_portable_formula_not_runtime_permissions(local_host):
    item, req = action_case()
    assert "post" not in example("chatzone-read-post")
    assert [s["id"] for s in item["document"]["steps"] if s["use"] == "http.post_json_if@1.0.0"] == [item["post"]["step"]]
    assert set(item["document"]["inputs"]) == item["sample"].keys() == item["presentation"]["inputs"].keys()
    assert set(item["document"]["outputs"]) == item["expected"].keys() == item["presentation"]["outputs"].keys()
    response = loom_api.dispatch("http-action-replay", req)
    assert response["mode"] == "replay" and response["delivery"] == "simulated"
    assert response["post"] == req["post"] and response["outputs"] == item["expected"]
    assert set(response["steps"]) == item["presentation"]["steps"].keys()
    effects = {s["id"] for s in item["document"]["steps"] if s["use"].startswith("http.")}
    assert [s for s in response["steps"] if s in effects] == ["me", "post", "reactions", "submit", "check"]
    assert "assistant." not in json.dumps(req["document"])
    assert not store.list_tasks() and not repo.items("effects") and not repo.items("runs")
    with pytest.raises(LoomError):
        local_host.validate(req["document"])
    with pytest.raises(LoomError):
        loom_api.dispatch("http-sequence-replay", req)
    with pytest.raises(LoomError):
        loom_api.dispatch("http-sequence-replay", {k: v for k, v in req.items() if k != "post"})


def test_examples_reject_incompatible_documents_and_old_bindings(offline_profiles, tmp_path, monkeypatch):
    item = example("chatzone-ensure-reaction")
    monkeypatch.setattr(loom_http, "_DOCUMENTS", tmp_path)
    file = tmp_path / "example.json"
    for patch in (dict(bindings=[]), dict(description="legacy"), dict(atom=offline_profiles["get"]),
                  dict(post_atom=offline_profiles["post"]), dict(post=None), dict(post=dict(item["post"], body=[])),
                  dict(reads=item["reads"][:-1]), dict(reads=item["reads"] + [item["reads"][0]]),
                  dict(post=dict(item["post"], step="other"))):
        file.write_text(json.dumps(dict(item, **patch)))
        assert loom_http.examples() == []
    for key in ("post", "expected", "sample", "presentation", "reads"):
        file.write_text(json.dumps({k: v for k, v in item.items() if k != key}))
        assert loom_http.examples() == []
    for use in ("http.get@2.0.0", "http.post_json_if@2.0.0", "http.extra@1.0.0"):
        changed = deepcopy(item)
        # Extra unsupported steps must not hide behind the valid GET/POST set.
        changed["document"]["steps"].append({"id": "unknown", "use": use})
        file.write_text(json.dumps(changed))
        assert loom_http.examples() == []
    file.write_text("not json")
    assert loom_http.examples() == []


def test_reaction_needs_fresh_matching_evidence_even_if_skipped(local_host):
    _, req = action_case()
    payload = req["post"]["body"]
    for before, state in (([], "simulated"), (None, "simulated"), ([dict(payload, emoji_name="eyes")], "simulated"),
                          ([dict(payload, user_id="z"*26)], "simulated"), ([payload], "skipped")):
        req["reads"][-2]["body"] = json.dumps(before)
        for after, verified in (([], False), (None, False), ([dict(payload, user_id="z"*26)], False),
                                ([dict(payload, post_id="x"*26)], False), ([dict(payload, emoji_name="eyes")], False),
                                ([dict(payload, create_at=123)], True)):
            req["reads"][-1]["body"] = json.dumps(after)
            response = loom_http.replay_sequence(req, action=True)
            assert response["delivery"] == state
            assert response["outputs"] == dict(already_present=state == "skipped", verified=verified)


def test_wrong_user_message_payload_or_untrusted_permissions_stop_action(local_host):
    _, req = action_case()
    reads = req["reads"]
    def change(i, data):
        update = deepcopy(req)
        update["reads"][i]["body"] = json.dumps(data)
        return update
    post = json.loads(reads[1]["body"])
    write = req["post"]
    for bad in (change(0, {"id": "x"*26}), change(1, dict(post, message="edited")),
                change(1, dict(post, delete_at=1)), change(1, dict(post, user_id="x"*26)),
                change(1, dict(post, channel_id="x"*26)), change(1, dict(post, type="system")),
                change(2, [{"post_id": "x"*26}]), change(2, [{}]), change(3, {"error": "no access"}),
                dict(req, reads=reads[:-1]), dict(req, post=None), dict(req, post=dict(write, step="post")),
                dict(req, post=dict(write, url=write["url"] + "/other")), dict(req, post=dict(write, body={})),
                dict(req, post=dict(write, body=dict(write["body"], emoji_name="eyes"))),
                dict(req, post=dict(write, headers={})), dict(req, bearer="secret"), dict(req, store="/tmp"),
                dict(req, live=True), dict(req, operation="unsafe"), dict(req, mode="run")):
        with pytest.raises(LoomError):
            loom_http.replay_sequence(bad, action=True)


def test_action_rejects_forged_or_incomplete_replay_results(local_host, monkeypatch):
    _, request = action_case()
    ok = loom_http.replay_sequence(request, action=True)
    for patch in (dict(delivery="attempted"), dict(delivery="unknown"), dict(delivery=None),
                  dict(post=dict(request["post"], body={})), dict(outputs=dict(ok["outputs"], verified=1)),
                  dict(steps=ok["steps"][::-1]), dict(mode="run"), dict(gets=ok["gets"][:-1])):
        monkeypatch.setattr(LocalEngine, "call", lambda *a, **kw: dict(ok, **patch))
        with pytest.raises(LoomError, match="invalid_response"):
            loom_http.replay_sequence(request, action=True)
