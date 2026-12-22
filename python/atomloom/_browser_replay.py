"""Inspect and replay browser formulas with a trusted CLI and no live driver."""

from __future__ import annotations

import hashlib
import json
import os
import tempfile
from contextlib import contextmanager
from dataclasses import dataclass
from pathlib import Path
from typing import Any, Iterator, Mapping
from urllib.parse import urlsplit

from . import EngineError, _LOCAL_CLI_ERROR_CODES, _SHA256, _operation_key
from ._http_replay import _id, _json_document, _snapshot
from ._inspection import _ports, _require

BrowserInput = str | os.PathLike[str] | Mapping[str, Any]


def _pin(value: Any) -> bool:
    return isinstance(value, str) and bool(_SHA256.fullmatch(value))


def _scope(plan_hash: str, inputs: dict[str, Any], actions: list[dict[str, Any]]) -> str:
    # browser/v1 uses Go struct field order for actions, sorted map keys in
    # the input tree, and encoding/json's HTML and line separator escapes.
    ordered = [{k: action[k] for k in ("step", "atom", "op", "url", "selector", "text") if k in action}
               for action in actions]
    data = json.loads(json.dumps(inputs, sort_keys=True, ensure_ascii=False))
    raw = json.dumps(["browser/v1", plan_hash, data, ordered], ensure_ascii=False, separators=(",", ":"))
    for char in "<>&\u2028\u2029":
        raw = raw.replace(char, "\\u%04x" % ord(char))
    return hashlib.sha256(raw.encode()).hexdigest()


def _literal(binding: Any, inputs: dict[str, Any]) -> Any:
    if "value" in binding:
        return binding["value"]
    ref = binding["ref"]
    _require(ref.startswith("inputs."))
    return inputs[ref[7:]]


@dataclass
class BrowserFiles:
    args: list[str]
    document: dict[str, Any] | None
    inputs: dict[str, Any]
    expect_scope: str | None
    replies: dict[str, Any] | None

    def plan(self, raw: Any) -> dict[str, Any]:
        _require(isinstance(raw, dict))
        plan, actions = raw["plan"], raw["actions"]
        _require(isinstance(plan, dict) and _pin(plan["hash"]) and _pin(raw["scope_sha256"]))
        _require(isinstance(actions, list) and 2 <= len(actions) <= 12)
        gets = {a["step"] for a in actions if a["op"] == "get"}
        _require(len(gets) <= 8 and raw.keys() == {"plan", "scope_sha256", "actions"} |
                 ({"verification_step"} if gets else set()))
        _require(_ports(plan["outputs"]).get("verified") == "bool")
        _require(isinstance(plan["nodes"], list) and len(plan["nodes"]) <= 1024)
        doc = self.document
        source = {step["id"]: step for step in doc["steps"]} if doc else {}
        if doc:
            _require(plan["outputs"].keys() == doc["outputs"].keys())
        seen: set[str] = set()
        effect_steps = []
        for node in plan["nodes"]:
            step, atom = node["id"], node["atom"]
            _require(_id(step) and step not in seen and not node.get("plans"))
            key = atom["name"] + "@" + atom["version"]
            _require(_operation_key(key) and atom["effect"] in ("read", "external", "pure"))
            deps = node["dependencies"]
            _require(deps is None or isinstance(deps, list) and all(d in seen for d in deps))
            if doc:
                item = source[step]
                _require(item["use"] == key)
                edges = set(item.get("depends_on", []))
                edges.update(link["ref"][6:] for link in item.get("with", {}).values()
                             if link.get("ref", "").startswith("steps."))
                _require(edges == set(deps or []))
            if atom["effect"] != "pure":
                effect_steps.append((step, key, atom["effect"]))
            seen.add(step)
        _require((not doc or seen == source.keys()) and len(actions) == len(effect_steps))
        page = actions[0]
        _require(page["op"] == "open" and actions[-1]["op"] == ("get" if gets else "matches"))
        origin = urlsplit(page["url"])
        checks = set(gets)
        verification = raw.get("verification_step", actions[-1]["step"])
        _require(any(n["id"] == verification and n["atom"]["output"] == "bool" for n in plan["nodes"]))
        for action, (step, key, effect) in zip(actions, effect_steps):
            op = action["op"]
            fields = {"step", "atom", "op", "url"}
            if op not in ("open", "get"):
                fields.update(("selector", "text"))
            _require(action.keys() == fields and all(isinstance(v, str) and v for v in action.values()))
            _require((action["step"], action["atom"]) == (step, key))
            _require(op in ("open", "matches", "button", "click", "get") and (op == "click") == (effect == "external"))
            _require((op == "open") == (action is page) and (op == "get") == (key == "http.get@1.0.0"))
            if op == "get":
                target = urlsplit(action["url"])
                _require((target.scheme, target.netloc) == (origin.scheme, origin.netloc))
            else:
                _require(action["url"] == page["url"])
            if op in ("button", "matches"):
                checks.add(step)
            if doc:
                args = source[step]["with"]
                if op in ("open", "get"):
                    _require(action["url"] == _literal(args["url"], self.inputs))
                else:
                    _require(args["url"] == {"ref": "steps." + page["step"]})
                    _require(all(action[k] == _literal(args[k], self.inputs) for k in ("selector", "text")))
        if doc:
            _require(doc["outputs"]["verified"] == {"ref": "steps." + verification})
            if gets:
                pending, connected = [verification], set()
                while pending:
                    node_id = pending.pop()
                    if node_id in connected:
                        continue
                    connected.add(node_id)
                    pending.extend(x["ref"][6:] for x in source[node_id].get("with", {}).values()
                                   if x.get("ref", "").startswith("steps."))
                _require(actions[-1]["step"] in connected)
        _require(_scope(plan["hash"], self.inputs, actions) == raw["scope_sha256"])
        if self.replies is not None and (checks != self.replies.keys() or
                any((key in gets) != isinstance(value, str) for key, value in self.replies.items())):
            raise EngineError("invalid_input")
        if self.expect_scope is not None and self.expect_scope != raw["scope_sha256"]:
            raise EngineError("conflict")
        return raw

    def receipt(self, plan: dict[str, Any], result: Any) -> dict[str, Any]:
        from .reviewed_catalog import _input_fits

        view, actions = plan["plan"], plan["actions"]
        fields = {"steps", "mode", "outputs", "scope_sha256", "plan_sha256", "checks"}
        clicks = [a["step"] for a in actions if a["op"] == "click"]
        if clicks:
            fields.add("delivery")
            _require(len(clicks) == 1 and result["delivery"] in ("skipped", "simulated"))
        _require(result.keys() == fields and result["mode"] == "replay")
        _require(result["scope_sha256"] == plan["scope_sha256"] and result["plan_sha256"] == view["hash"])
        _require(result["steps"] == [node["id"] for node in view["nodes"]])
        outputs = result["outputs"]
        _require(outputs.keys() == view["outputs"].keys())
        _require(all(_input_fits(kind, outputs[k]) for k, kind in view["outputs"].items()))
        checks = result["checks"]
        _require(checks.keys() == {n["id"] for n in view["nodes"] if n["atom"]["output"] == "bool"})
        _require(all(type(v) is bool for v in checks.values()))
        _require(self.replies is not None and all(checks[k] is v for k, v in self.replies.items() if type(v) is bool))
        _require(outputs["verified"] is checks[plan.get("verification_step", actions[-1]["step"])])
        if clicks and self.document:
            step = next(s for s in self.document["steps"] if s["id"] == clicks[0])
            ref = step["with"]["enabled"]["ref"]
            _require(ref.startswith("steps.") and checks[ref[6:]] is (result["delivery"] == "simulated"))
            for name, link in self.document["outputs"].items():
                if link == {"ref": "steps." + clicks[0]}:
                    _require(outputs[name] == result["delivery"])
        return result

    def replay_args(self) -> list[str]:
        if self.replies is None:
            raise EngineError("invalid_input")
        return ["run-browser", *self.args[1:], "--replay", str(Path(self.args[1]).with_name("replay.json"))]


@contextmanager
def browser_files(formula: BrowserInput, inputs: BrowserInput, *, replies: BrowserInput | None = None,
                  expect_scope: str | None = None, replay: bool = False) -> Iterator[BrowserFiles]:
    if (expect_scope is not None and not _pin(expect_scope)) or replay != (replies is not None):
        raise EngineError("invalid_input")
    try:
        with tempfile.TemporaryDirectory(prefix="atomloom-browser-replay-") as folder:
            root = Path(folder)
            src, data = root / "formula", root / "inputs.json"
            doc = _snapshot(formula, src, 1 << 20, formula=True)
            if doc is not None:
                _json_document(doc)
            values = _snapshot(inputs, data, 4 << 20)
            if values is None:
                raise EngineError("invalid_input")
            observations = None
            if replies is not None:
                observations = _snapshot(replies, root / "replay.json", 4 << 20)
                get_ids = ({s["id"] for s in doc["steps"] if s["use"] == "http.get@1.0.0"}
                           if doc is not None else None)
                if (not observations or len(observations) > 12
                        or any(not _id(k) or not (type(v) is bool or isinstance(v, str) and len(v.encode()) <= 1 << 20)
                               or get_ids is not None and ((k in get_ids) != isinstance(v, str))
                               for k, v in observations.items())):
                    raise EngineError("invalid_input")
            try:
                yield BrowserFiles(["browser-plan", str(src), "--input", str(data)], doc, values, expect_scope, observations)
            except (TypeError, KeyError, AttributeError, IndexError, ValueError, RecursionError):
                raise EngineError("invalid_engine_response") from None
    except EngineError as exc:
        code = exc.code
        raise EngineError(code if isinstance(code, str) and code in _LOCAL_CLI_ERROR_CODES else "engine_failed") from None
    except (TypeError, ValueError, UnicodeError, RecursionError, OverflowError):
        raise EngineError("invalid_input") from None
    except OSError:
        raise EngineError("source_unavailable") from None
