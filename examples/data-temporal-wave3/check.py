"""Independent synthetic oracle for six manifest/queue/availability operations."""
import argparse
import hashlib
import json
from pathlib import Path
import random
import subprocess
import tempfile
MIN,MAX=-(1<<63),(1<<63)-1
def manifest(d):
    a,b=d["expected"],d["observed"];first=list(dict.fromkeys(x for x in b if x in a))
    issues=[dict(ordinal=i,unexpected=x not in a,repeated=x in b[:i]) for i,x in enumerate(b) if x not in a or x in b[:i]]
    return dict(matched_unique=len(first),unexpected_observations=sum(x not in a for x in b),repeated_observations=len(b)-len(set(b)),
                inversions=sum(a.index(x)>a.index(y) for i,x in enumerate(first) for y in first[i+1:]),
                missing=[x for x in a if x not in b],issues=issues)
def causal(d):
    times={x["id"]:x["at"] for x in d["events"]};out=[]
    for i,r in enumerate(d["links"]):
        a,b=r["from"],r["to"];delta=times[b]-times[a] if a in times and b in times else None
        state=("both_missing" if a not in times and b not in times else "from_missing" if a not in times else "to_missing") if delta is None else ("below" if delta<r["min"] else "above" if delta>r["max"] else "within")
        out.append(dict(ordinal=i,state=state,delay=str(delta) if delta is not None else None))
    return out
def quorum(d):
    p=d["period"];rows=d["intervals"]
    ends=sorted({p["start"],p["end"]}|{x for r in rows for x in (r["start"],r["end"]) if p["start"]<x<p["end"]})
    out=[]
    for a,b in zip(ends,ends[1:]):
        if len({r["source"] for r in rows if r["start"]<=a<r["end"]})>=d["quorum"]:
            if out and out[-1]["end"]==a:out[-1]["end"]=b
            else:out.append(dict(start=a,end=b))
    return out
def fifo(d):
    q=list(d["initial"]);out=[]
    for i,r in enumerate(d["events"]):
        head=q[0] if q else None;v=r["id"];state="accepted"
        if r["op"]=="enqueue":
            if v in q:state="duplicate_enqueue"
            else:q.append(v)
        elif v not in q:state="unknown_dequeue"
        elif v!=head:state="out_of_order"
        else:q.pop(0)
        out.append(dict(ordinal=i,state=state,head_before=head,pending_count=len(q)))
    return dict(events=out,pending=q)
def batches(d):
    v=d["costs"];i=0;out=[]
    while i<len(v):
        j=max(j for j in range(i+1,min(len(v),i+d["max_count"])+1) if sum(v[i:j])<=d["capacity"])
        out.append(dict(first=i,end=j,count=j-i,total=sum(v[i:j])));i=j
    return out
def budget(d):
    def state(n):return "below" if n<d["minimum"] else "above" if n>d["maximum"] else "within"
    out=[dict(ordinal=i,balance=str(d["initial"]+sum(d["movements"][:i+1])),state=state(d["initial"]+sum(d["movements"][:i+1]))) for i in range(len(d["movements"]))]
    return dict(initial_state=state(d["initial"]),rows=out,final_balance=str(d["initial"]+sum(d["movements"])),violations=sum(r["state"]!="within" for r in out))
OPS=[
 ("records.audit_ordered_manifest",{"expected":"array","observed":"array"},manifest),
 ("records.audit_causal_links_int",{"events":"records","links":"records"},causal),
 ("time.quorum_availability_int",{"period":"object","intervals":"records","quorum":"int64"},quorum),
 ("records.audit_fifo_queue",{"initial":"array","events":"records"},fifo),
 ("records.plan_capacity_batches_int",{"costs":"array","capacity":"int64","max_count":"int64"},batches),
 ("records.audit_cumulative_budget_int",{"initial":"int64","minimum":"int64","maximum":"int64","movements":"array"},budget),
]
def cases(i,r):
    if i==0:return dict(expected=r.sample(list("abcde"),r.randrange(0,6)),observed=r.choices(list("abcdef"),k=r.randrange(0,20)))
    if i==1:return dict(events=[dict(id=k,at=r.choice([MIN,MAX,-1,0,1])) for k in "abcd" if r.randrange(3)],links=[dict(zip(["from","to"],edge),min=0,max=r.choice([0,1,MAX])) for edge in r.sample([(a,b) for a in "abcd" for b in "abcd" if a!=b],4)])
    if i==2:
        def interval():
            a,b=sorted(r.sample([MIN,MAX,-3,-2,-1,0,1,2,3],2));return dict(source=r.choice(["A","B","C"]),start=a,end=b)
        return dict(period=dict(start=MIN,end=MAX),intervals=[interval() for _ in range(r.randrange(0,15))],quorum=r.randrange(1,5))
    if i==3:return dict(initial=r.sample(list("abc"),r.randrange(0,4)),events=[dict(id=r.choice("abcd"),op=r.choice(["enqueue","dequeue"])) for _ in range(r.randrange(0,20))])
    if i==4:
        cap=r.choice([1,5,MAX]);return dict(costs=r.choices([0,1,cap],k=r.randrange(0,20)),capacity=cap,max_count=r.randrange(1,6))
    return dict(initial=r.choice([MIN,0,MAX]),minimum=MIN,maximum=r.choice([0,MAX]),movements=r.choices([MIN,MAX,0,1,-1],k=r.randrange(0,20)))
BAD=[
 dict(expected=["a","a"],observed=[]),
 dict(events=[],links=[{"from":"a","to":"a","min":0,"max":1}]),
 dict(period=dict(start=0,end=1),intervals=[],quorum=0),
 dict(initial=["a","a"],events=[]),
 dict(costs=[2],capacity=1,max_count=1),
 dict(initial=0,minimum=2,maximum=1,movements=[])
]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(574)
    with tempfile.TemporaryDirectory(prefix="wave3-proof-") as tmp:
        t=Path(tmp);src=t/"f.loom";canonical=t/"f.json";data=t/"input.json"
        for i,(name,ports,oracle) in enumerate(OPS):
            src.write_text("loom 1;\nformula proof;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+
                           f"let result = {name}@1.0.0("+",".join(f"{k}=$inputs.{k}" for k in ports)+");\noutput result=$steps.result;\n")
            compiled=call("compile-text",src);assert compiled.returncode==0,compiled.stderr;canonical.write_bytes(compiled.stdout)
            for j in range(26):
                d=BAD[i] if j==25 else cases(i,rng);data.write_text(json.dumps(d,separators=(",",":")))
                x=call("run-text",src,"--input",data);y=call("run",canonical,"--input",data)
                if j==25:assert x.returncode!=0 and y.returncode!=0 and not x.stdout and not y.stdout
                else:
                    assert x.returncode==y.returncode==0,(name,x.stderr,y.stderr)
                    assert x.stdout==y.stdout and json.loads(x.stdout)==dict(result=oracle(d)),name
            print(name,"PASS 25 exact/1 refusal both DSL")
if __name__=="__main__":main()
