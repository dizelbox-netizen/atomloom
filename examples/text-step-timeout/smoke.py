"""Check canonical JSON/text step timeouts with exact native operations."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)
fixture = Path(__file__).resolve().parent


def call(*args, reject=None):
    r = subprocess.run([cli, *args], capture_output=True, timeout=15)
    if reject:
        assert r.returncode == 1 and not r.stdout
        assert json.loads(r.stderr)["code"] == reject
        return
    assert r.returncode == 0 and not r.stderr, (args[0], r.stderr)
    return r.stdout


with tempfile.TemporaryDirectory(prefix="atomloom-timeout-parity-") as root:
    scratch = Path(root)
    text = fixture / "flow.loom"
    formula = fixture / "flow.loom.json"
    compiled = scratch / "compile.json"
    compiled.write_bytes(call("compile-text", text))
    assert json.loads(call("validate", compiled)) == json.loads(call("validate", formula))

    for value in (-(1 << 63), (1 << 63) - 1):
        supplied = scratch / "input.json"
        supplied.write_text(json.dumps({"value": value}), encoding="utf-8")
        a = call("run", formula, "--input", supplied)
        b = call("run-text", text, "--input", supplied)
        assert a == b and json.loads(a) == {"result": value}

    original = json.loads(formula.read_bytes())
    invalid_text = scratch / "invalid.loom"
    changed_json = scratch / "invalid.json"
    for n, code in ((0, "limit"), (30001, "limit"), (1.5, "invalid_input")):
        invalid_text.write_text(text.read_text().replace("1000", str(n)), encoding="utf-8")
        original["steps"][0]["control"]["timeout_ms"] = n
        changed_json.write_text(json.dumps(original), encoding="utf-8")
        call("compile-text", invalid_text, reject=code)
        call("validate", changed_json, reject=code)

    original["steps"][0]["control"]["timeout_ms"] = 999
    changed_json.write_text(json.dumps(original), encoding="utf-8")
    assert json.loads(call("validate", changed_json))["hash"] != json.loads(call("validate", formula))["hash"]

print("Step timeout: same JSON/text plan and exact int64 results; invalid literal durations rejected.")
