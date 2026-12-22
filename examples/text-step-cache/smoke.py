"""Stock CLI checks cache markup, not timing or native invocation counts."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)
fixture = Path(__file__).resolve().parent

def call(*args, reject=None):
    proc = subprocess.run([cli, *args], capture_output=True, timeout=15)
    if reject:
        assert proc.returncode == 1 and not proc.stdout
        assert json.loads(proc.stderr)["code"] == reject
        return
    assert proc.returncode == 0 and not proc.stderr, (str(args[0]), proc.stderr)
    return proc.stdout

with tempfile.TemporaryDirectory(prefix="atomloom-cache-") as tmp:
    d = Path(tmp)
    authored = fixture / "flow.loom.json"
    text = fixture / "flow.loom"
    compiled = d / "compiled.json"
    compiled.write_bytes(call("compile-text", text))
    truth = json.loads(call("validate", authored))
    assert json.loads(call("validate", compiled)) == truth
    for n in (-(1 << 63), 9007199254740993, (1 << 63) - 1):
        value = d / "input.json"
        value.write_text(json.dumps({"payload": {"n": n, "label": "synthetic"}}), encoding="utf-8")
        j = call("run", authored, "--input", value)
        t = call("run-text", text, "--input", value)
        assert j == t and json.loads(j) == {"first": n, "second": n}
    doc = json.loads(authored.read_bytes())
    for step in doc["steps"]:
        del step["control"]
    ordinary = d / "ordinary.json"
    ordinary.write_text(json.dumps(doc), encoding="utf-8")
    assert json.loads(call("validate", ordinary))["hash"] != truth["hash"]
print("Step cache: canonical JSON/text plan parity and exact stock output; invocation reuse covered by Go counter tests.")
