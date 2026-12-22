"""Verify frozen synthetic split slope evidence via a trusted local stock CLI."""
from fractions import Fraction
from hashlib import sha256
from itertools import combinations
import json
from pathlib import Path
from statistics import median
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
PINS = {
    "ordinary.loom": "d06943d183aced44153c519364751d2e1381a60670ffcd9d848574a4ed5af5fd",
    "robust.loom": "99b47aa578882c19cca5f9657fe8c88a1c69431c9ff5f20b8ff6df7c2ceed66b",
    "contract.json": "ad2a69d5c7aa1ac0bb9ccc756c8afd6df9c83a514eb28a76e6201b91f02dee9a",
    "regression.json": "d07f3954b5a122acc698d92b5ae4e393307d8502df1fd8fb5e62aa2d69eea106",
    "fresh.json": "54067755c6f2761d69ed490a8c2f4999112cceb4f40018fde7904413b2798f8e",
}
PLANS = {
    "ordinary": "f2ee29bd6a82600f963b851512b22cc888b5b8b59cd8b9c33f9278c79273cf4a",
    "robust": "a19403c7b89d54f3ffe1b667199aabc1225cfe73251974d3b522cd6878db1d3d",
}
TRUTHS = {
    "clean-positive": Fraction(3,2), "clean-negative": Fraction(-2,3),
    "one-offset": Fraction(2), "balanced-covariance": Fraction(2),
}
ACCURACY = {
    "clean-positive": (True,True), "clean-negative": (True,True),
    "one-offset": (False,True), "balanced-covariance": (True,False),
}


def truth_dto(f):
    return {"slope":{"numerator":str(f.numerator),"denominator":str(f.denominator)}}


def oracle(rows):
    xs, ys = ([r[k] for r in rows] for k in ("tick","reading"))
    mean_x, mean_y = (Fraction(sum(v),len(v)) for v in (xs,ys))
    ols = sum((x-mean_x)*(y-mean_y) for x,y in zip(xs,ys)) / sum((x-mean_x)**2 for x in xs)
    robust = median(Fraction(b["reading"]-a["reading"],b["tick"]-a["tick"])
                    for a,b in combinations(rows,2))
    return ols, robust


def check(binary, scratch):
    def cli(*args, denied=False):
        result = subprocess.run([binary,*args],cwd=scratch,stdin=subprocess.DEVNULL,
                                capture_output=True,timeout=15)
        if denied:
            assert result.returncode == 1 and not result.stdout
            assert json.loads(result.stderr)["code"] == "conflict"
        else:
            assert result.returncode == 0 and not result.stderr, result.stderr
        return result.stdout

    for file, pin in PINS.items():
        assert sha256((HERE/file).read_bytes()).hexdigest() == pin
    for side, pin in PLANS.items():
        flow = HERE/(side+".loom")
        assert json.loads(cli("contract-text",flow))["plan_hash"] == pin
        (scratch/(side+".json")).write_bytes(cli("compile-text",flow))

    known, fresh = (json.loads((HERE/(suite+".json")).read_bytes()) for suite in ("regression","fresh"))
    assert set(c["case_id"] for c in known+fresh) == TRUTHS.keys()
    test_input = scratch/"input.json"
    for case in known+fresh:
        tag = case["case_id"]
        truth = TRUTHS[tag]
        assert case["expected"] == truth_dto(truth)
        values = oracle(case["input"]["measurements"])
        assert tuple(value == truth for value in values) == ACCURACY[tag]
        test_input.write_text(json.dumps(case["input"]),encoding="utf-8")
        for side, value in zip(PLANS,values):
            text = cli("run-text",HERE/(side+".loom"),"--input",test_input)
            assert cli("run",scratch/(side+".json"),"--input",test_input) == text
            assert json.loads(text) == truth_dto(value)

    argv = ("compare-drafts-split",HERE/"contract.json",HERE/"ordinary.loom",
            HERE/"robust.loom",HERE/"regression.json")

    def side(name, correct, wrong):
        return dict(status="draft",plan_hash=PLANS[name],static_steps=2,correct=correct,wrong=wrong,failed=0)

    def report(correct, wrong, disagreements, deltas):
        return dict(status="draft_comparison",cases=2,incumbent=side("ordinary",correct,wrong),
                    candidate=side("robust",correct,wrong),output_disagreements=disagreements,
                    execution_disagreements=0,regressions=deltas,improvements=deltas)

    raw = cli(*argv,HERE/"fresh.json","--expect-incumbent",PLANS["ordinary"])
    assert json.loads(raw) == dict(status="draft_split_comparison",
                                   regression=report(2,0,0,0),fresh=report(1,1,2,1))
    cli(*argv,HERE/"fresh.json","--expect-incumbent","0"*64,denied=True)
    overlap = scratch/"new-label.json"
    row = dict(known[0],case_id="fresh-looking",family="fresh-looking")
    overlap.write_text(json.dumps([row],sort_keys=True,separators=(",",":")),encoding="utf-8")
    cli(*argv,overlap,"--expect-incumbent",PLANS["ordinary"],denied=True)


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: check.py TRUSTED_ATOMLOOM")
    with TemporaryDirectory(prefix="atomloom-slope-split-") as tmp:
        check(Path(sys.argv[1]).resolve(strict=True),Path(tmp))
    print("Two clean cases exact on both; fresh split: one improvement and one regression, no selection.")
