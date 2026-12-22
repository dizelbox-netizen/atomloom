"""Independent tiny-graph oracle for the offline recurring-maintenance flow."""
import itertools
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
EXPECTED = {
    "assignment": {
        "pairs": [{"left": "alarm", "right": "2025-01-07"}, {"left": "filter", "right": "2025-01-06"}],
        "unmatched_left": ["meter", "no_eligibility"],
        "unmatched_right": ["2025-01-09"],
    },
    "eligible_dates": [{"date": "2025-01-06", "ordinal": 1}, {"date": "2025-01-07", "ordinal": 2},
                       {"date": "2025-01-09", "ordinal": 4}],
    "holiday_edges": [{"left": "meter", "right": "2025-01-08"}],
}


def check(cli, work):
    flow = HERE / "flow.loom"
    example = HERE / "input.json"
    fixture = json.loads(example.read_bytes())
    jobs = fixture["jobs"]
    dates = [f"2025-01-0{d}" for d in (6, 7, 9)]
    edges = {(edge["left"], edge["right"]) for edge in fixture["eligibility"]}
    feasible = []
    for candidate in itertools.product([None, *dates], repeat=len(jobs)):
        selected = {(job, slot) for job, slot in zip(jobs, candidate) if slot is not None}
        if len({date for _, date in selected}) == len(selected) and selected <= edges:
            feasible.append(selected)
    best = max(map(len, feasible))
    expected_pairs = {(row["left"], row["right"]) for row in EXPECTED["assignment"]["pairs"]}
    if best != 2 or [p for p in feasible if len(p) == best] != [expected_pairs]:
        raise SystemExit("Independent assignment oracle disagrees")

    def run(*args):
        return subprocess.run([cli, *args], capture_output=True, timeout=10)
    def ok(*args):
        result = run(*args)
        if result.returncode != 0 or result.stderr:
            raise SystemExit("Unexpected native failure")
        return result.stdout

    text = ok("run-text", flow, "--input", example)
    if json.loads(text) != EXPECTED:
        raise SystemExit("Unexpected maintenance plan")
    portable = work / "flow.json"
    portable.write_bytes(ok("compile-text", flow))
    if text != ok("run", portable, "--input", example):
        raise SystemExit("Text/portable disagreement")
    temp = work / "input.json"
    for edge in (
        {"left": "unknown", "right": "2025-01-08"},   # Unknown job stays invalid on a holiday.
        {"left": "meter", "right": "2025-01-10"},     # Exclusive end was never a candidate.
        {"left": "meter", "right": "2025-01-08"},     # Duplicate among filtered edges stays invalid.
        {"left": "meter", "right": "2025-01-08", "note": "unexpected"},
    ):
        temp.write_text(json.dumps({**fixture, "eligibility": [*fixture["eligibility"], edge]}))
        rejected = run("run-text", flow, "--input", temp)
        if rejected.returncode != 1 or rejected.stdout or json.loads(rejected.stderr)["code"] != "invalid_input":
            raise SystemExit("Expected a closed eligibility refusal")


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    with TemporaryDirectory(prefix="atomloom-maintenance-assignment-") as tmp:
        check(Path(sys.argv[1]).resolve(strict=True), Path(tmp))
    print("Offline maintenance assignment: exact two fit, holiday edge and unmet work shown, unknown eligibility refused.")
