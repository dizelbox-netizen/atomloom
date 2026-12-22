"""Run built-in examples on an isolated Go socket. No adapter or account is used."""
from collections import Counter

import pytest

from server import loom_repo as repo
from server.loom_client import LoomError
from server.loom_connector_examples import examples
from tests.test_atomloom import local_host as local_host


def _run(host, name, **overrides):
    example = next(x for x in examples() if x["name"] == "demo-" + name)
    inputs = dict(example["sample"], **overrides)
    result = host.call("run", document=example["document"], input=inputs, run=repo.key(name, inputs))
    assert result["status"] == "succeeded"
    return result["outputs"]


def test_builtin_examples_do_not_share_mutable_state():
    rows = examples()
    assert Counter(row["connector"] for row in rows) == {"ChatZone": 6, "GitLab": 2, "Почта": 2}
    assert len({row["name"] for row in rows}) == len(rows)
    for row in rows:
        assert row["name"] == row["document"]["name"] and row["name"].startswith("demo-")
        assert row["rev"] == 0 and row["version"] == 1 and row["builtin"] is True
        assert row["document"]["schema"] == 1
        assert row["sample"].keys() == row["document"]["inputs"].keys() == row["presentation"]["inputs"].keys()
        assert row["expected"].keys() == row["outputs"].keys() == row["presentation"]["outputs"].keys()
        assert row["presentation"]["steps"].keys() == {s["id"] for s in row["document"]["steps"]}
    rows[0]["document"]["steps"].clear()
    rows[0]["sample"].clear()
    assert examples()[0]["document"]["steps"] and examples()[0]["sample"]


def test_every_example_is_a_pure_executable_document(local_host):
    for example in examples():
        doc = example["document"]
        preview = local_host.call("explain", document=doc)
        assert not preview.get("capabilities")
        for node in preview["plan"]["nodes"]:
            assert not node.get("plans")
            for atom in (node["atom"], *node["targets"].values()):
                assert atom["effect"] == "pure" and not atom.get("capabilities")
                assert not atom["name"].startswith("assistant.")
        assert preview["plan"]["outputs"] == example["outputs"]
        repo._check_presentation(example["presentation"], preview)
        actual = _run(local_host, example["name"].removeprefix("demo-"))
        assert repo.key(actual) == repo.key(example["expected"]), example["name"]
    assert not any(repo.items(kind) for kind in ("blocks", "definitions", "skills", "effects", "runs"))


def test_paths_are_encoded_as_single_segments(local_host):
    post = _run(local_host, "chatzone-get-post", post_id="a/b?#")
    assert post == {"request": {"method": "GET", "path": "/api/v4/posts/a%2Fb%3F%23"}}
    mr = _run(local_host, "gitlab-get-mr", project="org/a b/%2F", iid=39)
    assert mr["request"] == {"method": "GET", "path": "/api/v4/projects/org%2Fa%20b%2F%252F/merge_requests/39"}
    for iid in (0, -1):
        assert _run(local_host, "gitlab-get-mr", iid=iid) == {"valid": False, "request": {}}
    for name, patch in (("gitlab-get-mr", {"project": ".."}), ("chatzone-get-post", {"post_id": ""})):
        with pytest.raises(LoomError):
            _run(local_host, name, **patch)


def test_chatzone_requires_one_matching_reaction_and_keeps_thread_root(local_host):
    body = _run(local_host, "chatzone-post-reaction")["request"]["body"]
    assert _run(local_host, "chatzone-has-reaction", reactions=[body]) == {"present": True}
    mismatches = [dict(body, user_id="another"), dict(body, post_id="elsewhere"), dict(body, emoji_name="eyes")]
    for rows in ([], mismatches):
        assert _run(local_host, "chatzone-has-reaction", reactions=rows) == {"present": False}
    message = 'Line 1\n"Привет"'
    for root, want in (("", "parent"), ("start", "start")):
        reply = _run(local_host, "chatzone-thread-reply", post_id="parent", root_id=root, message=message)
        assert reply == {"request": {"path": "/api/v4/posts", "method": "POST",
                                     "body": {"channel_id": "channel5", "root_id": want, "message": message}}}
    for status in ("online", "away", "offline", "dnd"):
        assert _run(local_host, "chatzone-status", status=status)["request"]["body"]["status"] == status
    assert _run(local_host, "chatzone-status", status="unknown") == {"valid": False, "request": {}}
    with pytest.raises(LoomError):
        _run(local_host, "chatzone-read-post", post={"message": "No author"})


def test_gitlab_checks_the_owner_commit_and_merge_request(local_host):
    name = "gitlab-check-approval"
    sample = next(x["sample"] for x in examples() if x["name"] == "demo-" + name)
    mr, approvals = sample["mr"], sample["approvals"]
    for override in (
        {"mr": dict(mr, sha="b" * 40)}, {"mr": dict(mr, state="closed")},
        {"mr": dict(mr, state="merged")}, {"mr": dict(mr, draft=True)},
        {"mr": dict(mr, sha=""), "expected_sha": ""},
        {"approvals": dict(approvals, id=509)}, {"approvals": dict(approvals, approved_by=[])},
        {"approvals": dict(approvals, approved_by=[{"user": {"id": "17"}}])},
        {"owner_id": 18}, {"owner_id": 0, "approvals": dict(approvals, approved_by=[{"user": {"id": 0}}])},
    ):
        assert _run(local_host, name, **override) == {"approved": False}, override
    assert _run(local_host, name, mr=dict(mr, sha="f" * 64), expected_sha="f" * 64) == {"approved": True}
    with pytest.raises(LoomError):
        _run(local_host, name, approvals={"id": 508})


def test_mail_uses_only_headers_and_never_sends(local_host):
    header = next(x["sample"]["message"] for x in examples() if x["name"] == "demo-mail-reply")
    assert set(header) == {"uid", "from_name", "from_addr", "subject", "date", "seen"}
    for rows in ([], [dict(header, seen=True)]):
        assert _run(local_host, "mail-unread", messages=rows) == {"count": 0, "unread": []}
    reply = _run(local_host, "mail-reply", message=dict(header, subject="RE: Вопрос"), body="Да.\nСпасибо.")
    assert reply == {"valid": True, "draft": {"to": header["from_addr"], "subject": "RE: Вопрос",
                                             "body": "Да.\nСпасибо."}}
    for address in ("", "a@example.invalid,b@example.invalid", "a@example.invalid\nBcc: x@example.invalid"):
        assert _run(local_host, "mail-reply", message=dict(header, from_addr=address)) == {"valid": False, "draft": {}}
