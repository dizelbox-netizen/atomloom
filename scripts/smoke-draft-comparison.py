"""Check aggregate, paired Lab comparison through the real CLI."""
import json
from pathlib import Path
import re
import subprocess
import sys

cli, fixture, scratch = map(Path, sys.argv[1:])
args = [cli, "compare-drafts",
        *(fixture / (name + ".json") for name in ("contract", "incumbent", "candidate", "cases"))]
run = subprocess.run(args, capture_output=True, timeout=20, check=True)
if run.stderr:
    raise SystemExit("comparison wrote an unexpected diagnostic")
report = json.loads(run.stdout)
for label, counts in (("incumbent", (2, 2, 0)), ("candidate", (1, 2, 1))):
    side = report.pop(label)
    if not re.fullmatch(r"[0-9a-f]{64}", side.pop("plan_hash", "")):
        raise SystemExit(f"{label} did not report a plan hash")
    if side != dict(status="draft", static_steps=1, **dict(zip(("correct", "wrong", "failed"), counts))):
        raise SystemExit(f"{label} reported wrong aggregate counts")
if report != {"status": "draft_comparison", "cases": 4, "output_disagreements": 3,
              "execution_disagreements": 1, "regressions": 2, "improvements": 1}:
    raise SystemExit("wrong paired comparison or unexpected data in report")
print("Draft comparison: 4 shared cases, 2 regressions, 1 improvement, both remain drafts.")

# Persisted evidence is tested against the same real CLI, including a changed suite.
contract, incumbent, candidate, cases = args[2:]
original, duplicate, changed = (scratch / f"regression-{n}.json" for n in range(3))


def cli_json(*args, error=None):
    completed = subprocess.run([cli, *args], capture_output=True, timeout=20)
    if error:
        if (completed.returncode != 1 or completed.stdout
                or json.loads(completed.stderr)["code"] != error):
            raise SystemExit("Wrong archive rejection")
        return None
    if completed.returncode != 0 or completed.stderr:
        raise SystemExit(f"Regression CLI command failed: {args[0]}")
    return json.loads(completed.stdout)


def record(suite, out, error=None):
    return cli_json("record-regression", contract, incumbent, candidate, suite, "--out", out, error=error)


first = record(cases, original)
if first["status"] != "regression_observed" or first["cases"] != 4:
    raise SystemExit("Regression was not captured")
if record(cases, duplicate) != first or duplicate.read_bytes() != original.read_bytes():
    raise SystemExit("Regression evidence was not deterministic")
before_conflict = original.read_bytes()
record(cases, original, error="conflict")
if original.read_bytes() != before_conflict:
    raise SystemExit("Rejected overwrite changed the archive")
noncanonical = scratch / "noncanonical-regression.json"
noncanonical.write_bytes(b" " + before_conflict)
cli_json("match-regression", noncanonical, original, error="invalid_input")
new_cases = json.loads(cases.read_bytes())
new_cases[0]["expected"]["adjusted"] += 10
revised = scratch / "revised-cases.json"
revised.write_text(json.dumps(new_cases), encoding="utf-8")
record(revised, changed)
if cli_json("match-regression", duplicate, original) != {"status": "repeated_rejection"}:
    raise SystemExit("An exact prior rejection was not recognized")
if cli_json("match-regression", changed, original) != {"status": "stale_rejection"}:
    raise SystemExit("Changed suite did not stale rejection evidence")
if any(name.encode() in original.read_bytes() for name in ("increase-required", '"quantity"', "expected")):
    raise SystemExit("Unexpected raw fixture data in archive")
print("Regression history: exact replay matched; revised suite stale; overwrite rejected.")
