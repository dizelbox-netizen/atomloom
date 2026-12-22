"""The private v2 bridge is opt-in, pinned and never retries a run on v1."""
import json

import httpx
import pytest

from server import loom, loom_api, loom_client, loom_repo as repo, store
from server.loom_client import LoomError
from tests.test_atomloom import fixture, inbox_flow as inbox_flow, local_host as local_host, publish


def test_disabled_never_probes_the_socket(monkeypatch):
    monkeypatch.setenv("ASSISTANT_ATOMLOOM", "0")
    monkeypatch.setattr(loom_client, "managed_socket", None)
    monkeypatch.setattr(loom_client, "socket_path", lambda: pytest.fail("socket opened"))
    assert loom_api.summary() == {"state": "disabled"}
    with pytest.raises(LoomError, match="disabled"):
        loom_client.LocalEngine().call("run", document={})


@pytest.mark.parametrize("status,patch", [
    (200, {"request_id": "other"}),
    (200, {"protocol": True}),
    (200, {"protocol": 1}),
    (200, {"state": "failed"}),
    (200, {"error": {"code": "conflict"}}),
    (200, {"result": []}),
    (422, {"request_id": "other"}),
    (422, {"error": {"code": []}}),
    (422, {"result": {}}),
    (500, {}),
])
def test_invalid_reply_rejected_before_reading_a_result_or_an_error(status, patch):
    body = {"protocol": 2, "request_id": "expected"}
    if status == 200:
        body.update(state="completed", result={"name": "fixture"})
    else:
        body.update(state="failed", error={"code": "policy_denied"})
    body.update(patch)
    with pytest.raises(LoomError, match="invalid_response"):
        loom_client._reply(httpx.Response(status, json=body), "expected")


def test_ambiguous_and_oversized_responses_are_rejected(monkeypatch):
    duplicate = b'{"request_id":"wrong","request_id":"id","protocol":2,"state":"completed","result":{}}'
    with pytest.raises(LoomError, match="invalid_response"):
        loom_client._reply(httpx.Response(200, content=duplicate), "id")
    monkeypatch.setattr(loom_client, "MAX_BYTES", 8)
    with pytest.raises(LoomError, match="limit"):
        loom_client._reply(httpx.Response(200, content=duplicate), "id")


def test_original_client_and_new_client_use_one_isolated_host(local_host):
    args = dict(document=fixture("flow.loom"), input=fixture("input"), run="fixture")
    with httpx.Client(transport=httpx.HTTPTransport(uds=str(loom_client.socket_path())),
                      trust_env=False) as client:
        v1 = client.post("http://localhost/v1", json=dict(protocol=1, action="run", **args))
    assert v1.status_code == 200 and v1.json()["outputs"] == fixture("expected")
    assert "request_id" not in v1.json()
    # Compatibility for direct Python calls without a previously saved plan.
    assert local_host.call("run", **args) == v1.json()
    pin = v1.json()["hash"]
    assert local_host.call("simulate", expect_plan=pin, **args)["outputs"] == fixture("expected")
    with pytest.raises(LoomError, match="version_drift") as err:
        local_host.call("run", expect_plan="0" * 64, **args)
    assert (err.value.node, err.value.stage) == ("expect_plan", "compile")
    with pytest.raises(LoomError, match="invalid_input"):
        local_host.call("run", expect_plan=None, **args)
    with pytest.raises(LoomError, match="invalid_input"):
        local_host.call("run", document=args["document"], input={"x": 1.25},
                        expect_plan=pin, run="decimal")


def test_drift_precedes_source_read_and_task_creation(local_host, monkeypatch):
    monkeypatch.setattr(loom_client, "snapshot", lambda: pytest.fail("read a private source"))
    doc = {"schema": 1, "name": "source", "inputs": {}, "steps": [
        {"id": "tasks", "use": "assistant.statuses@1.0.0", "with": {}}],
        "outputs": {"items": {"ref": "steps.tasks"}}}
    with pytest.raises(LoomError, match="version_drift"):
        local_host.call("run", document=doc, input={}, run="source", expect_plan="0" * 64)
    definition = publish()
    definition["versions"][0]["plan"]["hash"] = "0" * 64
    repo.save("definitions", definition)
    with pytest.raises(LoomError, match="version_drift"):
        loom.start(definition["id"], 1, fixture("input"), "wrong-pin")
    assert not store.list_tasks() and not repo.items("runs")


def test_legacy_host_reports_upgrade_before_manual_or_skill_task(local_host, monkeypatch):
    from fastapi.testclient import TestClient
    from server.main import app

    client = TestClient(app, base_url="http://127.0.0.1")
    definition = publish()
    store.ensure_skill("demo", context="Synthetic skill")
    repo.bind("demo", definition["id"], 1, {}, fixture("input"), 0)
    calls = []

    def legacy(request):
        calls.append((request.url.path, json.loads(request.content)["action"]))
        return httpx.Response(405)

    monkeypatch.setattr(httpx, "HTTPTransport", lambda **kw: httpx.MockTransport(legacy))
    response = client.get("/api/atomloom")
    assert response.status_code == 200 and response.json()["state"] == "host_upgrade_required"
    with pytest.raises(LoomError, match="host_upgrade_required"):
        loom.start(definition["id"], 1, fixture("input"), "legacy")
    with pytest.raises(ValueError, match="Обновите локальный сервис"):
        store.run_skill("demo")
    assert calls == [("/v2", "catalog"), ("/v2", "validate"), ("/v2", "validate")]
    assert not store.list_tasks() and not repo.items("runs")


@pytest.mark.parametrize("failure", ["lost", "misrouted", "changed_hash"])
def test_run_is_not_replayed_on_transport_failure(local_host, monkeypatch, failure):
    definition = publish()
    pin = definition["versions"][0]["plan"]["hash"]
    calls = []

    def handle(request):
        q = json.loads(request.content)
        assert request.url.path == "/v2" and q["protocol"] == 2 and q["expect_plan"] == pin
        calls.append(q)
        result = {"hash": pin, "valid": True, "inputs_checked": False}
        response = dict(protocol=2, request_id=q["request_id"], state="completed", result=result)
        if q["action"] == "run":
            if failure == "lost":
                raise httpx.ReadTimeout("no response")
            result.update(mode="run", status="succeeded", completed=1, total=1, outputs={})
            if failure == "misrouted":
                response["request_id"] = calls[0]["request_id"]
            else:
                result["hash"] = "0" * 64
        return httpx.Response(200, json=response)

    monkeypatch.setattr(httpx, "HTTPTransport", lambda **kw: httpx.MockTransport(handle))
    args = (definition["id"], 1, fixture("input"), "same-command")
    run = loom.start(*args)
    assert run["status"] == "failed"
    assert run["reason"] == {"lost": "host_unavailable", "misrouted": "invalid_response",
                             "changed_hash": "version_drift"}[failure]
    assert loom.start(*args) == run
    assert [q["action"] for q in calls] == ["validate", "run"]
    assert len({q["request_id"] for q in calls}) == 2
    assert len(store.list_tasks()) == 1 and "outputs" not in run


def test_managed_legacy_host_stays_visible_until_shutdown(monkeypatch, tmp_path):
    import sys
    from server import config, loom_runtime

    # A real disposable Unix socket with the original v1-only routing
    # behavior. No production state, installed binary or supervisor involved.
    dev = tmp_path / "host"
    dev.mkdir(mode=0o700)
    binary = dev / "bin" / "atomloom-host"
    binary.parent.mkdir(mode=0o700)
    binary.write_text("#!" + sys.executable + "\n" + """
import os, socketserver, sys
from http.server import BaseHTTPRequestHandler
class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        self.rfile.read(int(self.headers["Content-Length"]))
        self.send_response(405 if self.path == "/v2" else 500)
        self.end_headers()
    def log_message(self, *args):
        pass
with socketserver.UnixStreamServer(sys.argv[-1], Handler) as server:
    os.chmod(sys.argv[-1], 0o600)
    server.serve_forever()
""")
    binary.chmod(0o700)
    monkeypatch.setattr(config, "STATE", tmp_path)
    monkeypatch.setattr(config, "EVAL_REPLAY", False)
    monkeypatch.setattr(loom_client, "DEV", dev)
    monkeypatch.delenv("ASSISTANT_ATOMLOOM", raising=False)
    monkeypatch.delenv("ASSISTANT_ATOMLOOM_SOCKET", raising=False)
    (tmp_path / "atomloom").mkdir(mode=0o700)
    loom_runtime.opt_in()
    with loom_runtime.managed_host(retry_s=.01):
        path = loom_client.managed_socket
        assert path is not None and path.is_socket()
        assert loom_api.summary()["state"] == "host_upgrade_required"
        assert loom_client.managed_socket == path
    assert not path.exists() and loom_client.readiness() == "disabled"


def test_binding_run_and_checkpoint_keep_original_pin_across_new_requests(local_host, monkeypatch):
    from fastapi.testclient import TestClient
    from server import main

    client = TestClient(main.app, base_url="http://127.0.0.1")
    monkeypatch.setattr(main, "_SKILL_RUN_AT", {})
    store.ensure_skill("bridge-proof", context="Local protocol fixture")
    store.update_skill("bridge-proof", inputs=[dict(name="line", type="string", required=True)])
    definition = publish("owner-review")
    pin = definition["versions"][0]["plan"]["hash"]
    saved = client.post("/api/atomloom/bind", json={
        "skill": "bridge-proof", "name": definition["id"], "version": 1,
        "mapping": {"text": "line"}, "defaults": {}, "rev": 0,
    })
    assert saved.status_code == 200 and saved.json()["hash"] == pin
    wire = []
    reply = loom_client._reply

    def observe(response, request_id):
        assert response.request.url.path == "/v2"
        wire.append(json.loads(response.request.content))
        return reply(response, request_id)

    monkeypatch.setattr(loom_client, "_reply", observe)
    created = client.post("/api/skills/bridge-proof/run", json={"inputs": {"line": "  Check  "}})
    assert created.status_code == 200
    task = created.json()
    assert task["status"] == "waits_owner" and task["formula_pin"]["hash"] == pin
    run = repo.get("runs", task["loom_run"])
    assert run["status"] == "waiting" and run["question"]["request"] == "Check"
    answer = client.post("/api/atomloom/control", json={
        "action": "answer", "answer": "  Confirmed  ", "id": run["id"], "rev": run["rev"]})
    assert answer.status_code == 200 and answer.json()["outputs"] == {"answer": "Confirmed"}
    assert store.read_task(task["id"])["status"] == "done"
    calls = [q for q in wire if q["action"] == "run"]
    assert len(calls) == 2 and calls[0]["checkpoint"] is None
    assert calls[1]["checkpoint"] == run["checkpoint"] and calls[1]["answers"] == {"review": "Confirmed"}
    assert {q["run"] for q in calls} == {run["id"]}
    assert {q["expect_plan"] for q in calls} == {pin}
    assert len({q["request_id"] for q in wire}) == len(wire)
    assert len(repo.items("runs")) == len(store.list_tasks()) == 1


def test_saved_revision_checks_its_pin_before_simulating_inputs(local_host):
    from server import loom_planner

    definition = repo.draft(**loom_planner.template(), rev=0)
    version = definition["versions"][0]
    version["document"]["name"] = "changed"
    # A stale plan must fail before even trying to use these wrong inputs.
    version["sample"] = {}
    repo.save("definitions", definition)
    with pytest.raises(LoomError, match="version_drift"):
        repo.revise(definition["id"], 1, definition["rev"], "test")
    assert repo.get("definitions", definition["id"])["versions"][0]["status"] == "draft"


def test_all_saved_inbox_simulations_reject_drift_before_dispatch(inbox_flow, monkeypatch):
    from server import inbox

    auto, rule, _, state, push = inbox_flow
    expected = auto._pin(auto.SKILL)["hash"]
    original = loom_client.LocalEngine.call
    seen = []

    def changed(engine, action, **fields):
        if action == "simulate":
            seen.append(fields.get("expect_plan"))
            fields["document"] = dict(fields["document"], name="changed")
            fields["input"] = {}
        return original(engine, action, **fields)

    monkeypatch.setattr(loom_client.LocalEngine, "call", changed)
    settings = dict(rule_id=rule["id"], rev=rule["rev"])
    with pytest.raises(LoomError, match="version_drift"):
        auto.preview(dict(settings, example="member", group=0))
    assert push()
    item, = inbox.list_items()["items"]
    with pytest.raises(LoomError, match="version_drift"):
        auto.preview(dict(settings, item_id=item["item_id"]))
    assert auto.process_one()
    job, = repo.items("processed")
    assert job["status"] == "blocked" and job["reason"] == "version_drift"
    assert seen == [expected] * 3
    assert not state["calls"] and not store.list_tasks()
    assert not repo.items("effects") and not repo.items("runs")
