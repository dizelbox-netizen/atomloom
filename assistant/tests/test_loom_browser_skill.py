"""Browser documents on a private host. No driver, grants, network or worker queue."""
from copy import deepcopy
from uuid import uuid4

import pytest
from fastapi.testclient import TestClient

from server import config, loom_api, loom_browser, loom_repo as repo, store
from server.loom_client import LocalEngine, LoomError
from tests.test_atomloom import local_host as local_host


SKILL = "independent-review"


@pytest.fixture
def offline(local_host, monkeypatch):
    """Even a code path that creates a task and immediately removes it must fail."""
    monkeypatch.setattr(config, "EVAL_REPLAY", False)
    monkeypatch.setattr(config, "DEMO_FORMULA_SKILLS", set())
    calls = []
    call = LocalEngine.call

    def inspect(self, action, **fields):
        assert action in {"browser_profiles", "browser_plan", "browser_replay", "browser_check"}, action
        calls.append(action)
        return call(self, action, **fields)

    def forbidden(*args, **kwargs):
        pytest.fail("a preview or a denied launch tried to create a task")

    monkeypatch.setattr(LocalEngine, "call", inspect)
    monkeypatch.setattr(store, "create_task", forbidden)
    store.ensure_skill(SKILL, context="Проверить переданную ссылку")
    store.update_skill(SKILL, inputs=[dict(name="target", type="string", required=True)])
    yield calls
    assert not store.list_tasks() and not repo.items("runs")
    assert not any(config.LEASES.iterdir()) and not any(config.RESULTS.iterdir())
    assert not (config.SKILLS / SKILL / "runs.jsonl").exists()


def draft(name="finish-item"):
    example, = (row for row in loom_browser.profiles()["examples"] if row["document"]["name"] == name)
    return dict(document=example["document"], sample=example["sample"], expected=example["expected"],
                rev=0, browser={"replay": example["replay"]}, save_id=str(uuid4()))


def publish(data):
    definition = loom_api.dispatch("draft", data)
    assert definition["versions"][0]["browser"] == data["browser"]
    assert definition["active"] is None
    for action in ("test", "approve", "publish"):
        definition = loom_api.dispatch("version", dict(name=definition["id"], version=1, action=action,
                                                       rev=definition["rev"]))
    assert definition["active"] == 1 and definition["versions"][0]["status"] == "published"
    field = "page_url" if "page_url" in data["sample"] else "url"
    return dict(name=definition["id"], skill=SKILL, version=1, rev=0, mapping={field: "target"},
                defaults={k: v for k, v in data["sample"].items() if k != field})


def bind(data):
    binding = loom_api.dispatch("bind", publish(data))
    pin = {k: binding[k] for k in ("name", "version", "hash")}
    field, = binding["mapping"]
    params = dict(skill=SKILL, rev=binding["rev"], inputs={"target": data["sample"][field]})
    return pin, params


@pytest.mark.parametrize("name", ["finish-item", "review-merge-request"])
def test_published_document_replays_bound_inputs_without_live_authority(offline, name):
    data = draft(name)
    pin, params = bind(data)
    saved = loom_api.saved_formula("skills", SKILL)
    assert saved["document"] == data["document"] and saved["hash"] == pin["hash"]
    order = [n["id"] for n in saved["plan"]["nodes"]]
    simulation = loom_api.dispatch("simulate", dict(saved=pin, sample=data["sample"]))
    preview = loom_api.dispatch("try-binding", params)
    for result in (simulation, preview):
        assert result["status"] == "succeeded" and result["mode"] == "replay" and result["preview_only"]
        assert result["hash"] == pin["hash"] and result["steps"] == order
        assert result["completed"] == result["total"] == len(order)
        assert result["outputs"] == data["expected"] and result["delivery"] == "simulated"
        assert result["checks"]["ready"] is True and "task" not in result
    assert preview["inputs"] == data["sample"] and preview["execution"]["mode"] == "preview"
    assert preview["scope_sha256"] == simulation["scope_sha256"]
    url = params["inputs"]["target"]
    changed = url.removesuffix("/42") + "/43" if name == "review-merge-request" else url + "/other"
    actual = loom_api.dispatch("try-binding", dict(params, inputs={"target": changed}))
    assert actual["hash"] == pin["hash"] and actual["scope_sha256"] != preview["scope_sha256"]
    assert actual["actions"][0]["url"] == changed and actual["mode"] == "replay"
    if name == "review-merge-request":
        click, = (a for a in actual["actions"] if a["op"] == "click")
        assert click["step"] == "submit" and click["text"] == "Approve" and click["url"] == changed
        assert actual["checks"]["enabled"] is False and actual["delivery"] == "skipped"
        assert actual["outputs"]["verified"] is False
    assert "browser_check" not in offline
    decision = loom_api.dispatch("select-execution", params)
    assert (decision["mode"], decision["reason"]) == ("wait_owner", "browser_grant_required")
    assert "browser_check" in offline


def test_existing_approval_in_example_is_not_a_receipt_for_a_real_click(offline):
    data = draft("review-merge-request")
    observations = data["browser"]["replay"]
    observations["previous"] = observations["approval"]
    data["expected"].update(eligible=False, already_approved=True, delivery="skipped")
    _, params = bind(data)
    result = loom_api.dispatch("try-binding", params)
    assert result["outputs"] == data["expected"] and result["outputs"]["verified"] is True
    assert result["mode"] == "replay" and result["preview_only"] and result["delivery"] == "skipped"
    assert result["checks"]["enabled"] is False and "browser_check" not in offline


def test_draft_rejects_invalid_observations_hybrid_and_outside_authority(offline):
    data = draft()
    fixtures = data["browser"]
    for patch in [
        {"browser": None}, {"browser": {}}, {"browser": {"replay": []}},
        {"browser": dict(fixtures, driver="local")}, {"browser": dict(fixtures, live=True)},
        {"browser": dict(fixtures, token="ignored")}, {"browser": dict(fixtures, scope={})},
        {"browser": {"replay": {"ready": 1, "check": True}}},
        {"browser": {"replay": {"ready": "yes", "check": True}}},
        {"browser": {"replay": {"ready": True}}},
        {"browser": {"replay": dict(fixtures["replay"], extra=True)}},
        {"expected": dict(data["expected"], verified=1)}, {"expected": dict(data["expected"], verified=False)},
        {"connectors": [{"name": "external"}]}, {"http": {"reads": []}}, {"hybrid": True}, {"driver": "local"},
    ]:
        with pytest.raises(LoomError):
            loom_api.dispatch("draft", {**data, **patch})
    assert not repo.items("definitions")


def test_save_receipt_and_test_evidence_cover_replay(offline):
    data = draft()
    saved = loom_api.dispatch("draft", data)
    assert loom_api.dispatch("draft", data) == saved
    changed = deepcopy(data)
    changed["browser"]["replay"]["ready"] = False
    with pytest.raises(LoomError, match="conflict"):
        loom_api.dispatch("draft", changed)
    changed.update(rev=saved["rev"], save_id=str(uuid4()))
    second = loom_api.dispatch("draft", changed)
    assert second["versions"][0]["evidence"] != second["versions"][1]["evidence"]
    with pytest.raises(LoomError, match="verification_failed"):
        repo.revise(second["id"], 2, second["rev"], "test")
    assert repo.get("definitions", saved["id"])["versions"][1]["status"] == "draft"


@pytest.mark.parametrize("change", ["replay", "document"])
def test_pinned_preview_rejects_overrides_stale_binding_and_damaged_version(offline, change):
    data = draft()
    pin, params = bind(data)
    simulation = dict(saved=pin, sample=data["sample"])
    for patch in [{"saved": dict(pin, hash="f" * 64)}, {"saved": dict(pin, version=2)},
                  {"document": data["document"]}, {"browser": data["browser"]}, {"replay": {}}, {"live": True}]:
        with pytest.raises(LoomError):
            loom_api.dispatch("simulate", {**simulation, **patch})
    for patch in [{"rev": 0}, {"inputs": {}}, {"inputs": {"target": 42}}, {"inputs": {"target": "file:///tmp"}},
                  {"inputs": dict(params["inputs"], driver="local")}, {"browser": data["browser"]}]:
        with pytest.raises(LoomError):
            loom_api.dispatch("try-binding", {**params, **patch})
    definition = repo.get("definitions", pin["name"])
    # A well-formed repository checksum alone does not establish publication evidence.
    version = definition["versions"][0]
    if change == "replay":
        version["browser"]["replay"]["ready"] = False
    else:
        version["document"]["steps"][-1]["with"]["selector"]["value"] = "#other"
    repo.save("definitions", definition)
    with pytest.raises(LoomError):
        loom_api.dispatch("simulate", simulation)
    with pytest.raises(LoomError):
        loom_api.dispatch("try-binding", params)
    with pytest.raises(ValueError):
        store.run_skill(SKILL, inputs=params["inputs"])


def test_ungranted_formula_cannot_fall_back_to_a_task_or_use_another_entrypoint(offline, monkeypatch):
    from server import main

    monkeypatch.setattr(main, "_SKILL_RUN_AT", {})
    api = TestClient(main.app, base_url="http://127.0.0.1")
    data = draft()
    pin, params = bind(data)
    for action in ("run", "event"):
        body = dict(name=pin["name"], version=1, command=action, inputs=data["sample"])
        response = api.post("/api/atomloom/" + action, json=body)
        assert response.status_code == 403 and response.json()["detail"]["code"] == "policy_denied"
    path = f"/api/skills/{SKILL}/run"
    body = dict(inputs=params["inputs"], force=True)
    assert api.post(path, json=body).status_code == 400
    assert "browser_check" in offline
    assert api.post(path, json=body, headers={"X-Assistant-Agent": "codex"}).status_code == 403
    for extra in ({}, dict(trigger="schedule", schedule_occurrence="once"), dict(trigger="custom"),
                  dict(inbox_event={"data": {"item_id": "synthetic"}}), dict(context_links=["item"])):
        with pytest.raises(ValueError):
            store.run_skill(SKILL, inputs=params["inputs"], **extra)
    monkeypatch.setattr(config, "EVAL_REPLAY", True)
    for demo in (set(), {SKILL}):
        monkeypatch.setattr(config, "DEMO_FORMULA_SKILLS", demo)
        assert api.post(path, json=body).status_code == 400


def test_only_manual_nonhybrid_skill_may_bind(offline):
    binding = publish(draft())
    with pytest.raises(LoomError):
        loom_api.dispatch("bind", dict(binding, hybrid=True))
    store.update_skill(SKILL, run_mode="schedule", schedule_text="*/5 * * * *",
                              inputs=[dict(name="target", type="string", required=True, default="https://example.invalid/item")])
    with pytest.raises(LoomError):
        loom_api.dispatch("bind", binding)
    # Event-only is a template property, not an editable skill setting.
    template = config.SKILLS / SKILL / "skill.md"
    meta, text = store._parse_frontmatter(template.read_text(encoding="utf-8"))
    meta.update(run_mode="manual", settings={"event_only": True})
    template.write_text(store._dump_frontmatter(meta) + "\n" + text, encoding="utf-8")
    with pytest.raises(LoomError):
        loom_api.dispatch("bind", binding)
    assert not repo.items("skills")


@pytest.mark.parametrize("change", ["schedule", "binding"])
def test_concurrent_edit_invalidates_preview(offline, monkeypatch, change):
    _, params = bind(draft())
    call = LocalEngine.call

    def edited(self, action, **fields):
        result = call(self, action, **fields)
        if action == "browser_replay":
            if change == "schedule":
                store.update_skill(SKILL, run_mode="schedule", schedule_text="*/5 * * * *",
                              inputs=[dict(name="target", type="string", required=True, default="https://example.invalid/item")])
            else:
                binding = repo.get("skills", repo.key(SKILL))
                binding["defaults"]["label"] = "Other"
                repo.save("skills", binding)
        return result

    monkeypatch.setattr(LocalEngine, "call", edited)
    with pytest.raises(LoomError, match="stale"):
        loom_api.dispatch("try-binding", params)
