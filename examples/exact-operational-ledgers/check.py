"""Exact independent authored/portable synthetic evidence."""
from itertools import permutations
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

if not __debug__ or len(sys.argv) != 2:
    raise SystemExit("usage (without optimization): python3 check.py /trusted/atomloom")
native=Path(sys.argv[1]).resolve(strict=True)
here=Path(__file__).resolve().parent
x=json.loads((here/"input.json").read_bytes())
y=json.loads((here/"expected.json").read_bytes())

def cost(order, mode):
    t=score=0
    for job in order:
        t+=job["duration"]
        score+=int(t>job["due"]) if mode=="due" else t*job["weight"]
    return score

assert min(cost(p,"due") for p in permutations(x["due_jobs"]))==y["due"]["minimum_late_count"]
assert str(min(cost(p,"weighted") for p in permutations(x["weighted_jobs"])))==y["weighted"]["weighted_completion_sum_decimal"]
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
    assert both(dict(x,due_jobs=[],weighted_jobs=[],latencies=[]))==dict(y,
      due=dict(on_time_order=[],late_ordinals=[],minimum_late_count=0),
      weighted=dict(order=[],weighted_completion_sum_decimal="0"),
      triangles=dict(violations=0,first=None,largest=None))
    invalid=dict(due_jobs=x["due_jobs"]+[dict(duration=0,due=9)],weighted_jobs=x["weighted_jobs"]+[dict(duration=1,weight=-1)],
      edges=x["edges"]+[{"from":0,"to":1,"flow":1}],latencies=[[1]],rules=x["rules"]+[dict(mask=1,value=2)],assignment=[0,0,2])
    for key,value in invalid.items():
        both(dict(x,**{key:value}),denied=True)
    print("PASS exact operational ledgers: 2 independent positives and 6 atomic refusals in both forms")
