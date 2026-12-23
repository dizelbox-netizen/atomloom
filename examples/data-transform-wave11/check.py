"""Independent exact oracle for six grouped/interval transforms."""
import argparse
from fractions import Fraction as F
import hashlib
import json
from pathlib import Path
import random
import subprocess
import tempfile
MIN,MAX=-(1<<63),(1<<63)-1
def ratio(q):return dict(numerator=str(q.numerator),denominator=str(q.denominator))
def strata(d):
    return [dict(ordinal=i,fold=sum(x["stratum"]==r["stratum"] for x in d["rows"][:i])%d["fold_count"],stratum_ordinal=sum(x["stratum"]==r["stratum"] for x in d["rows"][:i])) for i,r in enumerate(d["rows"])]
def prorate(d):
    edges=[d["start"]]+d["boundaries"]+[d["end"]]
    q=[F(abs(d["amount"])*(b-a),d["end"]-d["start"]) for a,b in zip(edges,edges[1:])]
    v=[x.numerator//x.denominator for x in q]
    for i in sorted(range(len(v)),key=lambda i:(-(q[i]-v[i]),i))[:abs(d["amount"])-sum(v)]:v[i]+=1
    if d["amount"]<0:v=[-x for x in v]
    assert sum(v)==d["amount"]
    return [dict(piece=i,start=edges[i],end=edges[i+1],amount=x) for i,x in enumerate(v)]
def rank(d):
    out=[]
    for i,r in enumerate(d["rows"]):
        g=[x["value"] for x in d["rows"] if x["key"]==r["key"]]
        out.append(dict(ordinal=i,rank_first=1+sum(x<r["value"] for x in g),rank_last=sum(x<=r["value"] for x in g),group_count=len(g)))
    return out
def pairs(d):
    return [dict(earlier=i,later=j,delta=str(b["value"]-a["value"])) for i,a in enumerate(d["rows"]) for j,b in enumerate(d["rows"]) if j>i and a["key"]==b["key"]]
def cumulative(d):
    out=[]
    for i,r in enumerate(d["rows"]):
        total=sum(x["value"] for x in d["rows"] if x["key"]==r["key"]);n=sum(x["value"] for x in d["rows"][:i+1] if x["key"]==r["key"])
        out.append(dict(ordinal=i,cumulative=str(n),group_total=str(total),share=ratio(F(n,total)) if total else None))
    return out
def interpolate(d):
    out=[]
    for i,r in enumerate(d["rows"]):
        v=r["value"];n=None;left=right=None;state="unbracketed"
        if v is not None:n=ratio(F(v));state="observed"
        else:
            g=[(j,x) for j,x in enumerate(d["rows"]) if x["key"]==r["key"] and x["value"] is not None]
            lo=[(j,x) for j,x in g if x["at"]<r["at"]];hi=[(j,x) for j,x in g if x["at"]>r["at"]]
            if lo and hi:
                left,a=max(lo,key=lambda x:x[1]["at"]);right,b=min(hi,key=lambda x:x[1]["at"])
                n=ratio(F(a["value"])+F((b["value"]-a["value"])*(r["at"]-a["at"]),b["at"]-a["at"]));state="interpolated"
        out.append(dict(ordinal=i,state=state,value=n,left_ordinal=left,right_ordinal=right))
    return out
OPS=[
 ("records.assign_stratified_folds",{"rows":"records","fold_count":"int64"},strata),
 ("records.prorate_interval_amount_int",{"start":"int64","end":"int64","amount":"int64","boundaries":"array"},prorate),
 ("records.group_rank_intervals_int",{"rows":"records"},rank),
 ("records.group_pairwise_deltas_int",{"rows":"records"},pairs),
 ("records.group_cumulative_shares_int",{"rows":"records"},cumulative),
 ("records.interpolate_missing_group_values_int",{"rows":"records"},interpolate)]
def cases(i,r):
    if i==0:return dict(rows=[dict(stratum=r.choice("abc")) for _ in range(20)],fold_count=r.randrange(2,8))
    if i==1:return dict(start=MIN,end=MAX,amount=r.choice([MIN,MAX,-3,0,1,7]),boundaries=sorted(r.sample([-3,-2,-1,0,1,2,3],r.randrange(0,8))))
    if i in (2,3,4):return dict(rows=[dict(key=r.choice("ab"),value=r.choice([0,1,MAX] if i==4 else [MIN,MAX,0,1,2])) for _ in range(15)])
    rows=[dict(key=k,at=t,value=r.choice([None,MIN,MAX,0,1])) for k in "ab" for t in r.sample([MIN,MAX,-2,-1,0,1,2],6)];r.shuffle(rows);return dict(rows=rows)
BAD=[
 dict(rows=[],fold_count=1),
 dict(start=0,end=1,amount=1,boundaries=[1]),
 dict(rows=[dict(key="x",value=None)]),
 dict(rows=[dict(key="x",value=True)]),
 dict(rows=[dict(key="x",value=-1)]),
 dict(rows=[dict(key="x",at=0,value=None),dict(key="x",at=0,value=1)])
]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(819)
    with tempfile.TemporaryDirectory(prefix="wave11-proof-") as tmp:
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
