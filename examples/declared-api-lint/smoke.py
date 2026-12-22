"""Compare independent declarations with real local check-app metadata, offline."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)
fixture = Path(__file__).resolve().parent
app = fixture.parent / "workbench-capacity-app" / "app.json"


def call(*args, reject=None):
    proc = subprocess.run([cli, *args], capture_output=True, timeout=15)
    if reject:
        assert proc.returncode == 1 and not proc.stdout, (args[0], proc.returncode)
        assert json.loads(proc.stderr)["code"] == reject, (args[0], reject, proc.stderr)
        return
    assert proc.returncode == 0 and not proc.stderr, (args[0], proc.returncode, proc.stderr)
    return json.loads(proc.stdout)


report = call("check-app", app)
cases = json.loads((fixture / "input.json").read_bytes())
spec = (fixture / "contract.json").read_text(encoding="utf-8")
assert cases["contract"] == spec and len(report["routes"]) == 2
cases["app_routes"] = report["routes"]
with tempfile.TemporaryDirectory(prefix="atomloom-api-lint-") as tmp:
    inputs = Path(tmp) / "input.json"

    def compare(params, reject=None):
        inputs.write_text(json.dumps(params), encoding="utf-8")
        return call("run", fixture / "flow.loom.json", "--input", inputs, reject=reject)

    assert compare(cases) == json.loads((fixture / "expected.json").read_bytes())
    changed = json.loads(spec)
    current = changed["paths"]["/api/profile"]
    current["get"] = current.pop("post")
    drift = compare(dict(cases, contract=json.dumps(changed)))
    assert drift["only_declared"] == [
        {"method": "GET", "path": "/api/profile", "operation_id": "readCapacityProfile"}
    ]
    assert drift["only_implemented"] == [{"method": "POST", "path": "/api/profile"}]

    compare(dict(cases, method="GET"), reject="source_unavailable")
    duplicate = json.loads(spec)
    duplicate["paths"]["/api/profile"]["post"]["operationId"] = "reportCapacityViolations"
    compare(dict(cases, contract=json.dumps(duplicate)), reject="conflict")
    duplicate_raw = '{"openapi":"3.1.0","paths":{"/api/profile":{},"/api/profile":{}}}'
    compare(dict(cases, contract=duplicate_raw), reject="invalid_input")
    ref = json.loads(spec)
    ref["paths"]["/api/profile"] = {"$ref": "#/components/pathItems/localOnly"}
    compare(dict(cases, contract=json.dumps(ref)), reject="invalid_input")

print("Declared API: exact 2/2 compiled routes offline; method drift, duplicate IDs/keys, absent method and path refs checked.")
