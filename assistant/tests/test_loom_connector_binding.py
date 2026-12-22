"""Connector resolution uses only isolated synthetic storage. No host is started."""
from copy import deepcopy

import pytest

from server import config, loom_blocks, loom_connectors as deps, loom_repo as repo
from server.loom_client import LocalEngine, LoomError
from server.loom_connector_examples import examples


@pytest.fixture(autouse=True)
def isolated(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "STATE", tmp_path)
    monkeypatch.setattr(config, "EVAL_REPLAY", True)
    monkeypatch.setattr(LocalEngine, "_request", lambda *a, **kw: pytest.fail("unexpected host call"))


def test_legacy_block_uses_the_same_group_for_display_and_resolution():
    doc = dict(schema=1, name="clean", inputs={"line": "string"},
               steps=[{"id": "trim", "use": "text.trim@1.0.0", "with": {"text": {"ref": "inputs.line"}}}],
               outputs={"text": {"ref": "steps.trim"}})
    version = dict(version=1, title="Trim", document=doc, presentation={}, outputs={"text": "string"}, hash="a"*64)
    record = repo.save("blocks", dict(id="clean", versions=[version]))
    visible, = loom_blocks.inventory()
    link = dict(name="clean", version=1, steps={"trim": "trim"})
    (pin, _), = deps.resolve(doc, [link])
    assert pin["config"] == deps._config(link, visible)
    assert repo.get("blocks", "clean") == record


def test_an_updated_builtin_cannot_impersonate_a_saved_copy(monkeypatch):
    original = next(b for b in examples() if b["name"] == "demo-chatzone-get-post")
    doc = deepcopy(original["document"])
    link = dict(name=original["name"], version=1, steps={s["id"]: s["id"] for s in doc["steps"]})
    saved = dict(name=link["name"], hash="b"*64, config=deps._config(link, original))
    version = dict(document=doc, connectors=[link], connector_pins=[saved])
    assert deps.fields(version)["dependencies"] == [(saved, doc)]
    changed = deepcopy(original)
    changed["document"]["steps"][1]["with"]["left"] = {"value": "/new/path/"}
    monkeypatch.setattr(deps, "_block", lambda *_: changed)
    with pytest.raises(LoomError, match="connector_mismatch"):
        deps.fields(version)


@pytest.mark.parametrize("pins", [None, [], [None], [{}], [{"hash": "not-a-plan"}]])
def test_invalid_saved_pin_never_triggers_an_unpinned_compile(pins):
    block = next(b for b in examples() if b["name"] == "demo-chatzone-get-post")
    doc = block["document"]
    link = dict(name=block["name"], version=1, steps={s["id"]: s["id"] for s in doc["steps"]})
    with pytest.raises(LoomError, match="version_drift"):
        deps.fields(dict(document=doc, connectors=[link], connector_pins=pins))


def test_legacy_connection_requires_an_exact_pin_not_a_system_name(monkeypatch):
    profile = dict(kind="custom", profile="a"*64, revision="b"*64)
    monkeypatch.setattr(deps, "_profiles", lambda: [({}, profile)])
    link = dict(connection=profile["profile"])
    pin = dict(id=profile["profile"], revision=profile["revision"])
    for label in ("Почта", "Other"):
        block = dict(connector=label)
        assert deps._config(link, block, {"config": pin}) == pin
        for config in [None, [], {}, {"id": "c"*64}]:
            with pytest.raises(LoomError, match="connection_unavailable"):
                deps._config(link, block, {"config": config})
        with pytest.raises(LoomError, match="connection_unavailable"):
            deps._config(link, dict(block, connection_kind="smtp"), {"config": pin})


def test_recorded_action_must_consume_the_copy_without_crossing_another_copy():
    nodes = {"a": {}, "wrap": {"with": {"object": {"ref": "steps.a"}}},
             "forward": {"with": {"value": {"ref": "steps.wrap"}}},
             "wait": {"depends_on": ["a"]}, "other": {"with": {"value": {"ref": "steps.a"}}},
             "alias": {"with": {"value": {"ref": "steps.other"}}}}
    nodes["joint"] = {"with": {"one": {"ref": "steps.a"}, "two": {"ref": "steps.alias"}}}
    nodes["broken"] = {"with": {"one": {"ref": "steps.a"}, "two": {"ref": "steps.missing"}}}
    for step in ("a", "wrap", "forward"):
        assert deps._action_source(step, nodes, {"a", "other"}, {"a": "source"}) == "source"
    for step in ("wait", "missing", "other", "alias", "joint", "broken"):
        assert deps._action_source(step, nodes, {"a", "other"}, {"a": "source"}) is None


def test_journal_uses_only_unambiguous_exported_values_even_for_skips():
    """The same insertion may feed several actions. Another copy must stay distinct."""
    def trim(step, ref):
        return {"id": step, "use": "text.trim@1.0.0", "with": {"text": {"ref": ref}}}
    doc = dict(schema=1, name="code", inputs={"line": "string"},
               steps=[trim("private", "inputs.line"), trim("result", "steps.private")],
               outputs={"code": {"ref": "steps.result"}})
    repo.save("blocks", dict(id="code", versions=[dict(version=1, document=doc)]))
    links = [dict(name="code", version=1, steps={"private": k, "result": k+"_out"}) for k in ("a", "b")]
    steps = [trim("a", "inputs.line"), trim("a_out", "steps.a"),
             trim("b", "inputs.line"), trim("b_out", "steps.b"),
             trim("send", "steps.a_out"), trim("retry", "steps.send"),
             trim("internal", "steps.a"), dict(trim("order", "inputs.line"), depends_on=["a_out"]),
             dict(id="mix", use="text.concat@1.0.0",
                  **{"with": {"left": {"ref": "steps.a_out"}, "right": {"ref": "steps.b_out"}}})]
    v = dict(version=1, status="archived", plan={"hash": "plan"}, document={"steps": steps}, connectors=links)
    repo.save("definitions", dict(id="scan", versions=[v]))
    call = dict(name="code", version=1, title="Code", connector="Reader")
    invalid = ["a", "internal", "order", "mix", "unknown"]
    calls = [dict(call, step=step) for step in ["send", *invalid]]
    calls.append(dict(call, step="b_out", version=True))
    skipped = {step: "existing" for step in ["retry", *invalid]}
    trace = [dict(step=c["step"], method="GET", target="/item", status="200") for c in calls]
    trace += [dict(step=s, method="SKIP", target="/item", status="existing") for s in skipped]
    repo.save("runs", dict(id="journal", task="local", name="scan", version=1, hash="plan",
                            status="succeeded", connector_calls=calls, skipped=skipped, execution_trace=trace))
    record, = deps.activity("code", 1)["runs"]
    assert record["connector_calls"] == [dict(call, step="send")]
    assert record["skipped"] == {"retry": "existing"}
    assert [(e["step"], e["method"]) for e in record["execution_trace"]] == [("send", "GET"), ("retry", "SKIP")]
    # Filtering first could assign one trace to two different connector versions.
    send = calls[0]
    for other in [dict(send, version=2), dict(send, version=True), dict(send, name="copy"), dict(send, title="changed")]:
        for items in ([send, other, send], [other, send, other]):
            row = repo.get("runs", "journal")
            repo.save("runs", dict(row, connector_calls=items, skipped={"send": "existing"}))
            assert deps.activity("code", 1)["runs"] == []
    row = repo.get("runs", "journal")
    repo.save("runs", dict(row, connector_calls=[send, send], skipped={}, execution_trace=[trace[0], trace[0]]))
    record, = deps.activity("code", 1)["runs"]
    assert record["connector_calls"] == [send]
    assert record["execution_trace"] == [trace[0], trace[0]]
