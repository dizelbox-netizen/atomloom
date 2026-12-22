"""Pinned action sequence plans and offline replay for both local transports."""

from __future__ import annotations

import hashlib
import json
import tempfile
from contextlib import contextmanager
from dataclasses import dataclass
from pathlib import Path
from typing import Any, Iterator

from . import EngineError, _LOCAL_CLI_ERROR_CODES, _contract_exact, _operation_key
from ._browser_replay import BrowserFiles, BrowserInput, _pin
from ._http_replay import _id, _json_document, _snapshot
from ._inspection import _ports, _require

_MAX = 4 << 20


def _scope(stages: list[dict[str, Any]], plans: list[dict[str, Any]]) -> str:
    hashes = [[p["plan"]["hash"], p.get("browser_scope_sha256", "")] for p in plans]
    raw = json.dumps(["action-sequence/v1", stages, hashes], ensure_ascii=False,
                     separators=(",", ":"), sort_keys=True)
    for char in "<>&\u2028\u2029":
        raw = raw.replace(char, "\\u%04x" % ord(char))
    return hashlib.sha256(raw.encode()).hexdigest()


def _browser(stage: dict[str, Any], plan: dict[str, Any], replies: dict[str, Any] | None):
    runner = BrowserFiles([], stage["document"], stage["input"], None, replies)
    view = {"actions": plan["actions"], "plan": plan["plan"], "scope_sha256": plan["browser_scope_sha256"]}
    if any(a["op"] == "get" for a in plan["actions"]):
        view["verification_step"] = plan["verification_step"]
    return runner, view


def _http_plan(stage: dict[str, Any], plan: dict[str, Any]) -> None:
    document = stage["document"]
    source = {item["id"]: item for item in document["steps"]}
    seen: set[str] = set()
    requests = []
    for node in plan["plan"]["nodes"]:
        step, atom = node["id"], node["atom"]
        key = atom["name"] + "@" + atom["version"]
        _require(_id(step) and step not in seen and not node.get("plans") and _operation_key(key))
        item = source[step]
        deps = set(item.get("depends_on", []))
        deps.update(arg["ref"][6:] for arg in item.get("with", {}).values()
                    if arg.get("ref", "").startswith("steps."))
        _require(item["use"] == key and deps == set(node["dependencies"] or []) and deps <= seen)
        seen.add(step)
        if key == "http.get@1.0.0":
            _require(atom["effect"] == "read")
            requests.append({"step": step, "method": "GET", "conditional": bool(item.get("control"))})
        elif key == "http.post_json_if@1.0.0":
            _require(atom["effect"] == "external")
            requests.append({"step": step, "method": "POST", "conditional": True})
        else:
            _require(atom["effect"] == "pure")
    _require(seen == source.keys() and _contract_exact(requests, plan["requests"]))
    _require(_contract_exact(stage["gets"], plan["gets"]))
    order = [("GET", entry["step"]) for entry in stage["gets"]]
    if stage["profile"] == "http-action":
        _require(_contract_exact(stage["post"], plan["post"]))
        order.insert(-1, ("POST", stage["post"]["step"]))
    _require(order == [(r["method"], r["step"]) for r in requests])


@dataclass
class SequenceFiles:
    args: list[str]
    stages: list[dict[str, Any]]
    replies: dict[str, dict[str, Any]] | None
    expect_scope: str | None

    def replay_args(self) -> list[str]:
        if self.replies is None:
            raise EngineError("invalid_input")
        return ["replay-action-sequence", self.args[1], "--replay", str(Path(self.args[1]).with_name("replies.json"))]

    def plan(self, raw: Any) -> dict[str, Any]:
        from .reviewed_catalog import _input_fits

        _require(raw.keys() == {"schema", "scope_sha256", "stages"} and _contract_exact(raw["schema"], 1))
        plans = raw["stages"]
        _require(isinstance(plans, list) and len(plans) == len(self.stages))
        available: dict[str, dict[str, str]] = {}
        for stage, p in zip(self.stages, plans):
            key, profile = stage["id"], stage["profile"]
            fields = {"id", "profile", "plan", "inputs", "verification_step"}
            if "bind" in stage:
                fields.add("bind")
            if profile == "browser":
                fields.update(("actions", "browser_scope_sha256"))
            else:
                fields.update(("requests", "gets"))
                if profile == "http-action":
                    fields.add("post")
            _require(p.keys() == fields and p["id"] == key and p["profile"] == profile)
            doc, view, inputs = stage["document"], p["plan"], p["inputs"]
            _require(_pin(view["hash"]) and _ports(inputs) == doc["inputs"] and inputs.keys() == stage["input"].keys())
            _require(all(_input_fits(kind, stage["input"][k]) for k, kind in inputs.items()))
            outputs = _ports(view["outputs"])
            _require(outputs.get("verified") == "bool" and outputs.keys() == doc["outputs"].keys())
            _require(doc["outputs"]["verified"] == {"ref": "steps." + p["verification_step"]})
            _require(_contract_exact(stage.get("bind"), p.get("bind")))
            for port, link in stage.get("bind", {}).items():
                _require(link.keys() == {"stage", "output"} and available[link["stage"]][link["output"]] == inputs[port])
            available[key] = outputs
            if profile == "browser":
                browser, child = _browser(stage, p, self.replies[key] if self.replies is not None else None)
                browser.plan(child)
            else:
                _http_plan(stage, p)
        _require(raw["scope_sha256"] == _scope(self.stages, plans))
        if self.expect_scope is not None and raw["scope_sha256"] != self.expect_scope:
            raise EngineError("conflict")
        return raw

    def receipt(self, plan: dict[str, Any], raw: Any) -> dict[str, Any]:
        from .reviewed_catalog import _input_fits

        _require(self.replies is not None and type(raw["verified"]) is bool)
        fields = {"mode", "scope_sha256", "stages", "verified"}
        if not raw["verified"]:
            fields.add("stopped_at")
        _require(raw.keys() == fields and raw["mode"] == "replay" and raw["scope_sha256"] == plan["scope_sha256"])
        rows = raw["stages"]
        _require(isinstance(rows, list) and 1 <= len(rows) <= len(self.stages))
        passed: dict[str, dict[str, Any]] = {}
        for i, row in enumerate(rows):
            stage, p = self.stages[i], plan["stages"][i]
            key, profile, view = stage["id"], stage["profile"], p["plan"]
            _require(row["id"] == key and row["profile"] == profile and row["plan_sha256"] == view["hash"])
            _require(row["steps"] == [n["id"] for n in view["nodes"]])
            for port, link in stage.get("bind", {}).items():
                _require(_contract_exact(passed[link["stage"]][link["output"]], stage["input"][port]))
            values = row["outputs"]
            _require(values.keys() == view["outputs"].keys())
            _require(all(_input_fits(kind, values[k]) for k, kind in view["outputs"].items()))
            if profile == "browser":
                browser, child = _browser(stage, p, self.replies[key])
                receipt = {k: v for k, v in row.items() if k not in ("id", "profile")}
                _require(not ({"scope_sha256", "mode"} & receipt.keys()))
                browser.receipt(child, dict(receipt, mode="replay", scope_sha256=child["scope_sha256"]))
            else:
                http_fields = {"id", "profile", "plan_sha256", "steps", "outputs"}
                if profile == "http-action":
                    http_fields.add("delivery")
                    _require(row["delivery"] in ("simulated", "skipped"))
                    for name, link in stage["document"]["outputs"].items():
                        if link == {"ref": "steps." + stage["post"]["step"]}:
                            _require(values[name] == row["delivery"])
                _require(row.keys() == http_fields)
            if values["verified"] is False:
                _require(i + 1 == len(rows) and raw["verified"] is False and raw["stopped_at"] == key)
                return raw
            passed[key] = values
        _require(raw["verified"] is True and len(rows) == len(self.stages))
        return raw


@contextmanager
def sequence_files(spec: BrowserInput, *, replies: BrowserInput | None = None,
                   expect_scope: str | None = None, replay: bool = False) -> Iterator[SequenceFiles]:
    if replay != (replies is not None) or expect_scope is not None and not _pin(expect_scope):
        raise EngineError("invalid_input")
    try:
        with tempfile.TemporaryDirectory(prefix="atomloom-sequence-") as folder:
            root = Path(folder)
            src = root / "sequence.json"
            document = _snapshot(spec, src, _MAX)
            if (not document or document.keys() != {"schema", "stages"} or not _contract_exact(document["schema"], 1)
                    or not isinstance(document["stages"], list) or not 1 <= len(document["stages"]) <= 16):
                raise EngineError("invalid_input")
            stages = document["stages"]
            ids: set[str] = set()
            for stage in stages:
                if (not isinstance(stage, dict) or not _id(stage.get("id")) or stage["id"] in ids
                        or stage.get("profile") not in ("http-action", "http-read", "browser")
                        or not isinstance(stage.get("input"), dict) or not isinstance(stage.get("document"), dict)):
                    raise EngineError("invalid_input")
                keys = {"id", "profile", "document", "input"}
                if "bind" in stage:
                    keys.add("bind")
                if stage["profile"] != "browser":
                    keys.add("gets")
                if stage["profile"] == "http-action":
                    keys.add("post")
                if stage.keys() != keys:
                    raise EngineError("invalid_input")
                ids.add(stage["id"])
                _json_document(stage["document"])
            data = None
            if replies is not None:
                saved = _snapshot(replies, root / "replies.json", _MAX)
                if (not saved or saved.keys() != {"schema", "stages"} or not _contract_exact(saved["schema"], 1)
                        or not isinstance(saved["stages"], dict) or saved["stages"].keys() != ids):
                    raise EngineError("invalid_input")
                data = saved["stages"]
                for stage in stages:
                    row = data[stage["id"]]
                    if (not isinstance(row, dict) or not 1 <= len(row) <= 12 or
                            not all(_id(k) and (type(v) is bool or isinstance(v, str) and len(v.encode()) <= 1 << 20)
                                    for k, v in row.items())):
                        raise EngineError("invalid_input")
                    if stage["profile"] != "browser" and (row.keys() != {g["step"] for g in stage["gets"]}
                                                         or not all(isinstance(v, str) for v in row.values())):
                        raise EngineError("invalid_input")
            try:
                yield SequenceFiles(["action-sequence-plan", str(src)], stages, data, expect_scope)
            except (TypeError, KeyError, AttributeError, IndexError, ValueError, RecursionError):
                raise EngineError("invalid_engine_response") from None
    except EngineError as exc:
        code = exc.code
        raise EngineError(code if isinstance(code, str) and code in _LOCAL_CLI_ERROR_CODES else "engine_failed") from None
    except (TypeError, KeyError, AttributeError, ValueError, UnicodeError, RecursionError, OverflowError):
        raise EngineError("invalid_input") from None
    except OSError:
        raise EngineError("source_unavailable") from None
