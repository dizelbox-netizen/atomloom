"""Offline exact native check against independent finite enumeration."""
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
    for s in (x,dict(x,edges=[dict(left=0,right=4)],items=[],polls=[],jobs=[],actions=[],events=[]),
        dict(x,edges=[],transitions=[dict(tick=lo,bad=True),dict(tick=hi-1,bad=False)],
             polls=[hi-2,hi-1],horizon=hi,
             jobs=[dict(release=lo,deadline=hi,duration=hi,reward=hi)]*2,start_tick=lo,
             actions=[dict(consume=hi,produce=0),dict(consume=0,produce=hi)],capacity=hi),
        dict(x,actions=[dict(consume=0,produce=1)],events=x["events"]+[3])):
        assert both(s)==reference(s)
    for k,v in dict(left=[0,4],items=[dict(start=1,end=1,units=1)],polls=[1,1],
        jobs=[dict(release=1,deadline=0,duration=1,reward=1)],actions=[dict(consume=-1,produce=0)],
        arcs=x["arcs"]+[dict({"from":3},to=0)]).items():
        both(dict(x,**{k:v}),denied=True)
    print("PASS exact operations audit: 4 exact positives and 6 atomic refusals per form")
