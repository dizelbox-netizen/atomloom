"""Actual local CLI proof for one inferred intermediate and two outputs."""
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)
here = Path(__file__).resolve().parent

def call(*args, reject=None):
    run = subprocess.run([cli, *args], capture_output=True, timeout=22)
    if reject:
        assert run.returncode == 1 and not run.stdout
        assert json.loads(run.stderr)["code"] == reject
        return
    assert run.returncode == 0 and not run.stderr, (args[0], run.stderr)
    return json.loads(run.stdout)

with tempfile.TemporaryDirectory(prefix="atomloom-fanout-") as tmp:
    root = Path(tmp)
    freeze = root / "frozen.json"
    goal, train, validation, holdout = (here / f"{name}.json" for name in ("goal","train","validation","holdout"))
    synth = ("synthesize-fanout", goal, train, validation, "--out")
    made = call(*synth, freeze)
    frozen = freeze.read_bytes()
    assert made["sha256"] == sha256(frozen).hexdigest()
    draft = json.loads(frozen)
    steps = {row["id"]: row for row in draft["document"]["steps"]}
    assert set(steps) == {"shared", "first", "second"}
    assert steps["shared"]["use"] == "time.interval_intersection@1.0.0"
    assert {steps[n]["use"] for n in ("first", "second")} == {"records.count@1.0.0", "jsonl.encode@1.0.0"}
    for n in ("first", "second"):
        assert list(steps[n]["with"].values()) == [{"ref":"steps.shared"}]

    dup = root / "repeat.json"
    assert call(*synth, dup) == made and dup.read_bytes() == frozen
    call(*synth, freeze, reject="conflict")
    check = ("verify-fanout", freeze, made["sha256"])
    run = call(*check, holdout)
    assert run["passed"] is True and run["metrics"]["Correct"] == run["metrics"]["Cases"] == 4
    call("verify-fanout", freeze, "0" * 64, root / "absent.json", reject="conflict")

    receipts = root / "passing-receipt.json"
    recorded = call(*check, holdout, "--receipt-out", receipts)
    raw_receipt = receipts.read_bytes()
    assert recorded["passed"] is True and recorded["plan_sha256"] == made["plan_sha256"]
    assert recorded["receipt_sha256"] == sha256(raw_receipt).hexdigest()
    assert json.loads(raw_receipt) == {
        "schema": 1, "type": "fanout_receipt", "artifact_sha256": made["sha256"],
        "plan_sha256": made["plan_sha256"],
        "holdout_sha256": sha256(holdout.read_bytes()).hexdigest(), "cases": 4, "correct": 4,
    }
    assert call("verify-fanout-receipt", freeze, made["sha256"], receipts, recorded["receipt_sha256"]) == {
        "schema": 1, "artifact_sha256": made["sha256"], "receipt_sha256": recorded["receipt_sha256"],
        "plan_sha256": made["plan_sha256"], "holdout_sha256": sha256(holdout.read_bytes()).hexdigest(),
        "cases": 4, "correct": 4,
    }
    call("verify-fanout-receipt", freeze, made["sha256"], receipts, "0" * 64, reject="conflict")
    call("verify-fanout-receipt", freeze, "0" * 64, receipts, recorded["receipt_sha256"], reject="conflict")
    changed_profile = dict(json.loads(raw_receipt), type="guarded_pair_receipt")
    wrong_profile = root / "wrong-profile.json"
    wrong_profile.write_text(json.dumps(changed_profile, separators=(",", ":")), encoding="utf-8")
    call("verify-fanout-receipt", freeze, made["sha256"], wrong_profile,
         sha256(wrong_profile.read_bytes()).hexdigest(), reject="invalid_input")
    call(*check, holdout, "--receipt-out", receipts, reject="conflict")
    assert receipts.read_bytes() == raw_receipt

    # The separately authored oracle changes, but the selected plan does not retrain.
    wrong = json.loads(holdout.read_bytes())
    wrong[0]["expected"]["count"] += 1
    broken = root / "wrong-oracle.json"
    broken.write_text(json.dumps(wrong), encoding="utf-8")
    rejected_receipt = root / "must-not-exist.json"
    failed = call(*check, broken, "--receipt-out", rejected_receipt)
    assert failed["passed"] is False and failed["metrics"]["Wrong"] == 1
    assert "receipt_sha256" not in failed and not rejected_receipt.exists()
    assert freeze.read_bytes() == frozen

    changed = json.loads(train.read_bytes())
    for i, entry in enumerate(changed):
        entry["case_id"] = f"new-id-{i}"
        entry["family"] = f"new-family-{i}"
    reused = root / "not-a-holdout.json"
    reused.write_text(json.dumps(changed), encoding="utf-8")
    call(*check, reused, reject="conflict")

print("Typed fanout: one reused overlap step, two outputs, 4/4 independently pinned holdouts; wrong and reused oracle cases rejected.")
