"""Offline native CLI contract for deterministic bounded lazy IF synthesis."""
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)
here = Path(__file__).resolve().parent


def call(*args, reject=None):
    r = subprocess.run([cli, *args], capture_output=True, timeout=20)
    if reject:
        assert r.returncode == 1 and not r.stdout, (r.returncode, args[0])
        assert json.loads(r.stderr)["code"] == reject, (args[0], reject)
        return
    assert r.returncode == 0 and not r.stderr, (r.returncode, args[0], r.stderr)
    return json.loads(r.stdout)


with tempfile.TemporaryDirectory(prefix="atomloom-guarded-pair-") as tmp:
    d = Path(tmp)
    first, second = d / "first.json", d / "second.json"
    synth = ("synthesize-guarded-pair", here / "goal.json", here / "train.json", here / "validation.json", "--out")

    left, right = call(*synth, first), call(*synth, second)
    assert set(left) == {"sha256", "plan_sha256", "candidates"}
    frozen = first.read_bytes()
    assert frozen == second.read_bytes() and left == right and left["candidates"] > 0
    pin = sha256(frozen).hexdigest()
    assert left["sha256"] == pin
    call(*synth, first, reject="conflict")
    assert first.read_bytes() == frozen

    artifact = json.loads(frozen)
    assert artifact["type"] == "guarded_pair" and artifact["plan_sha256"] == left["plan_sha256"]
    assert (artifact["true_operation"], artifact["false_operation"]) == (
        "integer.add@1.0.0", "integer.multiply@1.0.0")
    verify = ("verify-guarded-pair", first, pin)
    result = call(*verify, here / "holdout.json")
    assert set(result) == {"sha256", "metrics", "passed"} and result["sha256"] == pin
    assert result["passed"] is True and result["metrics"]["Correct"] == result["metrics"]["Cases"] == 2

    receipt_file = d / "receipt.json"
    receipt_result = call(*verify, here / "holdout.json", "--receipt-out", receipt_file)
    receipt = receipt_file.read_bytes()
    assert receipt_result["passed"] is True
    assert receipt_result["receipt_sha256"] == sha256(receipt).hexdigest()
    assert json.loads(receipt) == {
        "schema": 1, "type": "guarded_pair_receipt",
        "artifact_sha256": pin, "plan_sha256": artifact["plan_sha256"],
        "holdout_sha256": sha256((here / "holdout.json").read_bytes()).hexdigest(),
        "cases": 2, "correct": 2,
    }
    call(*verify, here / "holdout.json", "--receipt-out", receipt_file, reject="conflict")
    assert receipt_file.read_bytes() == receipt
    not_created = d / "bad-receipt.json"
    call("verify-guarded-pair", first, "0" * 64, d / "not-present.json",
         "--receipt-out", not_created, reject="conflict")
    assert not not_created.exists()

    # A corrupt artifact is rejected before any attempt to read the holdout.
    second.write_bytes(frozen + b"\n")
    call("verify-guarded-pair", second, pin, d / "not-present.json", reject="conflict")

    # Relabeling the supplied training examples does not create unseen data.
    reused = json.loads((here / "train.json").read_bytes())
    for i, case in enumerate(reused):
        case["case_id"] = f"relabeled-{i}"
        case["family"] = "relabeled-family"
    neg = d / "reuse.json"
    neg.write_text(json.dumps(reused), encoding="utf-8")
    call(*verify, neg, reject="conflict")

    # A disagreement with distinguishable fresh data is scored, never retrained.
    altered = json.loads((here / "holdout.json").read_bytes())
    altered[0]["expected"]["result"] -= 1
    neg.write_text(json.dumps(altered), encoding="utf-8")
    incorrect = call(*verify, neg, "--receipt-out", not_created)
    assert incorrect["passed"] is False and incorrect["metrics"]["Wrong"] == 1
    assert "receipt_sha256" not in incorrect and not not_created.exists()
    assert first.read_bytes() == frozen

    formula = d / "formula.json"
    formula.write_text(json.dumps(artifact["document"]), encoding="utf-8")
    for row in json.loads((here / "holdout.json").read_bytes()):
        args = row["input"]
        inputs = d / "input.json"
        inputs.write_text(json.dumps(args), encoding="utf-8")
        assert call("run", formula, "--input", inputs) == row["expected"]
        inputs.write_text(json.dumps(dict(args, when=not args["when"])), encoding="utf-8")
        call("run", formula, "--input", inputs, reject="invalid_input")
print("Guarded pair: same operands select different pure branches; 2/2 unseen cases, skipped overflows proved.")
