"""Independent exact arithmetic and dictionary oracle for six transforms."""
import argparse
from fractions import Fraction as F
import hashlib
import json
from pathlib import Path
import random
import subprocess
import tempfile
MIN,MAX=-(1<<63),(1<<63)-1
def allocate(d):
    q=[F(w*d["total"],sum(d["weights"])) for w in d["weights"]]
    a=[x.numerator//x.denominator for x in q]
    for i in sorted(range(len(a)),key=lambda i:(-(q[i]-a[i]),i))[:d["total"]-sum(a)]:a[i]+=1
    assert sum(a)==d["total"]
    return [dict(ordinal=i,allocation=x) for i,x in enumerate(a)]
def bins(d):
    out=[];edges=d["edges"]
    for i,r in enumerate(d["rows"]):
        j=sum(e<=r[d["field"]] for e in edges)
        out.append(dict(ordinal=i,bin=j,lower=edges[j-1] if j else None,upper=edges[j] if j<len(edges) else None))
    return out
def encode(d):
    f=d["field"];out=[]
    for i,r in enumerate(d["rows"]):
        state="missing" if f not in r else "null" if r[f] is None else "value"
        out.append(dict(ordinal=i,state=state,code=d["categories"].index(r[f]) if state=="value" else None))
    return out
def decode(d):
    f=d["field"];return [{} if r["state"]=="missing" else {f:None if r["state"]=="null" else d["categories"][r["code"]]} for r in d["codes"]]
def rebase(d):
    base={r["key"]:r["value"] for r in d["baselines"]}
    out=[]
    for i,r in enumerate(d["rows"]):
        q=F(r["value"],base[r["key"]]);out.append(dict(ordinal=i,ratio=dict(numerator=str(q.numerator),denominator=str(q.denominator))))
    return out
def lag(d):
    return [dict(ordinal=i,features=[dict(lag=l,value=next((x["value"] for x in d["rows"] if x["key"]==r["key"] and x["at"]==r["at"]-l),None)) for l in d["lags"]]) for i,r in enumerate(d["rows"])]
OPS=[
 ("records.allocate_integer_budget_int",{"weights":"array","total":"int64"},allocate),
 ("records.assign_threshold_bins_int",{"rows":"records","field":"string","edges":"array"},bins),
 ("records.encode_categories",{"rows":"records","field":"string","categories":"array"},encode),
 ("records.decode_categories",{"codes":"records","field":"string","categories":"array"},decode),
 ("records.rebase_group_values_int",{"rows":"records","baselines":"records"},rebase),
 ("records.exact_lag_features_int",{"rows":"records","lags":"array"},lag)]
def cases(i,r):
    if i==0:return dict(weights=[1]+r.choices([0,1,2,MAX],k=r.randrange(0,15)),total=r.choice([0,1,10,MAX]))
    if i==1:return dict(rows=[dict(x=r.choice([MIN,MAX,0,1,2])) for _ in range(12)],field="x",edges=sorted(r.sample([MIN,MAX,0,1,2],r.randrange(0,6))))
    if i in (2,3):
        categories=["","x","🚀","a\u0301","á"];r.shuffle(categories)
        d=dict(rows=[r.choice([{},dict(x=None)]+[dict(x=v) for v in categories]) for _ in range(15)],field="x",categories=categories)
        return d if i==2 else dict(codes=encode(d),field="x",categories=categories)
    if i==4:return dict(rows=[dict(key=r.choice("abc"),value=r.choice([MIN,MAX,0,1])) for _ in range(10)],baselines=[dict(key=k,value=r.choice([MIN,MAX,1,-1])) for k in "abc"])
    rows=[dict(key=k,at=t,value=r.choice([MIN,MAX,0,1])) for k in "ab" for t in r.sample([MIN,MIN+1,-1,0,1,MAX],4)];r.shuffle(rows)
    return dict(rows=rows,lags=r.sample([1,2,3,MAX],3))
BAD=[
 dict(weights=[0],total=1),dict(rows=[],field="x",edges=[1,1]),
 dict(rows=[dict(x="z")],field="x",categories=["a"]),
 dict(codes=[dict(ordinal=0,state="value",code=1)],field="x",categories=["a"]),
 dict(rows=[dict(key="a",value=1)],baselines=[dict(key="a",value=0)]),
 dict(rows=[],lags=[0])]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(759)
    with tempfile.TemporaryDirectory(prefix="wave9-proof-") as tmp:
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
