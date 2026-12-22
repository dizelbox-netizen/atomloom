"""Compare alternative alert formulas using a separately pinned scoring formula."""
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)
fx = Path(__file__).resolve().parent


def digest(p):
    return sha256(p.read_bytes()).hexdigest()


def call(*args, reject=None):
    r = subprocess.run([cli, *args], capture_output=True, timeout=20)
    if reject:
        assert r.returncode == 1 and not r.stdout, r
        assert json.loads(r.stderr)["code"] == reject, r.stderr
        return None
    assert r.returncode == 0 and not r.stderr, r.stderr
    return json.loads(r.stdout)


with tempfile.TemporaryDirectory(prefix="atomloom-scored-lab-") as tmp:
    root = Path(tmp)
    frozen = root / "frozen.json"
    spec, validation, holdout, scorer = (fx/n for n in ("spec.json","validation.json","holdout.json","scorer.loom.json"))
    variants = [(n,fx/f"{n}.loom.json") for n in ("restrictive","conservative")]
    options = [a for n,p in variants for a in ("--candidate",n,p,digest(p))]
    args = ("scored-experiment-select", spec, validation, "--scorer")
    made = call(*args, scorer, *options,"--out",frozen)
    pin = made["artifact_sha256"]
    assert pin == digest(frozen)
    selection = made["selection"]
    assert selection["status"] == "selected" and selection["winner"] == "conservative" and selection["cases"] == 4
    assert [(r["id"],r["total_score"],r["scored"],r["failed"]) for r in selection["scores"]] == [
        ("conservative",38,4,0),("restrictive",31,4,0)]
    checked = call("scored-experiment-verify",frozen,pin,holdout)
    assert checked["status"]=="not_passed" and checked["winner"]=="conservative"
    assert checked["total_score"]==29 and checked["cases"]==checked["scored"]==4 and checked["failed"]==0
    assert checked["holdout_sha256"]==digest(holdout) and checked["artifact_sha256"]==pin
    assert checked["scorer_plan_sha256"]==json.loads(spec.read_bytes())["scorer"]["plan_sha256"]
    drift=root/"drift.json"
    drift.write_bytes(scorer.read_bytes()+b" ")
    call(*args,drift,*options,"--out",root/"never.json",reject="conflict")
    assert not (root/"never.json").exists()
    call("scored-experiment-verify",frozen,"0"*64,root/"not-opened.json",reject="conflict")
    assert digest(frozen)==pin

print("Scored Lab: equal exact accuracy, different cost scores 38/31, frozen winner 29 below locked holdout floor 32.")
