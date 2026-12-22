"""Reusable formula blocks never execute or inherit a private host's authority."""
from concurrent.futures import ThreadPoolExecutor
from copy import deepcopy
from threading import Barrier

import pytest
from fastapi.testclient import TestClient

from server import config, loom_blocks as blocks, loom_repo as repo
from server.loom_client import LocalEngine, LoomError
from tests.test_atomloom import local_host as local_host


@pytest.fixture(autouse=True)
def isolated(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "STATE", tmp_path)


def block():
    return {
        "title": "Подготовить текст", "rev": 0,
        "presentation": {"inputs": {"text": "Исходный текст"},
                         "steps": {"clean": {"title": "Убрать пробелы"}},
                         "outputs": {"result": "Готовый текст"}},
        "document": {"schema": 1, "name": "prepare-text", "inputs": {"text": "string"},
                     "steps": [{"id": "clean", "use": "text.trim@1.0.0",
                                "with": {"text": {"ref": "inputs.text"}, "when": {"value": True}},
                                "control": {"op": "if", "cases": {"else": "text.lower@1.0.0"}}}],
                     "outputs": {"result": {"ref": "steps.clean"}}},
    }


def explain(self, action, *, document):
    assert action == "validate"
    step = document["steps"][0]

    def spec(key):
        name, version = key.split("@")
        return {"name": name, "version": version, "effect": "pure"}

    targets = {"main": spec(step["use"]), "else": spec(step["control"]["cases"]["else"])}
    return {"name": document["name"], "inputs": document["inputs"], "valid": True, "inputs_checked": False,
            "origins": {"text.trim@1.0.0": "library", "text.lower@1.0.0": "library"},
            "plan": {"hash": "a" * 64, "outputs": {"result": "string"},
                     "nodes": [{"id": "clean", "atom": spec(step["use"]), "targets": targets}]}}


def test_pinned_versions_and_lost_reply(local_host, monkeypatch):
    payload = block()
    pin = local_host.call("explain", document=payload["document"])["plan"]["hash"]
    original = blocks.save(payload)
    assert original == dict(payload, rev=1, version=1, name="prepare-text", connector="Мои формулы",
                            hash=pin, outputs={"result": "string"})
    assert blocks.inventory() == [original]
    revised = deepcopy(payload)
    revised.update(rev=1, title="Изменить текст")
    revised["presentation"]["steps"]["clean"]["description"] = "Сохранить исходный регистр."
    second = blocks.save(revised)
    assert second == dict(revised, rev=2, version=2, name="prepare-text", connector="Мои формулы",
                          hash=pin, outputs={"result": "string"})
    monkeypatch.setattr(LocalEngine, "call", lambda *a, **kw: pytest.fail("unexpected host call"))
    assert blocks.save(revised) == blocks.save(dict(revised, rev=2)) == second
    with pytest.raises(LoomError, match="stale"):
        blocks.save(payload)
    with pytest.raises(LoomError, match="stale"):
        blocks.save(dict(revised, rev=3))
    changed_type = deepcopy(revised)
    changed_type["document"]["steps"][0]["with"]["when"]["value"] = 1
    with pytest.raises(LoomError, match="stale"):
        blocks.save(changed_type)
    assert blocks.inventory() == [second, dict(original, rev=2)]
    saved = repo.get("blocks", "prepare-text")
    assert all(set(v) == {"version", "connector", "title", "document", "presentation", "hash", "outputs"}
               for v in saved["versions"])
    assert not any(repo.items(kind) for kind in ("runs", "skills", "definitions", "effects"))


def test_connector_is_versioned_and_groups_independent_formulas(local_host):
    from server.main import app

    client = TestClient(app, base_url="http://127.0.0.1")
    base = "/api/atomloom"

    def save(payload):
        response = client.post(base + "/save-block", json=payload)
        assert response.status_code == 200, response.text
        return response.json()

    first = dict(block(), connector="  Документы  ")
    second = dict(block(), connector="Документы", title="Привести к нижнему регистру")
    second["document"]["name"] = "lower"
    second["document"]["steps"][0]["use"] = "text.lower@1.0.0"
    one, other = save(first), save(second)
    assert one["connector"] == other["connector"] == "Документы"
    assert one["rev"] == other["rev"] == 1
    moved = dict(first, connector="Сообщения", rev=1)
    assert client.post(base + "/save-block", json=dict(moved, rev=0)).status_code == 409
    latest = save(moved)
    assert latest["connector"] == "Сообщения" and latest["hash"] == one["hash"]
    assert save(moved) == latest and latest["version"] == latest["rev"] == 2
    records = [r for r in client.get(base + "/blocks").json() if not r.get("builtin")]
    assert len(records) == 3
    assert latest in records and dict(one, rev=2) in records and other in records


def test_existing_records_default_to_personal_group_without_rewriting(monkeypatch):
    payload = block()
    version = dict(document=payload["document"], presentation=payload["presentation"], title=payload["title"],
                   version=1, hash="1" * 64, outputs={"result": "string"})
    record = repo.save("blocks", {"id": "prepare-text", "versions": [version]})
    monkeypatch.setattr(LocalEngine, "call", lambda *a, **kw: pytest.fail("unexpected host call"))
    previous, = blocks.inventory()
    assert previous["connector"] == "Мои формулы"
    assert blocks.save(payload) == blocks.save(dict(payload, connector="Мои формулы")) == previous
    assert repo.get("blocks", "prepare-text") == record


def test_connector_label_is_bounded_and_single_line(monkeypatch):
    monkeypatch.setattr(LocalEngine, "call", lambda *a, **kw: pytest.fail("unexpected host call"))
    for group in (None, 1, [], "", " ", "a" * 81, "ab\n", "a\x00b", "a\x7fb", "x\u202ey", "x\u2028y"):
        with pytest.raises(LoomError, match="invalid_input") as error:
            blocks.save(dict(block(), connector=group))
        assert error.value.node == "connector"
    monkeypatch.setattr(LocalEngine, "call", explain)
    assert blocks.save(dict(block(), connector="я" * 80))["connector"] == "я" * 80


def test_real_compiler_rejects_bad_references_and_private_operations(local_host):
    payload = block()
    payload["document"]["steps"][0]["with"]["text"] = {"ref": "steps.missing"}
    with pytest.raises(LoomError) as error:
        blocks.save(payload)
    assert error.value.stage == "compile"
    for key, args in (
        ("assistant.match_channel", {"event": {}, "policy": {}}),
        ("browser.open", {"url": "https://example.invalid", "browser": "Safari", "example": False, "when": False}),
    ):
        payload = block()
        payload["document"]["steps"] = [{"id": "clean", "use": key + "@1.0.0",
                                        "with": {k: {"value": v} for k, v in args.items()}}]
        with pytest.raises(LoomError, match="policy_denied"):
            blocks.save(payload)
    assert blocks.inventory() == []


@pytest.mark.parametrize("change", ["private", "effect", "capability", "nested", "missing", "unexpected"])
def test_hidden_branch_is_checked_even_when_the_main_atom_is_pure(monkeypatch, change):
    payload = block()
    if change == "private":
        payload["document"]["steps"][0]["control"]["cases"]["else"] = "assistant.match_channel@1.0.0"

    def altered(*args, **kwargs):
        result = explain(*args, **kwargs)
        node = result["plan"]["nodes"][0]
        target = node["targets"]["else"]
        if change == "effect":
            target["effect"] = "write"
        elif change == "capability":
            target["capabilities"] = ["private.read"]
        elif change == "nested":
            node["plans"] = {"else": "b" * 64}
        elif change == "missing":
            del node["targets"]["else"]
        elif change == "unexpected":
            node["targets"]["other"] = target
        return result

    monkeypatch.setattr(LocalEngine, "call", altered)
    with pytest.raises(LoomError, match="policy_denied"):
        blocks.save(payload)
    assert not repo.items("blocks")


def test_strict_fields_size_and_presentation(monkeypatch):
    payload = block()
    monkeypatch.setattr(LocalEngine, "call", lambda *a, **kw: pytest.fail("unexpected host call"))
    for key in payload:
        with pytest.raises(LoomError, match="invalid_input"):
            blocks.save({k: v for k, v in payload.items() if k != key})
    for key in ("sample", "expected", "mapping", "run", "capabilities", "grant", "hash", "version"):
        with pytest.raises(LoomError, match="invalid_input"):
            blocks.save(dict(payload, **{key: {}}))
    for patch in ({"title": " "}, {"title": "x" * 161}, {"rev": False}, {"rev": -1},
                  {"document": dict(payload["document"], schema=True)},
                  {"document": dict(payload["document"], name="../escape")}):
        with pytest.raises(LoomError, match="invalid_input"):
            blocks.save(dict(payload, **patch))
    oversized = deepcopy(payload)
    oversized["document"]["steps"][0]["with"]["text"] = {"value": "я" * (blocks.DOCUMENT_BYTES // 2)}
    with pytest.raises(LoomError, match="limit"):
        blocks.save(oversized)
    monkeypatch.setattr(LocalEngine, "call", explain)
    for labels in ({"steps": {"unknown": {}}}, {"steps": {"clean": {"use": "change"}}},
                   {"inputs": {"text": "x" * 161}}, {"outputs": {"absent": "value"}}):
        with pytest.raises(LoomError, match="invalid_presentation"):
            blocks.save(dict(payload, presentation=labels))
    first = blocks.save(payload)
    monkeypatch.setattr(blocks, "HISTORY_BYTES", 1)
    with pytest.raises(LoomError, match="limit"):
        blocks.save(dict(payload, title="Another", rev=1))
    assert blocks.inventory() == [first]


@pytest.mark.parametrize("same", [True, False])
def test_concurrent_edits_are_idempotent_or_conflict(monkeypatch, same):
    barrier = Barrier(2, timeout=5)

    def synchronized(*args, **kwargs):
        preview = explain(*args, **kwargs)
        barrier.wait()
        return preview

    monkeypatch.setattr(LocalEngine, "call", synchronized)
    a, b = block(), block()
    if not same:
        b["title"] = "Другой вариант"
    with ThreadPoolExecutor(max_workers=2) as pool:
        attempts = [pool.submit(blocks.save, data) for data in (a, b)]
    errors = [f.exception() for f in attempts if f.exception()]
    if same:
        assert not errors and attempts[0].result() == attempts[1].result()
    else:
        assert len(errors) == 1 and isinstance(errors[0], LoomError) and errors[0].code == "stale"
    saved, = blocks.inventory()
    assert saved["rev"] == saved["version"] == 1


def test_connection_type_is_versioned_independently_of_system_label(local_host):
    from server import loom_connectors
    payload = dict(block(), connector="Почта")
    first = blocks.save(payload)
    assert "connection_kind" not in first
    with pytest.raises(LoomError, match="connection_unavailable"):
        loom_connectors._config(dict(connection="a" * 64), first)
    for kind in ["other", {"password": "not-a-profile"}, None]:
        with pytest.raises(LoomError, match="invalid_input"):
            blocks.save(dict(payload, rev=1, connection_kind=kind))
    second = blocks.save(dict(payload, rev=1, connector="Reports", connection_kind="smtp"))
    assert second["connection_kind"] == "smtp" and second["version"] == 2
    assert second["hash"] == first["hash"]
    assert blocks.inventory() == [second, dict(first, rev=2)]
    third = blocks.save(dict(payload, rev=2, connector="Reports"))
    assert third["version"] == 3 and "connection_kind" not in third


def test_compiler_origins_decide_public_status_even_for_misleading_names(monkeypatch):
    payload = block()
    preview = explain(None, "validate", document=payload["document"])
    monkeypatch.setattr(LocalEngine, "call", lambda *a, **kw: preview)
    for key in ("text.trim@1.0.0", "text.lower@1.0.0"):
        preview["origins"][key] = "assistant"
        with pytest.raises(LoomError, match="policy_denied"):
            blocks.save(payload)
        preview["origins"][key] = "library"
    del preview["origins"]
    with pytest.raises(LoomError, match="host_upgrade_required"):
        blocks.save(payload)
    assert not blocks.inventory()
