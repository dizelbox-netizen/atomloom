"""Native two-form oracle verification for saved synthetic inputs."""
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
    for s in (x,dict(x,dictionary=[],evidence=[],points=[],edges=[],signal_a=[],first=[],length=0),
        dict(x,tokens=[hi,hi],dictionary=[dict(tokens=[hi],cost=hi)],
             points=[dict(x=lo,y=lo,weight=hi),dict(x=hi,y=hi,weight=hi)],
             signal_a=[dict(start=lo,end=hi,value=hi)],signal_b=[dict(start=lo,end=hi,value=lo)],
             first=[lo,hi,lo],second=[lo,lo,hi],length=2),
        dict(x,tokens=[],first=[0],second=[1],length=1)):
        assert both(s)==reference(s)
    for k,v in dict(dictionary=[dict(tokens=[],cost=1)], evidence=[dict(left=0,right=0,together_cost=1,apart_cost=0)],
                    points=[dict(x=0,y=True,weight=1)],left_count=0,
                    signal_a=[dict(start=0,end=2,value=1),dict(start=1,end=3,value=2)],length=9).items():
        both(dict(x,**{k:v}),denied=True)
    print("PASS exact operational models: 4 exact positives and 6 atomic refusals per form")
