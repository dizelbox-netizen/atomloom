"""Run a paired regression check with two real nested formula versions."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

binary = Path(sys.argv[1]).resolve(strict=True)
fixture = Path(__file__).resolve().parent
old, new = (fixture / f"{side}.loom" for side in ("incumbent", "candidate"))


def cli(*args):
    result = subprocess.run([binary, *args], capture_output=True, timeout=20, check=True)
    assert not result.stderr
    return json.loads(result.stdout)


def comparison(first, second):
    return cli("compare-drafts", fixture / "contract.json", first, second, fixture / "cases.json")


forward = comparison(old, new)
backward = comparison(new, old)
assert forward["cases"] == 4 and forward["regressions"] == 0 and forward["improvements"] == 2
assert forward["output_disagreements"] == 2 and forward["execution_disagreements"] == 0
assert backward["regressions"] == 2 and backward["improvements"] == 0
for name, correct in (("incumbent", 2), ("candidate", 4)):
    row = forward[name]
    assert row["status"] == "draft" and row["correct"] == correct and row["wrong"] == 4 - correct
    assert row["static_steps"] == 2 and row["failed"] == 0
assert forward["incumbent"]["plan_hash"] != forward["candidate"]["plan_hash"]
assert "77299" not in json.dumps(forward) and "short-lifetime" not in json.dumps(forward)

measured = cli("compare-drafts", "--measure", fixture / "contract.json", old, new, fixture / "cases.json")
assert measured["comparison"] == forward and measured["paired_successes"] == 4
for key in ("incumbent_counters", "candidate_counters"):
    counters = measured[key]
    assert counters["native_calls"] == 8 and counters["step_budget_used"] == 12
    assert counters["output_byte_budget_used"] > 0

with tempfile.TemporaryDirectory(prefix="atomloom-freshness-regression-") as directory:
    dest = Path(directory) / "candidate.loom.json"
    dest.write_text(json.dumps(cli("compile-text", new)), encoding="utf-8")
    assert comparison(old, dest) == forward

print("Telemetry Lab replay: improved two manually calculated cases, inverse replay found two regressions, both versions remain drafts.")
