"""Offline exact protocol-model proof in both DSL forms."""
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
    for s in (x,dict(x,hops=0,events=[],parents=[],unary=[],jobs=[],variable_count=0,clauses=[]),
        dict(x,source=0,target=0,hops=2,arcs=[dict({"from":0},to=0,cost=lo)]*2,
             parents=[-1,0],unary=[[hi],[hi]],label_transitions=[[hi]],
             jobs=[dict(arrival=lo,duration=hi,quantum=hi),dict(arrival=hi-1,duration=1,quantum=1)],
             variable_count=1,clauses=[[1],[-1]]),
        dict(x,dfa_transitions=[[],[]],accepting=[False,True],start=1,
             parents=[-1],unary=[[None,None]],clauses=[[]])):
        assert both(s)==reference(s)
    for k,v in dict(hops=-1,events=[dict(transaction=0,participant=0,kind="commit")],
                    accepting=[True],parents=[0],jobs=[dict(arrival=0,duration=0,quantum=1)],
                    clauses=[[1,1]]).items():
        both(dict(x,**{k:v}),denied=True)
    print("PASS exact operational protocols: 4 exact positives and 6 atomic refusals per form")
