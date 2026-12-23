"""Exact authored plus compiled portable parity with an independent toy oracle."""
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
    for sample in (x,dict(x,durations=[],grid=[],work=[],weights=[],sizes=[],values=[]),
                   dict(x,origin=hi,sizes=[2**62]*2,baseline=[hi,lo],shifted=[hi,lo],
                        values=[lo,lo,hi,hi],limit=lo,work=[dict(owner=0,units=hi)])):
        assert both(sample)==reference(sample)
    wide=dict(x,durations=[[hi],[hi]])
    p=[dict(job=i,stage=0,start_decimal=str(i*hi),complete_decimal=str((i+1)*hi),
            departure_decimal=str((i+1)*hi)) for i in range(2)]
    assert both(wide)==dict(reference(x),pipeline=p)
    for k,v in dict(durations=[[1],[1,2]],grid=[[1]],work=[dict(owner=3,units=1)],
                    sizes=[3],shifted=[1],values=[False]).items():
        both(dict(x,**{k:v}),denied=True)
    print("PASS exact operational traces: 4 exact positives and 6 atomic refusals per form")
