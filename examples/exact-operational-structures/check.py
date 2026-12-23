"""Independent toy oracle plus exact authored and portable native outputs."""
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
    for s in (x,dict(x,node_count=0,sizes=[],arcs=[],penalties=[],capacity=0,requests=[],grid=[],weights=[]),
                 dict(x,node_count=2,sizes=[hi,hi],arcs=[dict({"from":0},to=1)],capacity=0,
                      penalties=[hi],requests=[0,0],grid=[[hi,hi]],values=[hi,lo],weights=[hi,hi],threshold=hi),
                 dict(x,grid=[[-8,-2],[-2,-7]],numerator=1,denominator=1,weights=[0,0])):
        assert both(s)==reference(s)
    for k,v in dict(arcs=x["arcs"]+[dict({"from":4},to=0)],requests=[3],grid=[[0],[1,2]],
                    values=[1],sizes=[1],threshold=0).items():
        both(dict(x,**{k:v}),denied=True)
    print("PASS exact operational structures: 4 exact positives and 6 atomic refusals per form")
