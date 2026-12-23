"""Independent synthetic oracle for six row-payload transformations."""
import argparse
import hashlib
import json
from pathlib import Path
import random
import subprocess
import tempfile
MIN,MAX=-(1<<63),(1<<63)-1
def materialize(d):
    return [dict(**p,left=None if p["left_ordinal"] is None else d["left"][p["left_ordinal"]],
                 right=None if p["right_ordinal"] is None else d["right"][p["right_ordinal"]]) for p in d["pairs"]]
def equal(x,y):
    return type(x)==type(y) and x==y
def factor(d):
    r=d["rows"];shared={k:v for k,v in r[0].items() if all(k in row and equal(row[k],v) for row in r)} if r else {}
    return dict(shared=shared,residual=[{k:v for k,v in row.items() if k not in shared} for row in r])
def top(d):
    rows=d["rows"];g=d["group_field"];s=d["score_field"];out=[]
    for key in sorted({r[g] for r in rows}):
        for rank,(i,r) in enumerate(sorted(((i,r) for i,r in enumerate(rows) if r[g]==key),key=lambda x:(-x[1][s],x[0]))[:d["limit"]],1):
            out.append(dict(group=key,rank=rank,ordinal=i,row=r))
    return out
def interleave(d):
    return [dict(source=b["source"],ordinal=i,row=b["rows"][i]) for i in range(max([len(b["rows"]) for b in d["batches"]]+[0])) for b in d["batches"] if i<len(b["rows"])]
def merge(d):
    return [dict(run_ordinal=i,row_ordinal=j,row=r) for i,j,r in sorted(((i,j,r) for i,run in enumerate(d["runs"]) for j,r in enumerate(run)),key=lambda x:(x[2][d["field"]],x[0],x[1]))]
def nest(d):
    p,c=d["parents"],d["children"];pk,ck=d["parent_key"],d["child_key"]
    return dict(parents=[dict(ordinal=i,row=r,children=[dict(ordinal=j,row=x) for j,x in enumerate(c) if x[ck]==r[pk]]) for i,r in enumerate(p)],
                orphans=[dict(ordinal=j,row=x) for j,x in enumerate(c) if not any(r[pk]==x[ck] for r in p)])
OPS=[
 ("records.materialize_ordinal_alignment",{"left":"records","right":"records","pairs":"records"},materialize),
 ("records.factor_common_fields",{"rows":"records"},factor),
 ("records.top_per_group_int",{"rows":"records","group_field":"string","score_field":"string","limit":"int64"},top),
 ("records.interleave_batches",{"batches":"records"},interleave),
 ("records.merge_sorted_runs_int",{"runs":"array","field":"string"},merge),
 ("records.nest_children_by_key",{"parents":"records","children":"records","parent_key":"string","child_key":"string"},nest)]
def cases(i,r):
    def rows(n):return [dict(x=r.choice([None,False,0,"0"]),j=j) for j in range(n)]
    if i==0:
        a,b=rows(r.randrange(0,10)),rows(r.randrange(0,10));la=list(range(len(a)));rb=list(range(len(b)));r.shuffle(la);r.shuffle(rb)
        pairs=[dict(left_ordinal=la[j] if j<len(la) else None,right_ordinal=rb[j] if j<len(rb) else None) for j in range(max(len(la),len(rb)))];r.shuffle(pairs)
        return dict(left=a,right=b,pairs=pairs)
    if i==1:return dict(rows=[{k:r.choice([None,False,0,"0"]) for k in "abc" if r.randrange(3)} for _ in range(r.randrange(0,10))])
    if i==2:return dict(rows=[dict(g=r.choice("abc"),s=r.choice([MIN,MAX,0,1]),j=i) for i in range(15)],group_field="g",score_field="s",limit=r.randrange(1,5))
    if i==3:return dict(batches=[dict(source=k,rows=rows(r.randrange(0,6))) for k in "abc" if r.randrange(3)])
    if i==4:return dict(runs=[sorted([dict(score=r.choice([MIN,MAX,0,1]),j=j) for j in range(r.randrange(0,10))],key=lambda x:x["score"]) for _ in range(5)],field="score")
    return dict(parents=[dict(id=k) for k in "abc" if r.randrange(3)],children=[dict(parent=r.choice("abcd"),j=j) for j in range(10)],parent_key="id",child_key="parent")
BAD=[
 dict(left=[{}],right=[],pairs=[]),dict(rows=[None]),
 dict(rows=[dict(g="a",s=True)],group_field="g",score_field="s",limit=1),
 dict(batches=[dict(source="a",rows=[]),dict(source="a",rows=[])]),
 dict(runs=[[dict(x=1),dict(x=0)]],field="x"),
 dict(parents=[dict(id="a"),dict(id="a")],children=[],parent_key="id",child_key="parent")
]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(667)
    with tempfile.TemporaryDirectory(prefix="wave6-proof-") as tmp:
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
