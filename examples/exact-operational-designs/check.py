"""Exact authored and portable witness, bounded CLI, independent oracle."""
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
    for sample in (x,dict(x,signatures=[[True],[True]]),
        dict(x,steps=[],checkpoints=0,signatures=[[]],parents=[-1],count=1,points=[],operations=[],actions=[]),
        dict(x,steps=[dict(cost=hi,failure_weight=hi)],checkpoints=0,
             points=[dict(tick=lo,value=hi),dict(tick=0,value=lo),dict(tick=hi,value=hi)],
             actions=[dict(consume=hi,produce=0)]*2)):
        assert both(sample)==reference(sample)
    for k,v in dict(checkpoints=9,signatures=[[True],[True,False]],points=[dict(tick=1,value=False)],
                    parents=[-1,1],operations=[dict(stage=0,reads=[1,1],writes=[])],
                    actions=[dict(consume=-1,produce=0)]).items():
        both(dict(x,**{k:v}),denied=True)
    print("PASS exact operational designs: 4 exact positives and 6 atomic refusals per form")
