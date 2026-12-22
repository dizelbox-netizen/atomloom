"""Verify a compile-only symbolic review list through the freshly built CLI."""
import json
from pathlib import Path
import re
import subprocess
import sys

cli, fixture, scratch = map(Path, sys.argv[1:])
cases = fixture / "observations.json"
options = fixture / "options.json"


def invoke(observations, opts, error=None):
    out = subprocess.run([cli, "review-traces", fixture / "contract.json", observations, opts],
                         capture_output=True, timeout=20)
    if error:
        if out.returncode != 1 or out.stdout or json.loads(out.stderr)["code"] != error:
            raise SystemExit("Unexpected worklist rejection")
        return None
    if out.returncode or out.stderr:
        raise SystemExit("Worklist failed")
    return out.stdout


def save(name, obj):
    p = scratch / name
    p.write_text(json.dumps(obj), encoding="utf-8")
    return p


raw = invoke(cases, options)
out = json.loads(raw)
if len(out) != 2 or [(row["family_count"], row["case_count"]) for row in out] != [(4, 4), (3, 4)]:
    raise SystemExit("Wrong evidence counts")
for row, first in zip(out, ("b", "a")):
    if (set(row) != {"status", "plan_hash", "document", "case_count", "family_count"}
            or row["status"] != "review_only" or not re.fullmatch(r"[a-f0-9]{64}", row["plan_hash"])):
        raise SystemExit("Unexpected worklist shape")
    one_step, = row["document"]["steps"]
    if one_step["id"] != "step1" or one_step["with"]["left"] != {"ref": f"inputs.{first}"}:
        raise SystemExit("Source step was not normalized or binding was reordered")
for label in (b"source-step-", b"source-case-", b"failed-only", b"publish-draft"):
    if label in raw:
        raise SystemExit("Source trace metadata appeared in symbolic worklist")
observed = json.loads(cases.read_text())
if invoke(save("reversed-worklist.json", observed[::-1]), options) != raw:
    raise SystemExit("Input order changed the worklist")
empty = save("insufficient-worklist-options.json", {"min_cases": 3, "min_families": 5, "max_results": 4})
if json.loads(invoke(cases, empty)) != []:
    raise SystemExit("Worklist proposed insufficiently supported evidence")
observed[4]["trace"]["steps"][0]["bindings"]["left"] = "literal-not-a-reference"
invoke(save("malformed-failure-worklist.json", observed), options, error="invalid_input")
print("Reference worklist: 2 distinct symbolic groups, failed votes excluded, malformed corpus rejected.")
