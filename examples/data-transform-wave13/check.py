"""Independent synthetic oracle for six relation and rule transformations."""
import argparse
from fractions import Fraction
import hashlib
import json
from pathlib import Path
import random
import subprocess
import tempfile
MIN,MAX=-(1<<63),(1<<63)-1
def ranges(d):
    return [dict(point_ordinal=i,range_ordinal=j) for i,p in enumerate(d["points"]) for j,r in enumerate(d["ranges"]) if p["key"]==r["key"] and r["start"]<=p["at"]<r["end"]]
def nearest(d):
    out=[]
    for i,x in enumerate(d["left"]):
        candidates=[(abs(x["at"]-y["at"]),y["at"],j) for j,y in enumerate(d["right"]) if x["key"]==y["key"] and abs(x["at"]-y["at"])<=d["tolerance"]]
        dist,_,j=min(candidates) if candidates else (None,None,None)
        out.append(dict(left_ordinal=i,right_ordinal=j,distance=dist))
    return out
def templates(d):
    return [dict(row_ordinal=i,template_ordinal=j) for i,r in enumerate(d["rows"]) for j,t in enumerate(d["templates"]) if all(k in r and type(r[k])==type(v) and r[k]==v for k,v in t.items())]
def classify(d):
    out=[]
    for i,r in enumerate(d["rows"]):
        j=next((j for j,t in enumerate(d["rules"]) if all(c["min"]<=r[c["field"]]<=c["max"] for c in t["conditions"])),None)
        out.append(dict(ordinal=i,rule=d["rules"][j]["name"] if j is not None else None,rule_ordinal=j))
    return out
def tags(d):
    threshold=Fraction(d["numerator"],d["denominator"]);out=[]
    for i,x in enumerate(d["left"]):
        for j,y in enumerate(d["right"]):
            a,b=set(x["tags"]),set(y["tags"]);u=len(a|b);n=len(a&b)
            if (Fraction(n,u) if u else Fraction(1))>=threshold:
                out.append(dict(left_ordinal=i,right_ordinal=j,intersection=n,union=u))
    return out
def patch(d):
    out=[dict(r) for r in d["base"]]
    for p in d["patches"]:
        row=next(r for r in out if r[d["key_field"]]==p["key"]);f=p["field"];v=p["after"]
        if v["present"]:row[f]=v["value"]
        else:row.pop(f,None)
    return out
OPS=[
 ("records.range_join_int",{"points":"records","ranges":"records"},ranges),
 ("records.join_nearest_keyed_int",{"left":"records","right":"records","tolerance":"int64"},nearest),
 ("records.match_scalar_templates",{"rows":"records","templates":"records"},templates),
 ("records.classify_integer_rules",{"rows":"records","rules":"records"},classify),
 ("records.match_tag_sets",{"left":"records","right":"records","numerator":"int64","denominator":"int64"},tags),
 ("records.apply_checked_field_patches",{"base":"records","key_field":"string","patches":"records"},patch)]
def cases(i,r):
    def points():return [dict(key=r.choice("ab"),at=r.choice([MIN,MAX,-1,0,1])) for _ in range(10)]
    if i==0:return dict(points=points(),ranges=[dict(key=r.choice("ab"),**dict(zip(["start","end"],sorted(r.sample([MIN,MAX,-1,0,1],2))))) for _ in range(8)])
    if i==1:return dict(left=points(),right=points(),tolerance=r.choice([0,1,MAX]))
    if i==2:
        def row():return {k:r.choice([None,False,0,"0"]) for k in "ab" if r.randrange(2)}
        return dict(rows=[row() for _ in range(10)],templates=[row() for _ in range(7)])
    if i==3:return dict(rows=[dict(x=r.randrange(-2,4),y=r.randrange(-2,4)) for _ in range(12)],rules=[dict(name="A",conditions=[dict(field="x",min=-1,max=1),dict(field="y",min=0,max=2)]),dict(name="B",conditions=[dict(field="x",min=0,max=2)])])
    if i==4:return dict(left=[dict(tags=r.sample(list("abcd"),r.randrange(0,5))) for _ in range(6)],right=[dict(tags=r.sample(list("abcd"),r.randrange(0,5))) for _ in range(5)],numerator=r.randrange(0,4),denominator=3)
    base=[dict(id=k,x=r.choice([None,False,0,"0"])) for k in "abc"]
    working={r["id"]:dict(r) for r in base};patches=[]
    for _ in range(12):
        k=r.choice("abc");row=working[k];before=dict(present="x" in row,value=row.get("x"))
        after=dict(present=bool(r.randrange(2)),value=None)
        if after["present"]:after["value"]=r.choice([None,False,0,"0"]);row["x"]=after["value"]
        else:row.pop("x",None)
        patches.append(dict(key=k,field="x",before=before,after=after))
    return dict(base=base,key_field="id",patches=patches)
BAD=[
 dict(points=[],ranges=[dict(key="a",start=1,end=0)]),
 dict(left=[],right=[],tolerance=-1),
 dict(rows=[],templates=[dict(x=[])]),
 dict(rows=[{}],rules=[dict(name="A",conditions=[dict(field="x",min=0,max=1)])]),
 dict(left=[dict(tags=["a","a"])],right=[],numerator=1,denominator=2),
 dict(base=[dict(id="x",v=None)],key_field="id",patches=[dict(key="x",field="v",before=dict(present=False,value=None),after=dict(present=True,value=0))])
]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(878)
    with tempfile.TemporaryDirectory(prefix="wave13-proof-") as tmp:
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
