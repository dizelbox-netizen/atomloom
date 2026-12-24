"""Offline synthetic exact dual-form native witness."""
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
    for s in (x,dict(x,grid=[[True,True,True]],jobs=[],arcs=[],observations=[],claims=[],nodes=[],costs=[],edges=[]),
        dict(x,jobs=[dict(duration=hi,weight=hi)]*2,arcs=[dict({"from":0},to=1)],
             available=[0,0],claims=[dict(allocated=[hi,hi],maximum=[hi,hi])]*2,
             costs=[[None,hi,hi,hi],[hi,None,hi,hi],[hi,hi,None,hi],[hi,hi,hi,None]],
             edges=[dict(left=0,right=1,weight=hi),dict(left=1,right=2,weight=hi)]),
        dict(x,observations=x["observations"]+[dict(transaction=0,key=1,kind="write")],
             available=[0,0],costs=[[None]*4 for _ in range(4)],
             edges=[dict(left=0,right=1,weight=1),dict(left=2,right=3,weight=1)])):
        assert both(s)==reference(s)
    for k,v in dict(start_b=[0,0],arcs=[dict({"from":0},to=1),dict({"from":1},to=0)],
        observations=[dict(transaction=0,key=0,kind="bad")],claims=[dict(allocated=[1,1],maximum=[0,1])],
        nodes=[dict(parent=-1,leaf=-1)],edges=[dict(left=0,right=0,weight=1)]).items():
        both(dict(x,**{k:v}),denied=True)
    print("PASS exact coordination models: 4 exact positives and 6 atomic refusals per form")
