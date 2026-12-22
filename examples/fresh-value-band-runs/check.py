import json
from pathlib import Path
import subprocess
import sys
import tempfile

D=Path(__file__).resolve().parent
LO,HI=-(2**63),2**63-1

def label(d,t):
    eligible=[r for r in d["samples"] if r["time"]<=t]
    if not eligible:
        return "unobserved"
    row=max(eligible,key=lambda r:r["time"])
    if t-row["time"]>=d["max_age"]:
        return "stale"
    return "below" if row["value"]<d["low"] else "above" if row["value"]>d["high"] else "within"

def reference(d):
    # Independent breakpoint construction from all starts and potential expiries.
    a,b=d["start"],d["end"]
    events=sorted({a,b}|{t for r in d["samples"] for t in (r["time"],r["time"]+d["max_age"]) if a<t<b})
    segments=[]
    for left,right in zip(events,events[1:]):
        status=label(d,left)
        if segments and segments[-1]["status"]==status:
            segments[-1]["end"]=right
        else:
            segments.append(dict(start=left,end=right,status=status))
    for r in segments:
        r["ticks"]=str(r["end"]-r["start"])
    return {"runs":segments,"above":[r for r in segments if r["status"]=="above"]}

def main():
    src=D/"flow.loom"; raw=(D/"input.json").read_bytes(); data=json.loads(raw)
    ws=json.loads((D/"workspace.json").read_bytes())
    assert ws["formula"].encode()==src.read_bytes() and ws["inputs"].encode()==raw
    golden=json.loads((D/"expected.json").read_bytes())
    assert reference(data)==golden
    full=dict(samples=[dict(time=LO,value=LO),dict(time=-1,value=0),dict(time=HI-1,value=HI)],
              start=LO,end=HI,max_age=HI,low=LO,high=HI)
    positives=[data,dict(data,start=3,end=5),dict(data,samples=[]),full,
               dict(data,low=5,high=5),dict(data,max_age=1),
               dict(data,samples=[dict(time=i,value=i) for i in range(1024)],start=0,end=3)]
    negatives=[dict(data,low=9,high=2),dict(data,start=12),dict(data,max_age=0),
               dict(data,samples=data["samples"]+[dict(time=11,value=1)]),
               dict(data,samples=data["samples"]+[dict(time=99,value=True)]),
               dict(data,samples=data["samples"]+[dict(time=99,value=1,extra=1)]),
               dict(data,samples=[dict(time=i,value=i) for i in range(1025)])]
    if sys.argv[1:]==["--oracle-only"]:
        assert [label(data,i) for i in range(-1,12)]==[
            "unobserved","above","above","above","stale","stale","above",
            "within","within","within","stale","stale","below"]
        assert reference(full)=={"runs":[dict(start=LO,end=HI,status="within",ticks=str(2**64-1))],"above":[]}
        print("Independent breakpoint and per-tick oracles match the handwritten runs and full signed clock span.")
        return
    binary=Path(sys.argv[1]); assert binary.is_absolute()
    def cli(*argv):
        return subprocess.run([binary,*argv],stdin=subprocess.DEVNULL,capture_output=True,timeout=15)
    with tempfile.TemporaryDirectory() as temp:
        compiled=cli("compile-text",src)
        assert compiled.returncode==0 and compiled.stdout,compiled.stderr
        portable,inp=Path(temp)/"flow.json",Path(temp)/"input.json"
        portable.write_bytes(compiled.stdout)
        for denied,group in ((False,positives),(True,negatives)):
            for case in group:
                inp.write_text(json.dumps(case),encoding="utf8")
                a=cli("run-text",src,"--input",inp)
                b=cli("run",portable,"--input",inp)
                if denied:
                    assert a.returncode==b.returncode==1 and not a.stdout and not b.stdout
                else:
                    assert a.returncode==b.returncode==0,(a.stderr,b.stderr)
                    assert a.stdout==b.stdout and json.loads(a.stdout)==reference(case)
    print("Fresh value band runs: 7 exact positives and 7 no-output refusals, text and portable.")
if __name__=="__main__":
    main()
