"""Offline toy model and exact authored/portable parity."""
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
    for s in (x,dict(x,first=[],weighted_edges=[],cut_edges=[],fill_edges=[],arcs=[],
                     grid=[[True,False,True]],start=[0,0],goal=[0,2]),
              dict(x,first=[lo,hi,hi],second=[lo,hi],
                   weighted_edges=[dict(left=0,right=1,weight=hi),dict(left=2,right=3,weight=hi)],
                   cut_edges=[dict(e,weight=hi) for e in x["cut_edges"]],start=x["goal"])):
        assert both(s)==reference(s)
    for k,v in dict(gap_extend=3,weighted_edges=[dict(left=2,right=2,weight=0)],
                    cut_edges=[dict(left=0,right=1,weight=-1)],
                    fill_edges=[dict(left=0,right=1),dict(left=1,right=0)],
                    start=[1,1],arcs=[dict(start=9,end=1)]).items():
        both(dict(x,**{k:v}),denied=True)
    print("PASS exact structure plans: 3 exact positives and 6 atomic refusals per form")
