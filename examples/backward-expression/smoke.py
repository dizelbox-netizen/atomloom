"""Stock CLI synthesis: same goal, two different numeric structures."""
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)
fixtures = Path(__file__).resolve().parent


def call(*args, reject=None):
    run = subprocess.run([cli, *args], capture_output=True, timeout=25)
    if reject is not None:
        assert run.returncode == 1 and not run.stdout, run
        assert json.loads(run.stderr)["code"] == reject, run.stderr
        return None
    assert run.returncode == 0 and not run.stderr, run.stderr
    return json.loads(run.stdout)


def write(path, value):
    path.write_text(json.dumps(value, ensure_ascii=False, separators=(",", ":")), encoding="utf-8")


with tempfile.TemporaryDirectory(prefix="atomloom-expr-") as tmp:
    root = Path(tmp)
    goal = fixtures / "goal.json"
    seen = {}
    for label, ops in {"per-unit": ("add", "multiply"), "flat": ("multiply", "add")}.items():
        splits = [fixtures / f"{label}-{split}.json" for split in ("train", "validation", "holdout")]
        draft = root / f"{label}.json"
        make = ("synthesize-expression", goal, *splits[:2], "--out")
        got = call(*make, draft)
        data = draft.read_bytes()
        pin = sha256(data).hexdigest()
        assert got["schema"] == 1 and got["sha256"] == pin and got["calls"] == 2
        recorded = json.loads(data)
        assert [s["use"] for s in recorded["document"]["steps"]] == [f"money.{op}@1.0.0" for op in ops]
        assert not any((label + "-" + suffix).encode() in data
                       for suffix in ("train-1", "validation-1", "holdout-1"))

        repeat = root / f"{label}-repeat.json"
        assert call(*make, repeat) == got and repeat.read_bytes() == data
        call(*make, draft, reject="conflict")
        fields = {"schema": 1, "sha256": pin, "plan_sha256": got["plan_sha256"], "cases": 2,
                  "correct": 2, "passed": True, "wrong": 0, "missing": 0, "violations": 0}
        verify = ("verify-expression", draft, pin)
        assert call(*verify, splits[2]) == fields
        call("verify-expression", draft, "0" * 64, root / "absent.json", reject="conflict")

        receipt = root / f"{label}-receipt.json"
        issued = call(*verify, splits[2], "--receipt-out", receipt)
        raw_receipt = receipt.read_bytes()
        receipt_pin = sha256(raw_receipt).hexdigest()
        assert issued == dict(fields, receipt_sha256=receipt_pin)
        metadata = {"schema": 1, "artifact_sha256": pin, "plan_sha256": got["plan_sha256"],
                    "holdout_sha256": sha256(splits[2].read_bytes()).hexdigest(), "cases": 2, "correct": 2}
        assert json.loads(raw_receipt) == dict(metadata, type="expression_receipt")
        inspect = ("verify-expression-receipt", draft, pin)
        assert call(*inspect, receipt, receipt_pin) == dict(metadata, receipt_sha256=receipt_pin)
        wrong_type = root / f"{label}-wrong-type.json"
        write(wrong_type, dict(json.loads(raw_receipt), type="fanout_receipt"))
        call(*inspect, wrong_type, sha256(wrong_type.read_bytes()).hexdigest(), reject="invalid_input")
        call(*inspect, receipt, "0" * 64, reject="conflict")
        call(*verify, splits[2], "--receipt-out", receipt, reject="conflict")
        assert receipt.read_bytes() == raw_receipt

        altered = json.loads(splits[2].read_bytes())
        altered[0]["expected"]["result"]["minor"] += 1
        wrong = root / f"{label}-wrong.json"
        write(wrong, altered)
        assert call(*verify, wrong) == dict(fields, passed=False, correct=1, wrong=1)
        none = root / f"{label}-no-receipt.json"
        assert call(*verify, wrong, "--receipt-out", none) == dict(fields, passed=False, correct=1, wrong=1)
        assert not none.exists()

        reused = json.loads(splits[0].read_bytes())
        for i, case in enumerate(reused):
            case.update(case_id=f"new-{i}", family=f"other-{i}")
        duplicate = root / f"{label}-duplicate.json"
        write(duplicate, reused)
        call(*verify, duplicate, reject="conflict")
        assert draft.read_bytes() == data
        seen[label] = got["plan_sha256"]

    assert len(set(seen.values())) == 2
    cut_goal = root / "cut-goal.json"
    write(cut_goal, dict(json.loads(goal.read_bytes()), max_states=1))
    target = root / "not-frozen.json"
    call("synthesize-expression", cut_goal, fixtures / "flat-train.json",
         fixtures / "flat-validation.json", "--out", target, reject="limit")
    assert not target.exists()

print("Backward typed expression: 2 inferred structures, 4/4 exact independent cases; bad pins, reuse and search limit refused.")
