"""Independent deterministic oracle for six transformation atoms."""
import argparse
import hashlib
import itertools
import json
from pathlib import Path
import random
import subprocess
import tempfile
MIN,MAX=-(1<<63),(1<<63)-1
def grid(d):
    dims=d["dimensions"]
    return [dict(zip([x["name"] for x in dims],combo)) for combo in itertools.product(*(x["values"] for x in dims))]
def merge(d):
    return [dict(key=k,fields={f:v for row in d["rows"] if row["key"]==k for f,v in row["fields"].items()}) for k in sorted({r["key"] for r in d["rows"]})]
def sequence(d):
    m={r["sequence"]:r["payload"] for r in d["rows"]}
    return [dict(sequence=i,present=i in m,payload=m.get(i)) for i in range(d["first"],d["last"]+1)]
def explode(d):
    out=[]
    for i,r in enumerate(d["rows"]):
        for j,v in enumerate(zip(*(r[f] for f in d["fields"]))):
            out.append(dict(row_ordinal=i,element_ordinal=j,values=dict(zip(d["fields"],v))))
    return out
def scatter(d):
    m={r["ordinal"]:r["value"] for r in d["rows"]}
    return [dict(ordinal=i,present=i in m,value=m.get(i)) for i in range(d["size"])]
def split(d):
    out=[]
    for i,r in enumerate(d["intervals"]):
        ends=[r["start"]]+[b for b in d["boundaries"] if r["start"]<b<r["end"]]+[r["end"]]
        out.extend(dict(interval_ordinal=i,piece=j,start=a,end=b) for j,(a,b) in enumerate(zip(ends,ends[1:])))
    return out
OPS=[
 ("records.cartesian_dimensions",{"dimensions":"records"},grid),
 ("records.merge_sparse_fragments",{"rows":"records"},merge),
 ("records.materialize_sequence_grid_int",{"first":"int64","last":"int64","rows":"records"},sequence),
 ("records.explode_parallel_arrays",{"rows":"records","fields":"array"},explode),
 ("records.scatter_by_ordinal",{"rows":"records","size":"int64"},scatter),
 ("records.split_intervals_by_boundaries_int",{"intervals":"records","boundaries":"array"},split)]
def cases(i,r):
    if i==0:return dict(dimensions=[dict(name=k,values=r.sample([None,False,0,1,"","a"],r.randrange(1,5))) for k in "xyz"])
    if i==1:
        canon={k:{f:r.choice([None,False,0,"0",{"x":1}]) for f in "ab"} for k in "xyz"}
        return dict(rows=[dict(key=k,fields={f:canon[k][f] for f in "ab" if r.randrange(2)}) for k in r.choices(list(canon),k=12)])
    if i==2:
        first=r.choice([MIN,MAX-20,-10,0]);last=first+r.randrange(0,21)
        return dict(first=first,last=last,rows=[dict(sequence=x,payload=r.choice([None,False,0,"0"])) for x in range(first,last+1) if r.randrange(2)])
    if i==3:
        rows=[]
        for _ in range(8):
            n=r.randrange(0,6);rows.append(dict(a=r.choices([0,None,False],k=n),b=r.choices(["","x",None],k=n)))
        return dict(rows=rows,fields=["a","b"])
    if i==4:
        size=r.randrange(0,25);indices=list(range(size));r.shuffle(indices)
        return dict(rows=[dict(ordinal=j,value=r.choice([None,False,0,"0"])) for j in indices if r.randrange(2)],size=size)
    points=[MIN,MAX,-3,-2,-1,0,1,2,3]
    return dict(intervals=[dict(zip(["start","end"],sorted(r.sample(points,2)))) for _ in range(8)],boundaries=sorted(r.sample(points,r.randrange(len(points)+1))))
BAD=[
 dict(dimensions=[dict(name="x",values=[0,0])]),
 dict(rows=[dict(key="a",fields={"x":None}),dict(key="a",fields={"x":0})]),
 dict(first=MIN,last=MAX,rows=[]),
 dict(rows=[dict(a=[0],b=[])],fields=["a","b"]),
 dict(rows=[dict(ordinal=1,value=None)],size=1),
 dict(intervals=[],boundaries=[0,0])
]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(636)
    with tempfile.TemporaryDirectory(prefix="wave5-proof-") as tmp:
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
