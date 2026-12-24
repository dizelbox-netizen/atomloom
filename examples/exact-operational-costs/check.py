"""Native authored and portable outputs against small exact independent model."""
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
    for s in (x,dict(x,node_count=0,edges=[],arcs=[],weights=[],ranges=[],events=[],deltas=[]),
        dict(x,weights=[hi]*3,max_length=2,edges=[dict(left=0,right=1,weight=hi),dict(left=0,right=2,weight=hi)],
             deltas=[lo,hi,hi,lo],capacity=hi,initial=0,
             events=[dict(key=hi,delta=hi),dict(key=hi,delta=hi),dict(key=hi,delta=lo)]),
        dict(x,max_length=1,arcs=[dict({"from":0},to=0),dict({"from":2},to=2)])):
        assert both(s)==reference(s)
    for k,v in dict(edges=[dict(left=0,right=1,weight=-1)],weights=[0],ranges=[dict(start=0,end=1),dict(start=0,end=2)],
                    events=[dict(key=1,delta=0)],arcs=[dict({"from":0},to=4)],capacity=-1).items():
        both(dict(x,**{k:v}),denied=True)
    print("PASS exact operational costs: 4 exact positives and 6 atomic refusals per form")
