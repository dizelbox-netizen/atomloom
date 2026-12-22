#!/usr/bin/env python3
"""Check the frozen experiment boundary with public synthetic integer formulas."""
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

cli = Path(sys.argv[1]).resolve(strict=True)


def command(*args, error=None):
    p = subprocess.run([cli, *args], stdin=subprocess.DEVNULL, capture_output=True, timeout=10)
    if error:
        assert p.returncode == 1 and not p.stdout and json.loads(p.stderr)["code"] == error, p
        return None
    assert p.returncode == 0 and not p.stderr, p
    return p.stdout


def pin(path):
    return sha256(path.read_bytes()).hexdigest()


with TemporaryDirectory(prefix="frozen-shortlist-") as _work:
    folder = Path(_work)
    contract, cases, frozen = (folder / f for f in ("contract.json", "cases.json", "family.json"))
    contract.write_text(json.dumps({
        "description":"synthetic fixture","inputs":{"n":"int64"},"outputs":{"score":"int64"},
        "allow":["integer.add@1.0.0"],
    }))
    documents = []
    for name, offset in (("incumbent",1),("candidate_a",0),("candidate_b",2),("extra",3)):
        path = folder / (name+".loom")
        path.write_text(f"loom 1; formula {name}; input n:int64; let score=integer.add@1.0.0(left=$inputs.n,right={offset}); output score=$steps.score;")
        plan = json.loads(command("contract-text",path))["plan_hash"]
        documents.append((path,pin(path),plan))
    incumbent,a,b,c = documents
    opts = ["--profile","v1","--contract",contract,pin(contract)]
    roster = ["--incumbent",*incumbent,"--candidate",*a,"--candidate",*b]
    before = {x.name for x in folder.iterdir()}
    artifact = command("freeze-draft-shortlist",*opts,*roster)
    assert {x.name for x in folder.iterdir()} == before
    expected = {"schema":1,"profile":"paired-shortlist-v1","metric":"exact_paired_correctness",
        "family_adjustment":"bonferroni_all_candidates","alpha_numerator":1,"alpha_denominator":20,
        "contract_sha256":pin(contract),"incumbent":{"source_sha256":incumbent[1],"plan_sha256":incumbent[2]},
        "candidates":[{"source_sha256":d[1],"plan_sha256":d[2]} for d in (a,b)]}
    assert artifact == json.dumps(expected,separators=(",",":")).encode()+b"\n"
    frozen.write_bytes(artifact)
    def check(with_roster, *, error=None, expected_cases="0"*64):
        return command("confirm-frozen-draft-shortlist","--profile","v1","--frozen",frozen,pin(frozen),
            *opts[2:],"--cases",cases,expected_cases,*with_roster,error=error)
    # Nonexistent case path is reported only after valid roster/artifact.
    check(roster,error="source_unavailable")
    check(["--incumbent",*incumbent,"--candidate",*b,"--candidate",*a],error="conflict")
    check(roster[:-4],error="conflict")
    check(roster+["--candidate",*c],error="conflict")
    check(["--incumbent",*a,"--candidate",*incumbent,"--candidate",*b],error="conflict")
    a[0].write_bytes(a[0].read_bytes()+b"\n")
    assert json.loads(command("contract-text",a[0]))["plan_hash"] == a[2]
    changed=list(roster); changed[6]=pin(a[0])
    check(changed,error="conflict")
    a[0].write_bytes(a[0].read_bytes()[:-1])
    frozen.write_bytes(artifact+b"\n")
    check(roster,error="conflict")
    frozen.write_bytes(artifact)

    cases.write_text(json.dumps([{"case_id":str(i),"input":{"n":i},"expected":{"score":i}} for i in range(6)]))
    old=json.loads(command("confirm-draft-shortlist",*opts,"--cases",cases,pin(cases),*roster))
    got=json.loads(check(roster,expected_cases=pin(cases)))
    assert got.pop("frozen_sha256")==pin(frozen) and got==old
    assert [(c["wins"],c["adjusted_numerator"],c["adjusted_denominator"]) for c in got["candidates"]]==[(6,2,64),(0,1,1)]
print("Frozen Lab shortlist: exact artifact, unchanged evidence, and roster conflicts precede case access.")
