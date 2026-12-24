"""Exact native dual-DSL checker against independent small model."""
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
if not __debug__ or len(sys.argv)!=2:
    raise SystemExit("usage (no optimization): python3 check.py /trusted/atomloom")
sys.dont_write_bytecode=True
from oracle import reference
native=Path(sys.argv[1]).resolve(strict=True)
here=Path(__file__).resolve().parent
x=json.loads((here/"input.json").read_bytes())
assert reference(x)==json.loads((here/"expected.json").read_bytes())
with TemporaryDirectory() as path:
    root=Path(path); source=here/"flow.loom"; portable,data=root/"compiled.json",root/"input.json"
    def call(*args,denied=False):
        p=subprocess.run([native,*args],cwd=root,stdin=subprocess.DEVNULL,capture_output=True,timeout=15)
        if denied:
            assert p.returncode==1 and not p.stdout,(p.returncode,p.stderr)
        else:
            assert p.returncode==0 and not p.stderr,(p.returncode,p.stderr)
        return p.stdout
    portable.write_bytes(call("compile-text",source))
    def both(values,denied=False):
        data.write_text(json.dumps(values),encoding="utf-8")
        a=call("run-text",source,"--input",data,denied=denied)
        b=call("run",portable,"--input",data,denied=denied)
        assert a==b
        return None if denied else json.loads(a)
    lo,hi=-(2**63),2**63-1
    for s in (x,dict(x,budget=0,slot_count=0,versions=[],durations=[],schedule_arcs=[],policy_horizon=0,batch_arrivals=[],barrier_arrivals=[]),
              dict(x,path_arcs=[dict({"from":0},to=1,cost=lo,units=1),dict({"from":1},to=3,cost=lo,units=1)],
                   actions=[dict(state=0,reward=hi,weights=[hi,hi]),dict(state=1,reward=hi,weights=[0,1])],
                   batch_arrivals=[lo,lo+1,hi-1],timeout=hi,batch_horizon=hi,
                   barrier_arrivals=[dict(barrier=0,participant=0,tick=lo),dict(barrier=0,participant=1,tick=hi)]),
              dict(x,source=3,target=3,workers=1,batch_size=1,versions=[dict(parent=0,slots=[])])):
        assert both(s)==reference(s)
    for k,v in dict(path_arcs=x["path_arcs"]+[dict({"from":3},to=0,units=0,cost=0)],
                    versions=[dict(parent=1,slots=[])],schedule_arcs=[dict({"from":0},to=1),dict({"from":1},to=0)],
                    actions=[dict(state=0,reward=2,weights=[0,0])],
                    batch_arrivals=[1,0],barrier_arrivals=x["barrier_arrivals"]+[x["barrier_arrivals"][0]]).items():
        both(dict(x,**{k:v}),denied=True)
    print("PASS exact runtime models: 4 exact positives and 6 atomic refusals per form")
