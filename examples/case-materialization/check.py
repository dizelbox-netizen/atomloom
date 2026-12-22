"""Stock offline CLI receipt, with an independent handwritten synthetic suite."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

cli = Path(sys.argv[1]).resolve(strict=True)
here = Path(__file__).resolve().parent
formula, data, expected = (here / n for n in ("materialize.loom", "equipment.json", "expected-cases.json"))


def pin(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def run(*argv, code=None):
    r = subprocess.run([cli, *argv], capture_output=True, timeout=15)
    if argv[0] == "verify-case-materialization":
        for witness in (b"synthetic-early", b"secret-mutated-path", b"needs_service", b"pump-a"):
            assert witness not in r.stdout + r.stderr
    if code:
        assert r.returncode == 1 and not r.stdout
        assert json.loads(r.stderr)["code"] == code, r.stderr
        return None
    assert r.returncode == 0 and not r.stderr, r.stderr
    return r.stdout


plan = json.loads(run("contract-text", formula))["plan_hash"]

with TemporaryDirectory(prefix="atomloom-materialization-") as tmp:
    root = Path(tmp)
    portable = root / "materialize.json"
    portable.write_bytes(run("compile-text", formula))
    assert json.loads(run("contract", portable))["plan_hash"] == plan

    def verify(source=formula, inputs=data, cases=expected, p=None, ip=None, cp=None, code=None):
        return run("verify-case-materialization", "--profile", "v1",
                   "--materializer", source, p or plan, "--inputs", inputs, ip or pin(inputs),
                   "--cases", cases, cp or pin(cases), code=code)

    receipt = b'{"schema":1,"status":"reproduced","case_count":3}\n'
    assert verify() == verify(portable) == receipt
    for stale in ({"p":"0"*64}, {"ip":"0"*64}, {"cp":"0"*64}):
        verify(**stale, code="conflict")
    input_drift = root / "secret-mutated-path-input"
    fixture = json.loads(data.read_bytes())
    fixture["releases"][-1]["available"] = 16
    input_drift.write_text(json.dumps(fixture))
    verify(inputs=input_drift, code="conflict")
    bad = root / "secret-mutated-path-oracle"
    cases = json.loads(expected.read_bytes())
    bad.write_bytes(expected.read_bytes() + b"\n")
    verify(cases=bad, cp=pin(expected), code="conflict")
    assert verify(cases=bad) == receipt
    bad.write_text(json.dumps(list(reversed(cases))))
    verify(cases=bad, code="conflict")
    cases[0]["expected"]["needs_service"] = True
    bad.write_text(json.dumps(cases))
    verify(cases=bad, code="conflict")
    bad.write_text('[{"case_id":"broken","input":{},"expected":[]}]')
    verify(cases=bad, code="invalid_input")
    miss = root / "secret-mutated-path-absent"
    run("verify-case-materialization", "--profile", "v2", "--materializer", miss, plan,
        "--inputs", data, pin(data), "--cases", expected, pin(expected), code="invalid_input")
print("Case suite materialization: exact 8/20/80 independent synthetic oracle; portable parity, stale and drift refusals.")
