"""Offline exact two-form proof for synthetic operations."""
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
    for s in (x,dict(x,bound_a=0,bound_b=0,waits=[],running=[],node_count=0,events=[],left_weights=[],right_weights=[],edges=[],
                        first_tree=[],second_tree=[],first=[],second=[],third=[]),
        dict(x,rows=[dict(a=lo,b=hi),dict(a=hi,b=lo)],treated=1,bound_a=hi,bound_b=hi,
             waits=[dict(start=lo,end=hi,owner_priority=lo,waiter_priority=hi)],
             running=[dict(start=lo,end=hi,priority=0)],left_weights=[hi,hi],right_weights=[hi,hi],
             edges=[dict(left=0,right=0),dict(left=1,right=1)],
             first=[lo,hi],second=[hi,lo],third=[hi,hi]),
        dict(x,first_tree=[dict(parent=-1,label=0),dict(parent=0,label=4)],second_tree=[dict(parent=-1,label=4)],
             first=[2,2],second=[2],third=[2,2,2])):
        assert both(s)==reference(s)
    for k,v in dict(treated=0,running=[dict(start=0,end=2,priority=1),dict(start=1,end=3,priority=1)],
                    events=[dict(kind="remove",left=0,right=1)],left_weights=[-1],
                    first_tree=[dict(parent=0,label=0)],third=[True]).items():
        both(dict(x,**{k:v}),denied=True)
    print("PASS exact operational diagnostics: 4 exact positives and 6 atomic refusals per form")
