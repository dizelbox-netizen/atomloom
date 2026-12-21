"""Owner-defined inbox rules. Only the authenticated collector can enqueue live events."""
from __future__ import annotations

import asyncio
from contextvars import ContextVar
from datetime import datetime, timezone
import hashlib
import json
import logging
from pathlib import Path
import re
import secrets
import threading
from urllib.parse import quote

from server import approval_skill, config, inbox, leases, loom, loom_connectors, loom_planner, loom_repo as repo, store
from server import inbox_rules, inbox_triggers as predicates, skill_routes
from server.approval_skill import (NAME as SKILL, TEAM, ACTIONS, SOURCE, approval_summary,
                                   review, legacy_groups, validate as _approval_scope)
from server.loom_client import LocalEngine, LoomError, enabled, readiness

_LOCK = threading.Lock()
LOG = logging.getLogger("uvicorn")


class _DeliveryTrace:
    """One synchronous delivery. Diagnostics never serve as authorization or receipts."""

    def __init__(self):
        self.step = "check_source"
        self.rows = []

    def add(self, event):
        # No arguments, response bodies, page text or exception strings.
        self.rows.append(dict(step=self.step, **event))

    def skip(self, step, target):
        self.rows.append(dict(step=step, method="SKIP", target=target, status="existing"))


_delivery_trace: ContextVar[_DeliveryTrace | None] = ContextVar("delivery_trace", default=None)


def _source_call(tool, fn, *args):
    trace = _delivery_trace.get()
    if trace is None or tool not in ("whoami", "find_users", "find_channels", "get_channel_members", "get_thread"):
        return fn(*args)
    status = "failed"
    try:
        result = fn(*args)
        if isinstance(result, dict):
            status = "ok"
        return result
    finally:
        trace.add(dict(method="MCP", target=tool, status=status))


def _require(ok, reason="policy_denied"):
    if not ok:
        raise LoomError(reason)


def _now():
    return datetime.now(timezone.utc)


def envelope(item, skill):
    kind = item.get("channel_type")
    data = {k: item.get(k, "") for k in ("item_id", "scope", "channel_id", "channel_type", "sender", "thread_ref")}
    data["channel"] = item.get("channel", "") if kind in ("open", "private") else ""
    data["mention"] = item.get("is_mention") is True
    if item["source"] != "chatzone":
        data = {"item_id": item["item_id"], "scope": item["scope"],
                "version": item.get("content_version", "1"), "classification": item["classification"]}
    policy = skill_routes.POLICIES.get(skill)
    if policy and policy.source == item["source"]:
        extra = policy.event_data(item)
        _require(not set(extra).intersection(data), "invalid_mapping")
        data.update(extra)
    elif item["source"] == "chatzone" and _mode(skill) == "browser":
        data["body_sha256"] = hashlib.sha256(item["body"].encode()).hexdigest()
    return dict(specversion="1.0", source="urn:assistant:" + item["source"], type="inbox.message.v1",
                id=item["external_id"], time=item["received_at"], data=data)


def _approval_inputs(document, event, policy):
    args = dict(event=event, policy=policy)
    if "observations" in document["inputs"]:
        from server.approval_formula import initial_observations
        args["observations"] = initial_observations()
    return args


def _allowed(document, event, outputs):
    if not all(outputs.get(k) is True for k in ("channel", "sender", "repository")):
        return False
    if "observations" not in document["inputs"]:
        return outputs.get("actions") == ACTIONS
    return (outputs.get("allowed") is True
            and outputs.get("request") == dict(step="inspect_post", method="GET",
                                               path="/api/v4/posts/" + quote(event["id"], safe="")))


def install():
    """Explicit owner action. Do not replace local edits, versions or bindings."""
    with repo.LOCK:
        _require(enabled(), "disabled")
        definition = repo.get("definitions", SKILL, optional=True)
        case = loom_planner.template(SKILL)
        # Version numbers are local to a profile. Resume the original installer
        # only for an exact legacy document. Never replace an existing binding.
        if definition and definition["versions"][0]["document"] != case["document"]:
            case = next((c for c in (approval_skill.template_v1(), approval_skill.template_v2(),
                                     approval_skill.template_v3())
                         if definition["versions"][0]["document"] == c["document"]), None)
            _require(case, "conflict")
        if definition:
            first = definition["versions"][0]
            if "observations" in case["document"]["inputs"]:
                from server import approval_blocks, approval_formula
                previous = approval_blocks.legacy_references(case["document"]["steps"])
                if first.get("presentation") != case["presentation"]:
                    case = approval_formula.template(original_groups=True)
                if first.get("connectors") == previous:
                    case["connectors"] = previous
            # Profiles created before connector references already have the
            # same pure document. Reinstall must preserve that exact version.
            if "connectors" not in first:
                case.pop("connectors", None)
            LocalEngine().validate(case["document"], inputs=case["sample"], **loom_connectors.fields(first))
        source = (Path(__file__).with_name("skills") / SKILL / "SKILL.md").read_text()
        meta, text = store._parse_frontmatter(source)
        source = store._dump_frontmatter(dict(meta["metadata"], enabled=True, run_mode="manual")) + "\n\n" + text + "\n"
        dest = store._skill_dir(SKILL) / "skill.md"
        _require(not dest.is_symlink() and (not dest.exists() or dest.read_text() == source), "conflict")
        if not definition:
            definition = repo.draft(**case, rev=0, provenance="managed",
                                    purpose="Проверить сообщение, одобрить MR в Safari и подтвердить реакцию ChatZone.")
        v = definition["versions"][0]
        _require(repo.key(case) == repo.key({k: v.get(k) for k in case}) and not definition["paused"]
                 and definition["active"] in (None, 1), "conflict")
        for status, action in (("draft", "test"), ("tested", "approve"), ("approved", "publish")):
            if definition["versions"][0]["status"] == status:
                definition = repo.revise(SKILL, 1, definition["rev"], action)
        _require(definition["active"] == 1, "not_published")
        if not dest.exists():
            dest.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
            store.atomic_write_text(dest, source)
        binding = repo.get("skills", repo.key(SKILL), optional=True)
        if not binding:
            repo.bind(SKILL, SKILL, 1, {k: k for k in v["inputs"]}, {}, 0)
        else:
            _require(binding["name"] == SKILL and binding["version"] == 1, "conflict")
        migrate_rules()
        ident = repo.key("inbox", SKILL)
        if not _load(ident):
            template = dict(team=TEAM, channels=["oms-platform-team"], direct=True,
                            repositories=["oms/qa/autotests", "qa/clients/ozoms"])
            save_trigger(dict(name="Апрув MR команды OMS", source="chatzone", enabled=False,
                              action="skill", skill=SKILL, groups=legacy_groups(template),
                              rev=0), initial_id=ident)
    return overview()


def prepare_approval(body, *, recipe=approval_skill.template_v2):
    """Stage a reviewable recipe without touching the binding or its enabled rules."""
    _require(enabled(), "disabled")
    _require(set(body) == {"rev"} and type(body["rev"]) is int, "invalid_input")
    case = recipe()
    with repo.LOCK:
        current = repo.get("definitions", SKILL)
        binding = repo.get("skills", repo.key(SKILL))
        _require(store.read_skill(SKILL) and binding["name"] == SKILL, "missing_skill")
        existing = next((v for v in reversed(current["versions"]) if v["status"] != "archived"
                         and repo.key({k: v.get(k) for k in case}) == repo.key(case)), None)
        if existing:
            return dict(name=SKILL, version=existing["version"], rev=current["rev"], status=existing["status"])
        repo.check_rev(current, body["rev"])
        updated = repo.draft(**case, rev=current["rev"], provenance="managed",
                             purpose="Проверить сообщение, одобрить MR в Safari и подтвердить реакцию ChatZone.")
        return dict(name=SKILL, version=updated["versions"][-1]["version"], rev=updated["rev"], status="draft")


def select_approval(body):
    """Explicit switch or rollback. Activating a rule always needs new consent."""
    _require(enabled(), "disabled")
    _require(set(body) == {"rev", "binding_rev", "version"} and
             all(type(value) is int for value in body.values()), "invalid_input")
    with repo.LOCK, inbox_rules._LOCK:
        d = repo.get("definitions", SKILL)
        binding = repo.get("skills", repo.key(SKILL))
        repo.check_rev(d, body["rev"])
        repo.check_rev(binding, body["binding_rev"])
        _require(not d["paused"] and binding["name"] == SKILL and store.read_skill(SKILL), "not_published")
        _require(not any(row.get("enabled") and row.get("skill") == SKILL
                         for row in inbox_rules.load_rules(strict=True)), "rules_enabled")
        v = repo.version_of(d, body["version"])
        _require(not approval_skill.connection_issue(v), "policy_denied")
        _require(v["status"] in ("tested", "approved", "published"), "verification_required")
        LocalEngine().check_plan(v["document"], v["plan"]["hash"], **loom_connectors.fields(v))
        if v["status"] == "tested":
            d = repo.revise(SKILL, v["version"], d["rev"], "approve")
        if d["active"] != v["version"]:
            d = repo.revise(SKILL, v["version"], d["rev"],
                            "rollback" if v["status"] == "published" else "publish")
        if binding["version"] != v["version"] or binding["hash"] != v["plan"]["hash"]:
            binding = repo.bind(SKILL, SKILL, v["version"], {k: k for k in v["inputs"]},
                                {}, binding["rev"])
        return dict(name=SKILL, version=v["version"], rev=d["rev"], binding_rev=binding["rev"])


def _load(ident):
    return next((r for r in inbox_rules.load_rules() if r["id"] == ident), None)


def _public(row):
    return dict(id=row["id"], rev=row.get("rev", 1), name=row.get("name") or row.get("value", ""),
                source=row["source"], action=row["action"], enabled=row.get("enabled", True),
                skill=row.get("skill", ""), groups=legacy_groups(row))


def migrate_rules():
    """Copy old routes once, preserving ids, revisions, pause state and activation dates."""
    with repo.LOCK, inbox_rules._LOCK:
        old = repo.items("inbox_rules")
        if not old:
            return
        rows = inbox_rules.load_rules(strict=True)
        for r in old:
            row = dict(id=r["id"], rev=r["rev"], enabled=r["enabled"], source="chatzone",
                       name="Апрув MR команды OMS" if r["skill"] == SKILL else r["skill"], action="skill", skill=r["skill"],
                       groups=legacy_groups(r), since=r.get("since", ""))
            predicates.validate(row["source"], row["groups"])
            if r["enabled"]:
                row["target"] = repo.key({k: r[k] for k in
                    ("skill_hash", "formula", "version", "hash", "binding_rev") if k in r})
            current = next((v for v in rows if v["id"] == row["id"]), None)
            if current:
                _require(current == row, "conflict")
            else:
                rows.append(row)
        inbox_rules._save(rows)
        for r in old:
            repo.path("inbox_rules", r["id"]).unlink()


def _target(skill, *, consent):
    name = skill["name"]
    policy = skill_routes.POLICIES.get(name)
    target = dict(name=name, title=skill.get("title") or name, external=bool(policy))
    if policy:
        target.update(source=policy.source)
        if consent:
            target.update(consent=policy.consent)
    elif _mode(name) == "browser":
        target.update(source="chatzone", external=True, browser=True)
        if consent:
            target.update(consent="Разрешаю запуск браузерной формулы по одной ссылке из подходящего сообщения. "
                                  "Для выполнения нужен отдельный доступ к этой редакции правила.")
    return target


def overview(view="legacy"):
    _require(view in ("legacy", "routes", "skills"), "invalid_input")
    project = {"routes": skill_routes.route_view, "skills": skill_routes.parameters_view}.get(view, lambda r: r)
    skills = []
    for s in store.skill_targets():
        if not s.get("enabled", True) or s.get("email_result"):
            continue
        skills.append(_target(s, consent=True))
    rows = inbox_rules.load_rules()
    processed = repo.items("processed")
    result = dict(schema=2 if view == "legacy" else 3, installed=bool(any(s["name"] == SKILL for s in skills) and repo.get(
                "skills", repo.key(SKILL), optional=True)), skills=skills,
                rules=[project(_public(r)) for r in rows if "groups" in r or not inbox_rules.validate(r)],
                recent=[{k: j[k] for k in ("rule", "item_id", "status", "task", "reason", "updated") if k in j}
                        for j in processed[:20]])
    if view in ("routes", "skills") and any(r.get("skill") == SKILL for r in rows):
        result["approval"] = _approval_health(rows, processed)
    return result


def skill_overview(name: str):
    """Read only this skill's rules and delivery records, without invoking a handler."""
    _require(name == store._safe_slug(name) and len(name) <= 60, "invalid_input")
    skill = store.read_skill(name)
    _require(skill, "not_found")
    targets = []
    if skill["enabled"] and not skill["email_result"]:
        targets.append(_target(skill, consent=False))
    rows = [r for r in inbox_rules.load_rules(strict=True)
            if r.get("action") == "skill" and r.get("skill") == name]
    result = dict(schema=2, skills=targets, rules=[_public(r) for r in rows], recent=[], observations={})
    if not rows:
        return result
    by_id = {r["id"]: r for r in rows}
    for r in rows:
        result["observations"][r["id"]] = dict(since=r.get("since"), pending=0)
    # Old receipts have no revision. Show them in the journal without claiming
    # they belong to the active rule revision.
    recorded = set()
    for job in repo.items("processed"):
        rule = by_id.get(job.get("rule"))
        if not rule:
            continue
        obs = result["observations"][rule["id"]]
        if job.get("rule_rev") == rule.get("rev") and "last" not in obs:
            obs["last"] = job["updated"]
        if rule["id"] not in recorded:
            outcome = {k: job[k] for k in ("rule", "rule_rev", "item_id", "status", "task", "updated") if k in job}
            recorded.add(rule["id"])
            result["recent"].append(outcome)
    for job in repo.items("incoming"):
        rule = by_id.get(job.get("rule"))
        if rule and job.get("rule_rev") == rule.get("rev"):
            result["observations"][rule["id"]]["pending"] += 1
    return result


def _approval_health(rows, processed):
    """Read-only diagnostics. Never deliver an old post to test a rule."""
    from server.inbox_collector import config as collector_config
    settings = collector_config()
    source = next(s for s in inbox.get_sources() if s["source"] == "chatzone")
    source_state = ("disabled" if not settings["enabled"] or not settings["chatzone"]["enabled"]
                    else "unknown" if not source.get("at")
                    else "ready" if source["ok"]
                    else "auth" if "401" in source["error"] else "error")
    engine = readiness()
    pending = repo.items("incoming")
    rules = {}
    for row in rows:
        if row.get("skill") != SKILL or not row.get("enabled"):
            continue
        key = row["id"]
        binding = "unknown"
        if engine == "ready":
            try:
                binding = "ready" if row.get("target") == repo.key(_pin(SKILL)) else "binding_changed"
            except LoomError as exc:
                binding = exc.code
        latest = next((j for j in processed if j.get("rule") == key), None)
        rules[key] = dict(binding=binding, since=row.get("since"),
                          pending=sum(j.get("rule") == key for j in pending),
                          last=latest.get("updated") if latest else None,
                          outcome={k: latest[k] for k in ("status", "reason", "task") if k in latest}
                          if latest else None)
    return dict(source=source_state, checked_at=source.get("at"), engine=engine, rules=rules)


def _mode(skill):
    if skill == SKILL:
        return "approve"
    binding = repo.get("skills", repo.key(skill), optional=True)
    if binding and "inbox_link" in binding:
        return "browser"
    return "formula" if binding else "task"


def _skill_pin(name, mode):
    _require(isinstance(name, str) and name == store._safe_slug(name) and re.fullmatch(r"[a-zа-яё0-9-]{1,60}", name), "missing_skill")
    skill = store.read_skill(name)
    _require(skill and skill["enabled"] is True and not skill["email_result"], "missing_skill")
    missing = loom.event_inputs_required(skill)
    if missing:
        raise LoomError("event_inputs_required", missing[0])
    if mode != "task":
        _require(not store.read_skill_workflow(name) and not skill["success_criteria"]
                 and not skill.get("needs"), "invalid_mapping")
    return dict(skill_hash=hashlib.sha256(skill["skill"].encode()).hexdigest())


def _approval_generation(name, binding, version):
    _require(name == binding["name"] == SKILL and not binding.get("defaults")
             and not binding.get("json_inputs") and binding["mapping"] == {k: k for k in version["inputs"]})
    return approval_skill.generation(version)


def _pin(name):
    mode = _mode(name)
    pin = _skill_pin(name, mode)
    binding = repo.get("skills", repo.key(name), optional=True)
    if mode == "task":
        _require(name != SKILL and not binding, "invalid_mapping")
        store.preview_skill(name)
        return pin
    _require(enabled() and binding, "not_published")
    d = repo.get("definitions", binding["name"])
    v = repo.version_of(d, binding["version"])
    _require(not d["paused"] and d["active"] == v["version"] and v["status"] == "published"
             and v["plan"]["hash"] == binding["hash"], "not_published")
    if mode == "approve":
        _approval_generation(name, binding, v)
    elif mode == "browser":
        from server import loom_inbox_browser
        return loom_inbox_browser.pin(binding, v, pin["skill_hash"], definition=d)
    else:
        _require(not v["scope"], "not_published")
        _require(name != SKILL and v["inputs"] == {"event": "object"} and not binding.get("json_inputs")
                 and binding["mapping"] == {"event": "event"}, "invalid_mapping")
    return dict(pin, formula=d["id"], version=v["version"], hash=binding["hash"], binding_rev=binding["rev"])


def approval_dispatcher(binding, version, dependencies):
    """Expose only the registered methods of an authorized request handler."""
    if binding["skill"] != SKILL or not enabled():
        return None
    # The common resolver validates the exact published snapshot again after
    # the host call. Reuse it here instead of loading the entire history twice.
    _skill_pin(SKILL, "approve")
    if _approval_generation(SKILL, binding, version) != 4 or approval_skill.connection_issue(version):
        return None
    operations = approval_skill.bound_operations(version["connectors"], dependencies)
    return {step: _ApprovalRequests.steps[step] for step in operations}


def _spec(body):
    title, skill, action = body.get("name"), body.get("skill", ""), body.get("action")
    _require(isinstance(title, str) and 1 <= len(title.strip()) <= 120 and
             action in (*inbox_rules.ACTIONS, "skill") and isinstance(skill, str), "invalid_input")
    source, groups = body.get("source"), body.get("groups")
    predicates.validate(source, groups, local=action != "skill")
    if action == "skill":
        _require(skill and skill == store._safe_slug(skill) and len(skill) <= 60, "missing_skill")
    else:
        _require(action == "archive" or source in ("email", "any"), "invalid_input")
    return dict(name=title.strip(), source=source, action=action, groups=groups,
                skill=skill if action == "skill" else "")


def save_route(body):
    """Edit routing only. Resolve skill constraints inside the same revision lock."""
    with repo.LOCK, inbox_rules._LOCK:
        data = dict(body)
        if data.get("operation", "save") == "save":
            _spec(data)
            old = _load(data["id"]) if data.get("id") else None
            if old:
                repo.check_rev(old, data.get("rev"))
            skill_routes.restore(data, old)
        result = save_trigger(data)
        return result if "deleted" in result else skill_routes.route_view(result)


def save_parameters(body):
    """Changing the scope invalidates the consent for all groups of this rule."""
    _require(set(body) == {"id", "rev", "skill", "parameters"}, "invalid_input")
    with repo.LOCK, inbox_rules._LOCK:
        row = _load(body["id"])
        _require(row and row.get("skill") == body["skill"], "not_found")
        repo.check_rev(row, body["rev"])
        updated = skill_routes.configure(_public(row), body["parameters"])
        return skill_routes.parameters_view(save_trigger(updated))


def save_trigger(body, *, initial_id=None):
    """The rule contains only a routing predicate, action, and opaque authorization revision."""
    allowed = {"name", "source", "groups", "action", "skill", "rev", "id", "enabled", "authorize", "operation"}
    _require(not set(body) - allowed, "invalid_input")
    op = body.get("operation", "save")
    _require(op in ("save", "delete", "pause"), "invalid_input")
    with repo.LOCK, inbox_rules._LOCK:
        rows = inbox_rules.load_rules(strict=True)
        old = next((r for r in rows if r["id"] == body.get("id")), None)
        if body.get("id") or op != "save":
            _require(old is not None, "not_found")
        rev = body.get("rev")
        _require(type(rev) is int and rev == (old.get("rev", 1) if old else 0), "stale")
        if op == "delete":
            rows.remove(old)
            inbox_rules._save(rows)
            _cancel_previous(old)
            return {"deleted": old["id"]}
        if op == "pause":
            row = _public(old)
            row["enabled"] = False
        else:
            row = _spec(body)
            _require(type(body.get("enabled")) is bool, "invalid_input")
            row["enabled"] = body["enabled"]
            if row["enabled"]:
                policy = skill_routes.policy_for(row)
                browser = row["action"] == "skill" and _mode(row["skill"]) == "browser"
                _require(body.get("authorize") == ("external" if policy or browser else "enable"))
                if row["action"] == "skill":
                    if policy:
                        policy.validate(row)
                    elif browser:
                        from server import loom_inbox_browser
                        loom_inbox_browser.validate_rule(row)
                    row["target"] = repo.key(_pin(row["skill"]))
                row["since"] = _now().isoformat()
            elif row["skill"]:
                _require(store.read_skill(row["skill"]), "missing_skill")
        row.update(id=old["id"] if old else initial_id or "trigger-" + secrets.token_hex(12), rev=rev+1)
        if old:
            rows[rows.index(old)] = row
        else:
            _require(len(rows) < inbox_rules._MAX_RULES, "limit")
            rows.append(row)
        inbox_rules._save(rows)
        _cancel_previous(old)
        return _public(row)


def _cancel_previous(rule):
    """Fence a launch in progress, even in the gap before host registration.

    A command already dispatched cannot be taken back. The commit rechecks
    rule identity independently, including when the cancel reply is lost.
    """
    if not rule or not rule.get("enabled") or rule.get("action") != "skill":
        return
    try:
        for job in repo.items("incoming"):
            if (job.get("status") == "started" and job.get("browser_proof")
                    and job["rule"] == rule["id"] and job["rule_rev"] == rule["rev"]):
                ident = repo.key("inbox", job["id"])
                run = repo.get("runs", ident, optional=True)
                if (run and run["status"] == "running" and run["origin"] == "inbox"
                        and run.get("browser") and run["task"] == job["task"]):
                    LocalEngine().call("cancel", run=ident)
    except (OSError, LoomError, KeyError):
        LOG.warning("Could not confirm browser cancellation for the previous inbox rule revision")


def save_rule(body):
    """Adapter for clients predating the condition builder."""
    if "groups" in body:
        return save_trigger(body)
    mode = body["mode"]
    skill = SKILL if mode == "approve" else body["skill"]
    _require(isinstance(skill, str) and _mode(skill) == mode)
    ident = repo.key("inbox", skill)
    current = _load(ident)
    req = dict(rev=body["rev"])
    if current:
        req["id"] = ident
    if body["enabled"] is False:
        return save_trigger(dict(req, operation="pause"))
    _require(body["enabled"] is True and body.get("authorize") == mode)
    _require(type(body["direct"]) is bool and all(isinstance(body[k], list) and
             all(isinstance(x, str) and "," not in x for x in body[k]) for k in ("channels","repositories")),
             "invalid_input")
    return save_trigger(dict(req, name=skill, action="skill", source="chatzone", skill=skill, enabled=True,
                         authorize="external" if mode == "approve" else "enable",
                         groups=legacy_groups(dict(body, team=TEAM))), initial_id=ident)


def _active():
    return [r for r in inbox_rules.load_rules() if r.get("action") == "skill" and r.get("enabled") is True]


def active_channels():
    return {c for r in _active() for g in r["groups"] for c in predicates.exact(g, "channel")}


def watched_channel_ids():
    """Only browser rules explicitly authorized for an exact channel ID opt in."""
    watched = set()
    for rule in _active():
        if rule["source"] != "chatzone":
            continue
        ids = {v for group in rule["groups"] if not predicates.exact(group, "channel")
               and not predicates.exact(group, "channel_type").intersection({"direct", "group"})
               for v in predicates.exact(group, "channel_id") if re.fullmatch("[a-z0-9]{26}", v)}
        if not ids:
            continue
        try:
            # Changing an ordinary task into a browser skill does not authorize
            # collection of an entire channel until the new binding is accepted.
            if _mode(rule["skill"]) == "browser" and repo.key(_pin(rule["skill"])) == rule.get("target"):
                watched.update(ids)
        except (LoomError, OSError, ValueError):
            continue
    return sorted(watched)


def _lookup(item):
    cache = {}
    def check(team):
        if team not in cache:
            cache[team] = member(item["sender"], team)
        return cache[team]
    return check


def test_trigger(body):
    """Explain conditions against one existing message. No side effects, queue or engine."""
    spec = _spec(body["rule"])
    iid = body["item_id"]
    _require(isinstance(iid, str) and re.fullmatch(r"inb-[0-9a-f]{10}", iid), "invalid_input")
    scope = body.get("scope", "all")
    _require(scope in ("work", "personal", "all"), "invalid_input")
    try:
        item = inbox.get_scoped(iid, scope)
    except LookupError:
        raise LoomError("not_found") from None
    return predicates.evaluate(spec, item, _lookup(item))


def capture(item, *, ignore_since: bool = False):
    """Only trusted deliveries get here. Queue matched rules separately by message version.

    ignore_since — только явное действие владельца (кнопка «Обработать по
    правилам»): обычный сбор доставляет лишь посты новее rule.since."""
    if item["processing_status"] != "new" or item.get("snoozed_until"):
        return
    for rule in _active():
        if not predicates.evaluate(rule, item)["candidates"]:
            continue
        if not ignore_since:
            since = datetime.fromisoformat(rule["since"])
            timestamp = item["received_at"] if item["source"] == "chatzone" else item["created"]
            if inbox._parse_ts(timestamp) < (since if item["source"] == "chatzone" else since.replace(microsecond=0)):
                continue
        event = envelope(item, rule["skill"])
        ident = (repo.key(event["source"], event["id"], rule["id"]) if item["source"] == "chatzone"
                 else repo.key(event["source"], item["item_id"], rule["id"]))
        with repo.LOCK:
            if any(repo.get(kind, ident, optional=True) for kind in ("incoming", "processed")):
                continue
            repo.save("incoming", dict(id=ident, item_id=item["item_id"], event=event,
                                       rule=rule["id"], rule_rev=rule["rev"], status="queued"))


def _read(tool, **args):
    from server.inbox_collector import _cz_read
    result = _source_call(tool, _cz_read, tool, args)
    _require(isinstance(result, dict), "source_unavailable")
    return result


def channel(name):
    matches = [c for c in _read("find_channels", query=name, types=["open", "private"]).get("channels") or []
               if c.get("name") == name and c.get("type") in ("open", "private") and not c.get("is_archived")]
    _require(len(matches) == 1 and matches[0].get("id"), "channel_unavailable")
    return matches[0]


def member(sender_id, team_name=TEAM):
    users = _read("find_users", user_ids=[sender_id]).get("users") or []
    _require(len(users) == 1 and users[0]["id"] == sender_id and users[0].get("username")
             and not users[0].get("is_bot") and not users[0].get("is_deactivated"), "unknown_sender")
    team = channel(team_name)["id"]
    args = {"channel_id": team}
    for _ in range(20):
        page = _read("get_channel_members", **args)
        names = page.get("usernames")
        _require(isinstance(names, list) and all(isinstance(x, str) for x in names), "membership_incomplete")
        if users[0]["username"] in names:
            return True
        if not page.get("next_cursor"):
            return False
        args["next"] = page["next_cursor"]
    raise LoomError("membership_incomplete")


def _policy(rule, event, owner):
    d = event["data"]
    return dict(team=TEAM, owner_id=owner["user_id"], direct=rule["direct"],
                channels=rule["channels"], repositories=rule["repositories"],
                member_ids=[d["sender"]] if d["sender"] != owner["user_id"] and member(d["sender"]) else [])


def preview(body):
    """An owner can inspect a post without delivering it or changing its state."""
    from server import mcp
    try:
        return _preview(body)
    except (mcp.MCPError, RuntimeError, TimeoutError):
        raise LoomError("source_unavailable") from None


def _decision(version, event, result):
    """Use the same gate as live delivery. A continuation only authorizes its next request."""
    count = len(version["plan"]["nodes"])
    _require(result.get("status") == "succeeded" and result.get("completed") == result.get("total") == count
             and result.get("hash") == version["plan"]["hash"] and isinstance(result.get("outputs"), dict),
             "verification_failed")
    return dict(accepted=_allowed(version["document"], event, result["outputs"]),
                labels=version.get("presentation", {}).get("outputs", {}))


def _example(body):
    """Exercise a saved route and the pinned plan, without delivering a post."""
    _require(set(body) == {"example", "group", "rule_id", "rev"} and
             body["example"] in ("member", "outsider", "other_project"), "invalid_input")
    rule = _load(body["rule_id"])
    _require(rule and rule.get("skill") == SKILL and rule.get("action") == "skill", "not_found")
    repo.check_rev(rule, body["rev"])
    _approval_scope(rule)
    pin = _pin(SKILL)
    if rule.get("enabled"):
        _require(rule.get("target") == repo.key(pin), "binding_changed")
    index = body["group"]
    _require(type(index) is int and 0 <= index < len(rule["groups"]), "invalid_input")
    group = rule["groups"][index]
    def member_of(team):
        return team == TEAM and body["example"] != "outsider"
    policy = _group_policy(group, {"sender": "example-author"}, {"user_id": "example-owner"}, member_of)
    project = policy["repositories"][0]
    if body["example"] == "other_project":
        project = "example/outside"
        while any(project in predicates.exact(g, "repository") for g in rule["groups"]):
            project += "-test"
    direct = policy["direct"]
    item = dict(source="chatzone", scope="personal" if direct else "work",
                channel_type="direct" if direct else "private", channel="" if direct else policy["channels"][0],
                body=f"https://gitlab.ozon.ru/{project}/-/merge_requests/42", sender="example-author",
                external_id="example", received_at=_now().isoformat(), item_id="example")
    event = envelope(item, SKILL)
    match = predicates.evaluate(rule, item, member_of)
    definition = repo.get("definitions", pin["formula"])
    version = repo.version_of(definition, pin["version"])
    document = version["document"]
    # Show the atom results even for a rejection. Live dispatch stops at the
    # trigger in that case. This path never calls capture, start or Safari.
    result = LocalEngine().call("simulate", run=secrets.token_hex(16), document=document,
                                input=_approval_inputs(document, event, policy), expect_plan=pin["hash"],
                                **loom_connectors.fields(version))
    _require(result["hash"] == pin["hash"] and pin == _pin(SKILL) and rule == _load(rule["id"]), "stale")
    return dict(example=True, version=pin["version"], project=project, matched=all(match["checks"][index]),
                decision=_decision(version, event, result), outputs=result["outputs"])


def _comparison_versions(candidate, pin):
    """Only run the bound skill's saved, verified plans on a real message."""
    _require(not config.EVAL_REPLAY and not config.DEMO_FORMULA_SKILLS)
    _require(isinstance(candidate, dict) and set(candidate) == {"name", "version", "hash"}
             and type(candidate["version"]) is int and isinstance(candidate["hash"], str), "invalid_input")
    _require(candidate["name"] == pin["formula"] == SKILL)
    definition = repo.get("definitions", pin["formula"])
    working = repo.version_of(definition, pin["version"])
    chosen = repo.version_of(definition, candidate["version"])
    _require(chosen["plan"]["hash"] == candidate["hash"] and working["plan"]["hash"] == pin["hash"], "stale")
    _require(chosen["status"] in ("tested", "approved", "published"), "verification_required")
    _require(not approval_skill.connection_issue(chosen))
    return working, chosen


def _compare_message(versions, event, policy):
    """Keep post data, raw outputs and intermediate values inside the simulation."""
    results = {}
    for v in versions:
        if v["version"] in results:
            continue
        count = len(v["plan"]["nodes"])
        row = dict(version=v["version"], hash=v["plan"]["hash"], total=count, completed=0, allowed=False)
        results[v["version"]] = row
        if policy is None:
            continue
        try:
            result = LocalEngine().call("simulate", document=v["document"], run=secrets.token_hex(16),
                                        input=_approval_inputs(v["document"], event, policy), expect_plan=row["hash"],
                                        **loom_connectors.fields(v))
        except LoomError as exc:
            # A data-dependent failure in one extra calculation must not hide
            # the other version. Never return raw errors or the failing input.
            step = next((i for i, s in enumerate(v["document"]["steps"], 1) if s["id"] == exc.node), None)
            if step is None or exc.code in {"version_drift", "invalid_response", "host_unavailable"}:
                raise
            row["failed_step"] = step
            continue
        _require(result["hash"] == row["hash"] and result["status"] == "succeeded"
                 and result["completed"] == result["total"] == count, "verification_failed")
        outputs = result["outputs"]
        checks = {k: outputs.get(k) is True for k in ("channel", "sender", "repository")}
        row.update(checks, completed=count, allowed=_allowed(v["document"], event, outputs))
    return [results[v["version"]] for v in versions]


def _delivery_limits(rule, event):
    """Explain why a historical match is not proof of a new delivery."""
    from server.inbox_collector import config as collector_config
    settings = collector_config()
    reasons = []
    if not rule.get("enabled"):
        reasons.append("paused")
    if not settings["enabled"] or not settings["chatzone"]["enabled"]:
        reasons.append("source_disabled")
    sent, since = inbox._parse_ts(event["time"]), inbox._parse_ts(rule.get("since"))
    if sent and since and sent < since:
        reasons.append("before_activation")
    if not sent or not -60 <= (_now() - sent).total_seconds() <= 3600:
        reasons.append("expired")
    key = repo.key(event["source"], event["id"], rule["id"])
    if (repo.get("effects", repo.key(SKILL, event["source"], event["id"]), optional=True) or
            any(repo.get(kind, key, optional=True) for kind in ("processed", "incoming"))):
        reasons.append("already_seen")
    return reasons


def _preview(body):
    if "example" in body:
        return _example(body)
    from server import chatzone_preview
    from server.inbox_collector import _cz_identity
    linked = "post_url" in body
    compare = "candidate" in body
    _require(not compare or linked, "invalid_input")
    if linked:
        _require(set(body) - {"candidate"} == {"post_url", "rule_id", "rev"}, "invalid_input")
        _require(isinstance(body["post_url"], str) and chatzone_preview.PERMALINK.fullmatch(body["post_url"]),
                 "invalid_post_url")
    else:
        _require(re.fullmatch(r"inb-[0-9a-f]{10}", body["item_id"]), "invalid_input")
        item = inbox.get(body["item_id"])
        _require(item and item["source"] == "chatzone", "not_found")
    details = {}
    if "rule_id" in body:
        rule = _load(body["rule_id"])
        _require(rule and rule.get("skill") == SKILL and rule.get("action") == "skill", "not_found")
        repo.check_rev(rule, body.get("rev"))
        _approval_scope(rule)
        pin = _pin(SKILL)
        if rule.get("enabled"):
            _require(rule.get("target") == repo.key(pin), "binding_changed")
        if compare:
            versions = _comparison_versions(body["candidate"], pin)
        owner = _cz_identity()
        _require(owner.get("user_id") and owner.get("username"), "unknown_owner")
        if linked:
            item = chatzone_preview.linked_item(body["post_url"], owner, _read)
        event = envelope(item, SKILL)
        lookup = _lookup(item)
        match = predicates.evaluate(rule, item, lookup)
        if compare:
            index = match["candidates"][0] if match["matched"] else None
            policy = _group_policy(rule["groups"][index], item, owner, lookup) if index is not None else None
            working, candidate = _compare_message(versions, event, policy)
            _require(rule == _load(rule["id"]) and pin == _pin(SKILL)
                     and versions == _comparison_versions(body["candidate"], pin), "stale")
            return dict(matched=match["matched"], own=owner["user_id"] == item["sender"],
                        delivery_limits=_delivery_limits(rule, event),
                        group=index + 1 if index is not None else None, working=working, candidate=candidate)
        failed = [[condition["field"] for condition, ok in zip(group, row) if ok is False]
                  for group, row in zip(rule["groups"], match["checks"])]
        details = dict(matched=match["matched"], checks=match["checks"], failed=failed,
                       delivery_limits=_delivery_limits(rule, event),
                       own=owner["user_id"] == item["sender"],
                       self_dm=bool(owner.get("self_dm_channel_id")) and
                       owner["self_dm_channel_id"] == item.get("channel_id"),
                       review={k: event["data"][k] for k in ("repository", "iid") if k in event["data"]})
        if not match["matched"]:
            _require(rule == _load(rule["id"]) and pin == _pin(SKILL), "stale")
            return dict(details, actions=[])
        policy = _group_policy(rule["groups"][match["candidates"][0]], item, owner, lookup)
        definition = repo.get("definitions", pin["formula"])
        version = repo.version_of(definition, pin["version"])
        document = version["document"]
    else:
        pin = None
        event = envelope(item, SKILL)
        policy = _policy(body, event, _cz_identity())
        # Unversioned legacy preview takes the old event shape and returns
        # only the three gates and the intended action list.
        document = approval_skill.template_v1()["document"]
    result = LocalEngine().call("simulate", run=repo.key("preview", event), document=document,
                                input=_approval_inputs(document, event, policy),
                                **({"expect_plan": pin["hash"], **loom_connectors.fields(version)} if pin else {}))
    if pin:
        _require(result["hash"] == pin["hash"] and pin == _pin(SKILL) and rule == _load(rule["id"]), "stale")
        outputs = result["outputs"]
        if (approval_skill.generation(version) == 1 and outputs.get("actions") == ACTIONS
                and all(outputs.get(k) is True for k in ("channel", "sender", "repository"))):
            from server import inbox_safari
            details["scenarios"] = inbox_safari.simulate(event, owner, item["body"])
        return {**result["outputs"], **details, "hash": result["hash"], "version": pin["version"],
                "decision": _decision(version, event, result)}
    return result["outputs"]


def _group_policy(group, item, owner, lookup):
    return dict(team=TEAM, owner_id=owner["user_id"], member_ids=[item["sender"]] if lookup(TEAM) else [],
                direct="direct" in predicates.exact(group, "channel_type"),
                channels=sorted(predicates.exact(group, "channel")),
                repositories=sorted(predicates.exact(group, "repository")))


def _fresh(event, item, owner, *, approval=True):
    d = event["data"]
    _require(owner["user_id"] and owner["username"] and owner["user_id"] != d["sender"])
    _require(all(isinstance(x, str) and re.fullmatch("[a-z0-9]{26}", x)
                 for x in (d["channel_id"], d["sender"], event["id"])), "invalid_input")
    from server.chatzone_preview import selected_post
    post = selected_post(event["id"], _read)
    _require(post and post.get("author_id") == d["sender"] and post.get("channel_id") == d["channel_id"]
             and not post.get("type") and not post.get("attachments") and not post.get("files")
             and isinstance(post.get("message"), str), "message_changed")
    if approval:
        _require(review(post["message"]) == {
            k: d[k] for k in ("repository", "iid", "request", "url")}, "message_changed")
    else:
        _require((post.get("root_id") or post["id"]) == d["thread_ref"], "message_changed")
    from server.inbox_collector import _cz_clean_text
    _require(_cz_clean_text(post["message"].strip()) == item["body"].strip(), "message_changed")
    found = _read("find_channels", channel_ids=[d["channel_id"]]).get("channels") or []
    _require(len(found) == 1 and found[0]["id"] == d["channel_id"] and not found[0].get("is_archived")
             and found[0]["type"] == d["channel_type"]
             and (d["channel_type"] == "direct" or not approval and d["channel_type"] == "group"
                  or found[0]["name"] == d["channel"]), "channel_changed")
    return post["message"]


def _check(job):
    rule = _load(job["rule"])
    from server.inbox_collector import config as collector_config
    settings = collector_config()
    _require(settings["enabled"] and rule and rule["enabled"] and
             rule["action"] == "skill" and rule["rev"] == job["rule_rev"], "rule_changed")
    pin = _pin(rule["skill"])
    _require(repo.key(pin) == rule["target"], "binding_changed")
    item = inbox.get(job["item_id"])
    actual = envelope(item, rule["skill"]) if item else None
    _require(item and item["processing_status"] == "new" and not item.get("snoozed_until")
             and actual == job["event"] and predicates.evaluate(rule, item)["candidates"], "message_changed")
    source = item["source"]
    _require({"chatzone": settings["chatzone"]["enabled"], "jira": settings["jit"],
              "calendar": settings["calendar"], "email": True}.get(source), "source_unavailable")
    if source == "chatzone":
        age = (_now() - inbox._parse_ts(job["event"]["time"])).total_seconds()
        _require(-60 <= age <= 3600, "expired")
    return rule, item, pin


def _guard_for(job, run, owner, raw):
    event = job["event"]
    d = event["data"]
    run["evidence"] = dict(repository=d["repository"], iid=d["iid"], item_id=job["item_id"],
                           post_id=event["id"], scope=d["scope"])
    if "confirm_approval" in run["steps"] or "read_mr" in run["steps"]:
        run["evidence"]["verified"] = False

    def guard(step, *, intent_sha=None, **confirmed):
        with repo.LOCK:
            _require(repo.get("runs", run["id"])["rev"] == run["rev"], "stale")
            entry = dict(status=step, at=store.now_iso())
            if run.get("step"):
                entry["step"] = run["step"]
            # A pause during an external call blocks the next action. It must
            # never erase what the browser just confirmed about the last one.
            if confirmed:
                run["evidence"].update(confirmed)
                run["history"].append(entry)
                repo.save("runs", run)
            _, _, pin = _check(job)
            task = store.read_task(run["task"])
            _require(task and task["rev"] == run["task_rev"] and task.get("loom_run") == run["id"]
                     and not leases.stale(task["id"]) and (leases.info(task["id"]) or {}).get("run_id") == run["attempt"],
                     "lease_lost")
            _require(pin["hash"] == run["hash"] and not task.get("notes"), "stale")
            if not confirmed:
                if intent_sha is not None:
                    _require(step == "safari.approve" and re.fullmatch(r"[0-9a-f]{40}|[0-9a-f]{64}", intent_sha))
                    entry["intent_sha"] = intent_sha
                if step in ACTIONS:
                    from server.approval_evidence import intent
                    record = intent(job, run, owner, raw, step, intent_sha)
                    actions = run.get("write_intents", {})
                    _require(step not in actions, "already_attempted")
                    # Publish the intention before handing control to Safari.
                    # A failed write must not put a phantom intent in _finish.
                    saved = dict(run, history=[*run["history"], entry], write_intents={**actions, step: record})
                    repo.save("runs", saved)
                    run.update(saved)
                    return
                run["history"].append(entry)
                repo.save("runs", run)
    return guard


def _reserve(job, run, guard, first):
    # Different rules may match the same post. Reserve the effect before any
    # browser call and retain it even if the process dies or confirmation fails.
    with repo.LOCK:
        guard(first)
        event = job["event"]
        ident = repo.key(SKILL, event["source"], event["id"])
        _require(not repo.get("effects", ident, optional=True), "already_attempted")
        repo.save("effects", dict(id=ident, task=run["task"], run=run["id"]))


def _resolve(job, run, guard, action=approval_skill.STEPS["resolve_inbox"][0]):
    with repo.LOCK, inbox._LOCK:
        _require(run["evidence"].get("approval") and run["evidence"].get("reaction"), "missing_confirmation")
        guard(action)
        status = "failed"
        try:
            archived = inbox.archive(job["item_id"])
            _require(archived["item"]["processing_status"] == "archived", "missing_confirmation")
            status = "ok"
        finally:
            if "execution_trace" in run:
                run["execution_trace"].append(dict(step="resolve_inbox", method="ARCHIVE",
                                                   target="{item_id}", status=status))
        run["evidence"]["resolved"] = True
        run["history"].append(dict(status="inbox.confirmed", at=store.now_iso()))
        run["receipt"] = approval_summary(run)
        repo.save("runs", run)
        inbox.notify_source_change("chatzone")
    return "resolved"


def _apply(job, owner, raw, run, outputs):
    """Compatibility for already installed and authorized v1 recipes."""
    from server import inbox_safari
    _require(outputs.get("actions") == ACTIONS and all(outputs.get(k) is True
             for k in ("channel", "sender", "repository")))
    guard = _guard_for(job, run, owner, raw)
    _reserve(job, run, guard, "safari.inspect")
    inbox_safari.perform(job["event"], owner, raw, guard)
    _resolve(job, run, guard)


class _ApprovalSteps:
    """Only a verified collector delivery can supply individual host receipts."""

    steps = approval_skill.STEPS

    def __init__(self, job, owner, raw):
        self.job, self.owner, self.raw = job, owner, raw

    def _fresh_authority(self):
        # Refresh membership, source and identity before each write. These
        # calls can take time, so the local guard runs again immediately after.
        from server.inbox_collector import _cz_identity
        rule, item, _ = _check(self.job)
        current = _source_call("whoami", _cz_identity)
        _require(all(current.get(k) == self.owner[k] for k in ("user_id", "username")), "wrong_account")
        _require(predicates.evaluate(rule, item, _lookup(item))["matched"])
        _require(_fresh(self.job["event"], item, self.owner) == self.raw, "message_changed")

    def _perform(self, step, browser, run, guard):
        action, effect = self.steps[step]
        if effect != "read":
            self._fresh_authority()
        if step == "inspect_post":
            _reserve(self.job, run, guard, action)
            return browser.inspect_post()
        if step == "resolve_inbox":
            _require(run["evidence"].get("verified"), "missing_confirmation")
            return _resolve(self.job, run, guard, action)
        if step == "click_approve":
            if browser.existing:
                run["skipped"] = {step: "existing"}
            if browser.existing:
                guard("safari.skipped")
            else:
                guard(action, intent_sha=browser.sha)
            answer = browser.click_approve()
            guard("safari.confirmed", sha=browser.sha, approval=answer)
            return answer
        guard(action)
        if step == "open_mr":
            return browser.open_mr()
        if step == "find_approve":
            return browser.find_approve()
        if step == "confirm_approval":
            answer = browser.confirm_approval()
            guard("safari.verified", verified=True)
            return answer
        if step == "react_approved":
            _require(run["evidence"].get("verified"), "missing_confirmation")
            answer = browser.react_approved()
            guard("chatzone.confirmed", reaction=True)
            return answer
        raise LoomError("policy_denied")

    def execute(self, run, version):
        from server import inbox_safari
        _require(approval_skill.generation(version) == 2 and run["origin"] == "inbox"
                 and run["input"]["event"] == self.job["event"] and run["task"] == self.job["task"])
        event = self.job["event"]
        expected = dict(channel=True, sender=True, repository=True, data=event["data"], url=event["data"]["url"])
        guard = _guard_for(self.job, run, self.owner, self.raw)
        engine = LocalEngine()
        answers, checkpoint = {}, None

        def advance():
            return engine.call("run", document=version["document"], input=run["input"], run=run["id"],
                               answers=answers, checkpoint=checkpoint, expect_plan=run["hash"],
                               **loom_connectors.fields(version))

        # Keep checkpoints private and local to this attempt. A crash can leave
        # an external outcome uncertain. The persistent reservation forbids replay.
        with inbox_safari.ApprovalBrowser(event, self.owner, self.raw) as browser:
            for step in approval_skill.STEPS:
                result = advance()
                op = "assistant." + step
                request = dict(op=op, step=step, request=step)
                if step == "open_mr":
                    request["url"] = browser.url
                n = run["steps"].index(step)
                previous = checkpoint
                checkpoint = result.get("checkpoint")
                values = checkpoint.get("results") if isinstance(checkpoint, dict) else None
                prefix = run["steps"][:n]
                required = expected.keys() - ({"data", "url"} if step == "inspect_post" else set())
                computed = {k: expected[k] for k in prefix if k in expected}
                _require(result.get("status") == "waiting" and result.get("question") == request
                         and result.get("hash") == run["hash"] and result.get("total") == run["total"]
                         and result.get("completed") == n and isinstance(values, list) and len(values) == n
                         and isinstance(checkpoint, dict) and checkpoint.get("binding")
                         and (not previous or previous["binding"] == checkpoint["binding"])
                         and (not previous or repo.key(values[:len(previous["results"])]) == repo.key(previous["results"]))
                         and required <= set(prefix)
                         and repo.key({k: v for k, v in zip(prefix, values) if k in expected}) == repo.key(computed),
                         "invalid_response")
                run.update(completed=n, step=step)
                answer = self._perform(step, browser, run, guard)
                answers[step] = answer
                expected[step] = answer if step in ("find_approve", "click_approve") else True
        result = advance()
        _require(result.get("status") == "succeeded", "invalid_response")
        self.answers = answers
        return result

    def __call__(self, run, outputs):
        # Completing a plan or even sending a click is insufficient. Both
        # remote confirmations, local resolution and the typed result must agree.
        evidence = run["evidence"]
        _require(outputs.get("actions") == ACTIONS and outputs.get("button") == self.answers["find_approve"]
                 and outputs.get("clicked") == self.answers["click_approve"] == evidence.get("approval")
                 and evidence.get("verified")
                 and all(outputs.get(k) is True for k in ("channel", "sender", "repository", "inspected",
                                                           "opened", "confirmed", "reacted")),
                 "missing_confirmation")


class _ApprovalPorts(_ApprovalSteps):
    """Serve requests from the pinned graph. Never interpret an arbitrary browser command."""

    def execute(self, run, version):
        from server import inbox_safari
        event = self.job["event"]
        _require(approval_skill.generation(version) == 3 and run["origin"] == "inbox"
                 and repo.key(run["input"]["event"]) == repo.key(event) and run["task"] == self.job["task"])
        guard = _guard_for(self.job, run, self.owner, self.raw)
        engine = LocalEngine()
        answers, receipts, checkpoint = {}, {}, None
        self.answers = {}
        nodes = {s["id"]: s for s in version["document"]["steps"]}
        order = run["steps"]
        # No global executor, open page, credential or raw browser program is
        # exposed to an author. A request only carries typed, bound port values.
        with inbox_safari.ApprovalBrowser(event, self.owner, self.raw) as browser:
            for _ in range(len(approval_skill.PORTS) + 1):
                result = engine.call("run", document=version["document"], input=run["input"],
                                     run=run["id"], answers=answers, checkpoint=checkpoint,
                                     expect_plan=run["hash"], **loom_connectors.fields(version))
                if result.get("status") == "succeeded":
                    _require("resolve_inbox" in receipts, "missing_confirmation")
                    return result
                n = result.get("completed")
                previous, checkpoint = checkpoint, result.get("checkpoint")
                values = checkpoint.get("results") if isinstance(checkpoint, dict) else None
                _require(result.get("status") == "waiting" and result.get("hash") == run["hash"]
                         and result.get("total") == run["total"] and type(n) is int and 0 <= n < len(order)
                         and isinstance(values, list) and len(values) == n and checkpoint.get("binding")
                         and (not previous or (previous["binding"] == checkpoint["binding"]
                              and repo.key(values[:len(previous["results"])]) == repo.key(previous["results"]))),
                         "invalid_response")
                step = order[n]
                seen = dict(zip(order, values))
                _require(step in approval_skill.PORTS and step not in receipts
                         and all(k in seen and repo.key(seen[k]) == repo.key(v) for k, v in receipts.items()),
                         "invalid_response")
                def value(link):
                    if "value" in link:
                        return link["value"]
                    ref = link["ref"]
                    return seen[ref[6:]] if ref.startswith("steps.") else run["input"][ref[7:]]
                args = {key: value(link) for key, link in nodes[step]["with"].items() if key != "example"}
                _require(args.pop("when") is True and repo.key(result.get("question")) == repo.key(
                    dict(op=approval_skill.PORTS[step], step=step, args=args)), "invalid_response")
                run.update(completed=n, step=step)
                answer = self._port(step, args, browser, run, guard, seen, receipts)
                receipts[step] = answer
                answers[step] = json.dumps(answer, separators=(",", ":"), allow_nan=False)
        raise LoomError("invalid_response")

    def _port(self, step, args, browser, run, guard, seen, receipts):
        event = self.job["event"]
        if "url" in args:
            _require(args["url"] == browser.url, "invalid_response")
        if "post" in args:
            _require(args["post"] == event["id"], "invalid_response")
        if step == "inspect_post":
            _require(not receipts and all(seen.get(k) is True for k in ("channel", "sender", "repository")))
            return self._perform(step, browser, run, guard) == "verified"
        if step == "open_mr":
            _require(receipts.get("inspect_post") is True and args["browser"] == "Safari")
            return self._perform(step, browser, run, guard) == "opened"
        if step == "find_approve":
            _require(receipts.get("open_mr") is True)
            guard("safari.inspect")
            button = browser.find_approve(selector=args["selector"], labels=args["labels"])
            self.answers[step] = button
            if button == "existing":
                self.answers["click_approve"] = "existing"
                run["skipped"] = {"click_approve": "existing"}
                guard("safari.skipped", sha=browser.sha, approval="existing")
            return dict(button=button, sha=browser.sha)
        if step == "click_approve":
            _require(self.answers.get("find_approve") == "ready" and not browser.existing
                     and args["target"] == receipts["find_approve"])
            self.answers[step] = self._perform(step, browser, run, guard)
            return self.answers[step]
        if step == "read_mr":
            _require(run["evidence"].get("approval") and run["evidence"]["sha"] == browser.sha)
            guard("safari.verify")
            return browser.read_mr()
        if step == "react_approved":
            # Revalidate the raw evidence at the write boundary as well as
            # requiring a positive decision from the independent formula.
            row = receipts.get("read_mr")
            _require(row and seen.get("confirmed") is True and args["emoji"] == "approved")
            _require(row["sha"] == browser.sha and row["state"] == "opened" and row["draft"] is False,
                     "review_changed")
            _require(re.fullmatch("[1-9][0-9]*", row["viewer"]) and row["viewer"] in row["approvers"],
                     "missing_confirmation")
            guard("safari.verified", verified=True)
            return self._perform(step, browser, run, guard) == "reacted"
        if step == "resolve_inbox":
            _require(receipts.get("react_approved") is True and args["item"] == self.job["item_id"])
            return self._perform(step, browser, run, guard) == "resolved"
        raise LoomError("policy_denied")


class _ApprovalRequests(_ApprovalSteps):
    """A pure plan proposes one request. The pinned delivery authorizes each effect separately."""

    steps = approval_skill.REQUEST_STEPS

    def execute(self, run, version):
        from server import inbox_safari
        from server.approval_formula import initial_observations
        event = self.job["event"]
        obs = initial_observations()
        policy = run["input"]["policy"]
        _require(approval_skill.generation(version) == 4 and run["origin"] == "inbox"
                 and run["task"] == self.job["task"] and policy["owner_id"] == self.owner["user_id"]
                 and repo.key(run["input"]) == repo.key(dict(event=event, policy=policy, observations=obs)))
        guard = _guard_for(self.job, run, self.owner, self.raw)
        trace = _delivery_trace.get() or _DeliveryTrace()
        run["execution_trace"] = trace.rows
        run["evidence"]["verified"] = False
        engine = LocalEngine()
        doc = version["document"]
        sample = next(s["with"] for s in approval_skill.template_v3()["document"]["steps"]
                      if s["id"] == "find_approve")
        query = {k: sample[k]["value"] for k in ("selector", "labels")}
        post = "/api/v4/posts/" + quote(event["id"], safe="")
        data = event["data"]
        mr = "/api/v4/projects/" + quote(data["repository"], safe="") + "/merge_requests/" + data["iid"]
        reaction = dict(post_id=event["id"], user_id=self.owner["user_id"], emoji_name="approved")
        seen = set()
        dependencies = loom_connectors.fields(version)
        operations = approval_skill.bound_operations(version.get("connectors") or [],
                                                      dependencies.get("dependencies", []))

        def advance():
            # Observations are private to this attempt. The original immutable
            # event, rule and empty snapshot remain the delivery fingerprint.
            result = engine.call("run", document=doc, input=dict(run["input"], observations=obs),
                                 run=run["id"], expect_plan=run["hash"], **dependencies)
            out = result.get("outputs")
            _require(result.get("status") == "succeeded" and result.get("hash") == run["hash"]
                     and result.get("completed") == result.get("total") == run["total"]
                     and loom._typed(version["plan"]["outputs"], out), "invalid_response")
            _require(all(out.get(k) is True for k in ("channel", "sender", "repository", "allowed")))
            run["passes"] = run.get("passes", 0) + 1
            return result

        def request(step, **expected):
            result = advance()
            out = result["outputs"]
            if not out.get("request") and obs["read"] and not out["confirmed"]:
                raise LoomError("review_changed" if obs["mr"]["sha"] != obs["target"]["sha"]
                                else "missing_confirmation")
            if not out.get("request") and obs["checked"] and not out["reacted"]:
                raise LoomError("reaction_failed")
            _require(step in run["steps"] and step not in seen and
                     repo.key(out["request"]) == repo.key(dict(step=step, **expected)), "invalid_response")
            if operations:
                operation = operations.get(out["request"]["step"])
                _require(operation is not None, "connector_mismatch")
                run.setdefault("connector_calls", []).append(dict(step=step, **operation))
            seen.add(step)
            trace.step = step
            run.update(step=step, completed=run["steps"].index(step))
            return out

        with inbox_safari.ApprovalBrowser(event, self.owner, self.raw) as browser:
            browser.on_trace = trace.add
            request("inspect_post", method="GET", path=post)
            obs["inspected"] = self._perform("inspect_post", browser, run, guard) == "verified"
            request("open_mr", browser="Safari", url=browser.url)
            obs["opened"] = self._perform("open_mr", browser, run, guard) == "opened"
            request("find_approve", url=browser.url, **query)
            guard(self.steps["find_approve"][0])
            button = browser.find_approve(**query)
            obs["target"] = dict(button=button, sha=browser.sha)
            if button == "existing":
                run["skipped"] = {"click_approve": "existing"}
                trace.skip("click_approve", "Approve")
                guard("safari.skipped", sha=browser.sha, approval="existing")
            else:
                _require(button == "ready" and not browser.existing)
                request("click_approve", url=browser.url, target=obs["target"])
                obs["clicked"] = self._perform("click_approve", browser, run, guard)
            request("read_mr", method="GET", path=mr)
            guard(self.steps["read_mr"][0])
            row = browser.read_mr()
            obs.update(read=True, mr=row)
            out = request("list_reactions", method="GET", path=post + "/reactions")
            _require(out["confirmed"] is True and row["sha"] == browser.sha
                     and row["state"] == "opened" and row["draft"] is False
                     and re.fullmatch("[1-9][0-9]*", row["viewer"]) and row["viewer"] in row["approvers"]
                     and run["evidence"].get("approval") in ("existing", "approved"), "missing_confirmation")
            guard("safari.verified", verified=True)
            guard(self.steps["list_reactions"][0])
            obs.update(listed=True, reactions=browser.list_reactions())
            if reaction not in obs["reactions"]:
                out = request("react_approved", method="POST", path="/api/v4/reactions", body=reaction)
                _require(out["confirmed"] is True and out["reacted"] is False, "missing_confirmation")
                self._fresh_authority()
                guard(self.steps["react_approved"][0])
                browser.submit_reaction()
                obs["submitted"] = True
                request("verify_reaction", method="GET", path=post + "/reactions")
                guard(self.steps["verify_reaction"][0])
                obs.update(checked=True, reactions=browser.list_reactions())
            else:
                run.setdefault("skipped", {}).update(react_approved="existing", verify_reaction="existing")
                trace.skip("react_approved", "/api/v4/reactions")
                trace.skip("verify_reaction", "/api/v4/posts/{post_id}/reactions")
            if reaction in obs["reactions"]:
                guard("chatzone.confirmed", reaction=True)
            out = request("resolve_inbox", item=self.job["item_id"])
            _require(out["confirmed"] is True and out["reacted"] is True
                     and run["evidence"].get("reaction") is True, "reaction_failed")
            obs["resolved"] = self._perform("resolve_inbox", browser, run, guard) == "resolved"
        return advance()

    def __call__(self, run, outputs):
        _require(outputs["request"] == {} and all(outputs[k] is True for k in ("confirmed", "reacted", "resolved"))
                 and all(run["evidence"].get(k) is True for k in ("verified", "reaction", "resolved")),
                 "missing_confirmation")


def _dispatch(job):
    # Keep the preflight reads with this delivery only. Nested previews and
    # subsequent deliveries must not inherit another task's journal.
    token = _delivery_trace.set(_DeliveryTrace())
    try:
        return _dispatch_one(job)
    finally:
        _delivery_trace.reset(token)


def _dispatch_one(job):
    from server.inbox_collector import _cz_identity
    rule, item, pin = _check(job)
    event = job["event"]
    mode = _mode(rule["skill"])
    lookup = _lookup(item)
    result = predicates.evaluate(rule, item, lookup)
    if not result["matched"]:
        return "ignored"
    owner = {}
    if item["source"] == "chatzone":
        owner = _source_call("whoami", _cz_identity)
        _require(owner.get("user_id") and owner.get("username"), "unknown_owner")
        if owner["user_id"] == item["sender"]:
            return "ignored"
    inputs = {"event": event}
    raw = None
    launch = None
    if mode == "approve":
        _approval_scope(rule)
        group = rule["groups"][result["candidates"][0]]
        inputs["policy"] = _group_policy(group, item, owner, lookup)
        raw = _fresh(event, item, owner)
    if mode == "browser":
        from server import loom_inbox_browser
        binding = repo.get("skills", repo.key(rule["skill"]))
        link = binding["inbox_link"]
        number = loom_inbox_browser.message_number(link, item["body"])
        if number is None:
            return "ignored"
        version = repo.version_of(repo.get("definitions", pin["formula"]), pin["version"])
        launch = loom_inbox_browser.InboxLaunch(job, binding, version, number)
        inputs = launch.inputs
        original = _fresh(event, item, owner, approval=False)
        _require(loom_inbox_browser.message_number(link, original) == number, "message_changed")
    elif mode != "task":
        d = repo.get("definitions", pin["formula"])
        version = repo.version_of(d, pin["version"])
        doc = version["document"]
        if mode == "approve":
            inputs = _approval_inputs(doc, event, inputs["policy"])
        result = LocalEngine().call("simulate", run=job["id"], document=doc, input=inputs,
                                    expect_plan=pin["hash"], **loom_connectors.fields(version))
        _require(result["hash"] == pin["hash"], "binding_changed")
        if mode == "approve" and not _allowed(doc, event, result["outputs"]):
            return "ignored"
    with repo.LOCK, store._WRITE_LOCK:
        _check(job)
        if mode == "approve":
            _require(not repo.get("effects", repo.key(SKILL, event["source"], event["id"]),
                                  optional=True), "already_attempted")
        keys = ("formula", "version", "hash", "binding_rev") if launch else ("formula", "version", "hash")
        task = store.run_skill(rule["skill"], trigger="inbox", schedule_occurrence=job["id"],
                               context_links=["/api/inbox/" + item["item_id"]],
                               inbox_event=event, formula_pin={k: pin[k] for k in keys if k in pin},
                               **({"inbox_launch": launch} if launch else {}))
        _require(task and task["status"] == "open", "task_unavailable")
        if launch:
            job["browser_proof"] = launch.proof
        job["task"] = task["id"]
        repo.save("incoming", job)
    inbox.link(job["item_id"], task["id"])
    if mode == "task":
        return "created"
    callback = None
    if raw is not None:
        generation = approval_skill.generation(repo.version_of(d, pin["version"]))
        if generation in (2, 3, 4):
            adapter = {2: _ApprovalSteps, 3: _ApprovalPorts, 4: _ApprovalRequests}[generation]
            callback = adapter(job, owner, raw)
        else:
            callback = lambda run, out: _apply(job, owner, raw, run, out)
    run = loom.start(pin["formula"], pin["version"], inputs, job["id"], origin="inbox",
                     task_id=task["id"], task_rev=task["rev"], after_plan=callback,
                     **({"http_launch": launch} if launch else {}))
    job["reason"] = run.get("reason", "")
    return run["status"]


def _next_job():
    """Keep fresh, untouched approvals queued while our local host recovers."""
    from server import loom_runtime
    jobs = repo.items("incoming")
    if not jobs:
        return None
    recovering = None
    approvals = {(r["id"], r["rev"]) for r in _active() if _mode(r["skill"]) in ("approve", "browser")}
    for job in reversed(jobs):
        # A started job may already have changed GitLab. Never retry it.
        if job["status"] == "queued" and (job["rule"], job["rule_rev"]) in approvals:
            at = inbox._parse_ts(job["event"].get("time"))
            if at and -60 <= (_now() - at).total_seconds() <= 3600:
                if recovering is None:
                    recovering = loom_runtime._managed() and readiness() in ("disabled", "host_unavailable")
                if recovering:
                    continue
        return job
    return None


def _committed_delivery(job, task):
    """Reconcile only local, immutable evidence. The current rule may have changed."""
    if not loom.is_formula_task(task) or task.get("status") != "done":
        return False
    try:
        event, pin = job["event"], task["formula_pin"]
        source, item_id = event["source"], job["item_id"]
        # ChatZone deduplicates a post, other collectors a versioned inbox item.
        external = event["id"] if source == SOURCE else item_id
        if (source not in {SOURCE, "urn:assistant:email", "urn:assistant:jira", "urn:assistant:calendar"}
                or not external or not item_id or not job["rule"] or event["data"]["item_id"] != item_id
                or job["id"] != repo.key(source, external, job["rule"])
                or task["schedule_occurrence"] != job["id"] or task["id"] != job["task"]
                or task["loom_run"] != repo.key("inbox", job["id"])
                or repo.key(task["inbox_event"]) != repo.key(event)):
            return False
        run = loom.committed_run(task)
        if (not run or run["origin"] != "inbox" or run["chain"] != task["loom_run"]
                or not pin["hash"] or run["hash"] != pin["hash"] or run["name"] != pin["formula"]
                or run["version"] != pin["version"] or run["attempt"] != task["run_id"]
                or run["fingerprint"] != repo.key(run["name"], run["version"], run["input"], task["id"], "")):
            return False
        if "browser" in run or "browser_proof" in job:
            from server import loom_inbox_browser
            return source == SOURCE and loom_inbox_browser.committed(job, task, run)
        if repo.key(run["input"]["event"]) != repo.key(event):
            return False
        if task["skill"] != SKILL:
            return not run.get("managed") and set(run["input"]) == {"event"}
        evidence = run["evidence"]
        if "observations" in run["input"]:
            from server.approval_formula import initial_observations
            if (repo.key(run["input"]) != repo.key(dict(event=event, policy=run["input"]["policy"],
                                                        observations=initial_observations()))
                    or run["outputs"].get("request") != {}
                    or not all(run["outputs"].get(k) is True for k in ("confirmed", "reacted", "resolved"))
                    or evidence.get("verified") is not True):
                return False
        elif set(run["input"]) != {"event", "policy"}:
            return False
        return (run.get("managed") is True
                and evidence["item_id"] == item_id and evidence["post_id"] == external
                and evidence["approval"] in ("approved", "existing")
                and evidence["reaction"] is True and evidence["resolved"] is True
                and (not {"read_mr", "confirm_approval"}.intersection(run["steps"])
                     or evidence.get("verified") is True)
                and run["receipt"] == task["result"] == approval_summary(run)
                and approval_skill.is_approval_receipt(task, run["receipt"]))
    except (KeyError, TypeError, ValueError, LoomError):
        return False


def process_one():
    """A single consumer. Never automatically replay an ambiguous external write."""
    if not _LOCK.acquire(blocking=False):
        return False
    try:
        job = _next_job()
        if not job:
            return False
        if job["status"] == "queued":
            job["status"] = "started"
            repo.save("incoming", job)
            try:
                job["status"] = _dispatch(job)
            except Exception as exc:
                job.update(status="blocked", reason=exc.code if isinstance(exc, LoomError) else "source_unavailable")
        else:
            job.update(status="blocked", reason="interrupted")
            if not job.get("task"):
                # Task creation and the delivery journal are separate durable writes.
                task = next((t for t in store.list_tasks(status="open") if loom.is_formula_task(t)
                             and t.get("schedule_occurrence") == job["id"]
                             and t.get("inbox_event") == job["event"]), None)
                if task:
                    job["task"] = task["id"]
        with repo.LOCK:
            if not repo.get("processed", job["id"], optional=True):
                if job["status"] in ("blocked", "succeeded") and job.get("task"):
                    task = store.read_task(job["task"])
                    # Includes a lost _dispatch response after the queue commit.
                    if _committed_delivery(job, task):
                        job.update(status="succeeded", reason="")
                    elif job["status"] == "succeeded":
                        job.update(status="blocked", reason="interrupted")
                    # A crash before the first lease leaves nothing for lease expiry to find.
                    elif (task and task["status"] == "open" and not task.get("loom_run")
                          and task.get("schedule_occurrence") == job["id"]
                          and repo.key(task.get("inbox_event")) == repo.key(job["event"])):
                        loom.reconcile_interruption(task)
                repo.save("processed", {k: v for k, v in job.items()
                                        if k in ("id", "item_id", "task", "status", "reason", "rule", "rule_rev")})
            repo.path("incoming", job["id"]).unlink()
        return True
    finally:
        _LOCK.release()


async def worker():
    while True:
        try:
            if await asyncio.to_thread(process_one):
                continue
        except Exception as exc:
            LOG.warning("Inbox automation unavailable (%s)", type(exc).__name__)
        await asyncio.sleep(5)
