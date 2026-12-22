"""Actual dispatch counters for ordinary vs explicit cache runs."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)
fixture = Path(__file__).resolve().parent


def call(command, source, inputs, code=None):
    run = subprocess.run([cli, command, source, "--input", inputs],
                         capture_output=True, timeout=15)
    if code:
        assert run.returncode == 1 and not run.stdout
        failure = json.loads(run.stderr)
        assert failure["code"] == code
        assert set(failure) <= {"code", "stage", "message"}
        return
    assert run.returncode == 0 and not run.stderr, run.stderr
    return json.loads(run.stdout)


with tempfile.TemporaryDirectory(prefix="atomloom-cache-measure-") as tmp:
    p = Path(tmp)
    source = fixture / "flow.loom.json"
    doc = json.loads(source.read_bytes())
    for step in doc["steps"]:
        del step["control"]
    without_cache = p / "no-cache.json"
    without_cache.write_text(json.dumps(doc), encoding="utf-8")
    n = (1 << 63) - 1
    inputs = fixture / "input.json"
    outputs = {"first": n, "second": n}
    assert call("run", source, inputs) == call("run", without_cache, inputs) == outputs
    total_bytes = len(str(n)) * 2 + len(json.dumps(outputs, separators=(",", ":")).encode("utf-8"))
    base = {"schema": 1, "step_budget_used": 2, "output_byte_budget_used": total_bytes}
    hot = dict(base, native_calls=1, cache_hits=1)
    assert call("run-stats", without_cache, inputs) == dict(base, native_calls=2, cache_hits=0)
    assert call("run-stats", source, inputs) == hot
    assert call("run-stats", source, inputs) == hot  # a new execution starts cold
    bad = p / "bad.json"
    bad.write_text('{"payload":{"n":"not-an-int"}}', encoding="utf-8")
    call("run-stats", source, bad, code="invalid_input")
print("Measured pure cache: native calls 2→1, same exact integer outcomes and logical/output budgets.")
