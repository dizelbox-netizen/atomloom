"""Real stock chronological materialization and the existing frozen Lab gate."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
FORMULA = HERE / "materialize.loom"
PINS = {
    "validation": "783d426aa33247895fde656819c4bd49a7d41073dc9c269011a95817638eb9ca",
    "holdout": "f7b53f2ad178754d1790763f729aa226049fdcb3cc9e70e056a408473e49dd61",
}

# Independently authored expected timeline, feature values and judged labels.
# Nothing below derives labels from a candidate threshold.
ORACLE = {
    "validation": [
        ("a-early", "pump-a", 12, 8, 9, 8, False),
        ("b-baseline", "pump-b", 14, 13, 13, 20, True),
        ("a-later", "pump-a", 16, 8, 15, 80, True),
    ],
    "holdout": [
        ("c-later", "pump-c", 20, 19, 20, 81, True),
        ("d-later", "pump-d", 25, 24, 25, 22, False),
    ],
}


def run(cli, *args, code=None):
    result = subprocess.run([cli, *args], capture_output=True, timeout=12)
    if code is None:
        if result.returncode != 0 or result.stderr:
            raise SystemExit(f"Unexpected CLI result for {args[0]}: {result.stderr.decode()}")
    elif result.returncode != 1 or result.stdout or json.loads(result.stderr)["code"] != code:
        raise SystemExit(f"Expected closed {code} rejection for {args[0]}")
    return result.stdout


def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def preflight_fail(cli, tmp, portable):
    original = (HERE / "validation-input.json").read_bytes()

    def at_cutoff(doc):
        doc["outcomes"][2]["available"] = doc["cutoff"]

    def wrong_decision(doc):
        decision = doc["decisions"][0]
        decision["decision"] = doc["cutoff"]

    def duplicate(doc):
        doc["outcomes"][0]["id"] = doc["outcomes"][1]["id"]

    def remove_known(doc):
        doc["revisions"] = [v for v in doc["revisions"] if v["sensor"] != "alpha"]

    def decision_not_future(doc):
        doc["outcomes"][1]["available"] = doc["decisions"][0]["decision"]

    bad = tmp / "malformed.json"
    for mutate in (at_cutoff, wrong_decision, duplicate, remove_known, decision_not_future):
        body = json.loads(original)
        mutate(body)
        bad.write_text(json.dumps(body), encoding="utf-8")
        run(cli, "run-text", FORMULA, "--input", bad, code="invalid_input")
        run(cli, "run", portable, "--input", bad, code="invalid_input")


def verify(cli, tmp):
    portable = tmp / "materializer.json"
    portable.write_bytes(run(cli, "compile-text", FORMULA))
    split_paths = {}
    for partition, checked in ORACLE.items():
        fixture = HERE / (partition + "-input.json")
        a = run(cli, "run-text", FORMULA, "--input", fixture)
        b = run(cli, "run", portable, "--input", fixture)
        if a != b:
            raise SystemExit("Portable and text computations differ")
        actual = json.loads(a)
        expected = {"schema": 1, "dataset": "synthetic-pumps", "revision": "v1", "split": partition,
                    "cases": [{"id": id_, "group": group, "as_of_unix": decision,
                               "input": {"reading": value}, "expected": {"needs_service": label}}
                              for id_, group, decision, _, _, value, label in checked]}
        audit = [{"id": id_, "group": group, "decision": decision, "observed": observed,
                  "available": available, "value": value}
                 for id_, group, decision, observed, available, value, _ in checked]
        if actual != {"feature_audit": audit, "split_document": expected}:
            raise SystemExit("Independent chronology or closed typed case oracle differs")
        target = tmp / (partition + ".json")
        target.write_text(json.dumps(actual["split_document"], separators=(",", ":"), sort_keys=True),
                          encoding="utf-8")
        if sha(target) != PINS[partition]:
            raise SystemExit("Precommitted exact split bytes drifted")
        split_paths[partition] = target
    preflight_fail(cli, tmp, portable)

    # Compare observed history against the tempting but wrong latest revision
    # view: the early feature is 8, not the final recorded revision of 999.
    revisions = json.loads((HERE / "validation-input.json").read_bytes())["revisions"]
    latest_alpha = max((r for r in revisions if r["sensor"] == "alpha"), key=lambda r: r["available"])["value"]
    if latest_alpha != 999 or ORACLE["validation"][0][5] != 8:
        raise SystemExit("Synthetic future-leakage control drifted")

    spec = tmp / "spec.json"
    spec.write_text(json.dumps({"schema": 1, "dataset": "synthetic-pumps", "revision": "v1",
        "validation_sha256": sha(split_paths["validation"]), "holdout_sha256": sha(split_paths["holdout"]),
        "cutoff_unix": 20, "min_correct": 2,
        "contract": {"description": "Check synthetic pump service thresholds",
                     "inputs": {"reading": "int64"}, "outputs": {"needs_service": "bool"},
                     "allow": ["logic.greater@1.0.0"]}}), encoding="utf-8")
    args = []
    for candidate, file in (("lower", "threshold-10.loom"), ("higher", "threshold-50.loom")):
        binary = tmp / (candidate + ".json")
        binary.write_bytes(run(cli, "compile-text", HERE / file))
        args.extend(("--candidate", candidate, binary, sha(binary)))
    artifact = tmp / "selected.json"
    select = ("experiment-select", spec, split_paths["validation"], *args, "--out")
    selection = json.loads(run(cli, *select, artifact))
    pin = sha(artifact)
    if (selection["artifact_sha256"] != pin or selection["selection"]["winner"] != "lower"
            or {s["id"]: s["correct"] for s in selection["selection"]["scores"]}
            != {"higher": 2, "lower": 3}):
        raise SystemExit("Unexpected validation selection")
    changed_validation = tmp / "changed-validation.json"
    changed_validation.write_bytes(split_paths["validation"].read_bytes() + b" ")
    rejected_artifact = tmp / "rejected-artifact.json"
    run(cli, "experiment-select", spec, changed_validation, *args, "--out", rejected_artifact, code="conflict")
    if rejected_artifact.exists():
        raise SystemExit("Stale validation produced an artifact")
    same_candidate = json.loads(run(cli, "experiment-verify", artifact, pin, split_paths["holdout"]))
    if (same_candidate["winner"], same_candidate["status"], same_candidate["correct"],
            same_candidate["wrong"], same_candidate["failed"]) != ("lower", "not_passed", 1, 1, 0):
        raise SystemExit("Holdout did not retain the frozen winner")
    # The higher threshold would score 2/2 by the independent labels, but
    # this is not a rerun or candidate reconsideration by the Lab.
    if sum((row[5] > 50) == row[6] for row in ORACLE["holdout"]) != 2:
        raise SystemExit("Held-out regime-shift control drifted")
    run(cli, "experiment-verify", artifact, "0"*64, tmp / "absent.json", code="conflict")
    changed = tmp / "changed-holdout.json"
    changed.write_bytes(split_paths["holdout"].read_bytes() + b" ")
    run(cli, "experiment-verify", artifact, pin, changed, code="conflict")
    if sha(artifact) != pin:
        raise SystemExit("Frozen artifact bytes changed")


if __name__ == "__main__":
    if len(sys.argv) != 2 or not Path(sys.argv[1]).is_absolute():
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    cli = Path(sys.argv[1]).resolve(strict=True)
    with TemporaryDirectory(prefix="atomloom-point-in-time-lab-") as tmp:
        verify(cli, Path(tmp))
    print("Point-in-time Lab: late revisions excluded, cutoff labels rejected, lower threshold selected 3/3 and frozen holdout fails 1/2.")
