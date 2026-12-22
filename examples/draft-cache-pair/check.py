"""Verify exact reviewed cache draft construction without running the plans."""
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

CLI = Path(sys.argv[1]).resolve(strict=True)
SOURCE = Path(__file__).resolve().parent/"flow.loom.json"
PLAN = "ef19a5d2a1455a5bbe10d240803b3a073af5c151c5817da496c5ba02966e6d87"


def pin(p):
    return sha256(p.read_bytes()).hexdigest()


def invoke(*args, refused=None):
    result = subprocess.run([CLI, *args], capture_output=True, timeout=15)
    if refused:
        assert result.returncode == 1 and not result.stdout and json.loads(result.stderr)["code"] == refused
        assert b"private-cache-witness" not in result.stderr
        return None
    assert result.returncode == 0 and not result.stderr, result.stderr
    return json.loads(result.stdout)


def draft(*, src=SOURCE, source_pin=None, plan=PLAN, first="accepted", second="audit", refused=None):
    return invoke("draft-cache-pair", "--profile", "v1", "--source", src, source_pin or pin(src),
                  "--plan", plan, "--first", first, "--second", second, refused=refused)


with TemporaryDirectory(prefix="atomloom-exact-cache-draft-") as folder:
    out = Path(folder)
    original = invoke("contract", SOURCE)
    assert original["plan_hash"] == PLAN
    result = draft()
    assert len(result) == 10 and set(result) == {
        "schema", "status", "source_sha256", "source_plan_sha256", "draft_plan_sha256",
        "draft_sha256", "operation", "first", "second", "formula",
    }
    assert result["schema"] == 1 and result["status"] == "review_only"
    assert result["source_sha256"] == pin(SOURCE) and result["source_plan_sha256"] == PLAN
    assert (result["first"],result["second"],result["operation"]) == ("accepted","audit","csv.decode_typed@1.0.0")
    raw = result["formula"].encode("utf-8")
    assert not raw.endswith(b"\n") and sha256(raw).hexdigest() == result["draft_sha256"]
    expected = json.loads(SOURCE.read_bytes())
    for row in expected["steps"]:
        if row["id"] in {"accepted","audit"}:
            row["control"] = {"op": "cache"}
    assert json.loads(raw) == expected
    candidate = out/"draft.json"
    candidate.write_bytes(raw)
    draft_contract = invoke("contract", candidate)
    assert draft_contract["plan_hash"] == result["draft_plan_sha256"] != PLAN
    assert {k:v for k,v in draft_contract.items() if k!="plan_hash"} == {k:v for k,v in original.items() if k!="plan_hash"}
    assert draft() == result
    draft(second="independent", refused="invalid_input")
    draft(first="audit", second="accepted", refused="invalid_input")
    draft(first="private-cache-witness", refused="invalid_input")
    draft(first="accepted", second="accepted", refused="invalid_input")
    draft(source_pin="0"*64, refused="conflict")
    draft(plan="0"*64, refused="conflict")
    draft(src=candidate, plan=draft_contract["plan_hash"], refused="policy_denied")
    altered = out/"private-cache-witness.json"
    altered.write_bytes(SOURCE.read_bytes() + b"\n")
    draft(src=altered, source_pin=pin(SOURCE), refused="conflict")
    altered_bytes = altered.read_bytes()
    assert invoke("contract", altered)["plan_hash"] == PLAN
    redraft = draft(src=altered)
    assert redraft["formula"] == result["formula"] and redraft["source_sha256"] != result["source_sha256"]
    assert altered.read_bytes() == altered_bytes
    assert {p.name for p in out.iterdir()} == {"draft.json","private-cache-witness.json"}

print("Exact-repeat cache draft: two pinned wrappers only, unchanged ports, no automatic evaluation, wrong bindings refused.")
