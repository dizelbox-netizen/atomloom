"""Portable browser formulas. This bridge accepts only plans and synthetic observations."""
from __future__ import annotations

import hashlib
import json
from pathlib import Path
import re
from urllib.parse import urlsplit

from server import loom
from server.loom_client import LocalEngine, LoomError

_EXAMPLES = Path(__file__).with_name("browser_examples")
_DIGEST = re.compile(r"[0-9a-f]{64}")


def _key(atom):
    return atom["name"] + "@" + atom["version"]


def _operation(atom, operations):
    # Versions and dispatch come from the planner. These are the wire shapes
    # understood by this client, independent of connector and atom names.
    op = operations[_key(atom)]
    if op not in ("open", "button", "click", "matches", "get"):
        raise LoomError("invalid_response")
    ports = {"url": "string"}
    if op not in ("open", "get"):
        ports.update(selector="string", text="string")
    if op == "click":
        ports["enabled"] = "bool"
    capability = {"open": "browser.navigate", "click": "browser.click", "get": "network.get"}.get(op, "browser.inspect")
    if (atom.get("inputs") != ports or atom.get("effect") != ("external" if op == "click" else "read")
            or atom.get("output") != ("bool" if op in ("button", "matches") else "string")
            or atom.get("capabilities") != [capability]):
        raise LoomError("invalid_response")
    return op


def _scope(plan_hash, inputs, actions):
    # browser/v1 uses Go's encoding/json order for struct fields and
    # sorted map keys for the input tree. Go also escapes HTML and U+2028/9.
    encoded = json.dumps(inputs, sort_keys=True, ensure_ascii=False, separators=(",", ":"), allow_nan=False)
    ordered = [{k: a[k] for k in ("step", "atom", "op", "url", "selector", "text") if k in a} for a in actions]
    raw = json.dumps(["browser/v1", plan_hash, json.loads(encoded), ordered],
                     ensure_ascii=False, allow_nan=False, separators=(",", ":"))
    for char in "<>&\u2028\u2029":
        raw = raw.replace(char, "\\u%04x" % ord(char))
    return hashlib.sha256(raw.encode()).hexdigest()


def _check_actions(doc, inputs, plan):
    actions = plan["actions"]
    source = {row["id"]: row["with"] for row in doc["steps"] if "with" in row}
    page = actions[0]
    last = actions[-1]
    has_get = any(a["op"] == "get" for a in actions)
    if (page["op"] != "open" or not 2 <= len(actions) <= 12
            or last["op"] != ("get" if has_get else "matches")
            or plan["scope_sha256"] != _scope(plan["plan"]["hash"], inputs, actions)):
        raise LoomError("invalid_response")
    verified = doc["outputs"]["verified"]["ref"]
    if not verified.startswith("steps."):
        raise LoomError("invalid_response")
    if has_get:
        connected = set()
        pending = [verified[6:]]
        while pending:
            step = pending.pop()
            if step in connected:
                continue
            connected.add(step)
            for port in source.get(step, {}).values():
                ref = port.get("ref", "")
                if ref.startswith("steps."):
                    pending.append(ref[6:])
        if last["step"] not in connected or plan.get("verification_step") != verified[6:]:
            raise LoomError("invalid_response")
    elif verified != "steps." + last["step"]:
        raise LoomError("invalid_response")
    base = urlsplit(page["url"])
    for action in actions:
        args = source[action["step"]]
        if (action is page) != (action["op"] == "open"):
            raise LoomError("invalid_response")
        direct = action["op"] in ("open", "get")
        if direct:
            target = urlsplit(action["url"])
            if ((target.scheme, target.netloc) != (base.scheme, base.netloc)
                    or set(action) != {"op", "atom", "step", "url"}):
                raise LoomError("invalid_response")
        elif action["url"] != page["url"] or args["url"] != {"ref": "steps." + page["step"]}:
            raise LoomError("invalid_response")
        for key in (("url",) if direct else ("selector", "text")):
            value = args[key]
            if value != {"value": action[key]}:
                ref = value["ref"]
                if not ref.startswith("inputs.") or inputs[ref[7:]] != action[key]:
                    raise LoomError("invalid_response")


def _observation(value):
    return type(value) is bool or isinstance(value, str) and len(value.encode("utf-8")) <= 1 << 20


def profiles():
    host = LocalEngine()
    result = host.call("browser_profiles")
    atoms = result.get("atoms")
    operations = result.get("operations")
    if (not isinstance(operations, dict) or not isinstance(atoms, list) or not atoms or not all(
            isinstance(a, dict) and isinstance(a.get("name"), str) and a["name"]
            and isinstance(a.get("version"), str) and a["version"] and isinstance(a.get("capabilities"), list)
            for a in atoms) or len(operations) != len(atoms) or operations.keys() != set(map(_key, atoms))):
        raise LoomError("invalid_response")
    for atom in atoms:
        _operation(atom, operations)
    profile_names = {a["name"] for a in atoms}
    examples = {}
    for path in sorted(_EXAMPLES.glob("[A-Za-z]*.json")):
        if path.is_symlink() or not path.is_file():
            continue
        try:
            item = json.loads(path.read_bytes())
            if (not isinstance(item, dict) or set(item) != {"document", "sample", "replay", "expected"}
                    or not all(isinstance(v, dict) for v in item.values())
                    or not all(_observation(v) for v in item["replay"].values())):
                continue
            doc = item["document"]
            name = doc["name"]
            keys = {s["use"] for s in doc["steps"] if s["use"].partition("@")[0] in profile_names}
            if (not keys <= operations.keys() or not any(operations[k] == "open" for k in keys)
                    or not re.fullmatch(r"[a-zA-Z][a-zA-Z0-9_-]{0,63}", name)):
                continue
            examples[name] = item if name not in examples else None
        except (ValueError, KeyError, TypeError, AttributeError, OSError, RecursionError):
            continue
    return dict(atoms=atoms, operations=operations, examples=[v for v in examples.values() if v is not None])


def inspect(body, *, replay):
    keys = {"document", "input"} | ({"replay"} if replay else set())
    if (not isinstance(body, dict) or body.keys() != keys or not all(isinstance(v, dict) for v in body.values())
            or replay and (not 1 <= len(body["replay"]) <= 12 or
                           not all(_observation(v) for v in body["replay"].values()))):
        raise LoomError("invalid_input")
    doc = body["document"]
    rows = doc.get("steps")
    if (not isinstance(rows, list) or not rows or not isinstance(doc.get("outputs"), dict)
            or not all(isinstance(s, dict) and isinstance(s.get("id"), str)
                       and isinstance(s.get("use"), str) for s in rows)):
        raise LoomError("invalid_input", "document")
    host = LocalEngine()
    plan = host.call("browser_plan", document=doc, input={"input": body["input"]})
    try:
        plan = dict(plan)
        operations = plan.pop("operations")
        view = plan["plan"]
        steps = {s["id"]: s["use"] for s in rows}
        nodes = view["nodes"]
        order = [n["id"] for n in nodes]
        effects = [(n["id"], _key(n["atom"]), _operation(n["atom"], operations))
                   for n in nodes if n["atom"]["effect"] != "pure"]
        if (not _DIGEST.fullmatch(plan["scope_sha256"]) or not _DIGEST.fullmatch(view["hash"])
                or len(order) != len(rows) or len(set(order)) != len(rows)
                or any(_key(n["atom"]) != steps[n["id"]] for n in nodes)
                or view["outputs"].keys() != doc["outputs"].keys() or view["outputs"]["verified"] != "bool"
                or not effects or effects != [(a["step"], a["atom"], a["op"]) for a in plan["actions"]]
                or any(set(a) not in ({"step", "atom", "op", "url"}, {"step", "atom", "op", "url", "selector", "text"})
                       or not all(isinstance(v, str) for v in a.values()) for a in plan["actions"])):
            raise LoomError("invalid_response")
        _check_actions(doc, body["input"], plan)
    except (KeyError, IndexError, AttributeError, TypeError, ValueError, RecursionError) as exc:
        raise LoomError("invalid_response") from exc
    if not replay:
        return dict(mode="plan", **plan)
    result = host.call("browser_replay", document=doc, input={"input": body["input"], "replay": body["replay"]})
    try:
        actions = plan["actions"]
        clicks = [a["step"] for a in actions if a["op"] == "click"]
        checks = result["checks"]
        observations = {a["step"]: a["op"] for a in actions if a["op"] in ("button", "matches", "get")}
        required = {"mode", "plan_sha256", "scope_sha256", "steps", "outputs", "checks"}
        if clicks:
            required.add("delivery")
            arg = next(s for s in rows if s["id"] == clicks[0])["with"]["enabled"]["ref"]
            if (len(clicks) != 1 or result["delivery"] not in ("simulated", "skipped")
                    or not arg.startswith("steps.") or checks[arg[6:]] is not (result["delivery"] == "simulated")
                    or any(result["outputs"][k] != result["delivery"] for k, v in doc["outputs"].items()
                           if v == {"ref": "steps." + clicks[0]})):
                raise LoomError("invalid_response")
        if (result.keys() != required or result["mode"] != "replay" or result["plan_sha256"] != view["hash"]
                or result["scope_sha256"] != plan["scope_sha256"] or result["steps"] != order
                or not loom._typed(view["outputs"], result["outputs"])
                or clicks != [n["id"] for n in nodes if n["atom"]["effect"] == "external"]
                or checks.keys() != {n["id"] for n in nodes if n["atom"]["output"] == "bool"}
                or any(type(v) is not bool for v in checks.values())
                or body["replay"].keys() != observations.keys()
                or any((not isinstance(v, str) if observations[k] == "get" else checks[k] is not v)
                       for k, v in body["replay"].items())
                or result["outputs"]["verified"] is not checks[doc["outputs"]["verified"]["ref"][6:]]):
            raise LoomError("invalid_response")
    except (KeyError, IndexError, AttributeError, TypeError, StopIteration) as exc:
        raise LoomError("invalid_response") from exc
    return dict(mode="replay", result=result, **plan)


def _fixture(data):
    if not isinstance(data, dict) or data.keys() != {"replay"} or not isinstance(data["replay"], dict):
        raise LoomError("invalid_input", "browser")
    return data["replay"]


def validate(document, sample, expected, fixtures):
    """Compile and run the example with the exact observations before storage."""
    trial = inspect(dict(document=document, input=sample, replay=_fixture(fixtures)), replay=True)
    view = trial["plan"]
    if (not loom._typed(view["outputs"], expected)
            or any(a["op"] == "click" for a in trial["actions"]) and expected.get("verified") is not True):
        raise LoomError("invalid_input", "expected")
    return dict(plan=view, name=document["name"], inputs=document["inputs"])


def valid_scope(version, scope):
    if (any(k in version for k in ("http", "connectors", "connector_pins"))
            or version.get("hybrid") or "browser.navigate" not in scope
            or not scope <= {"browser.navigate", "browser.inspect", "browser.click", "network.get"}):
        return False
    for node in version["plan"]["nodes"]:
        spec = node["atom"]
        caps = spec.get("capabilities", [])
        if spec["effect"] == "pure":
            if caps:
                return False
        elif (len(caps) != 1 or spec["effect"] != ("external" if caps[0] == "browser.click" else "read")):
            return False
    return True


def inspect_saved(version, inputs, *, replay):
    from server import loom_repo as repo
    if (not valid_scope(version, set(version["scope"])) or not repo.evidence_matches(version)
            or not loom._typed(version["inputs"], inputs)):
        raise LoomError("verification_failed")
    body = dict(document=version["document"], input=inputs)
    if replay:
        body["replay"] = _fixture(version["browser"])
    checked = inspect(body, replay=replay)
    if repo.key(checked["plan"]) != repo.key(version["plan"]):
        raise LoomError("version_drift")
    return checked


def simulate(version, inputs):
    trial = inspect_saved(version, inputs, replay=True)
    result = trial["result"]
    total = len(result["steps"])
    return dict(result, status="succeeded", preview_only=True, completed=total, total=total,
                hash=result["plan_sha256"], actions=trial["actions"])
