"""Native CLI canonical and exact integer parity for pure text recovery."""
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
        assert proc.returncode == 1 and not proc.stdout, (args[0], proc.returncode)
        assert json.loads(proc.stderr)["code"] == reject, (args[0], reject, proc.stderr)
        return
    assert proc.returncode == 0 and not proc.stderr, (args[0], proc.stderr)
    return proc.stdout

with tempfile.TemporaryDirectory(prefix="atomloom-text-recovery-") as tmp:
    work = Path(tmp)
    source = fixture / "flow.loom"
    formula = fixture / "flow.loom.json"
    compiled = work / "compiled.json"
    compiled.write_bytes(call("compile-text", source))
    assert json.loads(call("validate", compiled)) == json.loads(call("validate", formula))
    inputs = work / "input.json"

    for n in (9007199254740993, -(1 << 63), (1 << 63) - 1):
        inputs.write_text(json.dumps({"n": n}), encoding="utf-8")
        j = call("run", formula, "--input", inputs)
        t = call("run-text", source, "--input", inputs)
        assert j == t and json.loads(t) == {"result": n}

    text = source.read_text(encoding="utf-8")
    bad_text, bad_json = work / "bad.loom", work / "bad.json"
    for target, code in (("integer.multiply@99.0.0", "invalid_version"), ("text.trim@1.0.0", "invalid_input")):
        bad_text.write_text(text.replace("integer.multiply@1.0.0", target), encoding="utf-8")
        raw = json.loads(formula.read_bytes())
        raw["steps"][1]["control"]["cases"]["else"] = target
        bad_json.write_text(json.dumps(raw), encoding="utf-8")
        call("run", bad_json, "--input", inputs, reject=code)
        call("run-text", bad_text, "--input", inputs, reject=code)
    for before, out_of_range in (("attempts 3", "attempts 11"), ("delay_ms 5", "delay_ms 60001")):
        bad_text.write_text(text.replace(before, out_of_range), encoding="utf-8")
        call("compile-text", bad_text, reject="limit")
    original = json.loads(formula.read_bytes())
    original["steps"][1]["with"]["right"]["value"] = 1
    bad_json.write_text(json.dumps(original), encoding="utf-8")
    bad_text.write_text(text.replace("$steps.retried, right = 0", "$steps.retried, right = 1"), encoding="utf-8")
    # Main fallback branch overflows; wrongly choosing the multiply alternate
    # would return success rather than preserving the native invalid result.
    call("run", bad_json, "--input", inputs, reject="invalid_input")
    call("run-text", bad_text, "--input", inputs, reject="invalid_input")
print("Recovery syntax: exact native JSON/text plan and 3 signed integer cases; invalid or mismatched fallback rejected.")
