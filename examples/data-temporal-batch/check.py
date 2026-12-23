"""Independent compact exact oracle suite for the six data operations."""
import argparse
from collections import Counter
import hashlib
import itertools
import json
from pathlib import Path
import random
import subprocess
import tempfile
MIN,MAX=-(1<<63),(1<<63)-1
def equal(a,b):
    return type(a)==type(b) and (all(equal(a[k],b[k]) for k in a) if isinstance(a,dict) and a.keys()==b.keys() else
        all(equal(x,y) for x,y in zip(a,b)) if isinstance(a,list) and len(a)==len(b) else a==b)
def arrival(d):
    t=d["ticks"]; inv=[(j,i) for i in range(len(t)) for j in range(i) if t[j]>t[i]]
    return dict(count=len(t),inversions=len(inv),tied_pairs=sum(a==b for a,b in itertools.combinations(t,2)),
                late_to_highwater=sum(t[i]<max(t[:i]) for i in range(1,len(t))),
                first_inversion=dict(earlier=inv[0][0],later=inv[0][1]) if inv else None)
def append(d):
    a,b=d["before"],d["after"];p=0
    for x,y in zip(a,b):
        if not equal(x,y):break
        p+=1
    state="unchanged" if p==len(a)==len(b) else "appended" if p==len(a) else "truncated" if p==len(b) else "mutated"
    return dict(state=state,common_prefix=p,before_count=len(a),after_count=len(b),
                appended_count=len(b)-p if state=="appended" else 0,first_changed_or_missing=p if p<len(a) else None)
def depth(d):
    p=d["period"];rows=d["intervals"]
    ends=sorted({p["start"],p["end"]}|{x for r in rows for x in (r["start"],r["end"]) if p["start"]<x<p["end"]})
    c=Counter()
    for a,b in zip(ends,ends[1:]):c[sum(r["start"]<=a<r["end"] for r in rows)]+=b-a
    return [dict(depth=k,duration=str(c[k])) for k in sorted(c)]
def idem(d):
    rows=[]
    for i,r in enumerate(d["batch"]):
        old=next((x for x in d["baseline"]+d["batch"][:i] if x["id"]==r["id"]),None)
        rows.append(dict(ordinal=i,status="new" if old is None else "replayed" if equal(old["payload"],r["payload"]) else "conflicting"))
    return {**{s:sum(r["status"]==s for r in rows) for s in ("new","replayed","conflicting")},"rows":rows}
def forks(d):
    rows=d["rows"];out=[]
    for i,r in enumerate(rows):
        p=r["previous"]
        prior=next((j for j,x in enumerate(rows) if x["key"]==r["key"] and x["version"]==p),None) if p is not None and p<r["version"] else None
        state="root" if p is None else "nonincreasing" if p>=r["version"] else "missing_predecessor" if prior is None else "linked"
        n=sum(x["key"]==r["key"] and x["previous"]==r["version"] and x["version"]>r["version"] for x in rows)
        out.append(dict(ordinal=i,state=state,predecessor_ordinal=prior,successor_count=n,fork=n>1))
    return out
def runs(d):
    def cell(r):
        f=d["field"];v=r.get(f)
        return ("missing" if f not in r else "null" if v is None else "value",v)
    out=[];i=0
    for (state,v),g in itertools.groupby(d["rows"],key=cell):
        n=len(list(g));out.append(dict(first=i,end=i+n,count=n,state=state,value=v));i+=n
    return out
OPS=[
 ("records.audit_arrival_order_int",{"ticks":"array"},arrival),
 ("records.audit_append_prefix",{"before":"records","after":"records"},append),
 ("time.interval_depth_histogram_int",{"period":"object","intervals":"records"},depth),
 ("records.audit_idempotent_batch",{"baseline":"records","batch":"records"},idem),
 ("records.audit_revision_forks_int",{"rows":"records"},forks),
 ("records.partition_value_runs",{"rows":"records","field":"string","kind":"string"},runs),
]
def cases(i,r):
    if i==0:
        return dict(ticks=r.choices([MIN,MAX,-1,0,1,2],k=r.randrange(0,20)))
    if i==1:
        a=[dict(x=r.choice([True,0,"0",None])) for _ in range(r.randrange(0,10))]
        b=list(a[:r.randrange(len(a)+1)])+[dict(x=r.choice([True,0,"0",None])) for _ in range(r.randrange(0,4))]
        return dict(before=a,after=b)
    if i==2:
        ends=sorted(r.sample([MIN,MAX,-3,-2,-1,0,1,2,3],2))
        intervals=[dict(zip(["start","end"],sorted(r.sample([MIN,MAX,-4,-3,-2,-1,0,1,2,3,4],2)))) for _ in range(8)]
        return dict(period=dict(start=ends[0],end=ends[1]),intervals=intervals)
    if i==3:
        return dict(baseline=[dict(id="a",payload=None)],batch=[dict(id=r.choice(["a","b","c"]),payload=r.choice([0,"0",None,False,{"v":1}])) for _ in range(12)])
    if i==4:
        rows=[dict(key=k,version=v,previous=r.choice([None,-1,0,1,2,3])) for k in ("a","b") for v in range(4)]
        r.shuffle(rows);return dict(rows=rows)
    return dict(rows=[r.choice([{},dict(x=None),dict(x=False),dict(x=True)]) for _ in range(20)],field="x",kind="bool")
BAD=[
 dict(ticks=[0.5]),
 dict(before=[{}],after=[None]),
 dict(period=dict(start=0,end=1),intervals=[dict(start=1,end=0)]),
 dict(baseline=[dict(id="a",payload=None),dict(id="a",payload=None)],batch=[]),
 dict(rows=[dict(key="a",version=0,previous=None),dict(key="a",version=0,previous=None)]),
 dict(rows=[dict(x="0")],field="x",kind="int64")
]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True)
    assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(542)
    with tempfile.TemporaryDirectory(prefix="data-batch-proof-") as tmp:
        t=Path(tmp);src=t/"f.loom";canonical=t/"f.json";data=t/"input.json"
        for i,(name,ports,oracle) in enumerate(OPS):
            src.write_text("loom 1;\nformula proof;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+
                           f"let result = {name}@1.0.0("+",".join(f"{k}=$inputs.{k}" for k in ports)+");\noutput result=$steps.result;\n")
            compiled=call("compile-text",src);assert compiled.returncode==0,compiled.stderr
            canonical.write_bytes(compiled.stdout)
            for j in range(26):
                d=BAD[i] if j==25 else cases(i,rng);data.write_text(json.dumps(d,separators=(",",":")))
                x=call("run-text",src,"--input",data);y=call("run",canonical,"--input",data)
                if j==25:assert x.returncode!=0 and y.returncode!=0 and not x.stdout and not y.stdout
                else:
                    assert x.returncode==y.returncode==0, (name,x.stderr,y.stderr)
                    assert x.stdout==y.stdout and json.loads(x.stdout)==dict(result=oracle(d)),name
            print(name,"PASS 25 exact/1 refusal both DSL")
if __name__=="__main__":main()
