"""Independent grouped data transform oracle with exact Python arithmetic."""
import argparse
from collections import Counter
from fractions import Fraction
import hashlib
import json
from pathlib import Path
import random
import subprocess
import tempfile
MIN,MAX=-(1<<63),(1<<63)-1
def frequency(d):
    g,c=d["group_field"],d["category_field"];counts=Counter()
    for r in d["rows"]:
        v=r.get(c);state="missing" if c not in r else "null" if v is None else "value"
        counts[(r[g],state,v)]+=1
    return [dict(group=k,state=s,value=v,count=n) for (k,s,v),n in sorted(counts.items())]
def firstlast(d):
    out=[]
    for k in sorted({r["key"] for r in d["rows"]}):
        g=sorted((r["at"],i,r["value"]) for i,r in enumerate(d["rows"]) if r["key"]==k)
        _,a,v=g[0];_,b,w=g[-1]
        out.append(dict(key=k,count=len(g),first_ordinal=a,last_ordinal=b,first_value=v,last_value=w,delta=str(w-v)))
    return out
def distinct(d):
    out=[]
    for i,r in enumerate(d["rows"]):
        prior={x["item"] for x in d["rows"][:i] if x["key"]==r["key"]}
        out.append(dict(ordinal=i,count=len(prior|{r["item"]}),first_occurrence=r["item"] not in prior))
    return out
def sessions(d):
    out=[None]*len(d["rows"])
    for k in {r["key"] for r in d["rows"]}:
        g=sorted((r["at"],i) for i,r in enumerate(d["rows"]) if r["key"]==k)
        for j,(t,i) in enumerate(g):
            cuts=[p for p in range(1,j+1) if g[p][0]-g[p-1][0]>d["max_gap"]]
            out[i]=dict(ordinal=i,key=k,session=len(cuts),session_start=g[cuts[-1] if cuts else 0][0])
    return out
def integral(d):
    out=[]
    for k in sorted({r["key"] for r in d["rows"]}):
        g=[r for r in d["rows"] if r["key"]==k]
        out.append(dict(key=k,count=len(g),covered_duration=str(sum(r["end"]-r["start"] for r in g)),integral=str(sum((r["end"]-r["start"])*r["value"] for r in g))))
    return out
def shares(d):
    out=[]
    for i,r in enumerate(d["rows"]):
        total=sum(x["value"] for x in d["rows"] if x["key"]==r["key"])
        q=Fraction(r["value"],total) if total else None
        out.append(dict(ordinal=i,group_total=str(total),share=dict(numerator=str(q.numerator),denominator=str(q.denominator)) if q is not None else None))
    return out
OPS=[
 ("records.group_frequency_table",{"rows":"records","group_field":"string","category_field":"string"},frequency),
 ("records.group_first_last_change_int",{"rows":"records"},firstlast),
 ("records.group_running_distinct",{"rows":"records"},distinct),
 ("records.assign_group_sessions_int",{"rows":"records","max_gap":"int64"},sessions),
 ("records.group_interval_integral_int",{"rows":"records"},integral),
 ("records.group_value_shares_int",{"rows":"records"},shares)]
def cases(i,r):
    if i==0:return dict(rows=[dict(g=r.choice("abc"),**(dict(c=r.choice([None,"","x","🚀"])) if r.randrange(3) else {})) for _ in range(20)],group_field="g",category_field="c")
    if i==1:
        rows=[dict(key=k,at=t,value=r.choice([MIN,MAX,0,1])) for k in "ab" for t in r.sample([MIN,MAX,0,1,2],r.randrange(0,6))];r.shuffle(rows);return dict(rows=rows)
    if i==2:return dict(rows=[dict(key=r.choice("abc"),item=r.choice(["","x","🚀"])) for _ in range(15)])
    if i==3:return dict(rows=[dict(key=r.choice("ab"),at=r.choice([MIN,MIN+1,0,1,MAX])) for _ in range(15)],max_gap=r.choice([0,1,MAX]))
    if i==4:
        rows=[dict(key=k,start=a,end=b,value=r.choice([MIN,MAX,-1,0,1])) for k in "ab" for a,b in [(MIN,0),(0,1),(2,MAX)] if r.randrange(3)];r.shuffle(rows);return dict(rows=rows)
    return dict(rows=[dict(key=r.choice("abc"),value=r.choice([0,1,MAX])) for _ in range(15)])
BAD=[
 dict(rows=[dict(g="a",c=True)],group_field="g",category_field="c"),
 dict(rows=[dict(key="a",at=0,value=1),dict(key="a",at=0,value=2)]),
 dict(rows=[dict(key="a",item=1)]),
 dict(rows=[],max_gap=-1),
 dict(rows=[dict(key="a",start=0,end=2,value=1),dict(key="a",start=1,end=3,value=1)]),
 dict(rows=[dict(key="a",value=-1)])
]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(789)
    with tempfile.TemporaryDirectory(prefix="wave10-proof-") as tmp:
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
