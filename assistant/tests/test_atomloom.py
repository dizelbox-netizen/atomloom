"""Integration with the real workspace binary. Only temporary stores and sockets."""
import json
import os
from pathlib import Path
import subprocess
import tempfile
import time

import pytest

from server import attention, config, leases, loom, loom_client, loom_planner, scheduler, store
from server import loom_repo as repo
from server.loom_client import LoomError


def fixture(name):
    return json.loads((config.ROOT / "server" / "loom_examples" / f"{name}.json").read_text())


@pytest.fixture
def local_host(tmp_path, monkeypatch):
    binary = os.getenv("ATOMLOOM_TEST_HOST")
    if not binary:
        pytest.skip("build the opt-in test host and set ATOMLOOM_TEST_HOST")
    for attr in ("TASKS", "META", "STATE", "LEASES", "SKILLS", "RUNTIME", "LOGS", "AUDIT", "RESULTS", "ARTIFACTS", "ATTENTION"):
        d = tmp_path / attr.lower()
        d.mkdir(exist_ok=True)
        monkeypatch.setattr(config, attr, d)
    with tempfile.TemporaryDirectory(dir="/tmp", prefix="loom-") as d:
        path = Path(d) / "test.sock"
        monkeypatch.setenv("ASSISTANT_ATOMLOOM_SOCKET", str(path))
        monkeypatch.setenv("ASSISTANT_ATOMLOOM", "1")
        server = subprocess.Popen([binary, "-socket", str(path)], env={"PATH": "/usr/bin:/bin"})
        try:
            for _ in range(600):
                if path.exists() and loom_client.readiness() == "ready":
                    break
                time.sleep(.01)
            assert loom_client.readiness() == "ready"
            yield loom_client.LocalEngine()
        finally:
            server.terminate()
            server.wait(timeout=5)


def test_disabled(monkeypatch):
    monkeypatch.delenv("ASSISTANT_ATOMLOOM", raising=False)
    assert loom_client.readiness() == "disabled"
    with pytest.raises(loom_client.LoomError, match="disabled"):
        loom_client.LocalEngine().call("atoms")


def test_managed_host_opt_in_and_shutdown(tmp_path, monkeypatch):
    import hashlib
    from server import loom_runtime, loom_api
    binary = os.getenv("ATOMLOOM_TEST_HOST")
    if not binary:
        pytest.skip("Set ATOMLOOM_TEST_HOST for local host integration")
    monkeypatch.setattr(config, "STATE", tmp_path)
    monkeypatch.setattr(config, "EVAL_REPLAY", False)
    monkeypatch.setattr(loom_client, "DEV", Path(binary).parent.parent)
    monkeypatch.delenv("ASSISTANT_ATOMLOOM", raising=False)
    monkeypatch.delenv("ASSISTANT_ATOMLOOM_SOCKET", raising=False)
    with loom_runtime.managed_host():
        assert not loom_client.enabled()
    (tmp_path / "atomloom").mkdir(mode=0o700)
    loom_runtime.opt_in()
    with loom_runtime.managed_host():
        assert loom_client.readiness() == "ready"
        assert loom_api.summary()["host_sha256"] == hashlib.sha256(Path(binary).read_bytes()).hexdigest()
        path = loom_client.socket_path()
        assert path.is_socket()
    assert not path.exists() and not loom_client.enabled()
    assert loom_runtime.managed_host_sha256 is None
    monkeypatch.setenv("ASSISTANT_ATOMLOOM", "0")
    with loom_runtime.managed_host():
        assert not loom_client.enabled()
    monkeypatch.delenv("ASSISTANT_ATOMLOOM")
    monkeypatch.setattr(config, "EVAL_REPLAY", True)
    with loom_runtime.managed_host():
        assert not loom_client.enabled()


def test_managed_host_recovers_without_restarting_the_assistant(tmp_path, monkeypatch):
    from contextlib import contextmanager
    from threading import Event
    from unittest.mock import Mock
    from server import loom_runtime
    monkeypatch.setattr(loom_runtime, "_managed", lambda: True)
    attempts = []
    ready = Event()
    stopped = Event()

    @contextmanager
    def process():
        attempts.append(1)
        if len(attempts) == 1:
            raise LoomError("host_unavailable")
        ready.set()
        try:
            yield Mock(poll=lambda: None)
        finally:
            stopped.set()

    monkeypatch.setattr(loom_runtime, "_local_process", process)
    with loom_runtime.managed_host(retry_s=0.01):
        assert ready.wait(2)
    assert stopped.is_set() and len(attempts) == 2


def test_real_host(local_host):
    doc = fixture("flow.loom")
    result = local_host.call("run", document=doc, input=fixture("input"), run="example")
    assert result["outputs"] == fixture("expected")
    task = store.create_task(text="Synthetic source")
    doc = {"schema": 1, "name": "source", "inputs": {}, "steps": [
        {"id": "tasks", "use": "assistant.statuses@1.0.0", "with": {}}],
        "outputs": {"items": {"ref": "steps.tasks"}}}
    assert local_host.call("run", document=doc, input={}, run="source")["outputs"] == {
        "items": [{"id": task["id"], "status": "open"}]}
    doc["steps"][0]["use"] = "arbitrary.write@1.0.0"
    with pytest.raises(loom_client.LoomError, match="invalid_version"):
        local_host.call("run", document=doc, input={}, run="denied")

def publish(name="new-open-items", rev=0):
    d = repo.draft(**loom_planner.template(name), rev=rev)
    for action in ("test", "approve", "publish"):
        d = repo.revise(name, len(d["versions"]), d["rev"], action)
    return d


def test_execution(local_host):
    d = publish()
    args = (d["id"], 1, fixture("input"), "event-1")
    r = loom.start(*args, origin="event")
    assert r["status"] == "succeeded" and r["outputs"] == fixture("expected")
    assert store.read_task(r["task"])["status"] == "done"
    from server import results
    assert results.read_result_full(r["task"])["meta"]["attempt_id"] == r["attempt"]
    assert loom.start(*args, origin="event") == r
    assert len(store.list_tasks()) == 1
    with pytest.raises(LoomError, match="conflict"):
        loom.start(d["id"], 1, {}, "event-1", origin="event")
    d = publish(rev=d["rev"])
    assert d["active"] == 2 and repo.get("runs", r["id"])["version"] == 1
    assert repo.revise(d["id"], 1, d["rev"], "rollback")["active"] == 1
    with pytest.raises(LoomError, match="stale"):
        repo.revise(d["id"], 1, d["rev"], "archive")


def test_event_redelivery_has_one_request_event(local_host, monkeypatch):
    from concurrent.futures import ThreadPoolExecutor
    from server import events

    d = publish()
    recorded = []
    monkeypatch.setattr(events, "outbox_append", recorded.append)
    with ThreadPoolExecutor(max_workers=4) as pool:
        runs = list(pool.map(lambda _: loom.submit_event(
            "same-event", d["id"], 1, fixture("input")), range(8)))
    requested = [e for e in recorded if e["type"] == "ATOMLOOM_REQUESTED"]
    assert len(requested) == 1
    assert {r["task"] for r in runs} == {requested[0]["task_id"]}
    assert requested[0]["correlation_id"] == runs[0]["chain"]


def test_attention_and_pause(local_host):
    d = publish("owner-review")
    r = loom.start(d["id"], 1, {"text": " check "}, "review")
    assert r["status"] == "waiting" and r["completed"] == 1
    assert not leases.info(r["task"])
    assert len(repo.get("runs", r["id"])["checkpoint"]["results"]) == 1
    paused = loom.control(r["id"], r["rev"], "pause")
    with pytest.raises(LoomError, match="stale"):
        loom.control(r["id"], r["rev"], "answer", "bad")
    waiting = loom.control(r["id"], paused["rev"], "resume")
    item, = attention._items_from_tasks([store.read_task(r["task"])])
    assert item["reason"] == "check"
    for repeated in (False, True):
        assert attention.act(item["attention_id"], "answer", note=" Yes ",
                             expected_revision=waiting["task_rev"])["repeated"] is repeated
    done = repo.get("runs", r["id"])
    assert done["outputs"] == {"answer": "Yes"} and done["completed"] == 3


def test_model_and_stop(local_host, monkeypatch):
    d = publish("hybrid-review")
    r = loom.start(d["id"], 1, {"text": "check"}, "m1")
    monkeypatch.delenv("ASSISTANT_ATOMLOOM_MODEL", raising=False)
    with pytest.raises(LoomError, match="model_unavailable"):
        loom.control(r["id"], r["rev"], "reason")
    monkeypatch.setenv("ASSISTANT_ATOMLOOM_MODEL", "1")
    monkeypatch.setattr(loom, "model_call", lambda _, text: " acceptable ")
    done = loom.control(r["id"], r["rev"], "reason")
    assert done["models"] == 1 and done["outputs"] == {"answer": "acceptable"}
    r = loom.start(d["id"], 1, {"text": "check"}, "m2")
    canceled = loom.control(r["id"], r["rev"], "stop")
    with pytest.raises(LoomError, match="already_finished"):
        loom.control(r["id"], canceled["rev"], "reason")
    assert store.read_task(r["task"])["status"] == "dropped"


def test_bound(local_host):
    d = publish()
    store.ensure_skill("sample", context="Compare snapshots")
    inst = store.run_skill("sample")
    assert not loom.run_bound(inst)
    repo.bind("sample", d["id"], 1, {}, fixture("input"), 0)
    assert loom.run_bound(inst)
    assert store.read_task(inst["id"])["status"] == "done"


def test_triage(local_host, monkeypatch):
    d = publish("triage")
    sample = loom_planner.template("triage")["sample"]
    sample["now"][1]["private"] = "never send"
    r = loom.start(d["id"], 1, sample, "priority")
    assert r["status"] == "waiting" and "never send" not in r["question"]["request"]
    monkeypatch.setenv("ASSISTANT_ATOMLOOM_MODEL", "1")
    monkeypatch.setattr(loom, "model_call", lambda _, msg: '{"C":"срочно","B":"планово"}')
    result = loom.control(r["id"], r["rev"], "reason")
    assert result["outputs"]["triage"]["C"] == "срочно" and result["models"] == 1
    r = loom.start(d["id"], 1, sample, "invalid")
    bad = loom.control(r["id"], r["rev"], "answer", '{"X":"invented"}')
    assert bad["status"] == "failed"


def test_schedule_and_shadow(local_host):
    from datetime import timedelta
    d = publish()
    store.ensure_skill("sample", context="Compare snapshots")
    sk = store.update_skill("sample", run_mode="schedule", schedule_text="*/5 * * * *")
    repo.bind("sample", d["id"], 1, {}, fixture("input"), 0)
    now = store.parse_dt(sk["schedule_next"]) + timedelta(seconds=1)
    assert "sample" in scheduler.tick(now)
    assert not scheduler.tick(now)
    assert repo.items("runs")[0]["outputs"] == fixture("expected")
    ids = []
    for i in range(2):
        t = store.create_task(text=f"Old path {i}", skill_inputs=fixture("input"))
        store.update_task(t["id"], skill=d["id"], status="done", result=json.dumps(fixture("expected")))
        ids.append(t["id"])
    suggestion = repo.shadow(ids, 0)
    assert suggestion["active"] is None and suggestion["versions"][0]["shadow"]["matches"] == 2
    assert loom.metrics()["correct_autonomous_share"] == 1


@pytest.mark.parametrize("boundary", ["saved", "rolled_back", "different_version", "edited", "finished"])
def test_schedule_restarts_without_losing_or_repeating_a_formula(local_host, monkeypatch, boundary):
    from datetime import timedelta

    class Interrupted(BaseException):
        pass

    d = publish()
    store.ensure_skill("sample", context="Compare snapshots")
    sk = store.update_skill("sample", run_mode="schedule", schedule_text="*/5 * * * *")
    repo.bind("sample", d["id"], 1, {}, fixture("input"), 0)
    now = store.parse_dt(sk["schedule_next"]) + timedelta(seconds=1)
    create = store.create_task

    def stop(*args, **kwargs):
        if boundary != "finished":
            create(*args, **kwargs)
        raise Interrupted()

    with monkeypatch.context() as patch:
        patch.setattr(store, "bump_skill_schedule" if boundary == "finished" else "create_task", stop)
        with pytest.raises(Interrupted):
            scheduler.tick(now)
    store.invalidate_catalog()
    store._invalidate_due_skills_cache()
    original, = store.list_tasks()
    assert original["skill"] == "sample" and original["formula_pin"]["version"] == 1
    assert original["schedule_occurrence"] == sk["schedule_next"]
    assert original["status"] == ("done" if boundary == "finished" else "open")
    if boundary in ("rolled_back", "different_version"):
        current = publish(rev=d["rev"])
        if boundary == "rolled_back":
            repo.revise(d["id"], 1, current["rev"], "rollback")
    elif boundary == "edited":
        store.update_task(original["id"], skill_inputs={"changed": True})
    assert scheduler.tick(now) == ["sample"] and not scheduler.tick(now)
    task, = store.list_tasks()
    assert task["id"] == original["id"] and not leases.info(task["id"])
    assert store.parse_dt(store.read_skill("sample")["schedule_next"]) > now
    if boundary in ("different_version", "edited"):
        assert task["status"] == "blocked" and not repo.items("runs")
    else:
        run, = repo.items("runs")
        assert task["status"] == "done" and task["attempts"] == 1
        assert run["version"] == 1 and run["task"] == task["id"]
        assert task["loom_run"] == run["id"] and run["verified"] is True
        assert run["outputs"] == fixture("expected")


def test_lost_lease_and_edit(local_host, monkeypatch):
    d = publish()
    execute = loom._execute

    def replace(run, version):
        assert leases.release(run["task"], "fastpath", run_id=run["attempt"])
        store.update_task(run["task"], status="open")
        leases.claim(run["task"], "fastpath", lease_s=60)
        return execute(run, version)

    monkeypatch.setattr(loom, "_execute", replace)
    result = loom.submit_event("duplicate", d["id"], 1, fixture("input"))
    assert result["status"] == "stale" and result["reason"] == "lease_lost"
    assert loom.submit_event("duplicate", d["id"], 1, fixture("input")) == result
    assert leases.info(result["task"])["run_id"] != result["attempt"]
    monkeypatch.setattr(loom, "_execute", execute)
    d = publish("owner-review")
    r = loom.start(d["id"], 1, {"text": "original"}, "edit")
    store.update_task(r["task"], text="revised")
    with pytest.raises(LoomError, match="stale"):
        loom.control(r["id"], r["rev"], "answer", "ok")


def test_web(local_host, monkeypatch):
    from server.main import app
    from fastapi.testclient import TestClient
    client = TestClient(app, base_url="http://127.0.0.1")
    base = "/api/atomloom"
    assert client.get(base, headers={"x-assistant-agent": "agent"}).status_code == 403
    assert client.get(base, headers={"origin": "null"}).status_code == 403
    assert client.get(base + "/run").status_code in (404, 405)
    assert client.post(base + "/run", content='{"a":1,"a":2}',
                       headers={"content-type": "application/json"}).status_code == 422
    assert client.get(base).json()["state"] == "ready"

    def post(endpoint, **fields):
        response = client.post(base + "/" + endpoint, json=fields)
        assert response.status_code == 200, response.text
        return response.json()

    case = client.get(base + "/templates/new-open-items").json()
    preview = post("explain", **case)
    assert len(preview["plan"]["nodes"]) == 4
    assert post("simulate", **case)["outputs"] == case["expected"]
    d = post("draft", rev=0, **case)
    for action in ("test", "approve", "publish"):
        d = post("version", action=action, name=d["id"], version=1, rev=d["rev"])
    r = post("run", name=d["id"], version=1, inputs=case["sample"], command="web-1")
    assert client.get(base + "/runs/" + r["id"]).json()["outputs"] == case["expected"]
    d = publish("owner-review")
    r = post("run", name=d["id"], version=1, inputs={"text": "choose"}, command="web-2")
    assert "checkpoint" not in r
    args = dict(id=r["id"], rev=r["rev"], action="answer", answer="ok")
    assert client.post(base + "/control", json=args,
                       headers={"x-assistant-agent": "agent"}).status_code == 403
    assert client.post(base + "/control", json=args).json()["outputs"] == {"answer": "ok"}
    assert client.post(base + "/control", json=args).status_code == 409
    monkeypatch.delenv("ASSISTANT_ATOMLOOM")
    assert client.get(base).json() == {"state": "disabled"}
    assert client.post(base + "/run", json={}).status_code == 503


def test_binding_editor_reads_and_checks_skill_parameters(local_host):
    from fastapi.testclient import TestClient
    from server.main import app
    client = TestClient(app, base_url="http://127.0.0.1")
    base = "/api/atomloom"
    store.ensure_skill("demo", context="Normalize")
    store.update_skill("demo", inputs=[dict(name="line", type="string", label="Строка", required=True),
                                       dict(name="limit", type="integer")])
    doc = dict(schema=1, name="trim", inputs={"text": "string"},
               steps=[dict(id="clean", use="text.trim@1.0.0", **{"with":{"text":{"ref":"inputs.text"}}})],
               outputs={"result":{"ref":"steps.clean"}})
    d = repo.draft(doc, {"text":" test "}, {"result":"test"}, 0)
    for action in ("test", "approve", "publish"):
        d = repo.revise("trim", 1, d["rev"], action)
    path = base + "/binding-options/demo"
    opts = client.get(path).json()
    assert not opts["blocks"] and opts["binding"] is None
    assert opts["parameters"][0] == dict(name="line", label="Строка", kind="string", optional=False,
                                         json_kinds=["object", "array", "records", "money", "null"])
    body = dict(skill="demo", name="trim", version=1, rev=0, mapping={"text":"line"}, defaults={})
    for field in ("missing", "limit"):
        assert client.post(base+"/bind", json=dict(body, mapping={"text":field})).status_code == 422
    assert client.post(base+"/bind", json=dict(body, mapping={}, defaults={"text":True})).status_code == 422
    assert not repo.items("skills")
    assert client.post(base+"/bind", json=body).status_code == 200
    assert client.get(path).json()["binding"]["mapping"] == {"text":"line"}
    assert loom.run_bound(store.run_skill("demo", inputs={"line":"  Hello  "}))
    run, = repo.items("runs")
    assert run["outputs"] == {"result":"Hello"}
    store.update_skill("demo", success_criteria=["manual check"])
    assert "success_criteria" in client.get(path).json()["blocks"]
    assert client.post(base+"/bind", json=dict(body,rev=1)).status_code == 422


def test_inbox_binding_rejects_unfilled_skill_fields_before_accepting_messages(local_host):
    from fastapi.testclient import TestClient
    from server import inbox_automation as auto
    from server.main import app
    client = TestClient(app, base_url="http://127.0.0.1")
    base = "/api/atomloom"
    name = "event-fields"
    store.ensure_skill(name, context="Read the event id")
    required = dict(name="limit", type="number", required=True)
    store.update_skill(name, inputs=[required])
    doc = dict(schema=1, name=name, inputs={"event": "object"}, steps=[
        {"id": "read", "use": "object.get_string@1.0.0",
         "with": {"object": {"ref": "inputs.event"}, "field": {"value": "id"}}}],
        outputs={"id": {"ref": "steps.read"}})
    d = repo.draft(doc, {"event": {"id": "test"}}, {"id": "test"}, rev=0)
    for action in ("test", "approve", "publish"):
        d = repo.revise(name, 1, d["rev"], action)
    body = dict(skill=name, name=name, version=1, rev=0, mapping={"event": "event"}, defaults={})
    path = base + "/binding-options/" + name
    assert client.get(path).json()["event_inputs_required"] == ["limit"]
    response = client.post(base + "/bind", json=body)
    assert response.status_code == 422
    assert response.json()["detail"] == {"code": "event_inputs_required", "field": "limit"}
    assert not repo.items("skills")
    store.update_skill(name, inputs=[dict(required, default=0), dict(name="filter", type="string")])
    assert client.get(path).json()["event_inputs_required"] == []
    assert client.post(base + "/bind", json=body).status_code == 200
    assert auto._pin(name)["formula"] == name
    # Changing the skill after binding must also prevent enabling its trigger.
    store.update_skill(name, inputs=[required])
    with pytest.raises(LoomError, match="event_inputs_required"):
        auto.save_rule(dict(mode="formula", skill=name, authorize="formula", enabled=True,
                            direct=True, channels=[], repositories=[], rev=0))
    assert not repo.items("incoming") and not store.list_tasks()


def test_skill_run_waits_for_the_current_host_and_checks_the_typed_response(local_host, monkeypatch):
    from fastapi.testclient import TestClient
    from server import main
    client = TestClient(main.app, base_url="http://127.0.0.1")
    monkeypatch.setattr(main, "_SKILL_RUN_AT", {})
    store.ensure_skill("letters", context="Count characters")
    store.update_skill("letters", inputs=[dict(name="line", type="string")])
    doc = {"schema":1, "name":"letters", "inputs":{"text":"string"}, "steps":[
        {"id":"clean", "use":"text.trim@1.0.0", "with":{"text":{"ref":"inputs.text"}}},
        {"id":"size", "use":"text.rune_count@1.0.0", "with":{"text":{"ref":"steps.clean"}}}],
        "outputs":{"length":{"ref":"steps.size"}}}
    d = repo.draft(doc, {"text":" test "}, {"length":4}, 0)
    for action in ("test","approve","publish"):
        d = repo.revise("letters", 1, d["rev"], action)
    repo.bind("letters","letters",1,{"text":"line"},{},0)
    url = "/api/skills/letters/run"
    assert client.post(url,json={"inputs":{}}).status_code == 400
    assert not store.list_tasks()
    response = client.post(url,json={"inputs":{"line":"  Привет, мир!  "}})
    assert response.status_code == 200
    t = response.json()
    assert t["status"] == "done" and t["formula_output"] == {"length":12}
    assert t["runner"] == "fastpath" and t["formula_pin"]["hash"] == d["versions"][0]["plan"]["hash"]
    r, = repo.items("runs")
    assert r["input"] == {"text":"  Привет, мир!  "} and r["outputs"] == t["formula_output"]
    assert not leases.info(t["id"])
    call = loom_client.LocalEngine.call
    def corrupt(engine, action, **kw):
        result = call(engine, action, **kw)
        if action == "run":
            result["outputs"]["length"] = "12"
        return result
    monkeypatch.setattr(loom_client.LocalEngine,"call",corrupt)
    bad = client.post(url,json={"inputs":{"line":"Hello"},"force":True}).json()
    assert bad["status"] == "blocked" and "formula_output" not in bad
    assert repo.get("runs", bad["loom_run"])["reason"] == "output_mismatch"
    assert not leases.info(bad["id"])
    repo.revise("letters",1,d["rev"],"pause")
    assert client.post(url,json={"inputs":{"line":"Hello"},"force":True}).status_code == 400
    assert not store.list_tasks(status="open")


def test_web_binding_revision_and_model_status(local_host, monkeypatch):
    from fastapi.testclient import TestClient
    from server.main import app

    client = TestClient(app, base_url="http://127.0.0.1")
    base = "/api/atomloom"
    monkeypatch.delenv("ASSISTANT_ATOMLOOM_MODEL", raising=False)
    d = publish("hybrid-review")
    store.ensure_skill("demo", context="Review")
    body = dict(skill="demo", name=d["id"], version=1, rev=0,
                mapping={}, defaults={"text": "First"}, hybrid=True)
    assert client.post(base + "/bind", json=body).status_code == 200
    binding, = client.get(base).json()["bindings"]
    assert binding == {"skill": "demo", "name": d["id"], "version": 1, "rev": 1, "hash": d["versions"][0]["plan"]["hash"]}
    body["defaults"] = {"text": "Second"}
    assert client.post(base + "/bind", json=body).status_code == 409
    body["rev"] = binding["rev"]
    assert client.post(base + "/bind", json=body).status_code == 200
    assert loom.run_bound(store.run_skill("demo"))
    r, = repo.items("runs")
    state = client.get(base + "/runs/" + r["id"]).json()
    assert state["question"]["request"] == "Second" and not state["model_available"]


def test_bot(local_host, monkeypatch):
    import asyncio
    from unittest.mock import AsyncMock
    from server.telegram import auth, router

    monkeypatch.setattr(auth, "_tg_section", lambda: dict(
        owner_user="10", chat_id="10", allowed_users=["10", "20"]))
    cl = AsyncMock()
    d = publish("owner-review")
    r = loom.start(d["id"], 1, {"text": "check"}, "bot")
    msg = {"chat": {"id": 10, "type": "private"}, "from": {"id": 10},
           "text": "/loom " + r["task"], "message_id": 17}
    asyncio.run(router.handle_message(msg, cl))
    row = cl.send_message.await_args.args[2]["inline_keyboard"][0]
    pause, stop = (button["callback_data"] for button in row[1:])
    assert len(pause) <= 64

    def click(user, button):
        asyncio.run(router.handle_callback({"id": "1", "message": msg, "from": {"id": user},
                                            "data": button}, cl))

    click(20, stop)
    assert repo.get("runs", r["id"])["status"] == "waiting"
    click(10, pause)
    rev = repo.get("runs", r["id"])["rev"]
    click(10, pause)
    assert repo.get("runs", r["id"])["rev"] == rev
    click(10, stop)
    assert "устарела" in cl.edit_message.await_args.args[2]
    assert repo.get("runs", r["id"])["status"] == "paused"


def test_history_integrity(local_host):
    d = publish()
    v = d["versions"][0]
    assert v["scope"] == []
    file = repo.path("definitions", d["id"])
    data = json.loads(file.read_text())
    data["versions"][0]["expected"] = {}
    file.write_text(json.dumps(data))
    with pytest.raises(LoomError, match="corrupt_state"):
        loom.start(d["id"], 1, fixture("input"), "bad")


def test_no_model_escalation(local_host, monkeypatch):
    from types import SimpleNamespace
    from server import llm, policy

    calls = []
    monkeypatch.setenv("ASSISTANT_ATOMLOOM_MODEL", "1")
    case = loom_planner.template()

    def respond(*args, **kwargs):
        calls.append(kwargs)
        return SimpleNamespace(text=json.dumps(case), calls=[])

    monkeypatch.setattr(llm, "chat", respond)
    assert loom_planner.propose("Compare two snapshots") == case
    assert calls[0]["tools"] == [] and not repo.items("definitions")
    case.update(loom_planner.template("hybrid-review"))
    with pytest.raises(LoomError, match="invalid_proposal"):
        loom_planner.propose("Compare two snapshots")
    monkeypatch.setattr(policy, "secret_findings", lambda _: ["synthetic"])
    with pytest.raises(LoomError, match="policy_denied"):
        loom_planner.propose("Private input")
    assert len(calls) == 2


def test_single_logical_command(local_host):
    from concurrent.futures import ThreadPoolExecutor

    d = publish()
    with ThreadPoolExecutor(max_workers=6) as pool:
        runs = list(pool.map(lambda _: loom.start(d["id"], 1, fixture("input"), "one"), range(12)))
    assert len({r["task"] for r in runs}) == len(store.list_tasks()) == 1
    assert repo.get("runs", runs[0]["id"])["status"] == "succeeded"


def test_interrupted(local_host, monkeypatch):
    d = publish()
    execute = loom._execute
    monkeypatch.setattr(loom, "_execute", lambda r, v: r)
    r = loom.start(d["id"], 1, fixture("input"), "lost")
    r["start"] -= 16
    repo.save("runs", r)
    paused = loom.recover(r["id"], r["rev"])
    assert paused["status"] == "paused"
    monkeypatch.setattr(loom, "_execute", execute)
    done = loom.control(r["id"], paused["rev"], "resume")
    assert done["outputs"] == fixture("expected")


def test_interrupted_formula_never_takes_a_new_lease_or_overwrites_a_new_revision(local_host, monkeypatch):
    d = publish()
    monkeypatch.setattr(loom, "_execute", lambda r, v: r)
    run = loom.start(d["id"], 1, fixture("input"), "superseded")
    tid = run["task"]
    assert not loom.reconcile_interruption(store.read_task(tid))
    assert leases.release(tid, "fastpath", run_id=run["attempt"])
    snapshot = store.update_task(tid, status="open")
    replacement = leases.claim(tid, "fastpath")
    assert not loom.reconcile_interruption(snapshot)
    assert leases.info(tid)["run_id"] == replacement["run_id"]
    assert leases.release(tid, "fastpath", run_id=replacement["run_id"])
    store.update_task(tid, status="done", result="Already verified")
    assert not loom.reconcile_interruption(snapshot)
    assert store.read_task(tid)["result"] == "Already verified"


def test_damaged_run_does_not_prevent_sweeping_other_formulas(local_host, monkeypatch):
    from server import queue_service
    d = publish()
    monkeypatch.setattr(loom, "_execute", lambda r, v: r)
    monkeypatch.setattr(leases, "_recent_activity", lambda _: False)
    runs = [loom.start(d["id"], 1, fixture("input"), command) for command in ("broken", "other")]
    for run in runs:
        owner = leases.info(run["task"])
        owner["lease_until"] = "2000-01-01T00:00:00"
        leases._write_owner(run["task"], owner)
    repo.path("runs", runs[0]["id"]).write_text("{")
    assert set(queue_service.sweep()) == {r["task"] for r in runs}
    assert all(store.read_task(r["task"])["status"] == "blocked" for r in runs)
    assert "Не удалось подтвердить запись" in store.read_task(runs[0]["task"])["result"]
    assert repo.get("runs", runs[1]["id"])["status"] == "stale"


def test_discovery_and_preflight(local_host, monkeypatch):
    from fastapi.testclient import TestClient
    from server.main import app

    client = TestClient(app, base_url="http://127.0.0.1")
    base = "/api/atomloom"
    for resource in ("catalog", "operators", "schema", "atoms/text.trim@1.0.0"):
        response = client.get(base + "/" + resource, headers={"x-assistant-agent": "agent"})
        assert response.status_code == 403
    catalog = client.get(base + "/catalog").json()
    assert catalog["allowed_effects"] == ["pure", "read"]
    assert catalog["control_effects"] == ["pure"]
    assert catalog["atoms"] == client.get(base + "/atoms").json()["atoms"]
    assert catalog["operators"] == client.get(base + "/operators").json()["operators"]
    assert {op["name"] for op in catalog["operators"]} >= {
        "assert", "call", "if", "switch", "foreach", "map", "parallel", "retry", "fallback"}
    assert client.get(base + "/schema").json()["properties"]["schema"]["const"] == catalog["schema_version"]
    atom = client.get(base + "/atoms/text.trim@1.0.0").json()
    assert atom in catalog["atoms"] and atom["inputs"] == {"text": "string"}
    assert client.get(base + "/atoms/text.trim@9.0.0").json()["detail"]["stage"] == "lookup"
    doc = fixture("flow.loom")
    validate = base + "/validate"
    result = client.post(validate, json={"document": doc}).json()
    assert result["valid"] and not result["inputs_checked"] and result["capabilities"] == []
    for field in ("inputs", "sample"):
        result = client.post(validate, json={"document": doc, field: fixture("input")}).json()
        assert result["inputs_checked"] and result["hash"] == result["plan"]["hash"]
    for bad in (None, [], "wrong", {}, {"before": "private literal", "now": []}):
        response = client.post(validate, json={"document": doc, "inputs": bad})
        assert response.status_code == 422 and "private literal" not in response.text
        detail = response.json()["detail"]
        assert detail["stage"] == "inputs" and detail["field"].startswith("inputs")
    assert client.post(validate, json={"document": doc, "inputs": {}, "sample": {}}).status_code == 422
    assert client.post(validate, json={"document": doc, "input": {}}).status_code == 422
    doc["steps"][0]["use"] = "missing@1.0.0"
    detail = client.post(validate, json={"document": doc}).json()["detail"]
    assert (detail["stage"], detail["field"], detail["code"]) == ("compile", "oldOpen.use", "invalid_version")
    doc["steps"][0]["control"] = {"op": "if", "cases": {"else": "other@1.0.0"}}
    gaps = client.post(base + "/gaps", json={"document": doc}).json()["gaps"]
    assert [g["operation"] for g in gaps] == ["missing@1.0.0", "other@1.0.0"]
    doc["steps"][0]["use"] = "missing"
    detail = client.post(validate, json={"document": doc}).json()["detail"]
    assert detail["stage"] == "parse" and detail["field"] == "steps[0].use"

    def forbid_read():
        pytest.fail("Validation attempted to load task data")

    monkeypatch.setattr(loom_client, "snapshot", forbid_read)
    doc = {"schema": 1, "name": "source", "inputs": {}, "steps": [
        {"id": "tasks", "use": "assistant.statuses@1.0.0", "with": {}}],
        "outputs": {"items": {"ref": "steps.tasks"}}}
    assert local_host.validate(doc, inputs={})["capabilities"] == ["assistant.statuses"]
    assert local_host.call("gaps", document=doc) == {"gaps": []}
    doc["steps"][0]["control"] = {"op": "call"}
    assert local_host.call("gaps", document=doc)["gaps"][0]["reason"] == "policy_denied"
    response = client.post(validate, json={"document": doc})
    assert response.status_code == 403 and response.json()["detail"]["stage"] == "policy"
    assert not repo.items("runs") and not store.list_tasks()
    monkeypatch.delenv("ASSISTANT_ATOMLOOM")
    assert client.get(base + "/catalog").status_code == 503


def test_planner_uses_catalog_and_checks_all_branches(local_host, monkeypatch):
    case = loom_planner.template()
    s = case["document"]["steps"][0]
    s["control"] = {"op": "if", "cases": {"else": s["use"]}}
    s["with"]["when"] = {"value": True}

    def answer(_, message):
        prompt = json.loads(message)
        assert {op["name"] for op in prompt["operators"]} == {"if", "call", "assert", "switch"}
        assert all(a["effect"] == "pure" for a in prompt["atoms"])
        assert "assistant.statuses" not in message
        return json.dumps(case)

    monkeypatch.setattr(loom_planner, "model_call", answer)
    assert loom_planner.propose("Compare") == case
    s["control"]["cases"]["else"] = "assistant.statuses@1.0.0"
    with pytest.raises(LoomError, match="invalid_proposal"):
        loom_planner.propose("Compare")
    s["control"] = {"op": "retry", "attempts": 2}
    with pytest.raises(LoomError, match="invalid_proposal"):
        loom_planner.propose("Compare")
    del s["control"], s["with"]["when"]
    case["sample"]["now"] = False
    with pytest.raises(LoomError, match="invalid_input"):
        loom_planner.propose("Compare")
    assert not repo.items("definitions") and not repo.items("runs")


@pytest.fixture
def inbox_flow(local_host, monkeypatch, request):
    from server import inbox_automation as auto, inbox_collector as collector
    from server import inbox_safari as safari
    from datetime import datetime, timezone
    from contextlib import contextmanager
    # Preserve the existing four-step production profile for migration and
    # compatibility tests. New installs start with the full atom graph.
    if getattr(request, "param", "legacy") == "legacy":
        repo.draft(**auto.approval_skill.template_v1(), rev=0)
    elif request.param == "fresh":
        repo.draft(**auto.approval_skill.template_v3(), rev=0)
    saved, = auto.install()["rules"]
    assert not saved["enabled"] and len(saved["groups"]) == 2
    assert not {"document", "version", "formula", "mode", "hash"}.intersection(saved)
    assert auto.install()["rules"] == [saved] and not auto.active_channels()
    body = dict(enabled=True, mode="approve", channels=["team-channel"], direct=True,
                repositories=["sample/project"], rev=saved["rev"], authorize="approve")
    rule = auto.save_rule(body)
    state = dict(calls=[], member=True, button="ready", reaction="reacted", channel="private")
    post = dict(id="p"*26, channel_id="c"*26, author_id="a"*26,
                create_at=datetime.now(timezone.utc).isoformat(),
                message="<https://gitlab.ozon.ru/sample/project/-/merge_requests/7>\nапрувните пожалуйста тесты")
    def read(tool, args):
        if tool == "find_users":
            return dict(users=[{"id": post["author_id"], "username": "author"}])
        if tool == "find_channels":
            if "channel_ids" in args:
                return dict(channels=[dict(id=post["channel_id"], type=state["channel"], name="team-channel")])
            return dict(channels=[dict(id="t"*26, type="private", name="oms-local")])
        if tool == "get_channel_members":
            if not args.get("next"):
                return dict(usernames=["other"], next_cursor="more")
            assert args["next"] == "more"
            return dict(usernames=["author"] if state["member"] else ["author2"])
        if tool == "get_thread":
            return dict(root_post=post)
        pytest.fail(tool)
    monkeypatch.setattr(collector, "_cz_identity", lambda: {"user_id":"o"*26, "username":"owner"})
    monkeypatch.setattr(collector, "_cz_read", read)
    @contextmanager
    def window(url):
        state["calls"].append(("open", url))
        def js(action, **args):
            state["calls"].append((action, args))
            return {"status":dict(inspect_post="ready", inspect_mr=state["button"], approve="approved",
                                  react=state["reaction"])[action], "sha":"a"*40}
        try:
            yield js
        finally:
            state["calls"].append(("close", url))
    monkeypatch.setattr(safari, "window", window)
    monkeypatch.setattr(safari, "config", type("Isolated", (), dict(EVAL_REPLAY=False)))
    def push():
        return collector._ingest_post(dict(post, channel_type=state["channel"]), "team-channel")
    return auto, rule, post, state, push


@pytest.mark.parametrize("button", ["ready", "approved"])
def test_approval_receipt_identifiers_are_not_report_metrics(inbox_flow, button, monkeypatch):
    from server import review
    monkeypatch.setattr(review.config, "REVIEW_ENABLED", True)
    auto, rule, post, state, push = inbox_flow
    state["button"] = button
    post["message"] = post["message"].replace("/7>", "/513>")
    assert push() and auto.process_one()
    job, = repo.items("processed")
    assert job["status"] == "succeeded", job.get("reason")
    task, = store.list_tasks()
    assert task["status"] == "done" and "MR !513" in task["result"]
    assert not review.requires_review(task)
    assert not review.requires_review(dict(task, result=task["result"].replace("a"*40, "1"*40)))
    for changes in (dict(result=task["result"] + "\n\nПроверено 42 файла"),
                    dict(result=task["result"].replace("!513", "!514")),
                    dict(result=task["result"] + "\n| Значение |"), dict(importance="high"),
                    dict(source="manual"), dict(category="audit"), dict(tags=["research"]),
                    dict(formula_pin=None), dict(inbox_event={"data": None}), dict(loom_run="")):
        assert review.requires_review(dict(task, **changes))


def test_approval_status_reports_real_delivery_without_replaying_it(inbox_flow, monkeypatch):
    from server import inbox
    auto, rule, post, state, push = inbox_flow
    inbox.set_source_status("chatzone", ok=False, error="ChatZone HTTP 401")
    health = auto.overview("routes")["approval"]
    assert health["source"] == "auth" and health["engine"] == "ready"
    assert health["rules"][rule["id"]]["binding"] == "ready"
    assert not health["rules"][rule["id"]]["last"] and not state["calls"]
    inbox.set_source_status("chatzone", ok=True)
    assert push()
    assert auto.overview("routes")["approval"]["rules"][rule["id"]]["pending"] == 1
    assert auto.process_one()
    count = len(state["calls"])
    monkeypatch.setattr(auto, "readiness", lambda: "host_unavailable")
    health = auto.overview("routes")["approval"]
    assert health["source"] == "ready" and health["engine"] == "host_unavailable"
    assert health["rules"][rule["id"]]["last"] and len(state["calls"]) == count
    assert not repo.items("incoming")


@pytest.mark.parametrize("scenario", ["member", "outsider", "other_project"])
@pytest.mark.parametrize("inbox_flow", ["legacy", "fresh"], indirect=True)
def test_approval_example_uses_pinned_plan_without_writes(inbox_flow, scenario, monkeypatch):
    from server import inbox_collector, inbox
    auto, rule, post, state, push = inbox_flow
    monkeypatch.setattr(inbox_collector, "_cz_read", lambda *args: pytest.fail("external read"))
    request = dict(example=scenario, group=0, rule_id=rule["id"], rev=rule["rev"])
    out = auto.preview(request)
    assert out["example"] and out["version"] == 1
    assert out["matched"] == (scenario == "member")
    assert out["outputs"]["actions"] == (auto.ACTIONS if scenario == "member" else [])
    assert not any(repo.items(k) for k in ("incoming", "processed", "effects", "runs"))
    assert not store.list_tasks() and not inbox.list_items()["items"] and not state["calls"]
    with pytest.raises(LoomError, match="invalid_input"):
        auto.preview(dict(request, actions=auto.ACTIONS))
    with pytest.raises(LoomError, match="stale"):
        auto.preview(dict(request, rev=0))


def test_approval_waits_only_before_first_attempt(inbox_flow, monkeypatch):
    from server import loom_runtime
    auto, rule, post, state, push = inbox_flow
    monkeypatch.setattr(loom_runtime, "_managed", lambda: True)
    monkeypatch.setattr(auto, "readiness", lambda: "host_unavailable")
    assert push()
    assert not auto.process_one()
    waiting, = repo.items("incoming")
    assert waiting["status"] == "queued" and not state["calls"]
    interrupted = {**waiting, "id": "interrupted", "status": "started", "rev": 0}
    repo.save("incoming", interrupted)
    assert auto.process_one() and not auto.process_one()
    assert repo.get("processed", "interrupted")["reason"] == "interrupted"
    assert not state["calls"]
    monkeypatch.setattr(auto, "readiness", lambda: "ready")
    assert auto.process_one() and not auto.process_one()
    assert repo.get("processed", waiting["id"])["status"] == "succeeded"
    assert sum(name == "approve" for name, _ in state["calls"]) == 1


def test_approval_expires_during_host_recovery(inbox_flow, monkeypatch):
    from datetime import timedelta
    from server import loom_runtime
    auto, rule, post, state, push = inbox_flow
    monkeypatch.setattr(loom_runtime, "_managed", lambda: True)
    monkeypatch.setattr(auto, "readiness", lambda: "disabled")
    assert push() and not auto.process_one()
    later = auto._now() + timedelta(hours=2)
    monkeypatch.setattr(auto, "_now", lambda: later)
    assert auto.process_one() and not repo.items("incoming")
    assert repo.items("processed")[0]["reason"] == "expired" and not state["calls"]


@pytest.mark.parametrize("direct,with_prose", [(True, False), (False, False), (False, True)])
def test_oms_formula_routes_only_fresh_posts(inbox_flow, direct, with_prose):
    from server import inbox
    auto, rule, post, state, push = inbox_flow
    if direct:
        state["channel"] = "direct"
    url = post["message"].split("\n")[0]
    post["message"] = "Список изменений:\n1. Тесты.\n" + url + "\nНужен аппрув оунеров" if with_prose else url
    assert push() and not push()
    assert len(repo.items("incoming")) == 1
    assert auto.process_one() and not auto.process_one()
    job, = repo.items("processed")
    assert job["status"] == "succeeded", job
    task, = store.list_tasks()
    assert task["status"] == "done" and task["skill"] == auto.SKILL
    assert task["formula_pin"]["hash"] == repo.get("skills", repo.key(rule["skill"]))["hash"]
    assert repo.get("runs", task["loom_run"])["models"] == 0
    assert not leases.eligible(task, "codex", {"web","bash","files"})
    with pytest.raises(leases.LeaseHeld):
        leases.claim(task["id"], "codex")
    assert post["message"] not in json.dumps(task["inbox_event"], ensure_ascii=False) or direct
    assert task["inbox_event"]["data"]["scope"] == ("personal" if direct else "work")
    entry = inbox.get(job["item_id"])
    assert entry["linked_task_ids"] == [task["id"]] and entry["processing_status"] == "archived"
    assert [name for name,_ in state["calls"]] == [
        "open","inspect_post","open","inspect_mr","approve","close","react","close"]
    assert state["calls"][-2][1]["post"] == post["id"]
    assert not push() and not repo.items("incoming")
    run = repo.get("runs", task["loom_run"])
    assert run["evidence"] == dict(sha="a"*40, approval="approved", reaction=True, resolved=True,
                                   post_id=post["id"], item_id=job["item_id"], scope=entry["scope"],
                                   iid="7", repository="sample/project")
    assert "MR !7" in task["title"] and "MR !7" in task["result"]
    assert run["receipt"] == task["result"] and "a"*40 in run["receipt"]
    assert loom.public(run, detail=True)["evidence"] == run["evidence"]


@pytest.mark.parametrize("failure", ["outsider","stale","no_button","reaction_failed","changed","old","wrong_repo","wrong_channel"])
def test_oms_never_closes_failed_or_unmatched_post(inbox_flow, failure):
    from server import inbox
    auto, rule, post, state, push = inbox_flow
    if failure == "outsider":
        state["member"] = False
    if failure == "no_button":
        state["button"] = "no_button"
    if failure == "reaction_failed":
        state["reaction"] = "reaction_failed"
    if failure == "wrong_repo":
        post["message"] = post["message"].replace("sample/project", "sample/project-fake")
    if failure == "old":
        post["create_at"] = "2020-01-01T12:00:00Z"
    if failure == "wrong_channel":
        state["channel"] = "group"
    assert push()
    if failure == "stale":
        auto.save_rule(dict(rule, enabled=False))
    if failure == "changed":
        post["message"] = post["message"].replace("/7>", "/8>")
    auto.process_one()
    entry, = inbox.list_items()["items"]
    assert entry["processing_status"] == "new"
    if failure in ("no_button", "reaction_failed"):
        task, = store.list_tasks()
        assert task["status"] == "blocked"
        run = repo.get("runs", task["loom_run"])
        assert run["reason"] == failure
        assert not run["verified"] and "resolved" not in run["evidence"]
        assert ("a"*40 in task["result"]) == (failure == "reaction_failed")
        assert "Подтверждения реакции нет" in task["result"]
        assert state["calls"][-1][0] == "close"
        assert sum(call[0]=="approve" for call in state["calls"]) == int(failure=="reaction_failed")
    else:
        assert not state["calls"] and not store.list_tasks()


def test_oms_preview_readonly_and_rule_authorization(inbox_flow):
    from fastapi.testclient import TestClient
    from server.main import app
    from server import inbox
    auto, rule, post, state, push = inbox_flow
    assert push()
    item, = inbox.list_items()["items"]
    base = "/api/atomloom/inbox"
    client = TestClient(app, base_url="http://127.0.0.1")
    assert client.get(base).json()["installed"]
    assert client.post(base + "-rule", json=dict(rule,enabled=False),
                       headers={"x-assistant-agent":"agent"}).status_code == 403
    assert client.post(base + "-rule", json=dict(rule,enabled=False),
                       headers={"origin":"https://other.invalid"}).status_code == 403
    assert client.post(base + "-rule", json=rule).status_code == 403
    for key in ("channels", "repositories", "direct", "none"):
        args = dict(channels=["team-channel"], direct=True, repositories=["sample/project"], item_id=item["item_id"])
        if key in ("channels", "repositories"):
            args[key] = []
        response = client.post(base+"-preview", json=args)
        assert response.status_code == 200, response.text
        assert bool(response.json()["actions"]) == (key not in ("channels", "repositories"))
    assert client.post(base+"-preview",json={"item_id":"../unknown"}).status_code == 422
    assert not state["calls"] and not store.list_tasks()
    assert client.post(base+"-rule",json=dict(rule,enabled=False)).status_code == 200
    assert client.post(base+"-rule",json=dict(rule,enabled=False)).status_code == 409


@pytest.mark.parametrize("direct", [True, False])
def test_oms_uses_unique_mr_url_not_message_text(direct):
    from server import approval_skill as skill
    url = "https://gitlab.ozon.ru/sample/app/-/merge_requests/9"
    expected = dict(repository="sample/app", iid="9", request=True, url=url)
    for text in (url, "<"+url+">", "[Описание]("+url+")", url+"/diffs",
                 "Список изменений:\n"+url+"\n\nНужен аппрув оунеров",
                 "Ревью: "+url+". Следом документация https://example.invalid/",
                 url+"\nПовтор ссылки: "+url):
        assert skill.review(text, direct) == expected
    for text in ("Ревью без ссылки", url+" "+url[:-1]+"8", url.replace("https:", "http:"),
                 url.replace("gitlab.ozon.ru", "gitlab.ozon.ru.example.invalid"),
                 "x"+url, "https://example.invalid/?next="+url,
                 url.replace("sample/app", "sample/..app")):
        assert not skill.review(text, direct)
    for suffix in ("?redirect=evil", "#discussion", "/evil", "/../1", "@elsewhere"):
        assert not skill.review(url+suffix, direct)


def test_oms_exact_request_and_member(monkeypatch):
    from server import inbox_automation as auto
    def malformed(tool, **kwargs):
        return {"find_users":{"users":[{"id":"a","username":"ann"}]},
                "find_channels":{"channels":[{"name":"oms-local","id":"x","type":"private"}]},
                "get_channel_members":{"usernames":"annabelle"}}[tool]
    monkeypatch.setattr(auto, "_read", malformed)
    with pytest.raises(LoomError, match="membership_incomplete"):
        auto.member("a")


def test_inbox_rule_non_formula_and_custom_formula(inbox_flow):
    from server import inbox
    from datetime import datetime, timezone
    auto, rule, post, state, push = inbox_flow
    auto.save_rule(dict(rule,enabled=False))
    for mode in ("task", "formula"):
        name = "example-"+mode
        store.ensure_skill(name, context="Test incoming event")
        if mode == "formula":
            doc = {"schema":1, "name":"event-id", "inputs":{"event":"object"}, "steps":[
                {"id":"read", "use":"object.get_string@1.0.0", "with":{
                    "object":{"ref":"inputs.event"}, "field":{"value":"id"}}}],
                "outputs":{"id":{"ref":"steps.read"}}}
            d = repo.draft(doc, {"event":{"id":"fake"}}, {"id":"fake"}, rev=0)
            for action in ("test","approve","publish"):
                d = repo.revise("event-id", 1, d["rev"], action)
            repo.bind(name,"event-id",1,{"event":"event"},{},0)
        saved = auto.save_rule(dict(mode=mode,skill=name,authorize=mode,enabled=True,
                                  direct=True,channels=[],repositories=[],rev=0))
        post.update(id=mode[0]*26, message="sensitive message", create_at=datetime.now(timezone.utc).isoformat())
        state["channel"]="direct"
        assert push() and auto.process_one()
        task, = [t for t in store.list_tasks() if t["skill"]==name]
        assert task["inbox_event"]["id"] == post["id"] and "sensitive message" not in str(task)
        assert task["status"] == ("done" if mode=="formula" else "open")
        assert not state["calls"]
        auto.save_rule(dict(saved,enabled=False))
    assert len(inbox.list_items()["items"]) == 2


def test_oms_rules_collect_their_channel_and_deduplicate(inbox_flow, monkeypatch):
    from server import inbox_collector as collector
    auto, rule, post, state, push = inbox_flow
    original = collector._cz_read
    def page(tool,args):
        if tool == "find_channels" and args.get("query")=="team-channel":
            return {"channels":[dict(id=post["channel_id"],name="team-channel",type="private")]}
        if tool=="get_channel_posts":
            assert args["channel"]==post["channel_id"]
            return {"channel_id":args["channel"],"posts":[post]}
        return original(tool,args)
    monkeypatch.setattr(collector,"_cz_read",page)
    cfg={"enabled":True,"chatzone":{"enabled":True,"channels":[],"mentions":False,"direct_messages":False},"lookback_h":24}
    assert collector.poll_chatzone(cfg)["ingested"] == 1
    assert auto.process_one() and not auto.process_one()
    assert repo.items("processed")[0]["status"] == "succeeded"


def _scan_two_pages(post, pages, patch):
    from server import inbox_collector as collector
    cid = post["channel_id"]

    def read(tool, args):
        if tool == "find_channels" and args.get("query") == "team-channel":
            return {"channels": [dict(id=cid, name="team-channel", type="private")]}
        assert tool == "get_channel_posts" and args["channel"] == cid
        cursor = args.get("next", "")
        pages.append(cursor)
        if not cursor:
            return dict(channel_id=cid, posts=[], next_cursor="second")
        assert cursor == "second"
        return dict(channel_id=cid, posts=[post])

    patch.setattr(collector, "_cz_read", read)
    patch.setattr(collector, "_cz_identity", lambda: dict(user_id="o"*26, username="owner"))
    return collector.poll_chatzone(dict(enabled=True, lookback_h=24, chatzone=dict(enabled=True)))


def _interrupt_collector(root, post, boundary):
    # Spawn with a fresh interpreter. The child must never touch the normal profile.
    from server import inbox_automation as auto
    assert config.STATE == root
    original = auto.capture
    pages = []

    def interrupt(item):
        assert pages == ["", "second"]
        if boundary == "queued":
            original(item)
        os._exit(73)

    with pytest.MonkeyPatch.context() as patch:
        patch.setattr(auto, "capture", interrupt)
        _scan_two_pages(post, pages, patch)


@pytest.mark.parametrize("boundary,rollback", [("received", True), ("queued", True), ("queued", False)])
def test_inbox_restarts_before_page_cursor_without_double_dispatch(inbox_flow, monkeypatch, boundary, rollback):
    import multiprocessing
    from server import inbox
    auto, rule, post, state, _ = inbox_flow
    monkeypatch.setenv("ASSISTANT_NO_DOTENV", "1")
    monkeypatch.setenv("ASSISTANT_STATE_DIR", str(config.STATE))
    worker = multiprocessing.get_context("spawn").Process(
        target=_interrupt_collector, args=(config.STATE, post, boundary))
    worker.start()
    try:
        worker.join(15)
        assert worker.exitcode == 73
    finally:
        if worker.is_alive():
            worker.terminate()
            worker.join(5)
    assert len(inbox.list_items()["items"]) == 1
    assert len(repo.items("incoming")) == int(boundary == "queued")
    assert not repo.items("processed") and not store.list_tasks()
    checkpoint, = (config.STATE / "inbox_items").glob("_cz_subscription_*.json")
    assert json.loads(checkpoint.read_text())["cursor"] == "second"

    # Publishing another version must not redirect an earlier event to it.
    definition = repo.get("definitions", auto.SKILL)
    current = publish(auto.SKILL, rev=definition["rev"])
    assert current["active"] == 2
    if rollback:
        repo.revise(auto.SKILL, 1, current["rev"], "rollback")
    pages = []
    with monkeypatch.context() as patch:
        stats = _scan_two_pages(post, pages, patch)
    assert pages == ["second"] and stats["duplicates"] == 1 and not stats["errors"]
    assert set(json.loads(checkpoint.read_text())) == {"completed"}
    job, = repo.items("incoming")
    assert job["rule_rev"] == rule["rev"]
    assert auto.process_one() and not auto.process_one()
    with monkeypatch.context() as patch:
        _scan_two_pages(post, pages, patch)
    assert pages == ["second", "", "second"]
    assert not auto.process_one() and not repo.items("incoming")
    receipt, = repo.items("processed")
    entry, = inbox.list_items(filter="all")["items"]
    assert receipt["id"] == job["id"] and entry["item_id"] == receipt["item_id"]
    assert entry["processing_status"] == ("archived" if rollback else "new")
    if not rollback:
        assert receipt["status"] == "blocked" and receipt["reason"] == "not_published"
        assert not state["calls"] and not store.list_tasks() and not repo.items("runs")
        return
    task, = store.list_tasks()
    run, = repo.items("runs")
    assert task["formula_pin"]["version"] == run["version"] == 1
    assert task["formula_pin"]["hash"] == definition["versions"][0]["plan"]["hash"]
    assert receipt["status"] == "succeeded" and receipt["task"] == task["id"]
    actions = [name for name, _ in state["calls"]]
    assert actions.count("approve") == actions.count("react") == 1


def test_managed_rule_cannot_run_as_manual_skill_or_untrusted_event(inbox_flow):
    auto, rule, post, state, push = inbox_flow
    with pytest.raises(ValueError,match="правилом входящих"):
        store.run_skill(auto.SKILL)
    case = auto.approval_skill.template_v1()
    for launch in (lambda: loom.submit_event("synthetic", auto.SKILL, 1, case["sample"]),
                   lambda: loom.start(auto.SKILL, 1, case["sample"], "manual")):
        with pytest.raises(LoomError, match="inbox_event_required"):
            launch()
    from fastapi.testclient import TestClient
    from server.main import app
    client = TestClient(app, base_url="http://127.0.0.1")
    for endpoint in ("run", "event"):
        resp = client.post("/api/atomloom/" + endpoint, json=dict(
            command="new-"+endpoint, name=auto.SKILL, version=1, inputs=case["sample"]))
        assert resp.status_code == 422 and resp.json()["detail"]["code"] == "inbox_event_required"
    assert not state["calls"] and not store.list_tasks() and not repo.items("runs")
    assert not auto.process_one()
    legacy = dict(name=auto.SKILL, verified=True, status="succeeded", matched_reference=True)
    public = loom.public(legacy, detail=True)
    assert public["plan_only"] and not public["verified"] and public["example"]
    assert loom.metrics([legacy])["previews"] == 1 and legacy["verified"]


def test_preview_uses_saved_conditions_and_pinned_formula(inbox_flow):
    from server import inbox
    auto, rule, post, state, push = inbox_flow
    assert push()
    item, = inbox.list_items()["items"]
    req = dict(rule_id=rule["id"], rev=rule["rev"], item_id=item["item_id"], repositories=[])
    result = auto.preview(req)
    assert result["matched"] and result["actions"] == auto.ACTIONS
    assert result["hash"] == auto._pin(auto.SKILL)["hash"]
    state["member"] = False
    assert not auto.preview(req)["matched"]
    with pytest.raises(LoomError, match="stale"):
        auto.preview(dict(req, rev=0))
    assert not state["calls"] and not store.list_tasks() and not repo.items("runs")


def test_approval_requires_all_confirmations(inbox_flow, monkeypatch):
    from server import inbox, inbox_safari
    auto, rule, post, state, push = inbox_flow
    monkeypatch.setattr(inbox_safari, "perform", lambda *args: None)
    assert push() and auto.process_one()
    task, = store.list_tasks()
    assert task["status"] == "blocked"
    assert repo.get("runs", task["loom_run"])["reason"] == "missing_confirmation"
    assert inbox.list_items()["items"][0]["processing_status"] == "new"


def test_oms_rule_concurrent_delivery_and_ambiguous_restart(inbox_flow):
    from concurrent.futures import ThreadPoolExecutor
    auto, rule, post, state, push = inbox_flow
    with ThreadPoolExecutor(max_workers=4) as pool:
        assert sum(pool.map(lambda _: push(), range(8))) == 1
    job, = repo.items("incoming")
    job["status"] = "started"
    repo.save("incoming", job)
    assert auto.process_one()
    assert not push()
    assert not state["calls"] and not repo.items("incoming")
    assert repo.items("processed")[0]["reason"] == "interrupted"


@pytest.mark.parametrize("stage", ["before_journal", "before_claim", "expired", "missing"])
def test_interrupted_inbox_task_is_closed_without_replaying_click(inbox_flow, monkeypatch, stage):
    from contextlib import contextmanager
    from server import inbox_safari as safari, queue_service

    class SimulatedCrash(BaseException):
        pass

    auto, rule, post, state, push = inbox_flow
    fake_window = safari.window

    @contextmanager
    def interrupt_after_click(url):
        with fake_window(url) as call:
            def js(action, **fields):
                reply = call(action, **fields)
                if action == "approve":
                    raise SimulatedCrash()
                return reply
            yield js

    def interrupt_before_claim(*args, **kwargs):
        raise SimulatedCrash()

    monkeypatch.setattr(safari, "window", interrupt_after_click)
    if stage == "before_journal":
        create = store.run_skill
        def interrupt_after_create(*args, **kwargs):
            create(*args, **kwargs)
            raise SimulatedCrash()
        monkeypatch.setattr(store, "run_skill", interrupt_after_create)
    elif stage == "before_claim":
        monkeypatch.setattr(loom, "start", interrupt_before_claim)
    assert push()
    with pytest.raises(SimulatedCrash):
        auto.process_one()
    job, = repo.items("incoming")
    tid = store.list_tasks()[0]["id"]
    assert ("task" in job) == (stage != "before_journal")
    assert auto.process_one()
    assert repo.items("processed")[0]["reason"] == "interrupted"
    assert repo.items("processed")[0]["task"] == tid
    if stage in ("expired", "missing"):
        assert store.read_task(tid)["status"] == "in_progress"
        owner = leases.info(tid)
        if stage == "expired":
            owner["lease_until"] = "2000-01-01T00:00:00"
            leases._write_owner(tid, owner)
            monkeypatch.setattr(leases, "_recent_activity", lambda _: False)
        else:
            assert leases.release(tid, "fastpath", run_id=owner["run_id"])
            store.update_task(tid, status="in_progress", assignee="fastpath", lease_until="2000-01-01T00:00:00")
        assert tid in queue_service.sweep()
        run, = repo.items("runs")
        assert run["status"] == "stale" and run["reason"] == "lease_lost" and not run["verified"]
        assert "safari.approve" in [entry["status"] for entry in run["history"]]
        assert len(repo.items("effects")) == 1
    task = store.read_task(tid)
    assert task["status"] == "blocked" and "Проверьте апрув" in task["result"]
    assert not task.get("next_claim_after") and not leases.info(tid)
    assert not push() and not auto.process_one() and tid not in queue_service.sweep()
    actions = [action for action, _ in state["calls"]]
    assert actions.count("approve") == (1 if stage in ("expired", "missing") else 0)
    assert "react" not in actions


def test_trigger_api_revision_preview_and_explicit_consent(inbox_flow):
    from fastapi.testclient import TestClient
    from server.main import app
    from server import inbox, inbox_rules
    auto, rule, _, state, push = inbox_flow
    client = TestClient(app, base_url="http://127.0.0.1")
    url = "/api/inbox/triggers"
    assert client.get(url).json()["rules"] == [rule]
    assert client.get(url).json()["schema"] == 2
    assert client.get(url, headers={"x-assistant-agent": "codex"}).status_code == 403
    pause = dict(operation="pause", id=rule["id"], rev=rule["rev"])
    assert client.post(url, json=pause, headers={"origin": "https://bad.invalid"}).status_code == 403
    assert client.post(url, json=pause, headers={"x-assistant-agent": "agent"}).status_code == 403
    paused = client.post(url, json=pause).json()
    assert not paused["enabled"] and paused["rev"] == rule["rev"] + 1
    assert client.post(url, json=pause).status_code == 409
    assert push()
    item, = inbox.list_items()["items"]
    result = client.post(url, json=dict(command="preview", rule=paused, item_id=item["item_id"], scope="work"))
    assert result.json()["matched"] and result.json()["checks"][1] == [True]*4
    assert not repo.items("incoming") and not state["calls"]
    assert client.post(url, json=dict(paused, formula="untrusted")).status_code == 422
    assert client.post(url, json=dict(paused, enabled=True, authorize="enable")).status_code == 403
    bad = dict(paused, enabled=True, authorize="external", groups=[paused["groups"][0][1:]])
    assert client.post(url, json=bad).status_code == 422
    updated = client.post(url, json=dict(paused, enabled=True, authorize="external")).json()
    assert updated["enabled"] and updated["rev"] == paused["rev"]+1
    assert not set(inbox_rules.load_rules()[0]) & {"document","formula","mode","hash","version"}
    assert client.post(url, json=dict(operation="delete", id=updated["id"], rev=updated["rev"])).status_code == 200
    assert not client.get(url).json()["rules"]


def test_trigger_migration_preserves_authorization_and_history(inbox_flow):
    from server import inbox_rules, inbox
    auto, rule, _, _, _ = inbox_flow
    old = auto._load(rule["id"])
    legacy = dict(id=old["id"], enabled=True, mode="approve", skill=auto.SKILL, team=auto.TEAM,
                  direct=True, channels=["team-channel"], repositories=["sample/project"],
                  since=old["since"], document={"old": True}, **auto._pin(auto.SKILL))
    repo.save("inbox_rules", legacy)
    inbox_rules._save([])
    auto.migrate_rules()
    auto.migrate_rules()
    row, = inbox_rules.load_rules()
    assert row["target"] == old["target"] and row["since"] == old["since"] and row["rev"] == legacy["rev"]
    assert row["groups"] == old["groups"] and not repo.items("inbox_rules") and "document" not in row
    item = inbox.ingest(dict(source="email", sender="test", external_id="local-test", text="hello"))["item"]
    local = auto.save_trigger(dict(name="Archive", source="email", rev=0, action="archive", enabled=True,
                              authorize="enable", groups=[[dict(field="sender", op="equals", value="test")]]))
    preview = inbox.preview_rule(local, "all")
    assert len(preview["targets"]) == 1
    with pytest.raises(ValueError):
        inbox.apply_history(dict(local, name="tampered"), "all", preview["targets"])
    with pytest.raises(ValueError):
        inbox.apply_history(auto._public(row), "all", preview["targets"])
    assert inbox.apply_history(local, "all", preview["targets"])["applied"] == 1
    assert inbox.get(item["item_id"])["processing_status"] == "archived"


def test_trigger_two_rules_cannot_repeat_external_action(inbox_flow):
    from datetime import datetime, timezone
    auto, rule, post, state, push = inbox_flow
    auto.save_trigger(dict(rule, id=None, name="second", rev=0, authorize="external"))
    post.update(create_at=datetime.now(timezone.utc).isoformat())
    state["reaction"] = "failed"
    assert push() and len(repo.items("incoming")) == 2
    assert auto.process_one() and auto.process_one() and not auto.process_one()
    assert [op for op, _ in state["calls"]].count("approve") == 1
    assert len(repo.items("effects")) == 1 and len(store.list_tasks()) == 1
    assert "already_attempted" in [job.get("reason") for job in repo.items("processed")]


@pytest.mark.parametrize("source", ["email", "jira", "calendar"])
def test_trigger_non_chat_sources_and_ordinary_skill(inbox_flow, source):
    from server import inbox_collector, inbox
    auto, _, _, state, _ = inbox_flow
    store.ensure_skill("process", context="Read item")
    cond = lambda f, op, val: dict(field=f, op=op, value=val)
    groups = [[cond("sender","equals","other")],
              [cond("title","starts","urgent"),cond("body","not_contains","ignore"),cond("sender","in","test, a")]]
    auto.save_trigger(dict(name="routing", rev=0, source=source, skill="process", action="skill",
                           enabled=True, authorize="enable", groups=groups))
    payload = dict(source=source, external_id="new", sender="test", text="sensitive test", title="URGENT 42")
    assert inbox_collector._deliver(payload)
    assert auto.process_one()
    task, = store.list_tasks()
    assert task["inbox_event"]["source"] == "urn:assistant:"+source and "sensitive test" not in str(task)
    assert not task.get("formula_pin") and not state["calls"]
    inbox.ingest(dict(payload, external_id="manual"))
    assert not auto.process_one()


def test_trigger_changes_invalidate_dispatch_and_saved_version_available_offline(inbox_flow, monkeypatch):
    from server import loom_api
    auto, rule, _, state, push = inbox_flow
    assert push()
    binding = repo.get("skills", repo.key(auto.SKILL))
    repo.save("skills", binding)
    assert auto.process_one() and not state["calls"]
    assert repo.items("processed")[0]["reason"] == "binding_changed"
    monkeypatch.setenv("ASSISTANT_ATOMLOOM", "0")
    saved = loom_api.saved_formula("skills",rule["skill"])
    assert saved["hash"] == binding["hash"] and saved["version"] == 1 and len(saved["document"]["steps"]) == 4


@pytest.mark.parametrize("condition", [
    dict(field="member_of", op="equals", value="~~bad"), dict(field="channel",op="in",value="test,"),
    dict(field="sender",op="regex",value="x"), dict(field="is_mention",op="contains",value="true"),
    dict(field="member_of",op="equals",value=""), dict(field="repository", op="equals", value="../path"),
])
def test_trigger_bad_condition(condition):
    from server import inbox_triggers
    with pytest.raises(ValueError):
        inbox_triggers.validate("chatzone", [[condition]])


def test_preexisting_approval_records_sha_without_click(inbox_flow):
    auto, _, _, state, push = inbox_flow
    state["button"] = "approved"
    assert push() and auto.process_one()
    task, = store.list_tasks()
    assert task["status"] == "done" and "Уже одобрен владельцем" in task["result"]
    run = repo.get("runs", task["loom_run"])
    assert run["evidence"]["approval"] == "existing" and run["evidence"]["sha"] == "a"*40
    assert not any(name == "approve" for name, _ in state["calls"])


def test_pause_after_click_keeps_proof_and_stops_reaction(inbox_flow, monkeypatch):
    from server import inbox, inbox_safari
    auto, rule, _, _, push = inbox_flow

    def interrupted(event, owner, raw, guard):
        guard("safari.approve", intent_sha="f"*40)
        auto.save_trigger(dict(id=rule["id"], rev=rule["rev"], operation="pause"))
        guard("safari.confirmed", sha="f"*40, approval="approved")
        pytest.fail("continued after the pause")

    monkeypatch.setattr(inbox_safari, "perform", interrupted)
    assert push() and auto.process_one()
    task, = store.list_tasks()
    run = repo.get("runs", task["loom_run"])
    assert run["reason"] == "rule_changed" and task["status"] == "blocked"
    assert run["evidence"]["sha"] == "f"*40 and "f"*40 in task["result"]
    assert "reaction" not in run["evidence"]
    assert inbox.list_items()["items"][0]["processing_status"] == "new"


def test_skill_settings_are_separate_from_routing_and_require_new_consent(inbox_flow):
    from server import inbox_rules
    from fastapi.testclient import TestClient
    from server.main import app
    auto, rule, post, state, push = inbox_flow
    client = TestClient(app, base_url="http://127.0.0.1")
    url = "/api/inbox/triggers"
    settings = "/api/atomloom/inbox-parameters"
    before = inbox_rules._path().read_bytes()
    routes = client.get(url+"?view=routes").json()
    assert routes["schema"] == 3 and next(s for s in routes["skills"] if s["name"] == auto.SKILL)["consent"]
    route, = routes["rules"]
    assert route["configured"] and route["group_refs"] == [0, 1]
    assert all([c["field"] for c in g][1:] == ["member_of"] for g in route["groups"])
    assert "sample/project" not in json.dumps(route)
    card, = client.get("/api/atomloom/inbox").json()["rules"]
    assert card["groups"] == route["groups"]
    assert [p["repositories"] for p in card["parameters"]] == [["sample/project"]]*2
    assert before == inbox_rules._path().read_bytes()
    assert push()
    args = dict(id=rule["id"], rev=rule["rev"], skill=auto.SKILL,
                parameters=[{"repositories":["other/project"]}, {"repositories":["sample/project"]}])
    assert client.post(settings, json=args, headers={"x-assistant-agent":"codex"}).status_code == 403
    assert client.post(settings, json=args, headers={"origin":"https://untrusted.invalid"}).status_code == 403
    assert client.post(settings, json=dict(args,enabled=True)).status_code == 422
    assert client.post(settings, json=dict(args,parameters=[{"repositories":["a/../b"]}]*2)).status_code == 422
    assert client.post(settings, json=dict(args,parameters=[])).status_code == 422
    assert client.post(url, json=dict(rule,command="route", authorize="external")).status_code == 422
    assert before == inbox_rules._path().read_bytes()
    changed = client.post(settings, json=args).json()
    assert not changed["enabled"] and changed["rev"] == rule["rev"]+1
    assert client.post(settings, json=args).status_code == 409
    assert auto.process_one() and repo.items("processed")[0]["reason"] == "rule_changed"
    assert not state["calls"] and not store.list_tasks()
    route, = client.get(url+"?view=routes").json()["rules"]
    payload = dict(route,command="route",enabled=True,authorize="external")
    assert client.post(url, json=dict(payload,authorize="enable")).status_code == 403
    assert client.post(url, json=dict(payload,group_refs=[0,2])).status_code == 409
    assert client.post(url, json=dict(payload,group_refs=[None,1])).status_code == 422
    # Deleting the first alternative must preserve the second one's precise permissions.
    kept = client.post(url, json=dict(payload,groups=[route["groups"][1]],group_refs=[1]))
    assert kept.status_code == 200 and kept.json()["enabled"]
    updated, = client.get("/api/atomloom/inbox").json()["rules"]
    assert updated["parameters"][0]["repositories"] == ["sample/project"]
    assert len(updated["groups"]) == 1
    assert not store.list_tasks() and not state["calls"]


def test_new_route_requires_skill_settings_and_cannot_inject_scope(inbox_flow):
    auto, _, _, state, _ = inbox_flow
    route, = auto.overview("routes")["rules"]
    draft = {k:route[k] for k in ("source","action","skill","groups","name")}
    new = auto.save_route(dict(draft, rev=0, enabled=False))
    assert not new["configured"] and not new["enabled"]
    with pytest.raises(ValueError):
        auto.save_route(dict(new, enabled=True, authorize="external",configured=True))
    with pytest.raises(LoomError):
        auto.save_route(dict(new, enabled=True, authorize="external",source="any"))
    assert not auto._load(new["id"])["enabled"] and not state["calls"]


def test_link_preview_identifies_self_without_delivering_or_clicking(inbox_flow, monkeypatch):
    from server import inbox, inbox_collector as collector
    from fastapi.testclient import TestClient
    from server.main import app
    auto, rule, post, state, _ = inbox_flow
    post.update(author_id="o"*26, message=post["message"].split("\n")[0])
    state["channel"] = "direct"
    monkeypatch.setattr(collector, "_cz_identity", lambda: dict(
        user_id=post["author_id"], username="owner", self_dm_channel_id=post["channel_id"]))
    monkeypatch.setattr(collector, "_deliver", lambda *_: pytest.fail("preview delivered"))
    client = TestClient(app, base_url="http://127.0.0.1")
    url = "/api/atomloom/inbox-preview"
    params = dict(rule_id=rule["id"], rev=rule["rev"], post_url="https://chatzone.o3t.ru/ozon/pl/"+post["id"])
    assert client.post(url, json=params, headers={"x-assistant-agent":"codex"}).status_code == 403
    result = client.post(url, json=params).json()
    assert result["matched"] and result["own"] and result["self_dm"]
    assert result["review"] == {"repository":"sample/project","iid":"7"}
    assert result["channel"] and result["repository"] and not result["sender"] and not result["actions"]
    assert "scenarios" not in result
    assert result["hash"] == auto._pin(auto.SKILL)["hash"]
    assert post["message"] not in str(result) and post["author_id"] not in str(result)
    assert not inbox.list_items()["items"] and not store.list_tasks() and not state["calls"]
    assert all(not repo.items(k) for k in ("incoming", "processed", "runs", "effects"))


def test_link_preview_checks_exact_reply_and_guards(inbox_flow, monkeypatch):
    from server import inbox_collector as collector
    auto, rule, post, state, _ = inbox_flow
    prefix = "https://chatzone.o3t.ru/ozon/pl/"
    req = dict(rule_id=rule["id"],rev=rule["rev"],post_url=prefix+post["id"])
    read = collector._cz_read
    calls = []
    def page(tool, args):
        calls.append(tool)
        if tool == "get_thread":
            assert args["thread_id"] == post["id"]
            if not args.get("next"):
                return dict(root_post=dict(post, id="r"*26, message="wrong"), posts=[{"id":"unrelated"}],
                            next_cursor="older")
            return dict(posts=[post])
        return read(tool,args)
    monkeypatch.setattr(collector, "_cz_read", page)
    for url in ["https://invalid.example/"+post["id"],prefix+"bad",prefix+post["id"]+"?q=1",prefix+"../"+post["id"]]:
        with pytest.raises(LoomError,match="invalid_post_url"):
            auto.preview(dict(req,post_url=url))
    for patch in (dict(item_id="inb-"+"0"*10),dict(author="a"),dict(policy={}),dict(rev=0)):
        with pytest.raises(LoomError):
            auto.preview(dict(req, **patch))
    assert not calls
    result = auto.preview(req)
    assert result["matched"] and not result["own"] and result["actions"] == auto.ACTIONS
    confirmations = ["safari.confirmed", "chatzone.approved", "chatzone.confirmed"]
    assert result["scenarios"] == {
        "available": {"steps": ["safari.approve", *confirmations]},
        "existing": {"steps": confirmations},
        "missing": {"steps": [], "reason": "no_button"},
    }
    assert all(not repo.items(k) for k in ("incoming", "processed", "runs", "effects"))
    assert calls.count("get_thread") == 2
    post["message"] = post["message"].replace("sample/project","other/project")
    assert not auto.preview(req)["matched"]
    post["files"] = [{}]
    with pytest.raises(LoomError,match="unsupported_post"):
        auto.preview(req)
    monkeypatch.setattr(collector, "_cz_read", lambda *_: {"root_post":dict(post, id="x"*26)})
    with pytest.raises(LoomError,match="post_unavailable"):
        auto.preview(req)
    assert not store.list_tasks() and not state["calls"]


def test_own_author_never_runs_real_actions(inbox_flow):
    auto, rule, post, state, push = inbox_flow
    post["author_id"] = "o"*26
    assert push() and auto.process_one()
    assert repo.items("processed")[0]["status"] == "ignored"
    assert not repo.items("effects") and not store.list_tasks() and not state["calls"]


def test_overview_only_shows_selected_skill_and_current_revision(inbox_flow):
    from fastapi.testclient import TestClient
    from server.main import app
    from server import inbox_collector, inbox_rules

    auto, approval, _, state, _ = inbox_flow
    client = TestClient(app, base_url="http://127.0.0.1")
    url = "/api/inbox/triggers?skill="
    store.ensure_skill("letters", context="Classify a letter")
    assert client.get(url + "letters").json()["rules"] == []
    rule = auto.save_trigger(dict(name="letters", skill="letters", source="email", action="skill",
                                  enabled=True, rev=0, authorize="enable",
                                  groups=[[dict(field="sender", op="equals", value="user")]]))
    snapshot = inbox_rules._path().read_bytes()
    a = client.get(url + auto.SKILL).json()
    assert not {"operations", "capabilities", "consent"} & a["skills"][0].keys()
    assert a["skills"][0]["external"] and a["skills"][0]["source"] == "chatzone"
    assert next(s for s in auto.overview("routes")["skills"] if s["name"] == auto.SKILL)["consent"]
    assert a["rules"] == [approval] and not a["recent"] and a["observations"][approval["id"]]["since"]
    assert client.get(url+"letters", headers={"x-assistant-agent": "codex"}).status_code == 403
    assert client.get(url+"letters&view=routes").status_code == 422
    assert client.get(url+"unknown").status_code == 404
    assert client.get(url+"../invalid").status_code == 422
    assert inbox_rules._path().read_bytes() == snapshot and not state["calls"] and not store.list_tasks()
    assert inbox_collector._deliver(dict(source="email", external_id="1", sender="user", text="private body"))
    pending = client.get(url+"letters").json()
    assert pending["rules"] == [rule] and pending["observations"][rule["id"]]["pending"] == 1
    assert not pending["recent"] and not pending["skills"][0]["external"]
    assert auto.process_one()
    after = client.get(url+"letters").json()
    task, = store.list_tasks()
    assert after["recent"][0]["task"] == task["id"] and after["observations"][rule["id"]]["last"]
    assert after["recent"][0]["rule_rev"] == rule["rev"]
    assert "private body" not in str(after) and approval["id"] not in str(after)
    assert not client.get(url+auto.SKILL).json()["recent"]
    auto.save_trigger(dict(rule, authorize="enable", name="renamed"))
    latest = client.get(url+"letters").json()
    assert latest["recent"] == after["recent"] and "last" not in latest["observations"][rule["id"]]
    assert not state["calls"]
