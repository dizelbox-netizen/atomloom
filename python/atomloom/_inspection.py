"""Map a Go-compiled entry plan back to its port-level data flow."""
from __future__ import annotations

import json
from typing import Any, Mapping, TypedDict

from . import EngineError, _KINDS, _PORT_NAME, _SHA256, _decode_strict_json, _operation_key


class PortSource(TypedDict):
    kind: str
    source: str  # inputs.<id>, steps.<id>, or "literal" (never the value)


class InspectedStep(TypedDict):
    id: str
    layer: int
    operator: str
    targets: dict[str, str]
    nested_plans: dict[str, str]
    dependencies: list[str]
    inputs: dict[str, PortSource]
    output_kind: str


class FormulaInspection(TypedDict):
    name: str
    plan_hash: str
    inputs_checked: bool
    inputs: dict[str, str]
    steps: list[InspectedStep]
    outputs: dict[str, PortSource]


def inspection_payload(formula: Mapping[str, Any], inputs: Mapping[str, Any] | None) -> dict[str, Any]:
    if not isinstance(formula, Mapping) or (inputs is not None and not isinstance(inputs, Mapping)):
        raise EngineError("invalid_input")
    # Use the exact submitted document for wiring even if the caller edits it
    # while the async client waits for a subprocess slot.
    try:
        raw = json.dumps(dict(formula), ensure_ascii=False, allow_nan=False, separators=(",", ":")).encode()
        if len(raw) > 4 << 20:
            raise EngineError("limit")
        payload = {"formula": _decode_strict_json(raw)}
    except (ValueError, TypeError, UnicodeError, RecursionError) as exc:
        raise EngineError("invalid_input") from exc
    if inputs is not None:
        payload["inputs"] = dict(inputs)
    return payload


def text_inspection_inputs(inputs: Mapping[str, Any] | None, expect_plan: str | None) -> dict[str, Any] | None:
    """Freeze optional caller JSON at the start of a two-stage text inspection."""
    if expect_plan is not None and (not isinstance(expect_plan, str) or not _SHA256.fullmatch(expect_plan)):
        raise EngineError("invalid_input")
    if inputs is None:
        return None
    if not isinstance(inputs, Mapping):
        raise EngineError("invalid_input")
    try:
        raw = json.dumps(dict(inputs), ensure_ascii=False, allow_nan=False, separators=(",", ":")).encode("utf-8")
        if len(raw) > 4 << 20:
            raise EngineError("limit")
        frozen = _decode_strict_json(raw)
    except (ValueError, TypeError, UnicodeError, RecursionError) as exc:
        raise EngineError("invalid_input") from exc
    return frozen


def text_inspection_report(report: FormulaInspection, compiled_plan: str) -> FormulaInspection:
    """Do not silently return a graph for a different compiled plan."""
    if report["plan_hash"] != compiled_plan:
        raise EngineError("invalid_engine_response")
    return report


def _require(condition: bool) -> None:
    if not condition:
        raise EngineError("invalid_engine_response")


def _ports(ports: Any) -> dict[str, str]:
    _require(isinstance(ports, dict) and len(ports) <= 128)
    for name, kind in ports.items():
        _require(isinstance(name, str) and bool(_PORT_NAME.fullmatch(name))
                 and isinstance(kind, str) and kind in _KINDS)
    return ports


def _bindings(args: Any, ports: Any, available: dict[str, str]) -> dict[str, PortSource]:
    kinds = _ports(ports)
    _require(isinstance(args, dict) and args.keys() == kinds.keys())
    result: dict[str, PortSource] = {}
    for name, kind in kinds.items():
        expr = args[name]
        _require(isinstance(expr, dict) and expr.keys() in ({"value"}, {"ref"}))
        source = expr.get("ref", "literal")
        if "ref" in expr:
            _require(isinstance(source, str) and available.get(source) == kind)
        result[name] = {"kind": kind, "source": source}
    return result


def _target(spec: Any, key: str) -> None:
    _require(isinstance(spec, dict) and _operation_key(key) and spec.get("effect") == "pure")
    _require((spec.get("name"), spec.get("version")) == tuple(key.split("@")))
    _require(isinstance(spec.get("output"), str) and spec["output"] in _KINDS)
    _ports(spec.get("inputs"))


def inspection_report(payload: dict[str, Any], response: dict[str, Any]) -> FormulaInspection:
    """Use native types and compiler order. Source references are absent from explain."""
    _require(isinstance(response, dict) and response.keys() == {"protocol", "request_id", "state", "plan_hash", "plan"})
    plan, pin = response["plan"], response["plan_hash"]
    _require(isinstance(pin, str) and bool(_SHA256.fullmatch(pin)) and isinstance(plan, dict) and plan.get("hash") == pin)
    doc = payload["formula"]
    entry = doc.get("entry", doc)
    definitions = doc.get("definitions", {})
    _require(isinstance(entry, dict) and isinstance(definitions, dict) and isinstance(entry.get("name"), str)
             and bool(_PORT_NAME.fullmatch(entry["name"])))
    inputs = _ports(entry.get("inputs"))
    available = {"inputs." + name: kind for name, kind in inputs.items()}
    steps, nodes = entry.get("steps"), plan.get("nodes")
    _require(isinstance(steps, list) and isinstance(nodes, list) and len(nodes) == len(steps) <= 1024)
    source = {}
    for item in steps:
        _require(isinstance(item, dict) and isinstance(item.get("id"), str) and bool(_PORT_NAME.fullmatch(item["id"])))
        source[item["id"]] = item
    _require(len(source) == len(steps))
    layers: dict[str, int] = {}
    report: list[InspectedStep] = []
    for node in nodes:
        _require(isinstance(node, dict) and isinstance(node.get("id"), str) and node["id"] in source)
        key = node["id"]
        step = source.pop(key)
        spec = node.get("atom")
        _target(spec, step.get("use"))
        ports = _bindings(step.get("with"), spec["inputs"], available)
        waits = step.get("depends_on", [])
        _require(isinstance(waits, list) and all(isinstance(x, str) and x in layers for x in waits))
        deps = sorted(set(waits) | {p["source"][6:] for p in ports.values() if p["source"].startswith("steps.")})
        _require("dependencies" in node and (node["dependencies"] == deps or (not deps and node["dependencies"] is None)))
        control = step.get("control", {})
        native = node.get("control", {})
        _require(isinstance(control, dict) and isinstance(native, dict))
        operator = control.get("op", "call")
        _require(isinstance(operator, str) and bool(_PORT_NAME.fullmatch(operator)) and native.get("op", "call") == operator)
        cases = control.get("cases", {})
        _require(isinstance(cases, dict) and "main" not in cases and native.get("cases", {}) == cases)
        targets = {"main": step["use"], **cases}
        resolved, nested = node.get("targets"), node.get("plans", {})
        _require(isinstance(resolved, dict) and resolved.keys() == targets.keys() and isinstance(nested, dict))
        for branch, operation in targets.items():
            _require(isinstance(branch, str) and bool(_PORT_NAME.fullmatch(branch)))
            _target(resolved[branch], operation)
        _require(nested.keys() == {k for k, v in targets.items() if v in definitions}
                 and all(isinstance(v, str) and _SHA256.fullmatch(v) for v in nested.values()))
        layers[key] = 1 + max((layers[d] for d in deps), default=0)
        available["steps." + key] = spec["output"]
        report.append({"id": key, "layer": layers[key], "operator": operator, "targets": targets,
                       "nested_plans": nested, "dependencies": deps, "inputs": ports, "output_kind": spec["output"]})
    outputs = _bindings(entry.get("outputs"), plan.get("outputs"), available)
    _require(bool(outputs))
    return {"name": entry["name"], "plan_hash": pin, "inputs_checked": "inputs" in payload,
            "inputs": inputs, "steps": report, "outputs": outputs}
