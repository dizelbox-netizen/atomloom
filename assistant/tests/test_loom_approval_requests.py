"""Run the standalone document on the real service, with private offline browser receipts."""
from contextlib import contextmanager

import pytest

from server import approval_skill, inbox, inbox_safari as safari, loom, loom_api, loom_repo as repo, store
from server.loom_client import LocalEngine, LoomError
from tests.test_atomloom import inbox_flow as inbox_flow, local_host as local_host
from tests.test_loom_approval_steps import binding, definition


@pytest.fixture
def flow(inbox_flow, monkeypatch):
    auto, rule, post, state, push = inbox_flow
    assert approval_skill.generation(definition()["versions"][0]) == 4
    assert binding()["mapping"] == {k: k for k in ("event", "policy", "observations")}
    original = safari.window
    state.update(requests=[], writes=0, reads=0)
    reaction = dict(post_id=post["id"], user_id="o"*26, emoji_name="approved")

    @contextmanager
    def window(url):
        with original(url) as page:
            def respond(action, **args):
                if action == "approve":
                    run, = repo.items("runs")
                    assert run["history"][-1]["intent_sha"] == "a"*40
                    assert run["write_intents"]["safari.approve"]["attempt"] == run["attempt"]
                    if state.get("lost_click"):
                        state["calls"].append((action, args))
                        raise LoomError("unknown_outcome")
                if action == "read_mr":
                    return dict(status="snapshot", snapshot=dict(
                        state="opened", draft=False, sha=state.get("sha", "a"*40),
                        viewer="17", approvers=state.get("approvers", ["17"])))
                if action == "list_reactions":
                    state["reads"] += 1
                    if state.get("foreign"):
                        return dict(status="snapshot", snapshot=[dict(reaction, user_id="other")])
                    exists = state.get("prior") or (state["writes"] and not state.get("missing"))
                    return dict(status="snapshot", snapshot=[reaction] if exists else [])
                if action == "submit_reaction":
                    run, = repo.items("runs")
                    assert run["write_intents"]["chatzone.approved"]["plan"] == run["hash"]
                    state["writes"] += 1
                    if state.get("lost_post"):
                        raise LoomError("unknown_outcome")
                    return dict(status="submitted")
                return page(action, **args)
            yield respond

    monkeypatch.setattr(safari, "window", window)
    original_call = LocalEngine.call

    def observe(self, action, **fields):
        response = original_call(self, action, **fields)
        if action == "run":
            out = response["outputs"]
            step = out["request"].get("step", "end")
            state["requests"].append(step)
            if step == state.get("tamper"):
                out["request"]["url"] = "https://example.invalid/"
        return response

    monkeypatch.setattr(LocalEngine, "call", observe)
    return auto, rule, post, state, push


pytestmark = pytest.mark.parametrize("inbox_flow", ["standalone"], indirect=True)


@pytest.mark.parametrize("existing,prior", [(False, False), (False, True), (True, True), (True, False)])
def test_real_host_waits_for_confirmations_and_commits_once(flow, existing, prior):
    auto, rule, post, state, push = flow
    state.update(button="approved" if existing else "ready", prior=prior)
    sample = auto.preview(dict(rule_id=rule["id"], rev=rule["rev"], group=0, example="member"))
    assert sample["matched"] and sample["outputs"]["request"]["step"] == "inspect_post"
    assert not state["calls"] and not state["requests"]
    assert push() and auto.process_one() and not push() and not auto.process_one()
    run, = repo.items("runs")
    task, = store.list_tasks()
    assert run["status"] == "succeeded", (run.get("reason"), state["requests"])
    assert task["status"] == "done" and loom.committed_run(task) == run and run["models"] == 0
    assert state["requests"] == ["inspect_post", "open_mr", "find_approve",
                                 *([] if existing else ["click_approve"]), "read_mr", "list_reactions",
                                 *([] if prior else ["react_approved", "verify_reaction"]), "resolve_inbox", "end"]
    assert run["passes"] == len(state["requests"]) and run["outputs"]["request"] == {}
    from server.approval_blocks import ACTIONS
    assert run["transfer"]["connectors"] == dict(count=9, loaded=0, reused=True)
    assert [x["name"] for x in loom.public(run, detail=True)["connector_calls"]] == [
        ACTIONS[step] for step in state["requests"][:-1]]
    trace = loom_api.status(run["id"])["execution_trace"]
    assert trace == run["execution_trace"] and "execution_trace" not in loom.public(run)
    assert all(set(row) == {"method", "target", "status", "step"} for row in trace)
    for call in run["connector_calls"]:
        entry, = loom_api.block_activity(call["name"], call["version"])["runs"]
        assert entry["connector_calls"] == [call]
        assert entry["execution_trace"] == [e for e in trace if e["step"] == call["step"]]
    reads = [row["step"] for row in trace if row["target"] == "get_thread"]
    assert reads == ["check_source", *([] if existing else ["click_approve"]),
                     *([] if prior else ["react_approved"]), "resolve_inbox"]
    assert [row["step"] for row in trace if row["method"] == "SKIP"] == list(run.get("skipped", {}))
    assert trace[-1] == dict(step="resolve_inbox", method="ARCHIVE", target="{item_id}", status="ok")
    assert post["id"] not in str(trace) and post["message"] not in str(trace)
    assert auto._delivery_trace.get() is None
    assert state["writes"] == int(not prior) and state["reads"] == 1 + int(not prior)
    assert sum(action == "approve" for action, args in state["calls"]) == int(not existing)
    assert run["input"]["observations"] == approval_skill.template_v4()["sample"]["observations"]
    assert inbox.get(run["evidence"]["item_id"])["processing_status"] == "archived"
    job, = repo.items("processed")
    assert job["status"] == "succeeded" and auto._committed_delivery(dict(job, event=task["inbox_event"]), task)
    assert set(run.get("write_intents", {})) == {"inbox.resolve"} | (
        set() if existing else {"safari.approve"}) | (set() if prior else {"chatzone.approved"})
    assert not loom_api.status(run["id"])["can_inspect_delivery"]


@pytest.mark.parametrize("lost", ["lost_click", "lost_post"])
def test_owner_inspection_reads_only_and_never_changes_a_receipt(flow, lost, monkeypatch):
    from server import approval_evidence, inbox_collector
    from fastapi.testclient import TestClient
    from server.main import app

    auto, rule, post, state, push = flow
    monkeypatch.setattr(approval_evidence.config, "EVAL_REPLAY", False)
    state[lost] = True
    assert push() and auto.process_one()
    run, = repo.items("runs")
    task, = store.list_tasks()
    assert run["reason"] == "unknown_outcome" and task["status"] == "blocked"
    args = dict(id=run["id"], rev=run["rev"])
    view = loom_api.status(run["id"])
    assert view["can_inspect_delivery"] and "write_intents" not in view
    proof = run["write_intents"]["safari.approve"]
    assert proof["rule"] == rule["id"] and proof["rule_rev"] == rule["rev"]
    assert proof["sha"] == "a"*40 and proof["body"] not in str(view) and proof["owner"] not in str(view)
    before = len(state["calls"])
    client = TestClient(app, base_url="http://127.0.0.1")
    path = "/api/atomloom/inspect-delivery"
    assert client.post(path, json=args, headers={"X-Assistant-Agent":"codex"}).status_code == 403
    assert client.post(path, json=dict(args, url="https://example.invalid")).status_code == 422
    assert client.post(path, json=dict(args, rev=0)).status_code == 409
    assert len(state["calls"]) == before
    answer = client.post(path, json=args)
    assert answer.status_code == 200, answer.text
    snapshot = answer.json()
    assert snapshot["approved"] and snapshot["same_commit"] and snapshot["open"]
    assert snapshot["reacted"] is (lost == "lost_post")
    state["sha"] = "b"*40
    changed = client.post(path, json=args).json()
    assert not changed["approved"] and not changed["same_commit"]
    assert sum(call == "approve" for call, _ in state["calls"]) == 1
    assert state["writes"] == int(lost == "lost_post")
    assert all(k in ("open", "inspect_post", "close") for k, _ in state["calls"][before:])
    before = len(state["calls"])
    post["message"] += " "
    assert client.post(path, json=args).status_code == 422
    monkeypatch.setattr(inbox_collector, "_cz_identity", lambda: dict(user_id="o"*26,username="someone"))
    assert client.post(path, json=args).status_code == 422
    assert len(state["calls"]) == before
    assert repo.items("runs") == [run] and store.list_tasks() == [task]
    assert inbox.get(run["evidence"]["item_id"])["processing_status"] == "new"


@pytest.mark.parametrize("changes,clicks,writes", [
    (dict(tamper="inspect_post"), 0, 0), (dict(tamper="click_approve"), 0, 0),
    (dict(tamper="react_approved"), 1, 0), (dict(tamper="resolve_inbox"), 1, 1),
    (dict(tamper="end"), 1, 1), (dict(sha="b"*40), 1, 0), (dict(approvers=["2"]), 1, 0),
    (dict(foreign=True), 1, 0), (dict(missing=True), 1, 1), (dict(button="no_button"), 0, 0),
])
def test_bad_request_or_missing_confirmation_blocks_without_retry(flow, changes, clicks, writes):
    auto, rule, post, state, push = flow
    state.update(changes)
    assert push() and auto.process_one() and not push() and not auto.process_one()
    run, = repo.items("runs")
    task, = store.list_tasks()
    assert run["status"] == "failed" and not run["verified"] and run["models"] == 0
    assert not loom.committed_run(task) and task["status"] == "blocked"
    assert state["writes"] == writes and sum(c == "approve" for c, _ in state["calls"]) == clicks
    if changes.get("tamper") != "end":
        assert inbox.get(run["evidence"]["item_id"])["processing_status"] == "new"
        assert all(row["method"] != "ARCHIVE" for row in loom_api.status(run["id"])["execution_trace"])
    assert auto._delivery_trace.get() is None
    if changes.get("approvers") or changes.get("sha"):
        assert "Подтверждения апрува нет" in task["result"]
    if changes.get("tamper") == "resolve_inbox":
        assert run["evidence"]["reaction"] is True and "Реакция approved подтверждена" in task["result"]


def test_source_error_keeps_the_last_call_without_recording_arguments(flow, monkeypatch):
    from server import inbox_collector
    auto, _, _, state, push = flow
    read = inbox_collector._cz_read

    def fail_after_read(tool, args):
        if tool == "get_thread" and state["reads"]:
            raise LoomError("source_unavailable", "private diagnostic")
        return read(tool, args)

    monkeypatch.setattr(inbox_collector, "_cz_read", fail_after_read)
    assert push() and auto.process_one()
    run, = repo.items("runs")
    assert run["status"] == "failed" and not state["writes"]
    trace = loom_api.status(run["id"])["execution_trace"]
    assert trace[-1] == dict(step="react_approved", method="MCP", target="get_thread", status="failed")
    assert "private diagnostic" not in str(trace)
    assert auto._delivery_trace.get() is None


@pytest.mark.parametrize("mode", ["normal", "existing", "lost_after_click"])
def test_delivery_journal_follows_observed_browser_calls(flow, monkeypatch, mode):
    """Collector → pinned Go plan → shipped JS in an isolated VM → run detail."""
    import json
    import shutil
    import subprocess
    from tests.test_approval_execution import _VM

    node = shutil.which("node")
    if not node:
        pytest.skip("Node.js is required for the private browser script")
    auto, _, post, _, push = flow
    post["message"] = post["message"].replace("/7>", "/42>")
    observed = []
    submitted = mode == "existing"

    @contextmanager
    def offline(url):
        observed.append("OPEN")
        def run(action, **args):
            nonlocal submitted
            payload = dict(source=safari.SCRIPT.read_text(), raw=post["message"], sha="a"*40,
                           reacted=submitted, mode=mode,
                           a=dict(args, action=action, url=url, slot="output", trace=True))
            proc = subprocess.run([node, "-e", _VM], input=json.dumps(payload), capture_output=True,
                                  text=True, env={"PATH": "/usr/bin:/bin"}, timeout=8, check=True)
            result = json.loads(proc.stdout)
            observed.extend(method for method, _ in result["calls"])
            submitted |= bool(result["bodies"])
            return result["answer"]
        yield run

    monkeypatch.setattr(safari, "window", offline)
    assert push() and auto.process_one() and not auto.process_one()
    run, = repo.items("runs")
    detail = loom_api.status(run["id"])
    trace = detail["execution_trace"]
    assert [r["method"] for r in trace if r["method"] not in ("MCP", "SKIP", "ARCHIVE")] == observed
    assert observed.count("CLICK") == int(mode != "existing")
    assert observed.count("POST") == int(mode == "normal")
    assert post["id"] not in str(trace) and post["message"] not in str(trace)
    if mode == "lost_after_click":
        assert trace[-1]["step"] == "click_approve" and trace[-1]["status"] == "no_response"
        assert run["status"] == "failed" and not run["evidence"].get("verified")
    else:
        assert trace[-1]["method"] == "ARCHIVE" and run["status"] == "succeeded"
        assert [r["step"] for r in trace if r["method"] == "SKIP"] == (
            ["click_approve", "react_approved", "verify_reaction"] if mode == "existing" else [])


def test_no_private_steps_or_grant_transfer_on_extension(flow):
    auto, rule, post, state, push = flow
    saved_rule = auto._load(rule["id"])
    case = approval_skill.template_v4()
    doc = case["document"]
    summary, = loom_api.summary()["managed_templates"]
    assert summary["expanded"] and summary["editor_template"] == "oms-mr-approve-v4"
    step = dict(id="more", use="text.trim@1.0.0", **{"with": {"text": {"value": " ok "}}})
    doc["steps"].append(step)
    d = repo.draft(**case, rev=definition()["rev"])
    assert not approval_skill.connection_issue(d["versions"][-1])
    step.update(use="assistant.match_channel@1.0.0", **{"with": {
        "event": {"ref": "inputs.event"}, "policy": {"ref": "inputs.policy"}}})
    d = repo.draft(**case, rev=d["rev"])
    assert approval_skill.connection_issue(d["versions"][-1])
    assert binding()["version"] == d["active"] == 1 and auto._load(rule["id"]) == saved_rule


def test_example_replays_all_requests_in_memory_without_dispatch(flow, monkeypatch):
    auto, rule, post, state, push = flow
    case = approval_skill.template_v4()
    monkeypatch.setattr(safari, "window", lambda *a: pytest.fail("real window"))
    fields = dict(document=case["document"], sample=case["sample"])
    result = loom_api.dispatch("simulate", fields)
    assert result["outputs"] == case["expected"]
    trace = result["replay"]
    assert [e["step"] for e in trace["exchanges"]] == [
        "inspect_post", "open_mr", "find_approve", "click_approve", "read_mr", "list_reactions",
        "react_approved", "verify_reaction", "resolve_inbox"]
    assert trace["outputs"]["resolved"] and trace["outputs"]["request"] == {}
    assert not any("operation" in e for e in trace["exchanges"])
    from server.approval_blocks import ACTIONS
    trace = loom_api.dispatch("simulate", dict(fields, connectors=case["connectors"]))["replay"]
    assert [e["operation"]["name"] for e in trace["exchanges"]] == list(ACTIONS.values())
    fields["sample"]["policy"]["repositories"] = []
    assert "replay" not in loom_api.dispatch("simulate", fields)
    assert not state["calls"] and not repo.items("runs") and not store.list_tasks()


def test_adapter_refuses_incomplete_or_miswired_operations(flow):
    from copy import deepcopy
    from server import loom_connectors
    base = definition()["versions"][0]
    dependencies = loom_connectors.fields(base)["dependencies"]
    for mode in ("partial", "swapped"):
        v = deepcopy(base)
        links = v["connectors"]
        if mode == "partial":
            links.pop()
            v["connector_pins"].pop()
        else:
            links[1]["steps"], links[2]["steps"] = links[2]["steps"], links[1]["steps"]
        assert approval_skill.connection_issue(v)
        with pytest.raises(LoomError, match="connector_mismatch"):
            approval_skill.bound_operations(links, dependencies[:len(links)])
    assert not repo.items("effects") and not store.list_tasks()


def test_connector_navigation_is_exactly_the_bound_operations(flow):
    from server.approval_blocks import ACTIONS
    assert [b["name"] for b in loom_api.blocks(in_use=True)] == list(ACTIONS.values())
    assert all(not b.get("archived") for b in loom_api.blocks(in_use=True, include_archived=True))
    unbound = approval_skill.template_v4()
    unbound["connectors"] = []
    repo.draft(**unbound, rev=definition()["rev"])
    assert [b["name"] for b in loom_api.blocks(in_use=True)] == list(ACTIONS.values())


def test_executor_is_a_verified_capability_not_an_atom_or_receipt(flow):
    from server.approval_blocks import ACTIONS
    auto, _, _, state, _ = flow
    saved = binding()
    version = definition()["versions"][0]
    names = [s["id"] for s in version["document"]["steps"]]
    template, = loom_api.summary()["managed_templates"]
    executor = template["executor_binding"]
    assert executor and executor["skill"] == saved["skill"] and executor["formula"] == saved["name"]
    assert (executor["version"], executor["hash"], executor["binding_rev"]) == (
        saved["version"], saved["hash"], saved["rev"])
    public = loom_api.saved_formula("skills", saved["skill"])
    assert public["connector_pins"] == [{k: pin[k] for k in ("name", "hash")} for pin in version["connector_pins"]]
    assert not {"operations", "capabilities", "consent"} & auto.skill_overview(saved["skill"])["skills"][0].keys()
    assert [a["step"] for a in executor["actions"]] == list(ACTIONS)
    assert all("atom" not in a for a in executor["actions"])
    assert {a["step"]: (a["action"], a["effect"]) for a in executor["actions"]} == auto._ApprovalRequests.steps
    for row, action in zip(loom_api.blocks(in_use=True), executor["actions"], strict=True):
        usage, = row["used_by"]
        assert usage["executor"] == dict(executor, actions=[action])
        assert action["name"] == row["name"] == ACTIONS[action["step"]]
        assert action["number"] == names.index(action["step"]) + 1
        assert action["title"] == row["title"]
        assert action["output_step"] == "request"
        assert action["source_step"] == next(s["step"] for s in usage["steps"] if s["id"] == action["output_step"])
        assert action["source_hash"] == repo.key(row["document"])
        assert action["pin_hash"] == next(p["hash"] for p in version["connector_pins"] if p["name"] == row["name"])
        if action["step"] == "read_mr":
            assert action["source_step"] == "gl_get_request"
            assert action["number"] > names.index("gl_get_request") + 1
    assert not state["calls"] and not state["requests"] and not repo.items("runs") and not repo.items("effects")


@pytest.mark.parametrize("case", ["paused", "pin", "changed", "wrong_skill", "draft", "replay", "demo", "offline"])
def test_executor_omitted_without_an_exact_supported_deployment(flow, monkeypatch, case):
    from server import config
    auto, _, _, state, _ = flow
    d, b = definition(), binding()
    v = d["versions"][0]
    if case == "replay":
        monkeypatch.setattr(config, "EVAL_REPLAY", True)
    elif case == "demo":
        monkeypatch.setattr(config, "DEMO_FORMULA_SKILLS", True)
    elif case == "offline":
        def unavailable(*args, **kwargs):
            raise LoomError("host_unavailable")
        monkeypatch.setattr(LocalEngine, "check_plan", unavailable)
    elif case == "wrong_skill":
        repo.save("skills", dict(b, skill="copy"))
    else:
        if case == "paused":
            d["paused"] = True
        elif case == "pin":
            v["connector_pins"][0]["hash"] = "0" * 64
        elif case == "changed":
            next(s for s in v["document"]["steps"] if s["id"] == "click_approve")["with"] = {}
        elif case == "draft":
            v["status"] = "draft"
        repo.save("definitions", d)
    assert not loom_api.loom_connectors.executor_binding(binding(), definition(), auto.approval_dispatcher)
    template, = loom_api.summary()["managed_templates"]
    assert not template["executor_binding"]
    assert all("executor" not in u for row in loom_api.blocks(in_use=True) for u in row["used_by"])
    assert not state["requests"] and not state["calls"] and not repo.items("runs")


def test_connector_explains_exact_calls_not_its_display_name(flow):
    auto, rule, post, state, push = flow
    rows = loom_api.blocks(in_use=True)
    version = definition()["versions"][0]
    nodes = version["document"]["steps"]
    assert len(rows) == len(version["connectors"]) == 9
    for row in rows:
        usage, = row["used_by"]
        assert usage["skill"] == binding()["skill"]
        assert usage["hash"] == binding()["hash"] == version["plan"]["hash"]
        assert usage["formula"] == definition()["id"] and usage["version"] == version["version"]
        link, = [link for link in version["connectors"] if link["name"] == row["name"]]
        assert {entry["id"]: entry["step"] for entry in usage["steps"]} == link["steps"]
        assert all(nodes[e["number"] - 1]["id"] == e["step"] for e in usage["steps"])
        assert set(usage["sources"]) == row["document"]["inputs"].keys()
        assert all(value is None or value.startswith(("inputs.", "steps.")) for value in usage["sources"].values())
    result = auto.preview(dict(rule_id=rule["id"], rev=rule["rev"], group=0, example="member"))
    assert result["decision"]["accepted"]
    assert result["decision"]["labels"] == version["presentation"]["outputs"]
    assert result["outputs"]["request"]["method"] == "GET"
    assert all(result["outputs"][key] is False for key in ("confirmed", "reacted", "resolved"))
    assert not state["calls"] and not store.list_tasks() and not repo.items("runs")


@pytest.mark.parametrize("prior", [True, False])
def test_activity_exposes_only_observed_records_of_this_copy(flow, prior):
    from fastapi.testclient import TestClient
    from server.main import app
    auto, rule, post, state, push = flow
    client = TestClient(app, base_url="http://127.0.0.1")
    path = "/api/atomloom/blocks/chatzone-add-reaction/1/activity"
    state.update(button="ready", prior=prior)
    assert client.get(path).json()["runs"] == []
    assert push() and auto.process_one()
    run, = repo.items("runs")
    count = len(state["calls"])
    response = client.get(path)
    assert response.status_code == 200
    data = response.json()
    assert data["name"] == "chatzone-add-reaction" and data["version"] == 1
    row, = data["runs"]
    assert row["id"] == run["id"] and row["task"] == run["task"]
    assert not {"input", "outputs", "evidence", "history", "answers"} & row.keys()
    assert row["execution_trace"] == [r for r in run["execution_trace"] if r["step"] == "react_approved"]
    assert bool(row["skipped"]) is prior and bool(row["connector_calls"]) is not prior
    assert row["execution_trace"] and post["id"] not in response.text and post["message"] not in response.text
    assert client.get(path.replace("/1/", "/2/")).status_code != 200
    unrelated = dict(run["connector_calls"][0], name=data["name"], version=data["version"])
    assert unrelated["step"] != "react_approved"
    for patch in [dict(mode="replay"), dict(hash="wrong"), dict(example=True),
                  dict(connector_calls=[unrelated], skipped={})]:
        current = repo.get("runs", run["id"])
        repo.save("runs", dict(run, rev=current["rev"], **patch))
        assert client.get(path).json()["runs"] == []
    assert len(state["calls"]) == count
