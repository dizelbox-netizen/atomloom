"""Exact authored/portable proof checked with independent tiny search."""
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
    for s in (x,dict(x,capacity_arcs=[],cost_arcs=[],costs=[[None,None],[None,None]]),
        dict(x,dimensions=[1,9],node_count=1,target=0,capacity_arcs=[],cost_arcs=[],windows=[],
             candidate_count=0,ballots=[],costs=[]),
        dict(x,dimensions=[hi]*3,node_count=3,target=2,
             capacity_arcs=[dict({"from":0},to=2,capacity=hi)],
             cost_arcs=[dict({"from":0},to=1,cost=lo),dict({"from":1},to=2,cost=lo)],
             windows=[dict(earliest=lo,latest=hi),dict(earliest=hi,latest=hi)],
             costs=[[None,hi,None],[None,None,hi],[None,None,None]])):
        assert both(s)==reference(s)
    for k,v in dict(dimensions=[1,0],capacity_arcs=[dict({"from":0},to=0,capacity=1)],
        cost_arcs=[dict({"from":0},to=1,cost=1)]*2,windows=[dict(earliest=1,latest=0)],
        ballots=[[0,0,1]],costs=[[0]]).items():
        both(dict(x,**{k:v}),denied=True)
    print("PASS exact decision plans: 4 exact positives and 6 atomic refusals per form")
