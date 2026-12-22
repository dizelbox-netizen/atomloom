"""Map one authenticated inbox link to typed browser inputs, without editing the formula."""
from __future__ import annotations

import hashlib
import re
import time
from urllib.parse import urlsplit

from server import inbox_triggers, loom_http, loom_http_skill, loom_repo as repo, store
from server.loom_client import LoomError


def _require(ok, code="invalid_mapping"):
    if not ok:
        raise LoomError(code, "inbox_link")


def _digest(data):
    return hashlib.sha256(loom_http._canonical(data)).hexdigest()


def _template(value):
    _require(isinstance(value, str) and len(value) <= 2048 and value.count("{id}") == 1
             and re.fullmatch(r"https?://[A-Za-z0-9.\[\]:-]+/[A-Za-z0-9._~{}/-]+", value))
    try:
        url = urlsplit(value)
        valid = (url.hostname and not url.netloc.endswith(":") and url.port != 0
                 and (url.scheme == "https" or url.hostname == "127.0.0.1" and url.port))
    except ValueError:
        valid = False
    _require(valid)
    for part in url.path[1:].split("/"):
        _require(part == "{id}" or part not in (".", "..") and re.fullmatch(r"[A-Za-z0-9._~-]+", part))


def resource(link, url):
    template = link["templates"][link["page"]]
    left, right = template.split("{id}")
    match = isinstance(url, str) and len(url) <= 2048 and re.fullmatch(
        re.escape(left) + r"([1-9][0-9]{0,18})" + re.escape(right), url)
    _require(match and int(match[1]) < 2**63, "invalid_input")
    return int(match[1])


def render(link, defaults, number):
    _require(type(number) is int and 0 < number < 2**63)
    urls = {k: template.replace("{id}", str(number)) for k, template in link["templates"].items()}
    _require(all(len(v) <= 2048 for v in urls.values()))
    if "number" in link:
        urls[link["number"]] = number
    return dict(defaults, **urls)


def preview_inputs(binding, supplied):
    _require(isinstance(supplied, dict) and supplied.keys() == {"url"}, "invalid_input")
    link = binding["inbox_link"]
    number = resource(link, supplied["url"])
    return render(link, binding["defaults"], number), number


def example(version, link, defaults):
    """Check the saved input contract without touching the runtime or the network."""
    from server import loom
    _require(repo.external_profile(version) == "browser" and isinstance(link, dict)
             and link.keys() in ({"page", "templates"}, {"page", "templates", "number"})
             and isinstance(defaults, dict))
    templates, page = link["templates"], link["page"]
    _require(isinstance(templates, dict) and 1 <= len(templates) <= 9
             and isinstance(page, str) and page in templates)
    fields = set(templates)
    for field, value in templates.items():
        _require(version["inputs"].get(field) == "string")
        _template(value)
    if "number" in link:
        key = link["number"]
        _require(isinstance(key, str) and version["inputs"].get(key) == "int64")
        fields.add(key)
    _require(set(defaults) == set(version["inputs"]) - fields)
    sample = version["sample"]
    number = resource(link, sample[page])
    args = render(link, defaults, number)
    _require(loom._typed(version["inputs"], args) and all(args[k] == sample[k] for k in fields))
    return args, number


def check_ports(version, link, actions):
    """A template can feed the page or a GET. Never interpolate a selector or a button label."""
    ports = {row["id"]: row.get("with", {}) for row in version["document"]["steps"]}
    templates, number = link["templates"], link.get("number")
    used = set()
    for action in actions:
        for port, value in ports[action["step"]].items():
            ref = value.get("ref", "")
            field = ref[7:] if ref.startswith("inputs.") else None
            if action["op"] == "open" and port == "url":
                _require(field == link["page"])
            if field in templates:
                _require(port == "url" and action["op"] in ("open", "get"))
                used.add(field)
            if number:
                _require(field != number)
    _require(used == set(templates))
    if number:
        _require({"ref": "inputs." + number} not in version["document"]["outputs"].values())


def validate_rule(rule):
    _require(rule["source"] == "chatzone" and rule["action"] == "skill", "wrong_source")
    inbox_triggers.validate(rule["source"], rule["groups"])
    for group in rule["groups"]:
        def exact(field):
            return inbox_triggers.exact(group, field)

        _require(exact("channel") or exact("channel_id") or exact("channel_type") == {"direct"})
        _require(exact("sender") or exact("member_of"))
        _require(all(re.fullmatch("[a-z0-9]{26}", value) for value in exact("channel_id") | exact("sender")))


def pin(binding, version, skill_hash, *, definition=None):
    from server import loom
    _require(not binding["mapping"] and not binding.get("json_inputs") and not binding["allow_hybrid"])
    args, _ = example(version, binding["inbox_link"], binding["defaults"])
    definition = definition or repo.get("definitions", binding["name"])
    skill = store.read_skill(binding["skill"])
    _require(skill and not loom.event_inputs_required(skill) and not store.read_skill_workflow(binding["skill"])
             and hashlib.sha256(skill["skill"].encode()).hexdigest() == skill_hash
             and loom.choose_execution(binding, definition, version, args, skill=skill)["mode"] == "formula",
             "incompatible_skill")
    return dict(skill_hash=skill_hash, formula=binding["name"], version=binding["version"],
                hash=binding["hash"], binding_rev=binding["rev"], binding_hash=binding["checksum"])


def rule_scope(binding, version, rule_id, skill_hash=None):
    """Pin the entire saved rule, including activation time. The grant uses example inputs."""
    from server import inbox_automation
    _require(isinstance(rule_id, str) and re.fullmatch("[a-zA-Z0-9_-]{1,128}", rule_id), "inbox_rule_required")
    rule = inbox_automation._load(rule_id)
    _require(rule and rule.get("enabled") is True and rule["skill"] == binding["skill"]
             and type(rule.get("rev")) is int and 0 < rule["rev"] < 2**63, "inbox_rule_required")
    scope = _scope(binding, version, rule, skill_hash)
    _require(repo.key(pin(binding, version, scope["skill_sha256"])) == rule["target"], "binding_changed")
    return scope


def _scope(binding, version, rule, skill_hash=None):
    validate_rule(rule)
    args, example_id = example(version, binding["inbox_link"], binding["defaults"])
    scope = loom_http_skill.grant_scope(binding, args, skill_hash)
    scope["inbox"] = dict(rule_id=rule["id"], rule_rev=rule["rev"], rule_hash=_digest(rule),
                          example_id=example_id, mapping=binding["inbox_link"])
    return scope


def message_number(link, text):
    # Accept a bare link or a ChatZone autolink, never a substring of a larger URL.
    if len(re.findall(r"https?://", text, re.I)) != 1:
        return None
    match = re.search(r"(?<!\S)(?:<(https?://[^\s<>]+)>|(https?://[^\s<>]+))(?!\S)", text)
    if not match:
        return None
    try:
        return resource(link, match[1] or match[2])
    except LoomError:
        return None


def _proof(job, pin, ticket, inputs):
    return _digest([job["id"], job["rule"], job["rule_rev"], job["event"], pin, inputs, ticket])


def committed(job, task, run):
    from server import loom
    return (not run.get("managed") and run["models"] == 0 and run["verified"] is True
            and run["status"] == "succeeded" and loom._external_confirmation(run, "browser")
            and job.get("browser_proof") == _proof(job, task["formula_pin"], run["browser"], run["input"]))


def _delivery(job, binding, version, ticket, args):
    from server import inbox_automation
    _require(job["status"] == "started" and job["event"]["source"] == "urn:assistant:chatzone"
             and job["id"] == repo.key(job["event"]["source"], job["event"]["id"], job["rule"]), "policy_denied")
    rule, item, target = inbox_automation._check(job)
    _require(binding["skill"] == rule["skill"] and target["binding_hash"] == binding["checksum"], "binding_changed")
    scope = _scope(binding, version, rule, target["skill_hash"])
    number = ticket["resource_id"]
    _require(ticket["expires"] > time.time()
             and ticket["key"] == loom_http_skill.grant_key(scope)
             and message_number(binding["inbox_link"], item["body"]) == number
             and _digest(render(binding["inbox_link"], binding["defaults"], number)) == _digest(args),
             "permissions_changed")
    return scope, {k: target[k] for k in ("formula", "version", "hash", "binding_rev")}


class InboxLaunch:
    """One ephemeral launch from an authenticated collector delivery. No API accepts a ticket."""
    def __init__(self, job, binding, version, number):
        self.job_id = job["id"]
        self.inputs = render(binding["inbox_link"], binding["defaults"], number)
        scope = rule_scope(binding, version, job["rule"])
        self.ticket = loom_http_skill.preflight(binding, version, self.inputs, scope=scope, resource_id=number)

    def authorize_task(self, binding, version, occurrence, event, pin, skill_hash):
        job = repo.get("incoming", self.job_id)
        _require(self.ticket and not job.get("task") and occurrence == self.job_id and event == job["event"],
                 "policy_denied")
        scope, expected = _delivery(job, binding, version, self.ticket, self.inputs)
        _require(pin == expected and skill_hash == scope["skill_sha256"], "binding_changed")
        self.proof = _proof(job, pin, self.ticket, self.inputs)

    def consume(self, task, version, inputs):
        ticket, self.ticket = self.ticket, None
        _require(ticket and task and task["rev"] == 1 and task["status"] == "open" and not task.get("attempts")
                 and not task.get("loom_run") and task.get("runner") == "fastpath"
                 and task.get("source") == "skill" and task.get("schedule_occurrence") == self.job_id
                 and task.get("schedule_parent") == "skill:" + task["skill"], "policy_denied")
        verify_delivery(task, version, inputs, ticket)
        return ticket


def verify_delivery(task, version, inputs, ticket):
    job = repo.get("incoming", task["schedule_occurrence"])
    _require(task["id"] == job["task"] and task.get("inbox_event") == job["event"]
             and job["browser_proof"] == _proof(job, task["formula_pin"], ticket, inputs), "permissions_changed")
    binding = repo.get("skills", repo.key(task["skill"]))
    scope, pin = _delivery(job, binding, version, ticket, inputs)
    _require(task["formula_pin"] == pin and task["skill_sha256"] == scope["skill_sha256"], "permissions_changed")
    return scope
