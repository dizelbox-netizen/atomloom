"""The planner sees only bounded public signatures from the active host."""
import json

import pytest

from server import loom_planner, loom_repo, store
from server.loom_client import LoomError
from server.loom_selection import PROPOSAL_SYSTEM, proposal_context
from tests.test_atomloom import inbox_flow as inbox_flow, local_host as local_host


def signature(name, **changes):
    return dict({"name": name, "version": "1.0.0", "inputs": {"n": "int64"},
                 "output": "int64", "effect": "pure"}, **changes)


def inspect_context(description, catalog):
    raw, allowed, ops = proposal_context(description, catalog)
    assert len((PROPOSAL_SYSTEM + raw).encode()) <= 8192
    body = json.loads(raw)
    assert body["description"] == description
    assert {a["name"] + "@" + a["version"] for a in body["atoms"]} == allowed
    assert {o["name"] for o in body["operators"]} == ops
    assert "sample" not in body and "expected" not in body
    if "example" in body:
        assert body["example"]["steps"][0]["use"] in allowed
    return body, allowed


def test_explicit_version_beats_large_namespaces_and_catalog_order():
    atoms = [signature(f"large.feature_{i}") for i in range(2500)]
    atoms += [signature("future.reconcile", version=v) for v in ("1.0.0", "10.0.0", "2.0.0")]
    atoms += [signature("small.one"), signature("fresh.zero", inputs={})]
    text = "Применить future.reconcile@2.0.0 " + "🧾" * 950
    body, allowed = inspect_context(text, {"atoms": atoms, "operators": []})
    assert body["atoms"][0] == signature("future.reconcile", version="2.0.0")
    assert {k for k in allowed if k.startswith("future.reconcile@")} == {"future.reconcile@2.0.0"}
    assert {"small.one@1.0.0", "fresh.zero@1.0.0"} <= allowed
    assert inspect_context(text, {"atoms": atoms[::-1], "operators": []}) == (body, allowed)


def test_oversized_first_signature_does_not_hide_other_matching_atoms():
    giant = signature("future.large", inputs={f"name_{n:060d}": "string" for n in range(128)})
    atoms = [giant, signature("future.small")]
    body, allowed = inspect_context("future.large future.small " + "\x00" * 950,
                                    {"atoms": atoms, "operators": []})
    assert allowed == {"future.small@1.0.0"}
    assert body["example"]["steps"][0]["use"] == "future.small@1.0.0"


def test_projection_discards_private_capabilities_samples_and_free_text():
    hidden = "private-fixture-897"
    atoms = [signature("assistant.review_prompt"), signature("ASSISTANT.inbox"),
             signature("public.read", effect="read"), signature("public.write", effect="write"),
             signature("public.send", effect="external"), signature("public.fake", capabilities=["read"]),
             signature("public.invalid", inputs={"invalid port": "int64"}),
             signature("public.bad", output=["string"]), signature("public.inject\nrun"),
             signature("public.sk-" + "x" * 32), signature("public.test", version="latest"),
             signature("public.test", inputs={"n": {"sample": hidden}}), None,
             signature("public.real", sample={"n": hidden}, prompt=hidden, summary=hidden)]
    catalog = {"atoms": atoms, "operators": [
        {"name": "if", "summary": hidden, "sample": hidden, "with": {"when": "bool"}},
        {"name": "retry"}, {"name": ["if"]},
    ]}
    body, allowed = inspect_context("real", catalog)
    assert allowed == {"public.real@1.0.0"}
    assert body["atoms"] == [signature("public.real")]
    assert hidden not in json.dumps(body)
    assert [op["name"] for op in body["operators"]] == ["if"]


def test_no_model_request_for_secret_or_empty_public_catalog(monkeypatch):
    monkeypatch.setattr(loom_planner, "model_call", lambda *_: pytest.fail("requested a model"))
    catalog = {"atoms": [signature("assistant.internal")], "operators": []}
    monkeypatch.setattr(loom_planner.LocalEngine, "catalog", lambda _: catalog)
    with pytest.raises(LoomError, match="invalid_proposal"):
        loom_planner.propose("calculate")
    catalog["atoms"].append(signature("public.real"))
    with pytest.raises(LoomError, match="policy_denied"):
        loom_planner.propose("Bearer " + "a" * 32)
    with pytest.raises(LoomError, match="invalid_input"):
        loom_planner.propose("\ud800")


def test_real_host_catalog_covers_multiple_domains(local_host):
    catalog = local_host.catalog()
    assert any(s["name"].startswith("assistant.") and s["effect"] == "pure" for s in catalog["atoms"])
    for query, expected in (("Прибавь семь дней к дате", "civil.add_days"),
                            ("Сумма в одной валюте", "money.sum"),
                            ("Рассчитай гистограмму", "metrics.histogram"),
                            ("Обрежь картинку PNG", "image.crop_png"),
                            ("Извлеки элементы HTML", "html.select_elements"),
                            ("Покажи список файлов в архиве ZIP", "archive.zip_list"),
                            ("Parse CSV", "csv.decode")):
        body, allowed = inspect_context(query, catalog)
        assert body["atoms"][0]["name"] == expected
        assert all(not k.startswith("assistant.") for k in allowed)
        assert all(s in catalog["atoms"] and s["effect"] == "pure" for s in body["atoms"])
        assert local_host.validate(body["example"])["valid"]


def test_propose_through_real_go_validation_without_reading_samples_or_activating(local_host, monkeypatch):
    monkeypatch.setattr(loom_planner, "template", lambda: pytest.fail("read a sample"))
    monkeypatch.setattr(loom_planner.llm, "chat", lambda *_a, **_kw: pytest.fail("external model"))
    mode = "ok"

    def respond(system, raw):
        body = json.loads(raw)
        assert len((system + raw).encode()) <= 8192
        doc = body["example"]
        step = doc["steps"][0]
        assert step["use"] == "integer.multiply@1.0.0"
        if mode == "version":
            step["use"] = "integer.multiply@9.0.0"
        if mode == "branch":
            step["control"] = {"op": "if", "cases": {"else": "assistant.review_prompt@1.0.0"}}
        if mode == "outside":
            step["use"] = next(s["name"] + "@" + s["version"] for s in local_host.catalog()["atoms"]
                               if s["effect"] == "pure" and not s["name"].startswith("assistant.")
                               and s not in body["atoms"])
        return json.dumps(dict(document=doc, sample={"left": 6, "right": 7}, expected={"result": 42}))

    monkeypatch.setattr(loom_planner, "model_call", respond)
    proposal = loom_planner.propose("Умножь два целых числа")
    result = local_host.call("simulate", document=proposal["document"], input=proposal["sample"], run="test")
    assert result["outputs"] == proposal["expected"] == {"result": 42}
    for mode in ("version", "branch", "outside"):
        with pytest.raises(LoomError, match="invalid_proposal"):
            loom_planner.propose("Умножь два целых числа")
    assert not loom_repo.items("definitions") and not loom_repo.items("runs") and not store.list_tasks()


@pytest.fixture
def execution(local_host, monkeypatch):
    from fastapi.testclient import TestClient
    from server import main

    monkeypatch.setattr(main, "_SKILL_RUN_AT", {})
    monkeypatch.setattr(loom_planner.llm, "chat", lambda *a, **kw: pytest.fail("model invoked"))
    store.ensure_skill("review", context="Run with explicit inputs")
    client = TestClient(main.app, base_url="http://127.0.0.1")
    return client, "/api/atomloom/select-execution", dict(skill="review", rev=0, inputs={})


def test_selection_uses_only_the_authorized_pin_and_measured_time(execution, monkeypatch):
    from tests.test_atomloom import fixture, publish

    client, url, request = execution
    definition = publish()
    publish("hybrid-review")
    assert client.post(url, json=request).json()["mode"] == "agent"
    task = store.run_skill("review")
    assert task["status"] == "open" and not task.get("formula_pin")
    assert not loom_repo.items("runs")
    store.ensure_skill("compare", context="Compare")
    pin = loom_repo.bind("compare", definition["id"], 1, {}, fixture("input"), 0)
    request.update(skill="compare", rev=pin["rev"])
    assert client.post(url, json=dict(request, rev=0)).status_code == 409
    assert client.post(url, json=dict(request, allow_hybrid=True)).status_code == 422
    assert client.post(url, json=request, headers={"x-assistant-agent": "codex"}).status_code == 403
    with monkeypatch.context() as patch:
        patch.setattr(loom_repo, "items", lambda *_: pytest.fail("scanned global history"))
        initial = client.post(url, json=request).json()
        assert initial["mode"] == "formula" and initial["risk"] == "pure"
        assert initial["confidence"] == "high" and initial["model_calls_limit"] == 0
        assert initial["median_elapsed_ms"] is None and initial["quality"]["runs"] == 0
        done = store.run_skill("compare")
        measured = client.post(url, json=request).json()
    run, = loom_repo.items("runs")
    assert run["task"] == done["id"] and run["mode"] == initial["mode"]
    assert measured["median_elapsed_ms"] == run["elapsed_ms"]
    assert measured["quality"] == dict(runs=1, checked=1, matched_reference=1, wrong=0)
    assert "inputs" not in measured and "outputs" not in measured


def test_selection_hybrid_waits_for_permission_and_does_not_infer_a_price(execution):
    from tests.test_atomloom import publish

    client, url, request = execution
    definition = publish("hybrid-review")
    data = {"text": "private material"}
    pin = loom_repo.bind("review", definition["id"], 1, {}, data, 0, allow_hybrid=True)
    request["rev"] = pin["rev"]
    decision = client.post(url, json=request).json()
    assert decision["mode"] == "hybrid" and decision["model_calls_limit"] == 1
    assert decision["risk"] == "model" and data["text"] not in json.dumps(decision)
    v = definition["versions"][0]
    limited = loom_planner.choose_execution(pin, definition, v, data, task={"id": "test", "max_cost_tier": 0})
    assert limited["mode"] == "wait_owner" and limited["reason"] == "cost_unknown"
    assert not store.list_tasks()
    task = store.run_skill("review")
    assert task["status"] == "waits_owner"
    run, = loom_repo.items("runs")
    assert run["mode"] == "hybrid" and run["models"] == 0
    changed = loom_repo.save("skills", dict(pin, allow_hybrid=False))
    decision = client.post(url, json=dict(request, rev=changed["rev"])).json()
    assert decision["mode"] == "wait_owner" and decision["reason"] == "scope_changed"
    with pytest.raises(ValueError, match="разрешения"):
        store.run_skill("review")
    assert len(store.list_tasks()) == 1


def test_wrong_answer_requires_review_only_for_the_affected_version(execution, monkeypatch):
    from tests.test_atomloom import fixture, publish

    client, url, request = execution
    definition = publish()
    pin = loom_repo.bind("review", definition["id"], 1, {}, fixture("input"), 0)
    call = loom_planner.LocalEngine.call

    def bad_answer(engine, action, **kwargs):
        result = call(engine, action, **kwargs)
        if action == "run":
            result["outputs"]["count"] += 1
        return result

    with monkeypatch.context() as patch:
        patch.setattr(loom_planner.LocalEngine, "call", bad_answer)
        assert store.run_skill("review")["status"] == "blocked"
    decision = client.post(url, json=dict(request, rev=pin["rev"])).json()
    assert decision["mode"] == "wait_owner" and decision["reason"] == "low_confidence"
    assert decision["quality"]["wrong"] == 1
    with pytest.raises(ValueError, match="эталоном"):
        store.run_skill("review")
    assert len(store.list_tasks()) == 1 and not store.list_tasks(status="open")
    nxt = publish(rev=definition["rev"])
    new_pin = loom_repo.bind("review", nxt["id"], 2, {}, fixture("input"), pin["rev"])
    decision = client.post(url, json=dict(request, rev=new_pin["rev"])).json()
    assert decision["mode"] == "formula" and not decision["quality"]["runs"]
    assert store.run_skill("review")["status"] == "done"


@pytest.mark.parametrize("confirmed", [False, True])
def test_selection_never_replays_an_external_action_through_a_new_route(execution, confirmed):
    from server import checkpoints, leases, loom, queue_service
    from tests.test_atomloom import fixture, publish

    task = store.run_skill("review")
    tid = task["id"]
    lease = leases.claim(tid, "fastpath")
    checkpoints.record(tid, lease["run_id"], "transfer", phase="before", idempotency_key="transfer-1")
    if confirmed:
        checkpoints.record(tid, lease["run_id"], "transfer", phase="verify", idempotency_key="transfer-1",
                           verified=True, postcondition="Recorded")
    assert queue_service.finish_fastpath(tid, status="open", result="interrupted")
    task = store.read_task(tid)
    assert loom_planner.choose_execution(None, task=task)["mode"] == "wait_owner"
    d = publish()
    loom_repo.bind("review", d["id"], 1, {}, fixture("input"), 0)
    assert loom.run_bound(task)
    assert store.read_task(tid)["status"] == "blocked"
    assert not loom_repo.items("runs") and not leases.info(tid)


def test_ordinary_skill_no_host_or_history_and_no_implicit_attachment(execution, monkeypatch):
    from server import loom

    def unexpected(*args, **kwargs):
        pytest.fail("ordinary skill accessed AtomLoom history or transport")

    monkeypatch.setattr(loom_planner, "_observations", unexpected)
    monkeypatch.setattr(loom_repo, "items", unexpected)
    monkeypatch.setattr(loom_planner.LocalEngine, "call", unexpected)
    monkeypatch.setattr(loom, "choose_execution", unexpected)
    monkeypatch.setenv("ASSISTANT_ATOMLOOM", "0")
    task = store.run_skill("review")
    assert task["status"] == "open" and not task.get("formula_pin") and not task.get("loom_run")


def test_selection_observes_skill_end_time_and_ignores_old_versions(execution, monkeypatch):
    from datetime import datetime, timedelta, timezone
    from tests.test_atomloom import fixture, publish

    client, url, request = execution
    d = publish()
    pin = loom_repo.bind("review", d["id"], 1, {}, fixture("input"), 0)
    task = store.run_skill("review")
    original = loom_repo.get("runs", task["loom_run"])
    monkeypatch.setattr(store, "skill_active_until", lambda _: datetime.now(timezone.utc) - timedelta(seconds=1))
    denied = client.post(url, json=dict(request, rev=pin["rev"])).json()
    assert denied["mode"] == "wait_owner" and denied["reason"] == "time_limit"
    with pytest.raises(ValueError, match="Срок действия"):
        store.run_skill("review")
    publish(rev=d["rev"])
    old = client.get("/api/atomloom/saved/runs/" + original["id"]).json()
    assert old["version"] == 1 and old["hash"] == original["hash"]
    assert loom_repo.items("runs") == [original]


def test_selection_refuses_to_route_managed_inbox_through_normal_skill(inbox_flow):
    auto, _, _, state, _ = inbox_flow
    pin = loom_repo.get("skills", loom_repo.key(auto.SKILL))
    decision = loom_planner.explain_execution(auto.SKILL, pin["rev"], {})
    assert decision["mode"] == "wait_owner" and decision["reason"] == "inbox_event_required"
    assert not state["calls"] and not store.list_tasks() and not loom_repo.items("runs")
