"""Demonstrate result parity and actual native-call savings on paired cases."""
import json
from pathlib import Path
import subprocess
import sys

fixture = Path(__file__).resolve().parent
binary = Path(sys.argv[1]).resolve(strict=True)
incumbent = fixture / "incumbent.loom"
candidate = fixture.parent / "text-step-cache" / "flow.loom"

result = subprocess.run(
    [binary, "compare-drafts", "--measure", fixture / "contract.json",
     incumbent, candidate, fixture / "cases.json"],
    capture_output=True, timeout=20, check=False,
)
assert result.returncode == 0 and not result.stderr, result.stderr.decode()
report = json.loads(result.stdout)
assert report["paired_successes"] == 4
comparison = report["comparison"]
assert comparison["regressions"] == comparison["improvements"] == 0
assert comparison["output_disagreements"] == comparison["execution_disagreements"] == 0
assert comparison["incumbent"]["correct"] == comparison["candidate"]["correct"] == 4
assert comparison["incumbent"]["plan_hash"] != comparison["candidate"]["plan_hash"]
assert comparison["incumbent"]["status"] == comparison["candidate"]["status"] == "draft"
old, new = report["incumbent_counters"], report["candidate_counters"]
assert old["native_calls"] == 8 and new["native_calls"] == 4
assert old["cache_hits"] == 0 and new["cache_hits"] == 4
assert old["step_budget_used"] == new["step_budget_used"] == 8
assert old["output_byte_budget_used"] == new["output_byte_budget_used"]
print("4/4 exact cases match; native atom dispatches 8 -> 4, same logical steps and charged bytes.")
