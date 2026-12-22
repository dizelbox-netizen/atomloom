"""Contract verification with the actual CLI, without adding a schema dependency."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)
root = Path(__file__).resolve().parent.parent
house = root / "examples" / "house-polygon-registry"
hi, lo = (1 << 63) - 1, -(1 << 63)

def call(*args, reject=False):
    p = subprocess.run([cli, *args], capture_output=True, timeout=20)
    if reject:
        assert p.returncode != 0 and not p.stdout, p
        assert json.loads(p.stderr)["code"] in {"invalid_input", "invalid_version", "policy_denied"}, p.stderr
        return None
    assert p.returncode == 0 and not p.stderr, p
    return json.loads(p.stdout)

prepared = call("contract-text", house / "flow.loom")
assert prepared == call("contract", house / "flow.loom.json")
assert set(prepared) == {"contract_version", "formula", "plan_hash", "input_schema", "output_schema"}
assert prepared["contract_version"] == 1
assert prepared["plan_hash"] == call("validate", house / "flow.loom.json")["hash"]
assert prepared["input_schema"]["required"] == ["avito", "cian", "polygon", "previous"]
assert prepared["output_schema"]["properties"] == {"registry": {"type": "object"}}

with tempfile.TemporaryDirectory(prefix="atomloom-contract-") as temp:
    base = Path(temp)
    source = base / "all.json"
    fields = {"n": "int64", "flag": "bool", "text": "string", "none": "null", "rows": "records",
              "money": "money", "arr": "array", "obj": "object"}
    formula = {"schema": 1, "name": "all-contract-kinds", "inputs": fields, "steps": [],
               "outputs": {name: {"ref": f"inputs.{name}"} for name in fields}}
    source.write_text(json.dumps(formula))
    for side, schema in ((k, v) for k, v in call("contract", source).items() if k.endswith("_schema")):
        assert schema["$schema"] == "https://json-schema.org/draft/2020-12/schema", side
        assert schema["type"] == "object" and schema["additionalProperties"] is False, side
        assert schema["required"] == sorted(fields), side
        props = schema["properties"]
        assert props == {
            "n": {"type": "integer", "minimum": lo, "maximum": hi},
            "flag": {"type": "boolean"}, "text": {"type": "string"}, "none": {"type": "null"},
            "rows": {"type": "array", "items": {"type": "object"}},
            "money": {"type": "object", "additionalProperties": False, "required": ["currency", "minor"],
                      "properties": {"minor": {"type": "integer", "minimum": lo, "maximum": hi},
                                     "currency": {"type": "string", "minLength": 3, "maxLength": 3, "pattern": "^[A-Z]{3}$"}}},
            "arr": {"type": "array"}, "obj": {"type": "object"},
        }
    call("contract", source, "--input", source, reject=True)

    formula = {"schema": 1, "name": "would-overflow", "inputs": {},
               "steps": [{"id": "add", "use": "integer.add@1.0.0",
                          "with": {"left": {"value": hi}, "right": {"value": 1}}}],
               "outputs": {"result": {"ref": "steps.add"}}}
    invalid_if_executed = base / "would-overflow.json"
    invalid_if_executed.write_text(json.dumps(formula))
    sample = base / "empty.json"
    sample.write_text("{}")
    contract = call("contract", invalid_if_executed)
    assert contract["input_schema"]["required"] == []
    assert contract["output_schema"]["properties"]["result"]["maximum"] == hi
    call("run", invalid_if_executed, "--input", sample, reject=True)
    formula["steps"][0]["use"] = "integer.add@999.0.0"
    invalid_if_executed.write_text(json.dumps(formula))
    call("contract", invalid_if_executed, reject=True)
print("Formula contracts: text/JSON and plan hash parity, all eight types, exact bounds, invalid versions rejected, no execution.")
