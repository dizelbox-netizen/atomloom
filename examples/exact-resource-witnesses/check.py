"""Verify saved reference and exact authored/portable native parity."""
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

if not __debug__ or len(sys.argv) != 2:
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
    for sample in (x,dict(x,sets=[],initial=0,matrix=[[None]],events=[]),
        dict(x,requirements=[],sets=[],left=[],right=[],target=0,initial=0,stations=[],
             events=[],matrix=[],nodes=[],count=0),
        dict(x,target=hi,initial=hi-1,stations=[dict(tick=0,fuel=hi)],matrix=[[lo]],
             nodes=[dict(parent=-1,weight=hi),dict(parent=0,weight=hi)],count=2,
             events=[dict(kind="enter",tick=lo),dict(kind="exit",tick=hi)])):
        assert both(sample)==reference(sample)
    for k,v in dict(sets=[dict(cost=0,targets=[0,0])],left=[[0,0]],
        stations=[dict(tick=18,fuel=1)],events=[dict(kind="exit",tick=0)],
        matrix=[[True]],nodes=[dict(parent=0,weight=1)]).items():
        both(dict(x,**{k:v}),denied=True)
    print("PASS resource witnesses: 4 exact positives and 6 atomic refusals per form")
