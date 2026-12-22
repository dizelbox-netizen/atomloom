#!/usr/bin/env python3
"""Deterministic offline paired shortlist witness using synthetic integer data."""
import hashlib
from math import comb
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)


def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def run(*argv):
    return subprocess.run([cli, *argv], capture_output=True, timeout=8)


def oracle(wins, losses, family):
    n = wins + losses
    top = sum(comb(n, j) for j in range(wins, n+1))
    bottom = 2**n
    adjusted = min(top * family, bottom)
    return top, bottom, adjusted, bottom, 20 * adjusted <= bottom


with tempfile.TemporaryDirectory(prefix="shortlist-check-") as scratch:
    tmp = Path(scratch)
    (tmp / "contract.json").write_text(json.dumps({
        "description": "Synthetic paired arithmetic labels", "inputs": {"n": "int64"},
        "outputs": {"value": "int64"}, "allow": ["integer.add@1.0.0"],
    }))
    cases = [{"case_id": str(i), "input": {"n": n}, "expected": {"value": n}}
             for i, n in enumerate([-9223372036854775808,-9007199254740993,-4,0,7,9223372036854775805])]
    (tmp / "cases.json").write_text(json.dumps(cases))
    argv = ["confirm-draft-shortlist", "--profile", "v1"]
    for tag in ("contract", "cases"):
        path = tmp / (tag + ".json")
        argv += ["--" + tag, path, sha(path)]
    docs = []
    for name, correction in (("incumbent", 1), ("identity", 0), ("wrong", 2)):
        path = tmp / (name + ".loom")
        path.write_text("loom 1; formula " + name + "; input n:int64; let value="
                        "integer.add@1.0.0(left=$inputs.n,right=" + str(correction) + ");"
                        " output value=$steps.value;")
        p = run("contract-text", path)
        assert p.returncode == 0, p.stderr
        docs.append((path,sha(path),json.loads(p.stdout)["plan_hash"]))
        argv += ["--incumbent" if name == "incumbent" else "--candidate", *docs[-1]]
    p = run(*argv)
    assert p.returncode == 0 and not p.stderr, p.stderr
    wanted = {
        "schema":1,"status":"paired_confirmation","units":len(cases),"family_size":2,
        "contract_sha256":sha(tmp/"contract.json"),"cases_sha256":sha(tmp/"cases.json"),
        "incumbent_source_sha256":docs[0][1],"incumbent_plan_sha256":docs[0][2],"candidates":[],
    }
    for i,(w,l,t,e) in enumerate(((6,0,0,"passes_fixed_alpha"),(0,0,6,"no_discordance"))):
        source,plan=docs[i+1][1:]
        wanted["candidates"].append(dict(candidate_index=i,source_sha256=source,plan_sha256=plan,
            wins=w,losses=l,ties=t,evidence=e,**dict(zip((
              "tail_numerator","tail_denominator","adjusted_numerator","adjusted_denominator","passes_alpha"),
              oracle(w,l,2)))))
    assert json.loads(p.stdout)==wanted
    bad = run(*argv[:-1], "0"*64)
    assert bad.returncode!=0 and not bad.stdout and json.loads(bad.stderr)["code"]=="conflict"
    docs[-1][0].write_bytes(docs[-1][0].read_bytes()+b"\n")
    bad = run(*argv)
    assert bad.returncode!=0 and not bad.stdout and json.loads(bad.stderr)["code"]=="conflict"
    # 5 unanimous wins alone passes (1/32), but family size two is 2/32:
    # the no-discordance candidate is not removed from the correction.
    case_file=tmp/"cases.json"
    case_file.write_text(json.dumps(cases[:-1]))
    argv[8]=sha(case_file)
    argv[-2]=sha(docs[-1][0])
    p=run(*argv)
    assert p.returncode==0, p.stderr
    row=json.loads(p.stdout)["candidates"][0]
    assert (row["wins"],row["adjusted_numerator"],row["adjusted_denominator"],row["passes_alpha"],row["evidence"])==(5,2,32,False,"not_established")
print("Paired shortlist: exact blinded-case scoring, fixed full-family correction, no partial report on stale pins.")
