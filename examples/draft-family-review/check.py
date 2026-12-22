"""Check fixed synthetic Lab folds with the stock offline CLI."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
P = "214d5fecad162578707eb672a43999676d1af2bb64c425047e904269bd1018ea"
Q = "56213a54ae4d567655ac07763e57e38a1fbd28104da8db7edc08b63a8555e5b8"


def require(ok, message):
    if not ok:
        raise SystemExit(message)


def check(cli, scratch):
    def call(*argv, error=None):
        result = subprocess.run([cli, *argv], cwd=scratch, stdin=subprocess.DEVNULL,
                                capture_output=True, timeout=15, check=False)
        if error:
            require(result.returncode == 1 and not result.stdout,
                    "Expected a failure with no partial report")
            require(json.loads(result.stderr)["code"] == error, "Wrong error code")
            return None
        require(result.returncode == 0 and not result.stderr, "Native command failed")
        return json.loads(result.stdout)

    def write(name, rows):
        path = scratch / name
        path.write_text(json.dumps(rows), encoding="utf-8")
        return path

    def review(suite, q_pin=Q, error=None):
        return call("review-draft-families", HERE / "contract.json", suite,
                    "--candidate", HERE / "p.loom", P,
                    "--candidate", HERE / "q.loom", q_pin, error=error)

    def fold(index, calibration, held, correct, plan=None):
        fields = {"family_index": index, "calibration_cases": calibration,
                  "held_cases": held, "calibration_correct": correct,
                  "status": "evaluated" if plan else "ambiguous",
                  "held_correct": 0, "held_wrong": held if plan else 0, "held_failed": 0}
        return {**fields, "selected_plan": plan} if plan else fields

    cases = HERE / "cases.json"
    # Independent oracle: P passes 1–3, Q passes 4–5; every expected value is true.
    # The holdout family does not contribute to its own selection.
    envelope = {"status": "review_only", "candidates": 2, "cases": 5}
    report = review(cases)
    require(report == {**envelope, "evaluations": 25, "folds": [
        fold(0, 2, 3, 2, Q), fold(1, 4, 1, 3, P), fold(2, 4, 1, 3, P),
    ]}, "Unexpected fold report or undeclared metadata")
    rows = json.loads(cases.read_bytes())
    # Change only family labels. Holding singleton bravo now ties 2–2.
    tied = [{**row, "family": family} for row, family in zip(
        rows, ("alpha", "alpha", "bravo", "charlie", "charlie"), strict=True)]
    require(review(write("tied.json", tied)) == {
        **envelope, "evaluations": 24, "folds": [
            fold(0, 3, 2, 2, Q), fold(1, 4, 1, 2), fold(2, 3, 2, 3, P),
        ],
    }, "Tie did not suppress held-family evaluation")

    review(cases, q_pin="0" * 64, error="conflict")
    duplicate = [*rows[:-1], {**rows[-1], "input": rows[0]["input"]}]
    review(write("relabeled.json", duplicate), error="conflict")

    # Separate, post hoc paired measurement; never feeds selection in any fold.
    pooled_rows = [{key: value for key, value in row.items() if key != "family"}
                   for row in rows]
    pooled = call("compare-drafts", HERE / "contract.json", HERE / "p.loom",
                  HERE / "q.loom", write("pooled.json", pooled_rows))
    require(pooled["cases"] == 5 and
            [(pooled[side]["plan_hash"], pooled[side]["correct"], pooled[side]["failed"])
             for side in ("incumbent", "candidate")] == [(P, 3, 0), (Q, 2, 0)],
            "Unexpected pooled comparison")
    print(json.dumps({"pooled_correct": [3, 2], "family_review": report,
                      "tied_family_index": 1, "tied_evaluations": 24}, indent=2))


if __name__ == "__main__":
    require(len(sys.argv) == 2, "usage: check.py /absolute/path/to/trusted/atomloom")
    binary = Path(sys.argv[1]).resolve(strict=True)
    with tempfile.TemporaryDirectory(prefix="atomloom-family-review-") as tmp:
        check(binary, Path(tmp))
