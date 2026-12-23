"""Independent synthetic oracle for six event/state reconciliation atoms."""
import argparse
from collections import Counter
import hashlib
import json
from pathlib import Path
import random
import subprocess
import tempfile
MIN,MAX=-(1<<63),(1<<63)-1
def watermarks(d):
    t=d["ticks"];return [dict(ordinal=i,prior_highwater=max(t[:i]) if i else None,
        lag=str(max(0,max(t[:i])-v) if i else 0),state="first" if not i else "late" if max(t[:i])-v>d["allowed_lateness"] else "on_time",
        highwater=max(t[:i+1])) for i,v in enumerate(t)]
def lifecycle(d):
    out=[]
    for k in sorted({r["id"] for r in d["starts"]+d["ends"]}):
        s=next(((i,r["at"]) for i,r in enumerate(d["starts"]) if r["id"]==k),(None,None))
        e=next(((i,r["at"]) for i,r in enumerate(d["ends"]) if r["id"]==k),(None,None))
        state="end_only" if s[0] is None else "start_only" if e[0] is None else "reversed" if e[1]<s[1] else "matched"
        out.append(dict(id=k,state=state,start_ordinal=s[0],end_ordinal=e[0],duration=str(e[1]-s[1]) if state=="matched" else None))
    return out
def coverage(d):
    p=d["period"];rows=d["intervals"];labels=sorted({r["source"] for r in rows})
    ends=sorted({p["start"],p["end"]}|{x for r in rows for x in (r["start"],r["end"]) if p["start"]<x<p["end"]})
    c=Counter()
    for a,b in zip(ends,ends[1:]):
        mask=sum(1<<i for i,s in enumerate(labels) if any(r["source"]==s and r["start"]<=a<r["end"] for r in rows))
        c[mask]+=b-a
    return [dict(sources=[s for i,s in enumerate(labels) if m&(1<<i)],duration=str(c[m])) for m in sorted(c)]
def cardinal(d):
    rows=d["rows"];rules={x["key"]:x for x in d["rules"]};c=Counter(x["key"] for x in rows)
    out=[]
    for k in sorted(c.keys()|rules.keys()):
        r=rules.get(k);n=c[k];lo=r["min"] if r else None;hi=r["max"] if r else None
        out.append(dict(key=k,count=n,min=lo,max=hi,state="unknown_group" if not r else "below" if n<lo else "above" if n>hi else "within"))
    return out
def totals(d):
    out=[]
    for k in sorted({x["key"] for x in d["left"]+d["right"]}):
        a=[r["value"] for r in d["left"] if r["key"]==k];b=[r["value"] for r in d["right"] if r["key"]==k]
        out.append(dict(key=k,left_count=len(a),right_count=len(b),left_total=str(sum(a)) if a else None,right_total=str(sum(b)) if b else None,
                        delta=str(sum(b)-sum(a)) if a and b else None,state="right_only" if not a else "left_only" if not b else "equal" if sum(a)==sum(b) else "different"))
    return out
def chain(d):
    out=[]
    for i,r in enumerate(d["rows"]):
        prior=[(x["at"],j,x) for j,x in enumerate(d["rows"]) if x["key"]==r["key"] and x["at"]<r["at"]]
        _,j,p=max(prior) if prior else (None,None,None)
        out.append(dict(ordinal=i,predecessor_ordinal=j,state="first" if p is None else "continuous" if p["after"]==r["before"] else "discontinuous"))
    return out
OPS=[
 ("records.audit_event_watermarks_int",{"ticks":"array","allowed_lateness":"int64"},watermarks),
 ("records.match_lifecycle_ids_int",{"starts":"records","ends":"records"},lifecycle),
 ("time.source_coverage_histogram_int",{"period":"object","intervals":"records"},coverage),
 ("records.audit_group_cardinality",{"rows":"records","rules":"records"},cardinal),
 ("records.reconcile_group_totals_int",{"left":"records","right":"records"},totals),
 ("records.audit_state_chain_int",{"rows":"records"},chain),
]
def cases(i,r):
    if i==0:return dict(ticks=r.choices([MIN,MAX,-2,1,0,5],k=r.randrange(0,20)),allowed_lateness=r.choice([0,2,MAX]))
    if i==1:return {s:[dict(id=k,at=r.choice([MIN,MAX,0,1])) for k in "abcd" if r.randrange(3)] for s in ("starts","ends")}
    if i==2:
        def interval():
            a,b=sorted(r.sample([MIN,MAX,-3,-2,-1,0,1,2,3],2))
            return dict(source=r.choice(["A","B","C"]),start=a,end=b)
        return dict(period=dict(start=MIN,end=MAX),intervals=[interval() for _ in range(r.randrange(0,15))])
    if i==3:return dict(rows=[dict(key=r.choice("abcd")) for _ in range(r.randrange(0,15))],rules=[dict(key=k,min=1,max=r.randrange(1,5)) for k in "abc"])
    if i==4:return {s:[dict(key=r.choice("abcd"),value=r.choice([MIN,MAX,-1,0,1])) for _ in range(r.randrange(0,15))] for s in ("left","right")}
    rows=[dict(key=k,at=t,before=r.choice("abc"),after=r.choice("abc")) for k in "ab" for t in r.sample(range(-5,6),6)];r.shuffle(rows);return dict(rows=rows)
BAD=[
 dict(ticks=[0],allowed_lateness=-1),
 dict(starts=[dict(id="a",at=0),dict(id="a",at=1)],ends=[]),
 dict(period=dict(start=0,end=1),intervals=[dict(source="a",start=1,end=1)]),
 dict(rows=[],rules=[dict(key="a",min=2,max=1)]),
 dict(left=[dict(key="a",value=True)],right=[]),
 dict(rows=[dict(key="a",at=1,before="a",after="b"),dict(key="a",at=1,before="b",after="c")])
]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(543)
    with tempfile.TemporaryDirectory(prefix="wave2-proof-") as tmp:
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
                    assert x.returncode==y.returncode==0,(name,x.stderr,y.stderr)
                    assert x.stdout==y.stdout and json.loads(x.stdout)==dict(result=oracle(d)),name
            print(name,"PASS 25 exact/1 refusal both DSL")
if __name__=="__main__":main()
