"""Native acceptance for the repair-receipt transport, not a promotion test."""
import hashlib
import json
from pathlib import Path
import runpy
import sys
from tempfile import TemporaryDirectory

here = Path(__file__).resolve().parent
_source = runpy.run_path(str(here / "repair.py"))
ROOT, encode, native, repair = (_source[k] for k in ("ROOT", "encode", "native", "repair"))
export = runpy.run_path(str(here / "workspace.py"))["export"]


def pin(data):
    return hashlib.sha256(data).hexdigest()


binary = Path(sys.argv[1]).resolve(strict=True)
with TemporaryDirectory() as temp:
    d = Path(temp)
    receipt, sample, target = (d / n for n in ("receipt.json", "sample.json", "workspace.json"))
    reviewed = repair(binary, 27, ROOT / "fresh.json", receipt)
    original = receipt.read_bytes()
    candidate_plan = reviewed["candidate_plan"]
    sample.write_text('{"a":8,"b":9}')
    result = export(binary, receipt, sample, pin(original), candidate_plan, target)
    assert result["workspace_sha256"] == pin(target.read_bytes())
    assert json.loads(target.read_bytes())["inputs"] == sample.read_text()
    # Explicit execution is the checker's independent step, not exporter behavior.
    assert native(binary, "run-workspace", target, "--expect-plan", candidate_plan,
                  "--expect-workspace", result["workspace_sha256"]) == {"total": 72}

    rejected = d / "absent.json"
    tampered = d / "edited.json"
    doc = json.loads(original)
    doc["document"]["steps"][0]["use"] = "integer.add@1.0.0"
    doc["candidate_sha256"] = pin(encode(doc["document"]))
    altered = encode(doc) + b"\n"
    tampered.write_bytes(altered)
    for source, expected, data, reason in (
        (tampered, pin(original), d/"not-read.json", "receipt_changed"),
        (tampered, pin(altered), d/"not-read.json", "candidate_changed"),
        (receipt, pin(original), d/"wrong-type.json", "native_rejected"),
    ):
        if reason == "native_rejected":
            data.write_text('{"a":"8","b":9}')
        try:
            export(binary, source, data, expected, candidate_plan, rejected)
        except ValueError as exc:
            assert str(exc) == reason and not rejected.exists()
        else:
            raise AssertionError("unsafe export")
    previously = target.read_bytes()
    try:
        export(binary, receipt, sample, pin(original), candidate_plan, target)
    except FileExistsError:
        assert target.read_bytes() == previously
    else:
        raise AssertionError("existing file replaced")
print("Repair workspace: pin and typed sample checked, separately executed native golden total 72.")
