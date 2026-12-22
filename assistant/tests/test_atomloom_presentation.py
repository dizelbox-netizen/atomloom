"""Version-scoped labels stay separate from the executable AtomLoom document."""
import copy

import pytest
from fastapi.testclient import TestClient

from server import config, loom_api, loom_planner, loom_repo as repo, store
from server.loom_client import LoomError
from tests.test_atomloom import local_host as local_host

BASE = "/api/atomloom"


def test_save_receipt_survives_lost_response_and_later_edit(local_host, monkeypatch):
    from server.main import app

    client = TestClient(app, base_url="http://127.0.0.1")
    case = loom_planner.template()
    name = case["document"]["name"]
    body = dict(case, rev=0, save_id="af5f455c-0102-4244-81ed-5f4d819179c1",
                presentation={"inputs": {"now": "Сегодня"}}, purpose="Сравнить обращения")
    assert client.get(BASE).json()["draft_receipts"] is True
    for invalid in (None, "", True, "../other", "a" * 200, []):
        assert client.post(BASE + "/draft", json=dict(body, save_id=invalid)).status_code == 422
    assert client.post(BASE + "/draft", json=body).status_code == 200
    # Lose both responses. Another tab can edit this definition in between.
    repo.revise(name, 1, 1, "test")
    later = repo.draft(**case, rev=2, purpose="Другая вкладка")
    monkeypatch.setattr(repo.LocalEngine, "call", lambda *a, **kw: pytest.fail("unexpected host call"))
    result = client.post(BASE + "/draft", json=body)
    assert result.status_code == 200 and result.json() == later
    versions = result.json()["versions"]
    assert len(versions) == 2 and versions[0]["status"] == "tested"
    assert versions[0]["save_id"] == body["save_id"] and "save_id" not in versions[1]
    for field, value in (("sample", {}), ("expected", {}), ("purpose", "Другой текст"),
                         ("presentation", {}), ("rev", 3), ("document", {"name": name})):
        conflict = client.post(BASE + "/draft", json={**body, field: value})
        assert conflict.status_code == 409 and conflict.json()["detail"]["code"] == "conflict"
    assert repo.get("definitions", name) == later


def test_concurrent_retry_creates_one_draft(local_host, monkeypatch):
    import threading
    from concurrent.futures import ThreadPoolExecutor
    case = loom_planner.template()
    barrier = threading.Barrier(2, timeout=5)
    original = repo.LocalEngine.call

    def explain(*args, **kwargs):
        explanation = original(*args, **kwargs)
        barrier.wait()
        return explanation

    monkeypatch.setattr(repo.LocalEngine, "call", explain)
    with ThreadPoolExecutor(max_workers=2) as pool:
        futures = [pool.submit(repo.draft, **case, rev=0,
                               save_id="122f0f35-3258-4cfe-89e0-02228d674091") for _ in range(2)]
    a, b = [f.result() for f in futures]
    assert a == b and a["rev"] == 1 and len(a["versions"]) == 1


def test_labels_follow_the_pinned_version_without_changing_execution(local_host, monkeypatch):
    from server.main import app

    client = TestClient(app, base_url="http://127.0.0.1")
    case = loom_planner.template()
    name = case["document"]["name"]
    labels = {"inputs": {"before": "Вчера", "now": "Сегодня"},
              "steps": {"delta": {"title": "Найти новые обращения", "description": "Сравнить по номеру."},
                        "size": {"description": "Посчитать оставшиеся строки."}},
              "outputs": {"count": "Сколько новых обращений"}}

    def post(path, **data):
        result = client.post(BASE + "/" + path, json=data)
        assert result.status_code == 200, result.text
        return result.json()

    # Internal callers and files predating the editor have no presentation key.
    old = repo.draft(**case, rev=0)
    original = old["versions"][0]
    assert "presentation" not in original
    current = post("draft", **case, rev=old["rev"], presentation=labels)
    version = current["versions"][1]
    assert version["presentation"] == labels
    for key in ("document", "plan", "inputs", "scope", "hybrid", "sample", "expected", "evidence"):
        assert version[key] == original[key]
    assert post("validate", **case)["plan"]["hash"] == version["plan"]["hash"]
    assert client.post(BASE + "/validate", json=dict(case, presentation=labels)).status_code == 422

    for action in ("test", "approve", "publish"):
        current = post("version", action=action, name=name, version=2, rev=current["rev"])
    store.ensure_skill("demo", context="Check new requests")
    post("bind", name=name, skill="demo", version=2, mapping={}, defaults=case["sample"], rev=0)
    run = post("run", name=name, version=2, inputs=case["sample"], command="labels")
    assert run["status"] == "succeeded" and run["outputs"] == case["expected"]

    other = {"steps": {"delta": {"title": "Изменённое название"}}}
    post("draft", **case, rev=current["rev"], presentation=other)
    versions = client.get(BASE + "/definitions/" + name).json()["versions"]
    assert versions[0] == original
    assert versions[1]["presentation"] == labels
    assert versions[2]["presentation"] == other
    assert versions[2]["plan"]["hash"] == versions[1]["plan"]["hash"]

    summary = client.get(BASE).json()
    assert summary["editor_schema"] == 1
    brief = summary["definitions"][0]["versions"]
    assert all(v["managed"] is False and "presentation" not in v for v in brief)
    monkeypatch.delenv("ASSISTANT_ATOMLOOM")
    for path in ("skills/demo", "runs/" + run["id"]):
        saved = client.get(BASE + "/saved/" + path).json()
        assert saved["presentation"] == labels
        assert saved["version"] == 2 and saved["document"] == case["document"]
        assert saved["hash"] == version["plan"]["hash"]


def test_managed_status_is_per_version_and_matches_binding_guard(local_host):
    from server.approval_skill import NAME

    special = loom_planner.template(NAME)
    ordinary = loom_planner.template()
    ordinary["document"]["name"] = NAME
    repo.draft(**ordinary, rev=0)
    ordinary["document"]["name"] = special["document"]["name"] = "another"
    alias = repo.draft(**ordinary, rev=0)
    repo.draft(**special, rev=alias["rev"])
    summary = loom_api.summary()
    managed = {d["id"]: [v["managed"] for v in d["versions"]] for d in summary["definitions"]}
    assert managed == {NAME: [True], "another": [False, True]}
    store.ensure_skill("demo", context="Check binding")
    for name, number in ((NAME, 1), ("another", 2)):
        with pytest.raises(LoomError, match="incompatible_skill"):
            loom_api.save_binding(dict(skill="demo", name=name, version=number, mapping={}, defaults={}, rev=0))
    assert not repo.items("skills")


def test_draft_rejects_invalid_labels_before_storage(tmp_path, monkeypatch):
    from server.main import app

    monkeypatch.setattr(config, "STATE", tmp_path)
    monkeypatch.setenv("ASSISTANT_ATOMLOOM", "1")
    case = loom_planner.template()
    document = copy.deepcopy(case["document"])
    plan = {"nodes": [{"id": step["id"]} for step in document["steps"]], "outputs": document["outputs"]}

    def explain(self, action, **payload):
        assert action == "validate" and payload == {"document": document, "input": case["sample"]}
        return {"name": document["name"], "inputs": document["inputs"], "plan": plan,
                "valid": True, "inputs_checked": True}

    monkeypatch.setattr(repo.LocalEngine, "call", explain)
    client = TestClient(app, base_url="http://127.0.0.1")
    for value, field in (
        (None, "presentation"), ([], "presentation"), ("", "presentation"),
        ({"other": {}}, "presentation.other"),
        ({"inputs": []}, "presentation.inputs"),
        ({"inputs": {"absent": ""}}, "presentation.inputs.absent"),
        ({"inputs": {"before": False}}, "presentation.inputs.before"),
        ({"outputs": {"before": "Wrong section"}}, "presentation.outputs.before"),
        ({"outputs": {"items": "x" * 161}}, "presentation.outputs.items"),
        ({"steps": {"new": {}}}, "presentation.steps.new"),
        ({"steps": {"size": 2}}, "presentation.steps.size"),
        ({"steps": {"size": {"title": []}}}, "presentation.steps.size.title"),
        ({"steps": {"size": {"description": "я" * 1201}}}, "presentation.steps.size.description"),
        ({"steps": {"delta": {"use": "other@1.0.0"}}}, "presentation.steps.delta.use"),
    ):
        reply = client.post(BASE + "/draft", json=dict(case, rev=0, presentation=value))
        assert reply.status_code == 422, reply.text
        assert reply.json()["detail"] == {"code": "invalid_presentation", "field": field}
    assert client.post(BASE + "/draft", json=dict(case, rev=0, managed=True)).status_code == 422
    assert not repo.items("definitions")


def test_presentation_limits_use_utf8_and_existing_plan_ids():
    preview = {"inputs": {}, "plan": {"outputs": {}, "nodes": [{"id": f"step{i}"} for i in range(40)]}}
    repo._check_presentation({"steps": {"step0": {"title": "x"*160, "description": "я"*1200}}}, preview)
    large = {"steps": {f"step{i}": {"description": "я"*1200} for i in range(40)}}
    with pytest.raises(LoomError, match="invalid_presentation") as exc:
        repo._check_presentation(large, preview)
    assert exc.value.node == "presentation"
    with pytest.raises(LoomError, match="invalid_presentation") as exc:
        repo._check_presentation({"steps": {"step0": {"title": "\ud800"}}}, preview)
    assert exc.value.node == "presentation.steps.step0.title"
