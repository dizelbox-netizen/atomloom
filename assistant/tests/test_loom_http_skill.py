"""FastAPI → pinned task → actual private Go host → loopback TLS → durable task result."""
from __future__ import annotations

import json
import os
from pathlib import Path
import subprocess
import tempfile
import time
from types import SimpleNamespace

import httpx
import pytest
from fastapi.testclient import TestClient

from server import config, leases, llm, loom, loom_client, loom_http_skill, loom_planner, loom_repo as repo
from server import orchestrator, results, runner, store
from server.loom_client import LoomError


@pytest.fixture
def live(tmp_path, monkeypatch):
    from server import main
    binary = os.getenv("ATOMLOOM_TEST_PEER")
    if not binary:
        pytest.skip("run bash scripts/test-http-skill.sh")
    for attr in ("TASKS", "META", "STATE", "LEASES", "SKILLS", "RUNTIME", "LOGS", "AUDIT", "RESULTS", "ARTIFACTS", "ATTENTION"):
        folder = tmp_path / attr.lower()
        folder.mkdir(exist_ok=True)
        monkeypatch.setattr(config, attr, folder)
    monkeypatch.setattr(config, "EVAL_REPLAY", False)
    monkeypatch.setattr(main, "_SKILL_RUN_AT", {})

    def forbidden(*args, **kwargs):
        pytest.fail("unexpected worker or model")

    for module, method in ((loom, "model_call"), (loom_planner, "model_call"), (llm, "chat"),
                           (llm, "chat_with_fallback"), (runner, "start"), (orchestrator, "_start_slot")):
        monkeypatch.setattr(module, method, forbidden)
    with tempfile.TemporaryDirectory(dir="/tmp", prefix="al-peer-") as root:
        folder = Path(root).resolve()
        process = subprocess.Popen([binary, "-test.run=^TestHTTPSkillFixture$", "-test.timeout=60s"],
                                   env={"PATH": "/usr/bin:/bin", "LOOM_TEST_PRIVATE_DIR": str(folder)},
                                   text=True, stdin=subprocess.PIPE, stdout=subprocess.PIPE)
        try:
            url = process.stdout.readline().strip()
            assert url.startswith("https://127.0.0.1:")
            monkeypatch.setattr(loom_client, "managed_socket", folder / "live.sock")
            api = TestClient(main.app, base_url="http://127.0.0.1")

            def post(path, **data):
                response = api.post("/api/" + path, json=data)
                assert response.status_code == 200, response.text
                assert "synthetic-token" not in response.text
                return response.json()

            def inspect(command="calls"):
                process.stdin.write(command + "\n")
                process.stdin.flush()
                return json.loads(process.stdout.readline())

            yield SimpleNamespace(api=api, post=post, inspect=inspect, url=url, grants=folder / "http-host")
        finally:
            process.stdin.close()
            process.wait(timeout=5)
            process.stdout.close()
            assert process.returncode == 0


def workspace(url, submit=None):
    def step(name, op, **data):
        return {"id": name, "use": op + "@1.0.0", "with": data}

    sample = {"url": url + ("/state" if submit else "/one")}
    steps = [step("before", "http.get", url={"ref": "inputs.url"})]
    reads = [dict(step="before", url=sample["url"], body="pending" if submit else "offline")]
    fixtures = dict(reads=reads)
    outputs, expected = {"data": {"ref": "steps.before"}}, {"data": "offline"}
    if submit:
        sample["submit"] = url + submit
        steps.extend([
            step("needed", "logic.equal_string", a={"ref": "steps.before"}, b={"value": "pending"}),
            step("commit", "http.post_json_if", url={"ref": "inputs.submit"}, body={"value": {"next": "done"}},
                 enabled={"ref": "steps.needed"}),
            dict(step("after", "http.get", url={"ref": "inputs.url"}), depends_on=["commit"]),
            step("check", "logic.equal_string", a={"ref": "steps.after"}, b={"value": "done"}),
        ])
        reads.append(dict(step="after", url=sample["url"], body="done"))
        fixtures["post"] = dict(step="commit", url=sample["submit"], body={"next": "done"})
        outputs, expected = {"verified": {"ref": "steps.check"}}, {"verified": True}
    doc = {"schema": 1, "name": "move-order" if submit else "any-label", "steps": steps,
           "inputs": {k: "string" for k in sample}, "outputs": outputs}
    return dict(document=doc, sample=sample, expected=expected, http=fixtures)


def publish(live, submit=None):
    data = workspace(live.url, submit)
    doc = data["document"]
    live.post("skills", name="outside", text="Обработать запрос", create_only=True,
              inputs=[dict(name="target", type="string", required=True)])
    definition = live.post("atomloom/draft", rev=0, **data)
    for action in ("test", "approve", "publish"):
        definition = live.post("atomloom/version", name=doc["name"], version=1, action=action, rev=definition["rev"])
    b = live.post("atomloom/bind", skill="outside", name=doc["name"], version=1, rev=0,
                  mapping={"url": "target"}, defaults={k: v for k, v in data["sample"].items() if k != "url"})
    pin = dict(name=b["name"], version=1, hash=b["hash"])
    assert live.post("atomloom/simulate", saved=pin, sample=data["sample"])["outputs"] == data["expected"]
    params = dict(skill="outside", rev=b["rev"], inputs=dict(target=data["sample"]["url"]))
    preview = live.post("atomloom/try-binding", **params)
    assert preview["mode"] == "replay" and preview["outputs"] == data["expected"]
    assert live.post("atomloom/select-execution", **params)["mode"] == "wait_owner"
    assert not live.inspect()["calls"] and not store.list_tasks()
    return b, data, params


def grant(live, b, data, *, expires=None):
    scope = loom_http_skill.grant_scope(b, data["sample"])
    key = loom_http_skill.grant_key(scope)
    body = dict(scope=scope, expires=expires or int(time.time()) + 600, credential="demo",
                gets=[dict(step=r["step"], url=r["url"]) for r in data["http"]["reads"]])
    if "post" in data["http"]:
        body.update(operation="stable-order-13", post=data["http"]["post"])
    token = live.grants / "demo.token"
    token.write_text("synthetic-token")
    token.chmod(0o600)
    path = live.grants / (key + ".json")
    path.write_text(json.dumps(body))
    path.chmod(0o600)
    return path


def test_two_inputs_one_connection_and_zero_model_calls(live):
    b, data, params = publish(live)
    assert live.api.post("/api/skills/outside/run", json={"inputs": params["inputs"]}).status_code == 400
    path = grant(live, b, data)
    assert live.post("atomloom/select-execution", **params)["mode"] == "formula"
    assert not live.inspect()["calls"] and not store.list_tasks()
    for target in ("/one", "/two"):
        url = live.url + target
        if target == "/two":
            assert live.api.post("/api/skills/outside/run", json={"inputs": {"target": url}}).status_code == 400
            data["sample"]["url"] = data["http"]["reads"][0]["url"] = url
            grant(live, b, data)
        task = live.post("skills/outside/run", inputs={"target": url})
        assert task["status"] == "done" and task["formula_output"] == {"data": target}, task.get("result")
        run = loom.committed_run(store.read_task(task["id"]))
        assert run["verified"] and run["models"] == 0 and not leases.info(task["id"])
        assert results.read_result(task["id"]) and "synthetic-token" not in json.dumps(run)
    info = live.inspect()
    assert info["calls"] == ["GET /one", "GET /two"] and len(set(info["ports"])) == 1
    path.unlink()
    assert live.api.post("/api/skills/outside/run", json=dict(inputs=params["inputs"], force=True)).status_code == 400
    assert live.inspect() == info


@pytest.mark.parametrize("kind", ["submit", "disconnect", "unchanged", "lost_host", "bad_output", "faulty_receipt"])
def test_durable_operation_prevents_second_post_after_restart(live, monkeypatch, kind):
    submit = "/" + kind if kind in ("submit", "disconnect", "unchanged") else "/submit"
    b, data, params = publish(live, submit)
    grant(live, b, data)
    original = loom_client._reply

    def fault(response, ident):
        if json.loads(response.request.content)["action"] != "http_execute":
            return original(response, ident)
        result = original(response, ident)
        if kind == "lost_host":
            raise httpx.ReadTimeout("lost host reply")
        if kind == "bad_output":
            result["outputs"]["verified"] = 1
        if kind == "faulty_receipt":
            result["delivery"] = "simulated"
        return result

    with monkeypatch.context() as scoped:
        scoped.setattr(loom_client, "_reply", fault)
        task = live.post("skills/outside/run", inputs=params["inputs"])
    run = repo.get("runs", task["loom_run"])
    assert live.inspect()["calls"] == ["GET /state", "POST " + submit, "GET /state"]
    assert run["models"] == 0 and not leases.info(task["id"])
    if kind in ("submit", "disconnect"):
        assert run["http_result"]["delivery"] == ("attempted" if kind == "submit" else "unknown")
        assert task["formula_output"] == {"verified": True} and task["status"] == "done"
    else:
        assert task["status"] == "blocked" and not run["verified"] and "formula_output" not in task
        assert not results.read_result(task["id"])
    with pytest.raises(LoomError, match="policy_denied"):
        loom.recover(run["id"], run["rev"])
    with pytest.raises(LoomError, match="policy_denied"):
        loom.control(run["id"], run["rev"], "resume")
    # Make the read stale on purpose. A new task and an empty in-memory
    # cache must not let the already reserved operation submit again.
    live.inspect("pending")
    live.inspect("restart")
    if kind == "bad_output":
        # The existing skill planner excludes a version with a known
        # output-type failure even before it asks the host for a grant.
        denied = live.api.post("/api/skills/outside/run", json=dict(inputs=params["inputs"], force=True))
        assert denied.status_code == 400 and "схемой" in denied.text
        assert live.inspect()["calls"] == ["GET /state", "POST " + submit, "GET /state"]
        return
    again = live.post("skills/outside/run", inputs=params["inputs"], force=True)
    assert again["status"] == "blocked" and again["id"] != task["id"]
    assert live.inspect()["calls"] == ["GET /state", "POST " + submit, "GET /state", "GET /state", "GET /state"]


def test_http_grant_never_transfers_to_other_entry_points(live, monkeypatch):
    b, data, params = publish(live, "/submit")
    grant(live, b, data)
    for extra in ({}, {"trigger": "schedule", "schedule_occurrence": "once"}, {"context_links": ["other"]}):
        with pytest.raises(ValueError):
            store.run_skill("outside", inputs=params["inputs"], **extra)
    for origin in ("manual", "event", "skill", "inbox"):
        with pytest.raises(LoomError, match="policy_denied"):
            loom.start(b["name"], 1, data["sample"], "cmd", origin=origin)
    assert live.api.post("/api/skills/outside/run", json={"inputs": params["inputs"]},
                         headers={"X-Assistant-Agent": "codex"}).status_code == 403
    with monkeypatch.context() as patch:
        patch.setattr(config, "EVAL_REPLAY", True)
        patch.setattr(config, "DEMO_FORMULA_SKILLS", {"outside"})
        assert live.api.post("/api/skills/outside/run", json={"inputs": params["inputs"]}).status_code == 400
    grant(live, b, data, expires=int(time.time()) - 1)
    assert live.api.post("/api/skills/outside/run", json={"inputs": params["inputs"]}).status_code == 400
    assert not live.inspect()["calls"] and not store.list_tasks()
