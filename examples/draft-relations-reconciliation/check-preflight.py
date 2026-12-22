"""Author-owned native CLI admission/read-order check, never opens blind data."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

here=Path(__file__).resolve().parent
cli=Path(sys.argv[1]).resolve(strict=True)
def h(p):
    return hashlib.sha256(p.read_bytes()).hexdigest()

with TemporaryDirectory() as root:
    root=Path(root)
    missing=root/"owned-nonexistent.blind.json"
    reviewed=here/"roster.json"
    invalid=root/"stale-roster.json"
    v=json.loads(reviewed.read_text())
    v["candidates"][-1]["expected_plan"]="0"*64
    invalid.write_text(json.dumps(v))
    contract=here/"contract.json"; policy=here/"policy.json"
    def call(roster,roster_pin,policy_pin,contract_path=contract):
        p=subprocess.run([cli,"audit-draft-relations",contract_path,policy,policy_pin,roster,roster_pin,
                          missing,"1"*64],capture_output=True,timeout=10)
        assert p.returncode and not p.stdout and b"owned-nonexistent" not in p.stderr
        return json.loads(p.stderr)["code"]
    missing_code=call(reviewed,h(reviewed),h(policy))
    assert missing_code!="conflict",missing_code
    assert call(invalid,h(invalid),h(policy))=="conflict"
    assert call(reviewed,"0"*64,h(policy))=="conflict"
    assert call(reviewed,h(reviewed),"0"*64)=="conflict"
    stale_contract=root/"stale-contract.json"
    stale_contract.write_bytes(contract.read_bytes()+b" ")
    assert call(reviewed,h(reviewed),h(policy),stale_contract)=="conflict"
print("Frozen reviewed roster, policy, contract and final candidate pin checked before missing blind source")
