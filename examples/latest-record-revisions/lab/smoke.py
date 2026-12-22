"""Compare two pure registry drafts using cases separate from the shipped example."""

import json
from pathlib import Path
import subprocess
import sys

engine = Path(sys.argv[1]).resolve(strict=True)
folder = Path(__file__).resolve().parent
report = subprocess.run([
    engine, "compare-drafts", "--measure", folder / "contract.json",
    folder / "arrival-order.json", folder.parent / "flow.loom.json", folder / "holdout.json",
], capture_output=True, timeout=20, check=True)
measured = json.loads(report.stdout)
assert measured["paired_successes"] == 5, measured
for side in ("incumbent_counters", "candidate_counters"):
    assert measured[side]["native_calls"] == 5, measured
got = measured["comparison"]
assert not report.stderr and got["status"] == "draft_comparison" and got["cases"] == 5, got
for key, correct in (("incumbent", 2), ("candidate", 5)):
    side = got[key]
    assert (side["correct"], side["wrong"], side["failed"], side["static_steps"]) == (correct, 5-correct, 0, 1), got
assert (got["improvements"], got["regressions"], got["output_disagreements"], got["execution_disagreements"]) == (3,0,3,0), got
print("Registry revision holdout: arrival-order 2/5, exact revisions 5/5, three improvements, no regressions or promotion.")
