"""Offline acceptance test through the built CLI; never uses marketplace input."""
from copy import deepcopy
import json
import re
from pathlib import Path
import subprocess
import sys

cli = Path(sys.argv[1]).resolve(strict=True)
here = Path(__file__).resolve().parent
steps = ["avito_scope", "cian_scope", "avito_report", "cian_report", "combined"]


def command(*args, body=None):
    process = subprocess.run([cli, *args], input=body, capture_output=True, timeout=20)
    assert process.returncode == 0 and not process.stderr, process.stderr
    return json.loads(process.stdout)


def run(name, inputs, formula):
    request = {"protocol": 1, "request_id": name, "op": "run",
               "payload": {"formula": formula, "inputs": inputs, "trace": "top_level"}}
    response = command("invoke", body=json.dumps(request).encode() + b"\n")
    assert response["protocol"] == 1 and response["request_id"] == name
    assert response["trace"]["scope"] == "top_level"
    return response


shape = json.loads((here / "normalized-input.schema.json").read_bytes())


def authored_shape_accepts(rule, value):
    """Offline fixture check for only the keywords this authored file uses."""
    assert not rule.keys() - {
        "$schema", "$defs", "$ref", "title", "description", "oneOf", "const", "enum",
        "type", "required", "properties", "additionalProperties", "items", "minItems",
        "maxItems", "uniqueItems", "minimum", "maximum", "minLength", "maxLength", "pattern",
    }
    if "$ref" in rule:
        name = rule["$ref"]
        assert name.startswith("#/$defs/") and len(rule) == 1
        return authored_shape_accepts(shape["$defs"][name.split("/")[-1]], value)
    if "oneOf" in rule:
        return sum(authored_shape_accepts(r, value) for r in rule["oneOf"]) == 1
    if "const" in rule:
        return value == rule["const"]
    if "enum" in rule:
        return value in rule["enum"]
    kind = rule["type"]
    if kind == "integer":
        return type(value) is int and rule["minimum"] <= value <= rule["maximum"]
    if kind == "null":
        return value is None
    if kind == "string":
        return (type(value) is str
                and rule.get("minLength", 0) <= len(value) <= rule.get("maxLength", len(value))
                and re.search(rule.get("pattern", ""), value) is not None)
    if kind == "array":
        return (type(value) is list and rule["minItems"] <= len(value) <= rule["maxItems"]
                and (not rule.get("uniqueItems") or len({json.dumps(v, sort_keys=True) for v in value}) == len(value))
                and all(authored_shape_accepts(rule["items"], item) for item in value))
    assert kind == "object"
    fields = rule["properties"]
    return (type(value) is dict and set(rule["required"]) <= value.keys()
            and (rule["additionalProperties"] or value.keys() <= fields.keys())
            and all(authored_shape_accepts(fields[key], value[key]) for key in fields.keys() & value.keys()))


def point(x, y):
    return {"lon_e6": x, "lat_e6": y}


def house(ident, x, y, price):
    return {"external_id": ident, "title": "Offline fixture", "kind": "house",
            "deal": "sale", "currency": "RUB", "price_minor": price,
            "status": "active", **point(x, y)}


def events(registry):
    return [(item["source"], item["event"]["external_id"], item["event"]["kind"])
            for item in registry["events"]]


def verified(result):
    assert result["state"] == "completed", result
    assert [step["id"] for step in result["trace"]["steps"]] == steps
    assert all(step["state"] == "completed" for step in result["trace"]["steps"])
    return result["outputs"]["registry"]


authored = json.loads((here / "flow.loom.json").read_bytes())
compiled = command("compile-text", here / "flow.loom")
polygon = [point(0, 0), point(6, 0), point(6, 2), point(2, 2), point(2, 6), point(0, 6)]
initial = {"polygon": polygon, "previous": {},
           "avito": {"captured_at": 100, "rows": [house("same", 1, 4, 100), house("notch", 4, 4, 50)]},
           "cian": {"captured_at": 100, "rows": [house("same", 2, 4, 200)]}}
prepared = json.loads((here / "kirov-prepared.json").read_bytes())
assert authored_shape_accepts(shape, prepared)
assert authored_shape_accepts(shape, initial)
bad_capture = deepcopy(initial)
bad_capture["avito"]["captured_at"] = 0
assert not authored_shape_accepts(shape, bad_capture)
assert run("zero-capture-offline", bad_capture, authored)["error"]["code"] == "invalid_input"
ambiguous = deepcopy(prepared)
ambiguous["cian"].update({"captured_at": 100, "rows": []})
assert not authored_shape_accepts(shape, ambiguous)
assert run("ambiguous-capture-offline", ambiguous, authored)["error"]["code"] == "invalid_input"
first = run("first-offline", initial, authored)
assert run("first-offline", initial, compiled) == first
base = verified(first)
assert base["observed_sources"] == 2
assert events(base) == [("avito", "same", "new"), ("cian", "same", "new")]
assert base["diagnostics"]["avito"]["outside"] == ["notch"]

later = {"polygon": polygon, "previous": base["next_state"],
         "avito": {"captured_at": 200, "rows": [house("same", 1, 4, 110)]},
         "cian": {"availability": "not_obtained", "reason": "access_unconfirmed",
                  "candidates": [{"title": "Unverified fixture", "listing_ref": "fixture:candidate", "price_minor": 1}]}}
assert authored_shape_accepts(shape, later)
wrong_source = deepcopy(later)
wrong_source["previous"]["avito"]["source"] = "cian"
assert not authored_shape_accepts(shape, wrong_source)
assert run("wrong-source-offline", wrong_source, authored)["error"]["code"] == "conflict"
second = verified(run("second-offline", later, compiled))
assert second["observed_sources"] == 1 and len(second["listings"]) == 2
assert events(second) == [("avito", "same", "changed")]
assert second["next_state"]["cian"] == base["next_state"]["cian"]
assert len(second["diagnostics"]["cian"]["unverified_candidates"]) == 1
assert [p["price"]["minor"] for p in second["next_state"]["avito"]["listings"][0]["price_history"]] == [100, 110]

repeat = {**later, "previous": second["next_state"]}
duplicate = run("same-capture-offline", repeat, authored)
assert duplicate["state"] == "failed" and duplicate["error"]["code"] == "conflict", duplicate
assert duplicate["error"]["node"] == "avito_report", duplicate
assert [step["id"] for step in duplicate["trace"]["steps"]] == steps[:2]
assert "outputs" not in duplicate

fresh = deepcopy(repeat)
fresh["avito"]["captured_at"] = 300
refreshed = verified(run("fresh-unchanged-offline", fresh, authored))
assert not refreshed["events"]
assert refreshed["next_state"]["cian"] == second["next_state"]["cian"]
assert refreshed["next_state"]["avito"]["listings"][0]["price_history"] == second["next_state"]["avito"]["listings"][0]["price_history"]

changed_polygon = deepcopy(fresh)
changed_polygon["polygon"] = [point(0, 0), point(6, 0), point(0, 6)]
assert authored_shape_accepts(shape, changed_polygon), "history coordinates are checked by runtime, not schema"
failure = run("changed-polygon-offline", changed_polygon, authored)
assert failure["state"] == "failed" and failure["error"]["code"] == "conflict", failure
assert failure["error"]["node"] == "avito_scope", failure
assert failure["trace"]["steps"] == [] and "outputs" not in failure
print("House registry CLI: text/JSON parity, two-source baseline, partial update, duplicate and changed-scope rejection.")
