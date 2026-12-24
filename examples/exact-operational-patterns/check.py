"""Offline exact native authored/portable checks against independent enumeration."""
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
    for s in (x,dict(x,costs=[dict(zero=1,one=1)],tokens=[],nodes=[],arcs=[],rows=[],bins=[],grid=[[None]]),
        dict(x,costs=[],tokens=[hi,lo,hi,lo],grid=[[hi,hi]],nodes=[dict(label=lo,weight=hi),dict(label=hi,weight=hi)],
        arcs=[dict({"from":0},to=1)],bins=[dict(reference=hi,observed=0),dict(reference=0,observed=hi)]),
        dict(x,grid=[[-1,None],[None,2]],costs=[dict(zero=hi,one=hi)]*3,min_run=3,max_run=3)):
        assert both(s)==reference(s)
    for k,v in dict(tokens=[True],costs=[dict(zero=-1,one=1)],arcs=x["arcs"]+[dict({"from":4},to=0)],
                    capacity_a=0,bins=[dict(reference=-1,observed=1)],grid=[[1],[2,None]]).items():
        both(dict(x,**{k:v}),denied=True)
    print("PASS exact operational patterns: 4 exact positives and 6 atomic refusals per form")
