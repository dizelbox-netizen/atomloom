"""Verify an opt-in native tuning receipt and exact calibration exclusions."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

ROOT = Path(__file__).resolve().parent
FILE = "542aed2e2be5e363e7a51ed3c861d8d57e28752ba8629cebdae6052cee59fbbf"
PLAN = "179a4f25fa7d7c246669bb045b6614574c7593ec7b80561e90dd2d899ee5979e"
binary = Path(sys.argv[1]).resolve(strict=True)
incumbent = ROOT / "incumbent.json"


def native(*args, rejected=None):
    run = subprocess.run([binary, *args], capture_output=True, timeout=20)
    if rejected:
        if not run.returncode or run.stdout or json.loads(run.stderr)["code"] != rejected:
            raise ValueError("unexpected rejection")
        return None
    if run.returncode or run.stderr:
        raise ValueError("unexpected native diagnostic")
    return json.loads(run.stdout)


envelope = native("tune-int-literal", ROOT / "request.json", incumbent,
                  "--expect-file", FILE, "--expect-incumbent", PLAN, "--receipt")
assert envelope["report"]["status"] == "review_only"
assert envelope["report"]["selected"]["value"] == 7
assert "document" not in envelope["report"]
assert "setup" not in envelope["receipt"]
with TemporaryDirectory(prefix="atomloom-tuning-receipt-") as directory:
    scratch = Path(directory)
    receipt, candidate, relabelled = (scratch / name for name in ("receipt.json", "candidate.json", "renamed.json"))
    receipt.write_bytes(envelope["receipt"].encode("utf-8"))
    candidate.write_bytes(envelope["candidate"].encode("utf-8"))
    pin = hashlib.sha256(receipt.read_bytes()).hexdigest()
    assert pin == envelope["receipt_sha256"]
    args = ("verify-int-literal-tuning", receipt, incumbent, candidate)
    result = native(*args, ROOT / "regression.json", ROOT / "fresh.json", "--expect-receipt", pin)
    assert result["status"] == "draft_split_comparison"
    assert result["regression"]["improvements"] == result["fresh"]["improvements"] == 1
    calibration = json.loads((ROOT / "request.json").read_text())["calibration"][0]
    relabelled.write_text(json.dumps([{**calibration, "case_id": "completely-renamed", "family": "new-family"}]))
    native(*args, ROOT / "regression.json", relabelled, "--expect-receipt", pin, rejected="conflict")
    missing = scratch / "unreadable-suite.json"
    native(*args, missing, missing, "--expect-receipt", "0" * 64, rejected="conflict")
    malformed = b'{"bad":true}'
    receipt.write_bytes(malformed)
    native(*args, missing, missing, "--expect-receipt", hashlib.sha256(malformed).hexdigest(),
           rejected="invalid_input")
print("Tuning receipt: native independent split passed, relabeled calibration and invalid pins blocked.")
