"""Run split comparisons through a trusted AtomLoom CLI without fixture writes."""
import json
from pathlib import Path
import subprocess
import sys

if len(sys.argv) != 2:
    raise SystemExit("usage: smoke-split.py TRUSTED_ATOMLOOM_BINARY")
cli = Path(sys.argv[1]).resolve(strict=True)
p = Path(__file__).resolve().parent
pin = "119c363f8a791e3fd16891222756b8e966c4d3f7c1ff97648f50daf22c6027f7"


def compare(fresh, incumbent_pin=pin):
    return subprocess.run([cli, "compare-drafts-split", p / "contract.json",
                           p / "incumbent.json", p / "candidate.json",
                           p / "regression-split.json", p / fresh,
                           "--expect-incumbent", incumbent_pin],
                          stdin=subprocess.DEVNULL, capture_output=True, timeout=15)


run = compare("fresh-split.json")
if run.returncode or run.stderr:
    raise SystemExit("split comparison failed")
report = json.loads(run.stdout)
if (report["status"] != "draft_split_comparison"
        or report["regression"]["cases"] != 1 or report["regression"]["regressions"] != 1
        or report["regression"]["improvements"] != 0
        or report["fresh"]["cases"] != 1 or report["fresh"]["regressions"] != 0
        or report["fresh"]["improvements"] != 1):
    raise SystemExit("one suite masked an outcome in the other")
for rejected in (compare("fresh-overlap.json"), compare("fresh-split.json", "0" * 64)):
    if rejected.returncode != 1 or rejected.stdout or json.loads(rejected.stderr).get("code") != "conflict":
        raise SystemExit("overlapping case or stale incumbent pin was not refused")
print("Split comparison: one known regression, one fresh improvement; relabel and stale pin refused.")
