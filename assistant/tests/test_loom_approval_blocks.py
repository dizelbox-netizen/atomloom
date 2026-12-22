"""MR connector formulas run on a private test socket, with no Safari or ChatZone calls."""
import json

import pytest

from server import approval_blocks, approval_skill, inbox_automation as auto, loom_api, loom_blocks, loom_connectors
from server import loom_repo as repo, store
from server.loom_client import LocalEngine, LoomError
from server.loom_connector_examples import builtin, examples, library
from tests.test_atomloom import local_host as local_host
from tests.test_loom_approval_steps import binding, definition


def test_catalog_and_exact_recipe_boundaries_without_an_engine(tmp_path, monkeypatch):
    monkeypatch.setattr(auto.config, "STATE", tmp_path)
    monkeypatch.setattr(LocalEngine, "call", lambda *a, **kw: pytest.fail("catalog must not compile formulas"))
    case = approval_skill.template_v4()
    doc = case["document"]
    assert repo.key(doc) == "r8473b425445bb0689a253ca99ebc149abda5a6ff"
    steps = {s["id"]: s for s in doc["steps"]}
    catalog = loom_api.blocks()
    links = case["connectors"]
    assert len(steps) == 168 and len(links) == len(catalog) == 9
    assert [b["name"] for b in catalog] == list(approval_blocks.ACTIONS.values())
    assert [b["connector"] for b in catalog] == [
        "ChatZone", "Safari", "Safari", "Safari", "GitLab", "ChatZone", "ChatZone", "ChatZone", "Входящие"]
    seen = set()
    for block, link in zip(catalog, links):
        assert block["builtin"] and not block.get("archived") and block["version"] == 1
        assert link["name"] == block["name"] and link["version"] == 1
        assert [s["id"] for s in block["document"]["steps"]] == list(link["steps"])
        assert block["document"]["inputs"].keys() == block["sample"].keys() == block["presentation"]["inputs"].keys()
        assert not any(token in json.dumps(block["document"]) for token in
                       ("logic.", "approved", "approve", "policy", "observations", "oms-local", "gitlab.ozon.ru"))
        assert block["outputs"]["request"] == "object"
        assert block["presentation"]["steps"]["request"] == {"group": block["title"]}
        assert all("description" not in label for label in block["presentation"]["steps"].values())
        loom_connectors._check_copy(block["document"], link["steps"], steps, seen)
    assert len(seen) == 25
    assert all(not steps[key]["use"].startswith("logic.") and not key.startswith("obs_") for key in seen)
    assert not {"allowed", "channel", "sender", "can_click", "confirmed", "reacted", "request"} & seen
    find, click = catalog[2:4]
    assert find["sample"]["query"]["labels"] == ["Approve", "Одобрить"]
    assert "button.js-approve-button" in find["sample"]["query"]["selector"]
    click["sample"]["target"]["button"] = "missing"
    assert click["expected"]["request"]["target"]["button"] == "ready"
    with pytest.raises(LoomError, match="conflict"):
        loom_blocks.save({k: click[k] for k in ("title", "document", "presentation", "rev")})
    click["document"]["steps"].clear()
    assert loom_api.blocks()[3]["document"]["steps"]


def test_history_keeps_original_documents_and_pins_out_of_the_picker(tmp_path, monkeypatch):
    monkeypatch.setattr(auto.config, "STATE", tmp_path)
    monkeypatch.setattr(LocalEngine, "call", lambda *a, **kw: pytest.fail("history must not compile formulas"))
    complete = loom_api.blocks(include_archived=True)
    assert complete == library(include_archived=True) and complete[:9] == library()
    assert complete[9:19] == [dict(b, archived=True) for b in examples()]
    old = complete[19:]
    assert [b["name"] for b in old] == list(approval_blocks.legacy_names())
    assert len(old) == 13 and all(b["archived"] and builtin(b["name"]) == b for b in complete[9:])
    # Snapshot before the split includes every document, caption, sample and expected result.
    previous = [{k: v for k, v in b.items() if k != "archived"} for b in old]
    assert repo.key(previous) == "r3a3317b7edf18ebe5145fbd304bed33f560c3cbe"
    case = approval_skill.template_v4()
    steps = {s["id"]: s for s in case["document"]["steps"]}
    seen = set()
    for link, block in zip(approval_blocks.legacy_references(list(steps.values())), old):
        assert link["name"] == block["name"]
        loom_connectors._check_copy(block["document"], link["steps"], steps, seen)
    assert seen == set(steps)


def test_every_mr_block_compiles_and_runs_independently(local_host):
    for block in library(include_archived=True):
        doc = block["document"]
        preview = local_host.validate(doc, inputs=block["sample"])
        assert not preview.get("capabilities")
        assert all(n["atom"]["effect"] == "pure" for n in preview["plan"]["nodes"])
        assert preview["plan"]["outputs"] == block["outputs"]
        repo._check_presentation(block["presentation"], preview)
        result = local_host.call("simulate", document=doc, run=block["name"], input=block["sample"],
                                 expect_plan=preview["hash"])
        assert repo.key(result["outputs"]) == repo.key(block["expected"]), block["name"]
    assert not store.list_tasks() and not any(repo.items(k) for k in ("effects", "runs", "blocks", "definitions"))


def test_browser_and_reaction_requests_take_the_callers_criteria(local_host):
    def run(name, **inputs):
        block = builtin(name)
        return local_host.call("simulate", document=block["document"], run=name, input=inputs)["outputs"]["request"]

    url = "https://example.invalid/form"
    options = dict(step="open_page", browser="Safari")
    assert run("safari-open-page", options=options, url=url) == dict(options, url=url)
    query = dict(step="find_button", selector="button.next", labels=["Далее", "Next"])
    assert run("safari-find-button", query=query, url=url) == dict(query, url=url)
    target = dict(selector="button.next", label="Далее")
    assert run("safari-click-button", options={"step": "continue"}, url=url, target=target) == dict(
        step="continue", url=url, target=target)
    body = dict(post_id="p3", user_id="u4", emoji_name="eyes")
    assert run("chatzone-add-reaction", action="mark_read", **body) == dict(
        step="mark_read", method="POST", path="/api/v4/reactions", body=body)
    assert not store.list_tasks() and not repo.items("effects")


def test_legacy_profile_prepares_a_separate_version_and_reuses_all_pins(local_host, monkeypatch):
    flat = approval_skill.template_v4()
    links = flat.pop("connectors")
    repo.draft(**flat, rev=0)
    rule, = auto.install()["rules"]
    previous = binding()
    archived = dict(flat, connectors=approval_blocks.legacy_references(flat["document"]["steps"]))
    staged_old = repo.draft(**archived, rev=definition()["rev"])
    old = repo.revise(auto.SKILL, 2, staged_old["rev"], "test")
    assert len(old["versions"][1]["connector_pins"]) == 13
    assert "connectors" not in loom_api.saved_formula("skills", auto.SKILL)
    info, = loom_api.summary()["managed_templates"]
    assert info["expanded_version"] == 2 and info["connector_version"] is None
    body = dict(template=info["editor_template"], skill=auto.SKILL, action="prepare", rev=old["rev"])
    staged = loom_api.dispatch("managed-template", body)
    assert staged["version"] == 3 and staged == loom_api.dispatch("managed-template", body)
    first, second, current = definition()["versions"]
    assert old["versions"] == [first, second] and first["document"] == second["document"] == current["document"]
    assert first["plan"]["hash"] == second["plan"]["hash"] == current["plan"]["hash"]
    assert current["connectors"] == links and len(current["connector_pins"]) == 9
    assert binding() == previous and auto._load(rule["id"]) == rule
    info, = loom_api.summary()["managed_templates"]
    assert info["connector_version"] == 3 and info["expanded_version"] == 3
    original = LocalEngine.call
    passes = []

    def observe(self, action, **fields):
        if action == "simulate":
            assert [pin for pin, _ in fields["dependencies"]] == current["connector_pins"]
            passes.append(action)
        assert action != "validate", "saved versions must reuse their pinned dependencies"
        return original(self, action, **fields)

    monkeypatch.setattr(LocalEngine, "call", observe)
    result = loom_api.dispatch("simulate", dict(sample=flat["sample"], saved=dict(
        name=auto.SKILL, version=3, hash=current["plan"]["hash"])))
    assert result["connector_cache"] == dict(count=9, reused=True, loaded=0)
    assert result["outputs"] == flat["expected"] and result["replay"]["outputs"]["resolved"] and len(passes) == 10
    repo.revise(auto.SKILL, 3, staged["rev"], "test")
    assert binding() == previous and auto._load(rule["id"]) == rule
    assert not store.list_tasks() and not any(repo.items(k) for k in ("effects", "runs", "blocks"))


def test_fresh_demo_uses_connected_recipe_and_rejects_edited_copy(local_host, monkeypatch):
    monkeypatch.setattr(auto.config, "DEMO_FORMULA_SKILLS", True)
    auto.install()
    version, = definition()["versions"]
    assert loom_api.saved_formula("skills", auto.SKILL)["connectors"] == version["connectors"]
    assert len(version["connector_pins"]) == 9
    case = approval_skill.template_v4()
    query = next(s for s in case["document"]["steps"] if s["id"] == "find_approve")
    query["with"]["field"]["value"] = "href"
    with pytest.raises(LoomError, match="connector_mismatch"):
        repo.draft(**case, rev=definition()["rev"])
    assert definition()["versions"] == [version]
