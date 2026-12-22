"""Real /v2 host, isolated storage and synthetic adapter profiles. No network deliveries."""
from concurrent.futures import ThreadPoolExecutor
from copy import deepcopy
import json
import os

import httpx
import pytest

from server import email, loom, loom_api, loom_client, loom_connectors as deps, loom_repo as repo, store
from server.loom_client import LoomError
from server.loom_connector_examples import examples
from tests.test_atomloom import local_host as local_host
from tests.test_loom_host_update import process


def example(name="demo-chatzone-get-post"):
    block = next(b for b in examples() if b["name"] == name)
    doc = deepcopy(block["document"])
    doc["name"] = "parent"
    link = dict(name=name, version=1, steps={s["id"]: s["id"] for s in doc["steps"]})
    return dict(document=doc, sample=block["sample"], expected=block["expected"], connectors=[link])


def test_api_validates_before_storage_and_refills_a_restarted_host(local_host, monkeypatch):
    from fastapi.testclient import TestClient
    from server.main import app
    client = TestClient(app, base_url="http://127.0.0.1")
    base = "/api/atomloom/"
    case = example()
    invalid = dict(case, rev=0, sample={"post_id": 123})
    rejected = client.post(base+"draft", json=invalid)
    assert rejected.status_code == 422 and not repo.items("definitions")
    result = client.post(base+"draft", json=dict(case, rev=0))
    assert result.status_code == 200, result.text
    version = result.json()["versions"][0]
    assert version["connectors"] == case["connectors"] and "connectors" not in version["document"]
    assert len(version["connector_pins"]) == 1
    calls = []
    original = loom_client._reply

    def capture(response, request_id):
        calls.append(json.loads(response.request.content))
        return original(response, request_id)

    monkeypatch.setattr(loom_client, "_reply", capture)
    with process(os.environ["ATOMLOOM_TEST_HOST"], monkeypatch):
        for i in range(2):
            answer = local_host.call("run", document=version["document"], expect_plan=version["plan"]["hash"],
                                     run=f"run-{i}", input={"post_id": f"item-{i}"}, **deps.fields(version))
            assert answer["outputs"]["request"]["path"] == f"/api/v4/posts/item-{i}"
            assert answer["connector_cache"] == dict(count=1, loaded=int(i == 0), reused=i == 1)
        assert [r["action"] for r in calls] == ["run", "connector_check", "connector_put", "run", "run"]
        assert calls[0]["run"] == calls[3]["run"] and calls[0]["request_id"] != calls[3]["request_id"]
        assert "input" not in calls[2] and calls[2]["document"]["name"] == "demo-chatzone-get-post"
        assert not store.list_tasks()


def test_mapped_skill_transfers_an_opaque_configuration_not_credentials(local_host, monkeypatch):
    from fastapi.testclient import TestClient
    from server import main
    monkeypatch.setattr(main, "_SKILL_RUN_AT", {})
    monkeypatch.setattr(deps.config, "EVAL_REPLAY", False)
    a = dict(id="personal-id", login="private@example.invalid", smtp_host="smtp.example.invalid",
             smtp_port=465, provider="custom", password="secret-marker", send=True, smtp_revision="initial")
    monkeypatch.setattr(email, "_accounts", lambda:[a])
    monkeypatch.setattr(email, "_smtp_send", lambda *a, **kw:pytest.fail("a draft cannot send"))
    client = TestClient(main.app, base_url="http://127.0.0.1")
    def post(path, **body):
        r = client.post("/api/"+path, json=body)
        assert r.status_code == 200, r.text
        return r.json()
    connection, = client.get("/api/atomloom/connections").json()
    case = example("demo-mail-reply")
    case["connectors"][0]["connection"] = connection["id"]
    sent = []
    original = loom_client._reply
    def capture(response, request_id):
        sent.append(json.loads(response.request.content))
        return original(response, request_id)
    monkeypatch.setattr(loom_client, "_reply", capture)
    skill = "prepare-letter"
    post("skills", name=skill, text="Подготовить черновик", create_only=True,
         inputs=[dict(name="line", type="string", required=True)])
    d = post("atomloom/draft", **case, rev=0)
    pin = dict(name="parent", version=1, hash=d["versions"][0]["plan"]["hash"])
    trial = dict(saved=pin, sample=dict(case["sample"], body="Preview only"))
    preview = post("atomloom/simulate", **trial)
    assert preview["outputs"]["draft"]["body"] == "Preview only"
    assert preview["connector_cache"] == dict(count=1, loaded=0, reused=True)
    assert not store.list_tasks()
    for invalid in (dict(trial, saved=dict(pin, hash="0"*64)), dict(trial, connectors=[]),
                    dict(trial, document=case["document"]), dict(trial, saved=dict(pin, version=True))):
        with pytest.raises(LoomError):
            loom_api.dispatch("simulate", invalid)
    for action in ("test", "approve", "publish"):
        d = post("atomloom/version", name="parent", version=1, rev=d["rev"], action=action)
    post("atomloom/bind", name="parent", skill=skill, rev=0, version=1,
         mapping={"body":"line"}, defaults={"message":case["sample"]["message"]})
    for text in ("First body", "Different body"):
        task = post(f"skills/{skill}/run", inputs={"line":text})
        assert task["status"] == "done" and task["formula_output"]["draft"]["body"] == text
        run = loom_api.status(task["loom_run"])
        assert run["models"] == 0 and run["attached"] and run["transfer"]["connectors"]["reused"]
    assert sum(r["action"] == "connector_put" for r in sent) == 1
    repeat = client.post(f"/api/skills/{skill}/run", json={"inputs":{"line":"First body"}})
    assert repeat.status_code == 429 and len(store.list_tasks()) == 2
    assert all(x not in json.dumps([connection,sent,d]) for x in ("secret-marker","private@example.invalid",
               "personal-id","smtp.example.invalid","smtp_revision"))
    a["smtp_revision"] = "changed"
    before = len(sent)
    with pytest.raises(LoomError, match="connection_changed"):
        loom_api.dispatch("simulate", trial)
    assert len(sent) == before
    with pytest.raises(ValueError, match="Настройки подключения изменились"):
        loom.prepare_binding(skill, {"line":"three"})
    assert len(store.list_tasks()) == 2
    a["send"] = False
    with pytest.raises(LoomError, match="connection_unavailable"):
        deps.fields(d["versions"][0])


@pytest.mark.parametrize("fault", ["copy", "name", "version", "duplicate", "secret", "cap", "alias", "link"])
def test_rejects_misleading_or_unavailable_dependencies_without_saving(local_host, fault):
    case = example()
    link = case["connectors"][0]
    if fault == "copy":
        case["document"]["steps"][0]["use"] = "text.trim@1.0.0"
    elif fault == "name":
        link["name"] = "unknown"
    elif fault == "version":
        link["version"] = True
    elif fault == "duplicate":
        case["connectors"].append(link)
    elif fault == "secret":
        link["config"] = dict(password="unexpected")
    elif fault == "cap":
        case["connectors"] *= 33
    elif fault == "alias":
        link["steps"]["request"] = "path"
    elif fault == "link":
        case["document"]["steps"][0]["with"]["segment"]["ref"] = "steps.path"
    with pytest.raises(LoomError):
        repo.draft(**case, rev=0)
    assert not repo.items("definitions")


def test_parallel_cold_start_coalesces_uploads_and_never_shares_answers(local_host, monkeypatch):
    case = example()
    bundle = deps.resolve(case["document"], case["connectors"])
    puts = []
    original = loom_client._reply
    def capture(response, request_id):
        if json.loads(response.request.content)["action"] == "connector_put":
            puts.append(request_id)
        return original(response, request_id)
    monkeypatch.setattr(loom_client, "_reply", capture)
    def run(i):
        return local_host.call("simulate", run=str(i), document=case["document"], input={"post_id":str(i)},
                               dependencies=bundle)["outputs"]["request"]["path"]
    with ThreadPoolExecutor(max_workers=5) as pool:
        assert list(pool.map(run, range(10))) == [f"/api/v4/posts/{i}" for i in range(10)]
    assert len(puts) == 1


@pytest.mark.parametrize("failure", ["lost", "different_stage", "unknown_pin", "stale_result"])
def test_only_explicit_pre_dispatch_miss_allows_refill(local_host, monkeypatch, failure):
    case = example()
    v = repo.draft(**case,rev=0)["versions"][0]
    reply = loom_client._reply
    actions = []
    def fault(response, request_id):
        request = json.loads(response.request.content)
        actions.append(request["action"])
        result = reply(response, request_id)
        assert result["status"] == "succeeded"
        if failure == "lost":
            raise httpx.ReadTimeout("response lost after completion")
        if failure == "stale_result":
            result["connectors"][0]["config"]["revision"] = "a"*64
            return result
        raise LoomError("connector_missing", "unknown" if failure=="unknown_pin" else "demo-chatzone-get-post",
                        stage="connectors" if failure=="unknown_pin" else "run")
    monkeypatch.setattr(loom_client, "_reply", fault)
    with pytest.raises(LoomError):
        local_host.call("run", document=case["document"], input=case["sample"], run="once",
                        expect_plan=v["plan"]["hash"], **deps.fields(v))
    assert actions == ["run"]


def test_usage_links_follow_arbitrary_repeated_copies_without_exporting_literals(local_host):
    from server import loom_blocks
    block = loom_blocks.save(dict(connector="Склад", title="Поместить товар", rev=0, presentation={},
        document=dict(schema=1, name="stock", inputs={"text": "string"}, outputs={"item": {"ref": "steps.clean"}},
                      steps=[{"id": "clean", "use": "text.trim@1.0.0", "with": {"text": {"ref": "inputs.text"}}}])))
    v = dict(version=1, status="published", plan={"hash": "test"}, document={"steps": [
        {"id": "one", "use": "text.trim@1.0.0", "with": {"text": {"value": "hidden-literal"}}},
        {"id": "two", "use": "text.trim@1.0.0", "with": {"text": {"ref": "steps.one"}}}]},
        connectors=[dict(name="stock", version=1, steps={"clean": step}) for step in ["one", "two"]])
    repo.save("definitions", dict(id="test", active=1, paused=True, versions=[v]))
    b = repo.save("skills", dict(id=repo.key("other"), skill="other", name="test", version=1, hash="test"))
    record, = loom_api.blocks(in_use=True)
    first, second = record["used_by"]
    assert first["sources"] == {"text": None} and second["sources"] == {"text": "steps.one"}
    assert first["paused"] and second["steps"] == [dict(id="clean", step="two", number=2)]
    assert "hidden-literal" not in str(record)
    changed = deepcopy(block)
    changed["document"]["steps"][0]["use"] = "text.lower@1.0.0"
    stale, = deps.bound_copies([changed])
    assert all(x.get("mismatch") and "steps" not in x for x in stale["used_by"])
    repo.save("skills", dict(b, hash="wrong"))
    assert not loom_api.blocks(in_use=True)


def test_registered_executor_matches_only_its_exact_copy_and_output(local_host, monkeypatch):
    from server import loom_blocks
    block = loom_blocks.save(dict(connector="Каталог", title="Найти товар", rev=0, presentation={},
        document=dict(schema=1, name="lookup", inputs={"text": "string"}, outputs={"code": {"ref": "steps.trim"}},
                      steps=[{"id": "trim", "use": "text.trim@1.0.0", "with": {"text": {"ref": "inputs.text"}}}])))
    steps = [{"id": key, "use": "text.trim@1.0.0", "with": {"text": {"ref": "inputs.text"}}}
             for key in ("first", "second")]
    d = repo.draft(document=dict(schema=1, name="orders", inputs={"text": "string"}, steps=steps,
                                 outputs={"code": {"ref": "steps.second"}}),
                   sample={"text": " abc "}, expected={"code": "abc"}, rev=0,
                   connectors=[dict(name="lookup", version=1, steps={"trim": s["id"]}) for s in steps])
    v = d["versions"][0]
    v["status"] = "published"
    d = repo.save("definitions", dict(d, active=1))
    b = repo.save("skills", dict(id=repo.key("warehouse"), skill="warehouse", name=d["id"],
                                 version=1, hash=v["plan"]["hash"]))
    calls = []
    action = dict(name=block["name"], version=1, output_step="trim", source_step="second",
                  source_hash=repo.key(block["document"]), pin_hash=v["connector_pins"][1]["hash"],
                  step="second", number=2, action="catalog.lookup", effect="read",
                  connector=block["connector"], title=block["title"])

    contracts = {"second": ("catalog.lookup", "read")}

    def adapter(binding, version, dependencies):
        assert not repo.LOCK._is_owned()
        assert binding == b and version == v and len(dependencies) == 2
        calls.append(binding["skill"])
        return contracts

    monkeypatch.setattr(loom_api, "managed_templates", lambda: {
        "inventory": dict(skill="warehouse", generation=lambda _: 8, connection_issue=lambda _: "",
                          dispatcher=adapter, operations=list, ports=list)})
    template, = loom_api.summary()["managed_templates"]
    assert template["executor_binding"]["actions"] == [action]
    row, = loom_api.blocks(in_use=True)
    assert not row.get("builtin") and calls == ["warehouse", "warehouse"]
    first, second = row["used_by"]
    assert "executor" not in first and second["executor"] == template["executor_binding"]
    for invalid in ({"missing": ("catalog.read", "read")}, {"second": ("catalog.read", "unknown")},
                    {"second": action}, {}):
        contracts = invalid
        assert not any(u.get("executor") for u in loom_api.blocks(in_use=True)[0]["used_by"])
        assert not loom_api.summary()["managed_templates"][0]["executor_binding"]


def test_dispatcher_follows_an_exported_value_without_guessing_from_order(local_host, monkeypatch):
    from server import loom_blocks

    def trim(name, ref, *after):
        step = {"id": name, "use": "text.trim@1.0.0", "with": {"text": {"ref": ref}}}
        if after:
            step["depends_on"] = list(after)
        return step

    source = dict(schema=1, name="parcel", inputs={"text": "string"},
                  steps=[trim("internal", "inputs.text"), trim("result", "steps.internal")],
                  outputs={"barcode": {"ref": "steps.result"}})
    loom_blocks.save(dict(connector="Доставка", title="Получить код", document=source,
                          rev=0, presentation={}))
    pipeline = [trim("a", "inputs.text"), trim("b", "steps.a"), trim("c", "inputs.text"),
                trim("d", "steps.c"), trim("wrapper", "steps.d", "b"), trim("send", "steps.wrapper"),
                trim("unrelated", "inputs.text", "d"), trim("private", "steps.c"),
                {"id": "both", "use": "text.concat@1.0.0",
                 "with": {"left": {"ref": "steps.b"}, "right": {"ref": "steps.d"}}}]
    d = repo.draft(document=dict(schema=1, name="scan", inputs=source["inputs"], steps=pipeline,
                                 outputs={"code": {"ref": "steps.send"}}),
                   sample={"text": " abc "}, expected={"code": "abc"}, rev=0,
                   connectors=[dict(name="parcel", version=1, steps={"internal": a, "result": b})
                               for a, b in (("a", "b"), ("c", "d"))])
    v = d["versions"][0]
    v["status"] = "published"
    d = repo.save("definitions", dict(d, active=1))
    b = repo.save("skills", dict(id=repo.key("packing"), skill="packing", name=d["id"],
                                 version=1, hash=v["plan"]["hash"]))

    def project(step):
        return deps.executor_binding(b, d, lambda *_: {step: ("parcel.track", "read")})

    action, = project("send")["actions"]
    assert (action["number"], action["output_step"], action["source_step"]) == (6, "result", "d")
    rows = deps.bound_copies(loom_blocks.inventory())
    deps.attach_executor(rows, {"packing": lambda *_: {
        "wrapper": ("parcel.inspect", "read"), "send": ("parcel.track", "external")}})
    first, second = rows[0]["used_by"]
    assert "executor" not in first
    assert [(a["step"], a["source_step"]) for a in second["executor"]["actions"]] == [
        ("wrapper", "d"), ("send", "d")]
    for invalid in ("unrelated", "private", "both", "a", "missing"):
        assert project(invalid) is None
    # A caller cannot reuse a valid checksum for an edited in-memory snapshot.
    with monkeypatch.context() as patch:
        patch.setitem(d["versions"][0], "purpose", "changed")
        assert project("send") is None
    with monkeypatch.context() as patch:
        patch.setitem(b, "rev", True)  # True compares equal to 1 in Python.
        assert project("send") is None
    check = loom_client.LocalEngine.check_plan

    def rebind_during_check(*args, **kwargs):
        check(*args, **kwargs)
        repo.save("skills", dict(b, hash="changed"))

    monkeypatch.setattr(loom_client.LocalEngine, "check_plan", rebind_during_check)
    assert project("send") is None
    assert not repo.items("runs") and not repo.items("effects")
