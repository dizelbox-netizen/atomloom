import json
from pathlib import Path
import subprocess
import sys
import tempfile

D=Path(__file__).resolve().parent
LO,HI=-(2**63),2**63-1

def reference(d):
    a,b=d["start"],d["end"]
    events={a,b}
    for r in d["samples"]:
        for t in (r["time"],r["time"]+d["max_age"]):
            if a<t<b:
                events.add(t)
    ordered=sorted(events)
    weights={}
    missing={"stale":0,"unobserved":0}
    for l,r in zip(ordered,ordered[1:]):
        active=max((s for s in d["samples"] if s["time"]<=l),key=lambda s:s["time"],default=None)
        if active is None:
            missing["unobserved"]+=r-l
        elif l-active["time"]>=d["max_age"]:
            missing["stale"]+=r-l
        else:
            x=active["value"]
            weights[x]=weights.get(x,0)+(r-l)
    duration=sum(weights.values())
    quantiles=[]
    for p in d["percentiles"]:
        rank=(duration*p+99)//100
        q=next((x for x in sorted(weights) if sum(n for value,n in weights.items() if value<=x)>=rank),None)
        quantiles.append(dict(percentile=p,value=q))
    return {"distribution":dict(covered_ticks=str(duration),uncovered_ticks=str(sum(missing.values())),quantiles=quantiles),
            "coverage":dict(fresh_ticks=str(duration),stale_ticks=str(missing["stale"]),unobserved_ticks=str(missing["unobserved"]))}

def main():
    src=D/"flow.loom"; raw=(D/"input.json").read_bytes(); data=json.loads(raw)
    ws=json.loads((D/"workspace.json").read_bytes())
    assert ws["formula"].encode()==src.read_bytes() and ws["inputs"].encode()==raw
    assert reference(data)==json.loads((D/"expected.json").read_bytes())
    full=dict(samples=[dict(time=LO,value=HI),dict(time=-1,value=LO),dict(time=HI-1,value=0)],
              start=LO,end=HI,max_age=HI,percentiles=[100,50,49])
    positives=[data,dict(data,start=-1,end=0),dict(data,samples=[]),full,
               dict(data,max_age=1),dict(data,percentiles=[50,1,100]),
               dict(data,samples=[dict(time=i,value=i) for i in range(2048)],start=0,end=3)]
    negatives=[dict(data,percentiles=[]),dict(data,percentiles=[1,1]),dict(data,percentiles=[False]),
               dict(data,percentiles=[0]),dict(data,percentiles=list(range(1,18))),
               dict(data,start=12,end=12),dict(data,max_age=0),
               dict(data,samples=data["samples"]+[dict(time=11,value=1)]),
               dict(data,samples=[dict(time=i,value=i) for i in range(2049)])]
    if sys.argv[1:]==["--oracle-only"]:
        ticks=sorted(max((r for r in data["samples"] if r["time"]<=t),key=lambda s:s["time"])["value"]
                     for t in range(0,12) if any(0<=t-s["time"]<3 for s in data["samples"]))
        assert ticks==[-5,-5,-5,0,100,100,100,100]
        assert reference(full)["distribution"]==dict(covered_ticks=str(2**64-1),uncovered_ticks="0",
             quantiles=[dict(percentile=100,value=HI),dict(percentile=50,value=0),dict(percentile=49,value=LO)])
        print("Handwritten result, independent per-tick fixture and full-width interval ranks match.")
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
    print("Time-weighted quantiles: 7 exact positives and 9 no-output refusals, text and portable.")
if __name__=="__main__":
    main()
