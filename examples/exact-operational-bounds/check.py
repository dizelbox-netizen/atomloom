"""Exact independent synthetic checks for both native DSL forms."""
from fractions import Fraction
from itertools import combinations, product
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

if not __debug__ or len(sys.argv) != 2:
    raise SystemExit("usage (without optimization): python3 check.py /trusted/atomloom")
native = Path(sys.argv[1]).resolve(strict=True)
here = Path(__file__).resolve().parent
x = json.loads((here / "input.json").read_bytes())
y = json.loads((here / "expected.json").read_bytes())
scores = [sum(c*v for c,v in zip([r["coefficient"] for r in x["terms"]], corner))
          for corner in product(*[(r["lower"],r["upper"]) for r in x["terms"]])]
assert (str(min(scores)),str(max(scores))) == (y["objective"]["minimum_decimal"],y["objective"]["maximum_decimal"])
candidate_counts = [sum(r["target"] for r in pick)
                    for pick in combinations([r for r in x["top_rows"] if r["score"]==5],2)]
candidate_counts = [1+n for n in candidate_counts]
assert (min(candidate_counts),max(candidate_counts)) == (y["exposure"]["minimum_target"],y["exposure"]["maximum_target"])
assert Fraction(sum(candidate_counts),len(candidate_counts)) == Fraction(5,3)
with TemporaryDirectory() as path:
    root=Path(path)
    source=here/"flow.loom"
    portable,data=root/"compiled.json",root/"input.json"
    def call(*args,denied=False):
        r=subprocess.run([native,*args],cwd=root,stdin=subprocess.DEVNULL,capture_output=True,timeout=15)
        if denied:
            assert r.returncode==1 and not r.stdout
        else:
            assert r.returncode==0 and not r.stderr
        return r.stdout
    portable.write_bytes(call("compile-text",source))
    def both(values,denied=False):
        data.write_text(json.dumps(values),encoding="utf-8")
        a=call("run-text",source,"--input",data,denied=denied)
        b=call("run",portable,"--input",data,denied=denied)
        assert a==b
        return None if denied else json.loads(a)
    assert both(x)==y
    alternative=dict(x,windows=[],batches=[],terms=[])
    assert both(alternative)==dict(y,queue=[],padding=[],objective=dict(minimum_decimal="0",maximum_decimal="0",minimizing_corner=[],maximizing_corner=[]))
    for key,value in dict(windows=x["windows"]+[dict(x["windows"][0],completed_before_window=9)],alignment=0,
                          marginal_basis_points=[-1],terms=x["terms"]+[dict(coefficient=1,lower=1,upper=0)],
                          top_rows=x["top_rows"]+[dict(score=0,target=1)],period_rows=x["period_rows"]+[dict(sequence="AA",period_1=0,period_2=0)]).items():
        both(dict(x,**{key:value}),denied=True)
    print("PASS exact operational bounds: 2 independent positives and 6 whole refusals in both forms")
