"""Exhaustive tiny synthetic oracles, plus both native DSL forms."""
from itertools import combinations, product
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

if not __debug__ or len(sys.argv) != 2:
    raise SystemExit("usage (no optimization): python3 check.py /trusted/atomloom")
native=Path(sys.argv[1]).resolve(strict=True)
here=Path(__file__).resolve().parent
x=json.loads((here/"input.json").read_bytes())
y=json.loads((here/"expected.json").read_bytes())
g=x["grid"]
rects=[((d-a)*(c-b),(a,b,d,c)) for a in range(len(g)) for d in range(a+1,len(g)+1)
       for b in range(len(g[0])) for c in range(b+1,len(g[0])+1)
       if all(g[i][j] for i in range(a,d) for j in range(b,c))]
area,rect=min(rects,key=lambda v:(-v[0],v[1]))
assert y["rectangle"]==dict(area=area,rectangle=dict(zip(("top","left","bottom","right"),rect)))
edges=[(r["from"],r["to"]) for r in x["edges"]]
cover_savings=max(len(sub) for i in range(len(edges)+1) for sub in combinations(edges,i)
                  if len({a for a,b in sub})==len(sub)==len({b for a,b in sub}))
assert y["paths"]["path_count"]==x["nodes"]-cover_savings
maximum=0
for candidate in product(range(-1,len(x["slots"])),repeat=len(x["requests"])):
    if all(candidate.count(j)<=s["capacity"] for j,s in enumerate(x["slots"])) and all(
            j<0 or w["earliest"]<=x["slots"][j]["tick"]<=w["latest"] for j,w in zip(candidate,x["requests"])):
        maximum=max(maximum,sum(j>=0 for j in candidate))
assert maximum==len(y["matching"]["matched"])
with TemporaryDirectory() as path:
    root=Path(path); source=here/"flow.loom"; portable,data=root/"compiled.json",root/"input.json"
    def call(*args,denied=False):
        p=subprocess.run([native,*args],cwd=root,stdin=subprocess.DEVNULL,capture_output=True,timeout=15)
        if denied:
            assert p.returncode==1 and not p.stdout
        else:
            assert p.returncode==0 and not p.stderr
        return p.stdout
    portable.write_bytes(call("compile-text",source))
    def both(values,denied=False):
        data.write_text(json.dumps(values),encoding="utf-8")
        a=call("run-text",source,"--input",data,denied=denied)
        b=call("run",portable,"--input",data,denied=denied)
        assert a==b
        return None if denied else json.loads(a)
    assert both(x)==y
    cycle={"from":2,"to":0,"bound":0}
    assert both(dict(x,constraints=x["constraints"]+[cycle]))==dict(y,constraints=dict(feasible=False,potentials_decimal=None))
    assert both(dict(x,grid=[[False]],items=[],requests=[]))==dict(y,rectangle=dict(area=0,rectangle=None),
       bins=[],matching=dict(matched=[],unmatched_ordinals=[]))
    invalid=dict(grid=[[True],[False,True]],edges=x["edges"]+[{"from":3,"to":0}],
        items=x["items"]+[dict(a=6,b=0)],slots=x["slots"]+[dict(tick=2,capacity=3)],
        constraints=x["constraints"]+[{"from":6,"to":0,"bound":1}],scenarios=x["scenarios"]+[[1,1]])
    for key,value in invalid.items():
        both(dict(x,**{key:value}),denied=True)
    print("PASS exact feasibility: 3 exact positives and 6 atomic refusals in each form")
