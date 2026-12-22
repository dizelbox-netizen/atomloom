"""Read-only inspection and replay. The editor cannot request live sequence execution."""
from __future__ import annotations

import hashlib
import json

from server import loom, loom_browser
from server.loom_client import LocalEngine, LoomError


def _encoded(value):
    raw = json.dumps(value, sort_keys=True, ensure_ascii=False, separators=(",", ":"), allow_nan=False)
    for char in "<>&\u2028\u2029":
        raw = raw.replace(char, "\\u%04x" % ord(char))
    return raw.encode()


def _require(ok):
    if not ok:
        raise LoomError("invalid_response")


def _plan(stages, plan):
    rows = plan["stages"]
    _require(plan.keys() == {"schema", "stages", "scope_sha256"} and type(plan["schema"]) is int
             and plan["schema"] == 1 and isinstance(rows, list) and len(rows) == len(stages))
    hashes, ports = [], {}
    for stage, row in zip(stages, rows):
        doc, view = stage["document"], row["plan"]
        name, profile = stage["id"], stage["profile"]
        _require(row["id"] == name and name not in ports and row["profile"] == profile
                 and loom_browser._DIGEST.fullmatch(view["hash"]) and row["inputs"] == doc.get("inputs", {})
                 and loom._typed(row["inputs"], stage["input"])
                 and view["outputs"].get("verified") == "bool" and view["outputs"].keys() == doc["outputs"].keys()
                 and doc["outputs"]["verified"] == {"ref": "steps." + row["verification_step"]})
        keys = {"id", "profile", "plan", "inputs", "verification_step"}
        if "bind" in stage:
            keys.add("bind")
            _require(stage["bind"] == row["bind"])
            for port, source in row["bind"].items():
                _require(ports[source["stage"]][source["output"]] == row["inputs"][port])
        ports[name] = view["outputs"]
        source = {s["id"]: s for s in doc["steps"]}
        seen, effects = set(), []
        for node in view["nodes"]:
            step, atom = node["id"], node["atom"]
            entry = source[step]
            deps = set(entry.get("depends_on", []))
            deps.update(arg["ref"][6:] for arg in entry.get("with", {}).values()
                        if arg.get("ref", "").startswith("steps."))
            _require(step not in seen and entry["use"] == loom_browser._key(atom)
                     and deps == set(node["dependencies"] or []) and deps <= seen)
            seen.add(step)
            if atom["effect"] != "pure":
                effects.append((step, entry["use"], atom["effect"]))
        _require(seen == source.keys() and len(seen) == len(doc["steps"]))
        if profile == "browser":
            keys.update(("browser_scope_sha256", "actions"))
            _require(effects == [(a["step"], a["atom"], "external" if a["op"] == "click" else "read")
                                 for a in row["actions"]])
            loom_browser._check_actions(doc, stage["input"], dict(row, scope_sha256=row["browser_scope_sha256"]))
        else:
            keys.update(("gets", "requests"))
            _require(row["gets"] == stage["gets"])
            order = [(g["step"], "GET") for g in row["gets"]]
            if profile == "http-action":
                keys.add("post")
                _require(_encoded(stage["post"]) == _encoded(row["post"]))
                order.insert(-1, (row["post"]["step"], "POST"))
            _require(order == [(r["step"], r["method"]) for r in row["requests"]])
            _require([(i, effect) for i, _, effect in effects] ==
                     [(i, "external" if method == "POST" else "read") for i, method in order])
            _require(all(r["conditional"] is (r["method"] == "POST" or bool(source[r["step"]].get("control")))
                         for r in row["requests"]))
        _require(row.keys() == keys)
        hashes.append([view["hash"], row.get("browser_scope_sha256", "")])
    _require(plan["scope_sha256"] == hashlib.sha256(_encoded(["action-sequence/v1", stages, hashes])).hexdigest())


def _receipt(stages, plan, result, replies):
    rows = result["stages"]
    passed = result["verified"]
    _require(type(passed) is bool and result["mode"] == "replay" and result["scope_sha256"] == plan["scope_sha256"]
             and result.keys() == {"mode", "scope_sha256", "verified", "stages"} | (set() if passed else {"stopped_at"})
             and isinstance(rows, list) and 1 <= len(rows) <= len(stages)
             and (len(rows) == len(stages) if passed else result["stopped_at"] == rows[-1]["id"]))
    values = {}
    for i, (stage, p, row) in enumerate(zip(stages, plan["stages"], rows)):
        view, outputs, name = p["plan"], row["outputs"], stage["id"]
        keys = {"id", "profile", "plan_sha256", "steps", "outputs"}
        _require(row["id"] == name and row["profile"] == p["profile"] and row["plan_sha256"] == view["hash"]
                 and row["steps"] == [n["id"] for n in view["nodes"]] and loom._typed(view["outputs"], outputs)
                 and outputs["verified"] is (passed or i < len(rows)-1))
        for port, link in p.get("bind", {}).items():
            _require(_encoded(values[link["stage"]][link["output"]]) == _encoded(stage["input"][port]))
        values[name] = outputs
        writes = [n["id"] for n in view["nodes"] if n["atom"]["effect"] == "external"]
        if writes:
            keys.add("delivery")
            _require(len(writes) == 1 and row["delivery"] in ("skipped", "simulated"))
            for key, link in stage["document"]["outputs"].items():
                if link == {"ref": "steps." + writes[0]}:
                    _require(outputs[key] == row["delivery"])
        if stage["profile"] == "browser":
            keys.add("checks")
            checks = row["checks"]
            _require(checks.keys() == {n["id"] for n in view["nodes"] if n["atom"]["output"] == "bool"}
                     and all(type(v) is bool for v in checks.values())
                     and outputs["verified"] is checks[p["verification_step"]]
                     and all(checks[k] is v for k, v in replies[name].items() if type(v) is bool))
            if writes:
                click = next(s for s in stage["document"]["steps"] if s["id"] == writes[0])
                ref = click["with"]["enabled"]["ref"]
                _require(ref.startswith("steps.") and checks[ref[6:]] is (row["delivery"] == "simulated"))
        _require(row.keys() == keys)


def inspect(body, *, replay):
    if not isinstance(body, dict) or body.keys() != ({"sequence", "replies"} if replay else {"sequence"}):
        raise LoomError("invalid_input")
    spec = body["sequence"]
    if not isinstance(spec, dict) or not isinstance(spec.get("stages"), list):
        raise LoomError("invalid_input")
    host = LocalEngine()
    plan = host.call("action_sequence_plan", document=spec)
    try:
        _plan(spec["stages"], plan)
        if not replay:
            return {"mode": "plan", "plan": plan}
        replies = body["replies"]
        result = host.call("action_sequence_replay", document=spec, input=replies)
        _receipt(spec["stages"], plan, result, replies["stages"])
        return {"mode": "replay", "plan": plan, "result": result}
    except (ValueError, KeyError, IndexError, AttributeError, TypeError, StopIteration, RecursionError) as exc:
        raise LoomError("invalid_response") from exc
