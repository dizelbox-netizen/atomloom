"""Standalone formula documents and the offline-only bridge to the public HTTP runner."""
from __future__ import annotations

import json
from pathlib import Path
import re

from server.loom_client import LocalEngine, LoomError

_DOCUMENTS = Path(__file__).with_name("portable")


def profiles():
    """Fetch the opt-in atom descriptors without adding capabilities to the skill catalog."""
    try:
        specs = LocalEngine().call("http_profiles")
    except LoomError:
        # A host from before the action profile still supports read-only examples.
        try:
            specs = {"get": LocalEngine().call("http_profile")}
        except LoomError:
            return {}
    if not isinstance(specs, dict):
        return {}
    return {k: s for k, s in specs.items() if isinstance(s, dict)
            and isinstance(s.get("name"), str) and isinstance(s.get("version"), str)
            and isinstance(s.get("inputs"), dict) and s.get("output") == "string"
            and ((k == "get" and s["name"] == "http.get" and s.get("effect") == "read")
                 or (k == "post" and s["name"] == "http.post_json_if" and s.get("effect") in ("external", "write")))}


def _atom_key(spec):
    return spec["name"] + "@" + spec["version"]


def _compatible_workspace(item, specs):
    required = {"document", "presentation", "sample", "expected", "reads"}
    if (not isinstance(item, dict) or item.keys() not in (required, required | {"post"})
            or not all(isinstance(item[k], dict) for k in required - {"reads"})):
        return False
    doc, reads = item["document"], item["reads"]
    if (not isinstance(doc.get("name"), str) or not re.fullmatch(r"[A-Za-z][A-Za-z0-9_-]{0,63}", doc["name"])
            or type(doc.get("schema")) is not int or doc["schema"] != 1
            or not isinstance(doc.get("inputs"), dict) or not isinstance(doc.get("outputs"), dict)
            or not isinstance(doc.get("steps"), list) or not isinstance(reads, list) or not 1 <= len(reads) <= 8
            or not all(isinstance(r, dict) and set(r) == {"step", "url", "body"}
                       and all(isinstance(v, str) for v in r.values()) for r in reads)):
        return False
    get = _atom_key(specs["get"])
    post = _atom_key(specs["post"]) if "post" in specs else None
    ids, gets, writes = set(), set(), []
    for step in doc["steps"]:
        name, use = step["id"], step["use"]
        if not isinstance(name, str) or not name or name in ids or not isinstance(use, str):
            return False
        ids.add(name)
        if use == get:
            gets.add(name)
        elif use == post:
            writes.append(name)
        elif use.startswith("http."):
            return False
        if any(key.startswith("http.") for key in step.get("control", {}).get("cases", {}).values()):
            return False
    if len(gets) != len(reads) or gets != {row["step"] for row in reads}:
        return False
    if "post" not in item:
        return not writes
    grant = item["post"]
    return (len(gets) >= 2 and isinstance(grant, dict) and set(grant) == {"step", "url", "body"}
            and writes == [grant["step"]] and isinstance(grant["url"], str) and isinstance(grant["body"], dict))


def examples() -> list[dict]:
    """Return independent workspaces by document name, without granting any capability."""
    specs = profiles()
    if not specs.get("get"):
        return []
    by_name = {}
    for path in sorted(_DOCUMENTS.glob("*.json")):
        if path.name.startswith(".") or path.is_symlink() or not path.is_file():
            continue
        try:
            item = json.loads(path.read_text(encoding="utf-8"))
            if not _compatible_workspace(item, specs):
                continue
        except (OSError, ValueError, TypeError, KeyError, AttributeError, RecursionError):
            continue
        name = item["document"]["name"]
        # A URL must identify a single document. Do not silently select one
        # of two different files based on the directory listing order.
        by_name[name] = item if name not in by_name else None
    return [by_name[name] for name in sorted(by_name) if by_name[name] is not None]


def replay(body):
    """A recipe can only inspect a supplied response. Never accept a token or live flag."""
    if (not isinstance(body, dict) or set(body) != {"document", "input", "url", "body"}
            or not isinstance(body["input"], dict) or not isinstance(body["document"], dict)
            or not isinstance(body["url"], str) or not isinstance(body["body"], str)):
        raise LoomError("invalid_input")
    if len(body["body"].encode()) > 512 << 10 or len(body["url"].encode()) > 4096:
        raise LoomError("limit")
    return _run("http_replay", body, {"url": body["url"]})


def replay_sequence(body, *, action=False):
    required = {"document", "input", "reads"}
    if action:
        required.add("post")
    if (not isinstance(body, dict) or set(body) != required
            or not isinstance(body["input"], dict) or not isinstance(body["document"], dict)
            or not isinstance(body["reads"], list) or not 1 <= len(body["reads"]) <= 8):
        raise LoomError("invalid_input")
    reads = body["reads"]
    if not all(isinstance(row, dict) and set(row) == {"step", "url", "body"}
               and all(isinstance(value, str) for value in row.values()) for row in reads):
        raise LoomError("invalid_input", "reads")
    if any(len(r["url"].encode()) > 4096 for r in reads) or sum(len(r["body"].encode()) for r in reads) > 512 << 10:
        raise LoomError("limit")
    gets = [dict(step=r["step"], url=r["url"]) for r in reads]
    receipt = {"gets": gets}
    order = [r["step"] for r in reads]
    if action:
        post = body["post"]
        if (len(reads) < 2 or not isinstance(post, dict) or set(post) != {"step", "url", "body"}
                or not isinstance(post["url"], str) or not isinstance(post["step"], str)
                or not isinstance(post["body"], dict)):
            raise LoomError("invalid_input", "post")
        if len(post["url"].encode()) > 4096 or len(_canonical(post["body"])) > 64 << 10:
            raise LoomError("limit", "post")
        receipt["post"] = post
        order.insert(-1, post["step"])
    result = _run("http_action_replay" if action else "http_sequence_replay", body, receipt)
    effects = set(order)
    if len(effects) != len(order) or [step for step in result["steps"] if step in effects] != order:
        raise LoomError("invalid_response")
    if action and (result.get("delivery") not in ("skipped", "simulated")
                   or type(result["outputs"].get("verified")) is not bool):
        raise LoomError("invalid_response")
    return result


def _canonical(value):
    # Equality alone treats a boolean and an integer as the same JSON body.
    return json.dumps(value, sort_keys=True, ensure_ascii=False, allow_nan=False, separators=(",", ":")).encode()


def _run(action, body, expected):
    doc = body["document"]
    nodes = doc.get("steps")
    if (not isinstance(nodes, list) or not nodes
            or not all(isinstance(n, dict) and isinstance(n.get("id"), str) for n in nodes)):
        raise LoomError("invalid_input", "steps")
    result = LocalEngine().call(action, document=doc, input={k: v for k, v in body.items() if k != "document"})
    steps = result.get("steps")
    if (result.get("mode") != "replay" or any(_canonical(result.get(k)) != _canonical(v) for k, v in expected.items())
            or not isinstance(result.get("hash"), str) or not re.fullmatch("[a-f0-9]{64}", result["hash"])
            or not isinstance(steps, list) or not all(isinstance(s, str) for s in steps)
            or len(steps) != len(nodes) or len(set(steps)) != len(nodes)
            or set(steps) != {s["id"] for s in nodes}
            or not isinstance(doc.get("outputs"), dict) or not isinstance(result.get("outputs"), dict)
            or result["outputs"].keys() != doc["outputs"].keys()):
        raise LoomError("invalid_response")
    return result


def plan(body):
    """Check the static plan. Input values and proposed permissions grant no network access."""
    required = {"document", "input", "gets"}
    if (not isinstance(body, dict) or body.keys() not in (required, required | {"post"})
            or not isinstance(body["document"], dict) or not isinstance(body["input"], dict)
            or not isinstance(body["gets"], list) or not 1 <= len(body["gets"]) <= 8):
        raise LoomError("invalid_input")
    doc = body["document"]
    if not isinstance(doc.get("steps"), list) or not doc["steps"] or not isinstance(doc.get("outputs"), dict):
        raise LoomError("invalid_input", "document")
    gets = body["gets"]
    if any(not isinstance(row, dict) or set(row) != {"step", "url"}
           or not isinstance(row["step"], str) or not isinstance(row["url"], str)
           or len(row["url"].encode()) > 4096 for row in gets):
        raise LoomError("invalid_input", "gets")
    methods = [(row["step"], "GET") for row in gets]
    if "post" in body:
        post = body["post"]
        if (len(gets) < 2 or not isinstance(post, dict) or set(post) != {"step", "url", "body"}
                or not isinstance(post["url"], str) or not isinstance(post["step"], str)
                or not isinstance(post["body"], dict)):
            raise LoomError("invalid_input", "post")
        if len(post["url"].encode()) > 4096 or len(_canonical(post["body"])) > 64 << 10:
            raise LoomError("limit", "post")
        methods.insert(-1, (post["step"], "POST"))
    payload = {k: v for k, v in body.items() if k != "document"}
    result = LocalEngine().call("http_plan", document=doc, input=payload)
    preview = result.get("plan")
    requests = result.get("requests")
    if (result.get("inputs_checked") is not True or not isinstance(preview, dict)
            or not isinstance(preview.get("hash"), str) or not re.fullmatch("[0-9a-f]{64}", preview["hash"])
            or result.get("plan_sha256") != preview["hash"] or result.get("inputs") != doc.get("inputs")
            or not isinstance(preview.get("outputs"), dict) or result.get("outputs") != preview["outputs"]
            or preview["outputs"].keys() != doc["outputs"].keys()
            or not isinstance(requests, list) or not isinstance(preview.get("nodes"), list)
            or not all(isinstance(r, dict) and set(r) == {"step", "method", "conditional"}
                       and type(r["conditional"]) is bool for r in requests)
            or [(r["step"], r["method"]) for r in requests] != methods):
        raise LoomError("invalid_response")
    try:
        steps = {s["id"]: s for s in doc["steps"]}
        order = [n["id"] for n in preview["nodes"]]
        if (len(order) != len(doc["steps"]) or len(set(order)) != len(order)
                or set(order) != steps.keys() or result.get("steps") != order
                or any(_atom_key(n["atom"]) != steps[n["id"]]["use"] for n in preview["nodes"])
                or [n["id"] for n in preview["nodes"] if n["atom"]["effect"] != "pure"] != [s for s, _ in methods]
                or any(r["conditional"] != (r["method"] == "POST" or bool(steps[r["step"]].get("control")))
                       for r in requests)):
            raise LoomError("invalid_response")
    except (KeyError, TypeError, AttributeError) as exc:
        raise LoomError("invalid_response") from exc
    return dict(mode="plan", plan=preview, inputs_checked=True, requests=requests)
