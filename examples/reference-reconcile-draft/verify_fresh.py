"""Verify a previously fixed reconciliation draft without selecting or tuning it."""

import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile

here = Path(__file__).resolve().parent
binary = Path(sys.argv[1]).resolve(strict=True)
PIN = "edf080ecadf803722350ef89f2efdde8ec7529c3ecadee8865d2542a71b0b889"


def call(*args, reject=None):
    result = subprocess.run([binary, *args], capture_output=True, timeout=20)
    if reject is not None:
        assert result.returncode == 1 and not result.stdout, result
        assert json.loads(result.stderr)["code"] == reject, result.stderr
        return None
    assert result.returncode == 0 and not result.stderr, result
    return json.loads(result.stdout)


def fixture(path):
    return json.loads(path.read_text(encoding="utf-8"))


def write(path, data):
    path.write_text(json.dumps(data, ensure_ascii=False) + "\n", encoding="utf-8")
    return path


with tempfile.TemporaryDirectory(prefix="atomloom-reference-reconcile-") as work:
    root = Path(work)
    artifact = root / "frozen.json"
    contract, traces, checks, sources = (here / n for n in
        ("contract.json", "traces.json", "checks.json", "source-cases.json"))

    # There is no holdout path in the learner's argument list. Enforce the
    # separately recorded pin before this evaluator opens the fresh suite.
    frozen = call("freeze-reference-draft", contract, traces, checks, "--out", artifact, "--source-cases", sources)
    assert frozen == {"status": "frozen_draft", "sha256": PIN, "checks": 2}, frozen
    sealed = artifact.read_bytes()
    assert hashlib.sha256(sealed).hexdigest() == PIN

    held_out = here / "fresh.json"
    cases = fixture(held_out)
    assert 4 <= len(cases) <= 6
    outcomes = [case["expected"]["count"] for case in cases]
    assert all(type(n) is int and n >= 0 for n in outcomes)
    assert all(case["expected"]["count"] == len(case["expected"]["changes"]) for case in cases)
    assert any(n > 0 for n in outcomes) and 0 in outcomes
    report = call("verify-reference-draft", artifact, PIN, held_out)
    assert report.keys() == {"sha256", "cases", "status", "plan_hash"}, report
    assert report["status"] == "draft" and report["sha256"] == PIN and report["cases"] == len(cases)
    assert len(report["plan_hash"]) == 64

    # An incorrect but well-typed oracle must not produce a passing report.
    positive = next(case for case in cases if case["expected"]["count"] > 0)
    positive["expected"] = {"changes": [], "count": 0}
    wrong = write(root / "wrong-fresh.json", cases)
    call("verify-reference-draft", artifact, PIN, wrong, reject="invalid_input")

    # Renaming a source fixture is not enough to make it fresh.
    replay = fixture(sources)[0]
    replay["case_id"], replay["family"] = "new-label-on-old-input", "new-family-on-old-input"
    relabeled = write(root / "relabeled.json", [replay])
    call("verify-reference-draft", artifact, PIN, relabeled, reject="conflict")
    assert artifact.read_bytes() == sealed

print(json.dumps({"status": "draft", "new_synthetic_cases": len(cases), "changed": sum(n > 0 for n in outcomes),
                  "unchanged": outcomes.count(0), "wrong_oracle_rejected": True, "renamed_replay_rejected": True,
                  "candidate_pin": PIN}, sort_keys=True))
