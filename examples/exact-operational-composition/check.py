"""Offline dual DSL exact oracle with bounded process calls."""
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
    for s in (x,dict(x,edges=[],loads=[],nodes=[],arcs=[],first=[],node_count=0,pair_edges=[],events=[]),
        dict(x,weights=[hi,hi],edges=[dict(left=0,right=1)],terminals=[0,1],
             loads=[hi,hi,hi],nodes=[dict(start=lo,end=lo),dict(start=hi,end=hi)],
             arcs=[dict({"from":0},to=1)],first=[lo],second=[hi],
             pair_edges=[dict(left=0,right=4,weight=hi),dict(left=1,right=3,weight=hi)]),
        dict(x,events=[dict(kind="open",tag=1),dict(kind="close",tag=2),dict(kind="open",tag=3),
                       dict(kind="close",tag=3),dict(kind="open",tag=2),dict(kind="close",tag=2)])):
        assert both(s)==reference(s)
    for k,v in dict(terminals=[0,0],loads=[-1],arcs=[dict({"from":0},to=1),dict({"from":1},to=0)],
                    first=[True],pair_edges=[dict(left=1,right=1,weight=1)],events=[dict(kind="unknown",tag=0)]).items():
        both(dict(x,**{k:v}),denied=True)
    print("PASS exact operational composition: 4 exact positives and 6 atomic refusals per form")
