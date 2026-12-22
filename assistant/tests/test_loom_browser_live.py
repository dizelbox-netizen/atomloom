"""FastAPI → private AtomLoom host → headless Chrome → synthetic loopback MR."""
from datetime import datetime, timedelta, timezone
import hashlib
from http.server import ThreadingHTTPServer
import json
import os
from pathlib import Path
import runpy
import shutil
import threading

from fastapi.testclient import TestClient
import pytest

from scripts import loom_http_grant as grants
from server import config, events, leases, llm, loom, loom_client, loom_http_skill, loom_planner
from server import loom_repo as repo, loom_runtime, notify, orchestrator, results, runner, store


SKILL = "review-local-change"
LAUNCH = f"/api/skills/{SKILL}/run"


@pytest.fixture
def browser(tmp_path, monkeypatch):
    binary = os.getenv("ATOMLOOM_TEST_HOST")
    python = shutil.which("python3.14")
    if not binary or not python:
        pytest.skip("Set ATOMLOOM_TEST_HOST and install Python 3.14 with Playwright and Chrome")
    library = Path(os.environ.get("ATOMLOOM_LIB", Path.home() / "go/src/github.com/dizelbox-netizen/atomloom"))
    driver = library / "examples/browser_driver/driver.py"
    if not driver.is_file():
        pytest.skip("Set ATOMLOOM_LIB to the checkout containing the stock browser driver")
    root = tmp_path.resolve()
    root.chmod(0o700)
    state = root / "state"
    state.mkdir(mode=0o700)
    monkeypatch.setattr(config, "STATE", state)
    for attr in ("TASKS", "META", "LEASES", "SKILLS", "RUNTIME", "LOGS", "AUDIT", "RESULTS",
                 "ARTIFACTS", "ATTENTION", "RESULT_BLOCKS", "CLAIMS", "INBOX", "CONTEXT", "KNOWLEDGE"):
        folder = state / attr.lower()
        folder.mkdir(mode=0o700)
        monkeypatch.setattr(config, attr, folder)
    (state / "atomloom").mkdir(mode=0o700)
    monkeypatch.setattr(config, "EVAL_REPLAY", False)
    monkeypatch.setattr(config, "DEMO_FORMULA_SKILLS", frozenset())
    monkeypatch.setattr(events, "OUTBOX", config.META / "events.outbox.jsonl")
    monkeypatch.setattr(loom_client, "DEV", Path(binary).resolve(strict=True).parent.parent)
    monkeypatch.delenv("ASSISTANT_ATOMLOOM_SOCKET", raising=False)
    monkeypatch.delenv("ASSISTANT_ATOMLOOM", raising=False)
    assert loom_client.managed_socket is None
    from server import main
    monkeypatch.setattr(main, "_SKILL_RUN_AT", {})
    monkeypatch.setattr(events, "_HANDLERS", [])
    monkeypatch.setattr(notify, "on_task_event", lambda *_: None)
    monkeypatch.setattr(notify, "notify_final_answer", lambda *_: None)

    def forbidden(*args, **kwargs):
        pytest.fail("unexpected model or worker")

    for module, method in ((loom, "model_call"), (loom_planner, "model_call"), (llm, "chat"),
                           (llm, "chat_with_fallback"), (runner, "start"), (orchestrator, "_start_slot")):
        monkeypatch.setattr(module, method, forbidden)

    # The fixture wrapper permits exactly one fixed local POST from a real click
    # on its own top-level page. Chrome's context has networking disabled.
    script = config.ROOT / "scripts/check-browser-review.py"
    fixture = runpy.run_path(str(script))
    with ThreadingHTTPServer(("127.0.0.1", 0), fixture["Fixture"]) as http:
        http.origin = f"http://127.0.0.1:{http.server_port}"
        http.case, http.calls = "accepted", []
        http.approved = http.sent = http.failed = False
        wrapper = root / "driver.py"
        wrapper.write_text(f"import runpy\nrunpy.run_path({str(script)!r})"
                           f"['driver']({http.server_port}, {str(driver.resolve(strict=True))!r})\n",
                           encoding="utf-8")
        wrapper.chmod(0o600)
        monkeypatch.setenv("ASSISTANT_ATOMLOOM_BROWSER_PYTHON", str(Path(python).resolve(strict=True)))
        monkeypatch.setenv("ASSISTANT_ATOMLOOM_BROWSER_DRIVER", str(wrapper))
        thread = threading.Thread(target=http.serve_forever)
        thread.start()
        # No application lifespan. The only children are the explicitly
        # scoped test host and the driver it starts for a granted execution.
        api = TestClient(main.app, base_url="http://127.0.0.1")
        try:
            yield api, http, fixture, root
        finally:
            http.shutdown()
            thread.join()
            api.close()


def post(api, route, **body):
    response = api.post("/api/" + route, json=body)
    assert response.status_code == 200, response.text
    return response.json()


def attach(api, http, fixture):
    example = json.loads(fixture["SAMPLE"].read_bytes())
    document, sample, replay = example["document"], example["sample"], example["replay"]
    for field, route in (("page_url", "PAGE"), ("account_url", "ACCOUNT"), ("mr_url", "MR"),
                         ("approvals_url", "APPROVALS")):
        sample[field] = http.origin + fixture[route]
    for name in ("before", "after"):
        replay[name] = json.dumps(dict(json.loads(replay[name]), web_url=sample["page_url"]))
    post(api, "skills", name=SKILL, create_only=True, text="Проверить локальный MR",
         inputs=[dict(name="target", type="string", required=True)])
    definition = post(api, "atomloom/draft", rev=0, document=document, sample=sample,
                      browser={"replay": replay}, expected=example["expected"])
    for action in ("test", "approve", "publish"):
        definition = post(api, "atomloom/version", name=document["name"], version=1,
                          action=action, rev=definition["rev"])
    binding = post(api, "atomloom/bind", name=document["name"], version=1, skill=SKILL, rev=0,
                   mapping={"page_url": "target"}, defaults={k: v for k, v in sample.items() if k != "page_url"})
    params = dict(skill=SKILL, rev=binding["rev"], inputs={"target": sample["page_url"]})
    preview = post(api, "atomloom/try-binding", **params)
    assert preview["mode"] == "replay" and preview["delivery"] == "simulated" and preview["preview_only"]
    assert preview["inputs"] == sample and preview["outputs"] == example["expected"]
    return params, preview


def install(root, inputs, preview):
    # prepare and install each own a short-lived private host.
    assert loom_client.managed_socket is None
    source, draft = root / "inputs.json", root / "draft.json"
    source.write_text(json.dumps(inputs), encoding="utf-8")
    source.chmod(0o600)
    expires = (datetime.now(timezone.utc) + timedelta(minutes=10)).isoformat()
    assert grants.main(["prepare", SKILL, "--inputs", str(source), "--out", str(draft),
                        "--expires", expires, "--operation", "local-mr-42.approve"]) == 0
    data = draft.read_bytes()
    grant = json.loads(data)["grant"]
    assert grant["scope"]["input"] == preview["inputs"]
    assert grant["actions"] == preview["actions"] and grant["browser_scope"] == preview["scope_sha256"]
    assert grant["operation"] == "local-mr-42.approve"
    assert grants.main(["install", str(draft), "--sha256", hashlib.sha256(data).hexdigest()]) == 0
    return loom_http_skill.grant_key(grant["scope"])


def test_browser_skill_runs_once_and_rechecks_after_host_restart(browser):
    api, http, fixture, root = browser
    assert grants.main(["init"]) == 0
    with loom_runtime.local_host():
        params, preview = attach(api, http, fixture)
        denied = post(api, "atomloom/select-execution", **params)
        assert (denied["mode"], denied["reason"]) == ("wait_owner", "browser_grant_required")
        body = dict(inputs=params["inputs"], force=True)
        assert api.post(LAUNCH, json=body).status_code == 400
    key = install(root, params["inputs"], preview)
    assert not http.calls and not store.list_tasks() and not repo.items("runs")

    start = ["GET " + fixture[k] for k in ("PAGE", "ACCOUNT", "APPROVALS", "MR")]
    end = ["GET " + fixture[k] for k in ("APPROVALS", "MR")]
    submit = "POST " + fixture["SUBMIT"]
    task_ids = set()
    for recheck in (False, True):
        with loom_runtime.local_host():
            assert post(api, "atomloom/select-execution", **params)["mode"] == "formula"
            # The same grant cannot authorize even a different URL on this fixture.
            other = dict(target=params["inputs"]["target"].removesuffix("/42") + "/43")
            before = list(http.calls)
            assert api.post(LAUNCH, json=dict(inputs=other, force=True)).status_code == 400
            assert http.calls == before and len(store.list_tasks()) == len(task_ids)
            task = post(api, f"skills/{SKILL}/run", **body)
            assert task["status"] == "done" and task["id"] not in task_ids, task.get("result")
            task_ids.add(task["id"])
            run = loom.committed_run(store.read_task(task["id"]))
            assert run and run["verified"] and run["models"] == 0 and run["hash"] == preview["hash"]
            assert run["input"] == preview["inputs"] and run["steps"] == preview["steps"]
            assert run["outputs"] == task["formula_output"] == dict(
                verified=True, already_approved=recheck, eligible=not recheck, delivery="attempted")
            public = loom.public(run)
            assert public["browser_confirmed"] and public["verified"] and public["browser_run"]
            assert not set(public) & {"browser", "browser_result", "outputs", "input", "replay"}
            assert not loom.public(dict(run, browser_result={}))["browser_confirmed"]
            receipt = run["browser_result"]
            assert receipt["recheck"] is recheck and receipt["delivery"] == "attempted"
            assert receipt["scope_sha256"] == preview["scope_sha256"]
            assert results.read_result(task["id"]) and not leases.info(task["id"])
            assert http.sent and http.approved and http.calls == before + start + ([] if recheck else [submit]) + end
    assert http.calls.count(submit) == 1 and len(task_ids) == 2
    assert grants.main(["revoke", key]) == 0
    before = list(http.calls)
    with loom_runtime.local_host():
        assert api.post(LAUNCH, json=body).status_code == 400
    assert http.calls == before and {task["id"] for task in store.list_tasks()} == task_ids
    assert len(repo.items("runs")) == 2

@pytest.mark.parametrize("case,posts", [("other-user", 0), ("new-revision", 1), ("lost-response", 1),
                                        ("changed-binding", 1), ("conflict", 1)])
def test_live_skill_will_not_commit_an_unverified_result(browser, monkeypatch, case, posts):
    api, http, fixture, root = browser
    http.case = case
    assert grants.main(["init"]) == 0
    with loom_runtime.local_host():
        params, preview = attach(api, http, fixture)
    install(root, params["inputs"], preview)
    if case == "changed-binding":
        # Change the actual binding after the live response but before queue commit.
        original = loom_client.LocalEngine.call

        def change_binding(self, action, **fields):
            answer = original(self, action, **fields)
            if action == "browser_execute":
                assert answer["outputs"]["verified"] is True
                binding = repo.get("skills", repo.key(SKILL))
                repo.save("skills", binding)
            return answer

        monkeypatch.setattr(loom_client.LocalEngine, "call", change_binding)
    with loom_runtime.local_host():
        task = post(api, f"skills/{SKILL}/run", inputs=params["inputs"], force=True)
        run, = repo.items("runs")
        assert task["status"] == "blocked" and not leases.info(task["id"])
        assert run["models"] == 0 and not run["verified"] and not loom.public(run)["browser_confirmed"]
        assert run["reason"] == {"changed-binding": "permissions_changed", "lost-response": "unknown_outcome"}.get(
            case, "missing_confirmation")
        assert not task.get("formula_output") and not run.get("outputs")
        assert http.calls.count("POST " + fixture["SUBMIT"]) == posts


@pytest.mark.parametrize("executor", ["autopilot", "interactive"])
def test_stop_fences_only_the_formula_even_before_host_dispatch(browser, monkeypatch, executor):
    from server import main
    api, http, fixture, root = browser
    assert grants.main(["init"]) == 0
    with loom_runtime.local_host():
        params, preview = attach(api, http, fixture)
    install(root, params["inputs"], preview)
    original = loom_client.LocalEngine.call
    stopped = []

    def forbidden(*args, **kwargs):
        pytest.fail("formula stop must not signal the server's process tree or ordinary workers")

    def cancel_first(self, action, **fields):
        if action == "browser_execute":
            run = repo.get("runs", fields["run"])
            path = "/api/tasks/" + run["task"] + "/stop"
            assert api.post(path, headers={"X-Assistant-Agent": "codex"}).status_code == 403
            response = api.post(path)
            assert response.status_code == 200 and response.json()["status"] == "blocked"
            stopped.append(run["id"])
        return original(self, action, **fields)

    monkeypatch.setattr(config, "EXECUTOR", executor)
    monkeypatch.setattr(main.procs, "kill_tree", forbidden)
    monkeypatch.setattr(runner, "stop", forbidden)
    monkeypatch.setattr(loom_client.LocalEngine, "call", cancel_first)
    with loom_runtime.local_host():
        task = post(api, f"skills/{SKILL}/run", inputs=params["inputs"], force=True)
    run, = repo.items("runs")
    assert stopped == [run["id"]] and run["status"] == "failed" and not http.calls
    assert not leases.info(task["id"]) and task["status"] == "blocked" and not task.get("formula_output")


def test_browser_grant_recompiles_actions_and_requires_installed_driver(browser, monkeypatch):
    api, http, fixture, root = browser
    assert grants.main(["init"]) == 0
    with loom_runtime.local_host():
        params, preview = attach(api, http, fixture)
    key = install(root, params["inputs"], preview)
    monkeypatch.delenv("ASSISTANT_ATOMLOOM_BROWSER_DRIVER")
    with loom_runtime.local_host():
        assert post(api, "atomloom/select-execution", **params)["mode"] == "wait_owner"
        assert api.post(LAUNCH, json=dict(inputs=params["inputs"], force=True)).status_code == 400
    assert grants.main(["revoke", key]) == 0
    draft = root / "draft.json"
    raw = draft.read_bytes()
    for change in ("actions", "browser_scope", "driver", "operation", "replay"):
        data = json.loads(raw)
        grant = data["grant"]
        if change == "actions":
            next(a for a in grant["actions"] if a["op"] == "click")["selector"] = "#other"
        elif change == "operation":
            del grant["operation"]
        else:
            grant[change] = "f" * 64
        draft.write_text(json.dumps(data), encoding="utf-8")
        digest = hashlib.sha256(draft.read_bytes()).hexdigest()
        assert grants.main(["install", str(draft), "--sha256", digest]) == 1
        assert not (config.STATE / "atomloom" / "http-host" / (key + ".json")).exists()
    assert not store.list_tasks() and not repo.items("runs") and not http.calls
