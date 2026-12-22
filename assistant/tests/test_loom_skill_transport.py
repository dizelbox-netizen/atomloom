"""The public skill API must wait for the pinned Go run and never fall back to AI."""
import json

import httpx
import pytest
from fastapi.testclient import TestClient

from server import leases, llm, loom, loom_client, loom_planner, loom_repo as repo
from server import orchestrator, queue_service, results, runner, store
from tests.test_atomloom import local_host as local_host


@pytest.mark.parametrize("fault", [None, "wrong_type", "lost_response", "publish_once", "publish_unavailable"])
def test_mapped_skill_is_a_single_typed_go_request_and_queue_commit(local_host, monkeypatch, fault):
    from server import main

    # Enabling the model option must not turn a pure formula into an LLM task.
    monkeypatch.setenv("ASSISTANT_ATOMLOOM_MODEL", "1")
    monkeypatch.setattr(main, "_SKILL_RUN_AT", {})

    def forbidden(*args, **kwargs):
        pytest.fail("pure skill attempted a model call or an ordinary worker launch")

    for module, method in ((loom, "model_call"), (loom_planner, "model_call"),
                           (llm, "chat"), (llm, "chat_with_fallback"),
                           (runner, "start"), (orchestrator, "_start_slot")):
        monkeypatch.setattr(module, method, forbidden)

    client = TestClient(main.app, base_url="http://127.0.0.1")

    def post(path, **fields):
        response = client.post("/api/" + path, json=fields)
        assert response.status_code == 200, response.text
        return response.json()

    skill = "dispatch-ready"
    post("skills", name=skill, text="Показать готовые отправления", create_only=True,
         inputs=[dict(name="shipments", type="string", required=True)])
    # One user parameter is decoded as records. A separately bound constant
    # supplies the state. The caller cannot override it via other skill fields.
    document = {
        "schema": 1, "name": "select-ready", "inputs": {"rows": "records", "state": "string"},
        "steps": [
            {"id": "selected", "use": "records.where_equal@1.0.0", "with": {
                "rows": {"ref": "inputs.rows"}, "field": {"value": "status"}, "equals": {"ref": "inputs.state"}}},
            {"id": "size", "use": "records.count@1.0.0", "with": {"rows": {"ref": "steps.selected"}}},
            {"id": "urgent", "use": "records.contains_fields@1.0.0", "with": {
                "rows": {"ref": "steps.selected"}, "fields": {"value": {"priority": "high"}}}},
        ],
        "outputs": {"ready": {"ref": "steps.selected"}, "count": {"ref": "steps.size"},
                    "expedite": {"ref": "steps.urgent"}},
    }
    reference = [dict(id="sample", status="ready", priority="normal")]
    definition = post("atomloom/draft", document=document, rev=0,
                      sample=dict(rows=reference, state="ready"),
                      expected=dict(ready=reference, count=1, expedite=False))
    for action in ("test", "approve", "publish"):
        definition = post("atomloom/version", name=document["name"], version=1,
                          action=action, rev=definition["rev"])
    binding = post("atomloom/bind", skill=skill, name=document["name"], version=1, rev=0,
                   mapping={"rows": "shipments"}, json_inputs=["rows"], defaults={"state": "ready"})
    rows = [dict(id="Отправление №1", status="ready", priority="high"),
            dict(id="Отправление №2", status="held", priority="normal")]
    inputs = dict(shipments=json.dumps(rows, ensure_ascii=False))
    expected = dict(ready=rows[:1], count=1, expedite=True)
    preview = post("atomloom/try-binding", skill=skill, rev=binding["rev"], inputs=inputs)
    assert preview["inputs"] == dict(rows=rows, state="ready") and preview["outputs"] == expected
    assert not store.list_tasks() and not repo.items("runs")

    original = loom_client._reply
    requests = []

    def inspect_go_response(response, request_id):
        request = json.loads(response.request.content)
        if request["action"] != "run":
            return original(response, request_id)
        assert response.request.url.path == "/v2" and request["document"] == document
        assert request["input"] == preview["inputs"] and request["expect_plan"] == binding["hash"]
        requests.append(request["run"])
        task, = store.list_tasks()
        assert task["status"] == "in_progress" and task["loom_run"] == request["run"]
        assert task["run_id"] == leases.info(task["id"])["run_id"]
        assert not results.read_result(task["id"]) and not task.get("loom_commit")
        # The private Go service really received the request and computed the
        # output in every case. Inject faults only at the response boundary.
        raw = json.loads(response.read())
        assert raw["result"]["outputs"] == expected
        if fault == "lost_response":
            raise httpx.ReadTimeout("simulated lost response")
        if fault == "wrong_type":
            raw["result"]["outputs"]["expedite"] = 1  # Equal to True in Python, wrong JSON type.
            response = httpx.Response(200, json=raw)
        return original(response, request_id)

    monkeypatch.setattr(loom_client, "_reply", inspect_go_response)
    publish = repo.publish_completion
    publications = []

    def publish_result(record):
        publications.append(record["id"])
        if fault == "publish_unavailable" or fault == "publish_once" and len(publications) == 1:
            raise OSError("lost publication")
        return publish(record)

    monkeypatch.setattr(repo, "publish_completion", publish_result)
    created = post(f"skills/{skill}/run", inputs=inputs)
    tid, rid = created["id"], created["loom_run"]
    if fault == "publish_unavailable":
        assert created["status"] == "done" and created["formula_result_pending"]
        assert "formula_output" not in created and repo.prepared_ids() == {rid}
        monkeypatch.setattr(repo, "publish_completion", publish)
        assert queue_service.sweep() == [tid]
    task = client.get(f"/api/tasks/{tid}").json()
    run = client.get(f"/api/atomloom/runs/{rid}").json()
    receipt = client.get(f"/api/tasks/{tid}/result")
    assert run["mode"] == "formula" and run["models"] == 0 and run["attempt"] == task["run_id"]
    failed = fault in ("wrong_type", "lost_response")
    assert run["attached"] is (not failed)
    assert run["transfer"] == dict(origin="skill", inputs={
        "rows": dict(type="records", source="shipments", json=True),
        "state": dict(type="string", source=None, json=False)},
        outputs={"ready":"records", "count":"int64", "expedite":"bool"})
    assert "input" not in run and "Отправление №2" not in str(run)
    assert task["runner"] == "fastpath" and task["formula_pin"]["hash"] == run["hash"] == preview["hash"]
    assert not leases.info(tid) and not queue_service.sweep() and not queue_service.ready_tasks()
    assert not store.list_tasks(status="open") and requests == [rid]
    assert len(store.list_tasks()) == len(repo.items("runs")) == 1
    if failed:
        assert created["status"] == task["status"] == "blocked"
        assert run["status"] == "failed" and not run["verified"]
        assert run["reason"] == ("output_mismatch" if fault == "wrong_type" else "host_unavailable")
        assert "outputs" not in run and "formula_output" not in created
        assert not loom.committed_run(task) and receipt.status_code == 404
    else:
        assert created["status"] == task["status"] == "done"
        assert run["status"] == "succeeded" and run["verified"]
        saved = loom.committed_run(task)
        assert saved["checksum"] == task["loom_commit"] and saved["result_digest"] == task["loom_result"]
        assert saved["outputs"] == run["outputs"] == expected
        if fault != "publish_unavailable":
            assert created["formula_output"] == expected
        assert type(run["outputs"]["count"]) is int and run["outputs"]["expedite"] is True
        assert receipt.status_code == 200 and receipt.json()["result"]["status"] == "completed"
        assert receipt.json()["meta"]["attempt_id"] == run["attempt"]
