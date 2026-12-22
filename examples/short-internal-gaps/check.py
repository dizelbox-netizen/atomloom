"""Check native gap extraction against an independent endpoint event sweep."""
from collections import Counter
import json
from pathlib import Path
import subprocess
import sys
import tempfile

here=Path(__file__).resolve().parent
cli=Path(sys.argv[1]).resolve(strict=True)
lo,hi=-(1<<63),(1<<63)-1

def oracle(rows,cap):
    delta=Counter()
    for a,b in rows:
        delta[a]+=1
        delta[b]-=1
    cursor=0
    start=None
    out=[]
    for tick,n in sorted(delta.items()):
        nxt=cursor+n
        if cursor>0 and nxt==0: start=tick
        if cursor==0 and nxt>0 and start is not None and 0<tick-start<cap:
            out.append(dict(start=start,end=tick,duration=tick-start))
        cursor=nxt
    return out

with tempfile.TemporaryDirectory() as temp:
    data=Path(temp)/"sample.json"
    flow=here/"flow.loom"
    portable=Path(temp)/"portable.json"
    portable.write_bytes(subprocess.check_output([cli,"compile-text",flow],timeout=10))
    def run(rows,cap,built=False):
        data.write_text(json.dumps(dict(intervals=[dict(start=a,end=b) for a,b in rows],shorter_than=cap)))
        return subprocess.run([cli,"run" if built else "run-text",portable if built else flow,"--input",data],capture_output=True,timeout=10)
    cases=[
        ([(40,45),(12,20),(14,16),(0,10),(20,22)],5),
        ([(3*i+1,3*i+2) for i in reversed(range(512))],3),
        ([(lo,lo+1),(hi-1,hi)],hi),
        ([(lo,lo+1),(0,5)],hi),
        ([(lo,lo+1),(-1,5)],hi),
        ([(0,4),(1,2),(4,6),(0,4),(-9,-5),(8,9)],2),
        ([],1),([(0,1),(2,3)],1),
        ([(hi-10,hi-8),(hi-7,hi)],2),
    ]
    stock=json.loads((here/"input.json").read_text())
    assert stock=={"intervals":[dict(start=a,end=b) for a,b in cases[0][0]],"shorter_than":5}
    for rows,cap in cases:
        for built in (False,True):
            got=run(rows,cap,built)
            assert got.returncode==0,got.stderr
            assert json.loads(got.stdout)==dict(gaps=oracle(rows,cap)),got.stdout
    for rows,cap in [([],0),([], -1), ([(0,1)]*1025,4), ([(0,1),(2,2)],2)]:
        got=run(rows,cap)
        assert got.returncode and not got.stdout
print("Independent sweep matches exact native gaps, 512 intervals, signed extremes and portable parity")
