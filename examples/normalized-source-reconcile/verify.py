"""Verify offline behavior with an already built AtomLoom CLI."""
import copy
import json
from pathlib import Path
import subprocess
import sys
import tempfile

base = Path(__file__).resolve().parent
cli = Path(sys.argv[1]).resolve(strict=True)
fixture = json.loads((base / "input.json").read_bytes())


def run(*args, reject=False):
    result = subprocess.run([cli, *args], capture_output=True, timeout=15)
    if reject:
        assert result.returncode == 1 and not result.stdout, result
        assert json.loads(result.stderr)["code"] == "invalid_input", result.stderr
        return None
    assert result.returncode == 0 and not result.stderr, result
    return result.stdout


native = base / "flow.loom"
canonical = base / "flow.loom.json"
assert run("compile-text", native) == canonical.read_bytes()
output = run("run-text", native, "--input", base / "input.json")
assert output == run("run", canonical, "--input", base / "input.json")
assert json.loads(output) == json.loads((base / "expected.json").read_bytes())

with tempfile.TemporaryDirectory(prefix="atomloom-source-reconcile-") as work:
    path = Path(work) / "input.json"
    for test in ("unknown", "null", "absent", "duplicate-id", "duplicate-priority", "unknown-canonical"):
        data = copy.deepcopy(fixture)
        if test == "unknown":
            data["after"][0]["approved_state"] = "4"  # not integer 4
        elif test == "null":
            data["after"][0]["approved_state"] = None
            data["after"][0]["display_state"] = None
            data["after_aliases"].append({"from": None, "to": "active"})
        elif test == "absent":
            del data["after"][0]["approved_state"], data["after"][0]["display_state"]
        elif test == "duplicate-id":
            data["after"][0]["id"] = data["after"][1]["id"]
        elif test == "duplicate-priority":
            data["after_priority"] = ["approved_state", "approved_state"]
        elif test == "unknown-canonical":
            data["after_aliases"][0]["to"] = "sold"
        path.write_text(json.dumps(data), encoding="utf-8")
        run("run-text", native, "--input", path, reject=True)
        run("run", canonical, "--input", path, reject=True)

print("Two normalized exports: exact golden in text and JSON, six rejected cases in both.")
