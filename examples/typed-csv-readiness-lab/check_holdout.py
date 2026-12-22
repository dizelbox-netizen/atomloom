"""Verify, without reselection, the independently authored negative holdout."""
import hashlib
import itertools
import json
from pathlib import Path
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
PINS = {
    "candidate.json": "ddab3dd844cabfd536da84b84d24b48cf4d72e6fb06683d0f3d14a07b1bdf518",
    "goal.json": "19445d8293e6d7bf4d9e8cd4b98e6334ea241e7831277dcbfc9957e86d8f54ec",
    "train.json": "59a0dee4adb0d3ed4700e3f8fb57168f7942d2646c9d9bbac3c3ac4c8864defd",
    "validation.json": "31be44f789d572913870511fafccaca62e8cdf6d5c7cdfc0dd898cd3bd41e23c",
    "holdout.json": "cf8115bbcd5ddda00cd05d4c01bc9935b9bd420985e8b1c521bc47927f63890e",
}
PLAN = "46368261ee80de1e6cd3806c999bae13485490e0e766cfce3505b3dce5b77975"
RECEIPT = "35943d5a7a1fc35ba76d7f41500f732381a6efefa0c9bb356da1a6574e80e1fb"
COLS = ("source_valid", "schema_exact", "rows_valid", "empty_permitted")


def evaluate(binary, *args):
    proc = subprocess.run([binary, *map(str, args)], check=True, capture_output=True, timeout=15)
    return json.loads(proc.stdout)


def main():
    assert len(sys.argv) == 2, "pass a trusted stock CLI path"
    binary = str(Path(sys.argv[1]).resolve(strict=True))
    documents = {}
    for name, pin in PINS.items():
        raw = (HERE / name).read_bytes()
        assert hashlib.sha256(raw).hexdigest() == pin, name
        documents[name] = json.loads(raw)

    used = list(itertools.chain(documents["train.json"], documents["validation.json"]))
    withheld = documents["holdout.json"]
    assert len(used) == 9 and len(withheld) == 7
    assert len({row["case_id"] for row in used+withheld}) == 16
    assert len({row["family"] for row in used+withheld}) == 16
    assert len({tuple(row["input"][name] for name in COLS) for row in used+withheld}) == 16
    assert all(row["expected"] == {"result": False} for row in withheld)
    assert any(row["expected"] == {"result": True} for row in used)

    draft = HERE / "candidate.json"
    with tempfile.TemporaryDirectory(prefix="atomloom-csv-holdout-") as tmp:
        receipt = Path(tmp) / "receipt.json"
        report = evaluate(binary, "verify-expression", draft, PINS[draft.name],
                          HERE / "holdout.json", "--receipt-out", receipt)
        assert report == {"schema": 1, "cases": 7, "correct": 7, "wrong": 0, "missing": 0,
                          "violations": 0, "passed": True, "plan_sha256": PLAN,
                          "sha256": PINS[draft.name], "receipt_sha256": RECEIPT}
        assert hashlib.sha256(receipt.read_bytes()).hexdigest() == RECEIPT
        exact = evaluate(binary, "verify-expression-receipt", draft, PINS[draft.name], receipt, RECEIPT)
        assert exact == {"schema": 1, "artifact_sha256": PINS[draft.name], "cases": 7, "correct": 7,
                         "holdout_sha256": PINS["holdout.json"], "plan_sha256": PLAN, "receipt_sha256": RECEIPT}
    print("CSV readiness holdout: frozen candidate, 7/7 withheld negative cases; no reselection.")


if __name__ == "__main__":
    main()
