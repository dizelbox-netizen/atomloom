"""Published HTTP and browser programs use the existing skill lifecycle and a separate host authorization."""
from __future__ import annotations

import hashlib
import re
import time
from urllib.parse import urlsplit

from server import config, leases, loom_http, loom_repo as repo, security, store
from server.loom_client import LocalEngine, LoomError


def validate(document, sample, expected, fixtures):
    from server.loom import _typed
    if (not isinstance(fixtures, dict) or fixtures.keys() not in ({"reads"}, {"reads", "post"})
            or not isinstance(fixtures["reads"], list)):
        raise LoomError("invalid_input", "http")
    reads = fixtures["reads"]
    if not all(isinstance(row, dict) and row.keys() == {"step", "url", "body"}
               and all(isinstance(v, str) for v in row.values()) for row in reads):
        raise LoomError("invalid_input", "reads")
    body = dict(document=document, input=sample, gets=[dict(step=r["step"], url=r["url"]) for r in reads])
    if "post" in fixtures:
        body["post"] = fixtures["post"]
    plan = loom_http.plan(body)["plan"]
    if not _typed(plan["outputs"], expected) or "post" in fixtures and expected.get("verified") is not True:
        raise LoomError("invalid_input", "expected")
    # Reject malformed/oversized fixtures before they enter a private definition.
    simulate(dict(document=document, plan=plan, http=fixtures), sample)
    return dict(plan=plan, name=document["name"], inputs=document["inputs"])


def simulate(version, inputs):
    fixtures = version["http"]
    result = loom_http.replay_sequence(dict(document=version["document"], input=inputs, **fixtures),
                                       action="post" in fixtures)
    steps = [n["id"] for n in version["plan"]["nodes"]]
    if result["hash"] != version["plan"]["hash"] or result["steps"] != steps:
        raise LoomError("version_drift")
    return dict(result, status="succeeded", completed=len(steps), total=len(steps))


def valid_scope(version, scope):
    if version.get("connectors") or version.get("connector_pins") or version["hybrid"]:
        return False
    write = "post" in version["http"]
    expected = {"network.get", "network.post_json"} if write else {"network.get"}
    return scope == expected and all(
        atom["effect"] == "pure" and not atom.get("capabilities")
        or (atom["name"], atom["effect"], tuple(atom.get("capabilities", ()))) in {
            ("http.get", "read", ("network.get",)), ("http.post_json_if", "external", ("network.post_json",))}
        for atom in (node["atom"] for node in version["plan"]["nodes"]))


def grant_scope(binding, inputs, template_digest=None):
    if not template_digest:
        template = store._skill_dir(binding["skill"]) / "skill.md"
        template_digest = hashlib.sha256(template.read_bytes()).hexdigest()
    return dict(skill=binding["skill"], skill_sha256=template_digest, binding_rev=binding["rev"],
                formula=binding["name"], version=binding["version"], hash=binding["hash"], input=inputs)


def grant_key(scope):
    return hashlib.sha256(loom_http._canonical(scope)).hexdigest()


def _writes(version):
    return "browser.click" in version["scope"] if "browser" in version else "post" in version["http"]


def _check_response(response, version, *, execution=False):
    profile = repo.external_profile(version)
    write = _writes(version)
    keys = {"mode", "hash", "revision", "expires", "steps", "write"}
    if profile == "browser":
        keys.add("scope_sha256")
        if execution:
            keys.add("recheck")
    if execution:
        keys.update({"run", "outputs"})
        if write:
            keys.add("delivery")
    if (not isinstance(response, dict) or response.keys() != keys
            or response["mode"] != profile + ("_execute" if execution else "_check")
            or response["hash"] != version["plan"]["hash"] or response["write"] is not write
            or response["steps"] != [n["id"] for n in version["plan"]["nodes"]]
            or type(response["expires"]) is not int or response["expires"] <= time.time()
            or not isinstance(response["revision"], str) or not re.fullmatch("[0-9a-f]{64}", response["revision"])):
        raise LoomError("invalid_response")
    ticket = {k: response[k] for k in ("revision", "expires", "write")}
    if profile == "browser":
        digest = response["scope_sha256"]
        if (not isinstance(digest, str) or not re.fullmatch("[0-9a-f]{64}", digest)
                or execution and type(response["recheck"]) is not bool):
            raise LoomError("invalid_response")
        ticket["scope_sha256"] = digest
    return ticket


def preflight(binding, version, inputs, *, scope=None, resource_id=None):
    if config.EVAL_REPLAY or binding["skill"] in config.DEMO_FORMULA_SKILLS:
        raise LoomError("policy_denied")
    profile = repo.external_profile(version)
    if "inbox_link" in binding:
        if (profile != "browser" or not scope or not scope.get("inbox")
                or type(resource_id) is not int or not 0 < resource_id < 2**63):
            raise LoomError("policy_denied")
    elif scope is not None or resource_id is not None:
        raise LoomError("policy_denied")
    else:
        scope = grant_scope(binding, inputs)
    key = grant_key(scope)
    resource = {} if resource_id is None else dict(resource_id=resource_id)
    if profile == "browser":
        from server import loom_browser
        plan = loom_browser.inspect_saved(version, inputs, replay=False)
    result = LocalEngine().call(profile + "_check", key=key, expect_plan=binding["hash"],
                                document=version["document"], input=dict(scope=scope, **resource))
    ticket = dict(_check_response(result, version), key=key, **resource)
    if profile == "browser" and ticket["scope_sha256"] != plan["scope_sha256"]:
        raise LoomError("invalid_response")
    return ticket


class OwnerLaunch:
    """Ephemeral and single-use. Never recover a dispatch ticket from task data."""
    def __init__(self, request):
        self.request = request
        self.ticket = None

    def check(self, binding, version, inputs):
        origin = self.request.headers.get("origin")
        if origin and urlsplit(origin).netloc != self.request.headers.get("host"):
            raise LoomError("policy_denied")
        security.require_owner_decision(self.request, "atomloom." + repo.external_profile(version) + "_skill")
        self.ticket = preflight(binding, version, inputs)

    def consume(self, task, version, inputs):
        ticket, self.ticket = self.ticket, None
        if (not ticket or config.EVAL_REPLAY or not task or task["rev"] != 1 or task.get("attempts")
                or task.get("skill") in config.DEMO_FORMULA_SKILLS
                or task.get("schedule_parent") or task.get("schedule_occurrence") or task.get("inbox_event")
                or task.get("loom_run") or task.get("source") != "skill" or task.get("runner") != "fastpath"
                or not task.get("formula_pin") or not task.get("skill_sha256") or not task.get("skill")):
            raise LoomError("policy_denied")
        binding = repo.get("skills", repo.key(task["skill"]))
        scope = grant_scope(binding, inputs, task["skill_sha256"])
        if (ticket["key"] != grant_key(scope) or ticket["expires"] <= time.time()
                or scope["hash"] != version["plan"]["hash"] or scope["formula"] != version["document"]["name"]
                or scope["version"] != version["version"] or ticket["write"] != _writes(version) or ("scope_sha256" in ticket) != ("browser" in version)):
            raise LoomError("policy_denied")
        return ticket


def current_scope(run, task, definition, version):
    """Check the same launch identity immediately before I/O and at task commit."""
    profile = repo.external_profile(version)
    if (not profile or repo.external_profile(run) != profile or not run[profile]
            or config.EVAL_REPLAY or run["origin"] not in ("skill", "inbox") or run["models"]
            or not task.get("skill") or task["skill"] in config.DEMO_FORMULA_SKILLS):
        raise LoomError("permissions_changed")
    binding = repo.get("skills", repo.key(task["skill"]))
    ticket = run[profile]
    if run["origin"] == "inbox":
        from server import loom_inbox_browser
        if (profile != "browser" or "inbox_link" not in binding or run.get("managed")
                or run["id"] != repo.key("inbox", task.get("schedule_occurrence"))):
            raise LoomError("permissions_changed")
        scope = loom_inbox_browser.verify_delivery(task, version, run["input"], ticket)
    else:
        if "inbox_link" in binding or "resource_id" in ticket or task.get("inbox_event"):
            raise LoomError("permissions_changed")
        scope = grant_scope(binding, run["input"])
    pin = dict(formula=run["name"], version=run["version"], hash=run["hash"], binding_rev=binding["rev"])
    if (task.get("formula_pin") != pin or task.get("skill_sha256") != scope["skill_sha256"]
            or scope["skill"] != task["skill"] or ticket["key"] != grant_key(scope)
            or ticket["expires"] <= time.time() or definition["paused"] or definition["active"] != run["version"]
            or version["plan"]["hash"] != run["hash"] or version["status"] != "published"
            or not repo.evidence_matches(version)):
        raise LoomError("permissions_changed")
    return scope


def execute(run, version):
    from server.loom import _matches_attempt
    profile = repo.external_profile(version)
    ticket = run[profile]
    with repo.LOCK, leases._LOCK, store._WRITE_LOCK:
        task = store.read_task(run["task"])
        lease = leases.info(run["task"]) or {}
        if (config.EVAL_REPLAY or not task or not _matches_attempt(task, run)
                or task["rev"] != run["task_rev"] or task["status"] != "in_progress"
                or lease.get("run_id") != run["attempt"] or leases.stale(run["task"])
                or task.get("assignee") != "fastpath" or run["origin"] not in ("skill", "inbox")):
            raise LoomError("lease_lost")
        definition = repo.get("definitions", run["name"])
        if repo.key(repo.version_of(definition, run["version"])) != repo.key(version):
            raise LoomError("permissions_changed")
        scope = current_scope(run, task, definition, version)
    try:
        resource = {"resource_id": ticket["resource_id"]} if "inbox" in scope else {}
        result = LocalEngine().call(profile + "_execute", key=ticket["key"], document=version["document"],
                                    input=dict(scope=scope, revision=ticket["revision"], **resource),
                                    expect_plan=run["hash"], run=run["id"])
        actual = _check_response(result, version, execution=True)
        if (result["run"] != run["id"] or dict(actual, key=ticket["key"], **resource) != ticket
                or ticket["write"] and result["delivery"] not in ("skipped", "attempted", "unknown")):
            raise LoomError("invalid_response")
    except LoomError as exc:
        # The host may have lost the reply after dispatch. Never repeat a
        # click or POST through another engine, resume button or task worker.
        if ticket["write"]:
            raise LoomError("unknown_outcome") from exc
        raise
    receipt = dict(write=ticket["write"], steps=result["steps"])
    if ticket["write"]:
        receipt["delivery"] = result["delivery"]
    if profile == "browser":
        receipt.update(scope_sha256=ticket["scope_sha256"], recheck=result["recheck"])
        click = next((n["id"] for n in version["plan"]["nodes"] if n["atom"]["effect"] == "external"), None)
        if (not isinstance(result["outputs"], dict) or click and any(
                result["outputs"].get(name) != result["delivery"]
                for name, port in version["document"]["outputs"].items() if port == {"ref": "steps." + click})):
            raise LoomError("invalid_response")
    run[profile + "_result"] = receipt
    return dict(result, status="succeeded", completed=len(result["steps"]), total=len(result["steps"]))
