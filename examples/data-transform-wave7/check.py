"""Independent synthetic oracle for seven deterministic data transforms."""
import argparse
import hashlib
import itertools
import json
from pathlib import Path
import random
import subprocess
import tempfile
MIN,MAX=-(1<<63),(1<<63)-1
def gather(d):
    return [dict(draw_ordinal=i,source_ordinal=j,row=d["rows"][j]) for i,j in enumerate(d["ordinals"])]
def partition(d):
    return dict(selected=[dict(ordinal=i,row=r) for i,r in enumerate(d["rows"]) if d["mask"][i]],rejected=[dict(ordinal=i,row=r) for i,r in enumerate(d["rows"]) if not d["mask"][i]])
def compress(d):
    return [dict(count=len(list(g)),row=json.loads(k)) for k,g in itertools.groupby(d["rows"],key=lambda r:json.dumps(r,sort_keys=True,separators=(",",":")))]
def expand(d):
    return [r["row"] for r in d["runs"] for _ in range(r["count"])]
def buckets(d):
    cuts=[None]+d["boundaries"]+[None];out=[]
    for i,(a,b) in enumerate(zip(cuts,cuts[1:])):
        out.append(dict(bucket=i,start=a,end=b,rows=[dict(ordinal=j,row=r) for j,r in enumerate(d["rows"]) if (a is None or a<=r[d["field"]]) and (b is None or r[d["field"]]<b)]))
    return out
def columns(d):
    return dict(row_count=len(d["rows"]),columns=[dict(field=f,ordinals=[i for i,r in enumerate(d["rows"]) if f in r],values=[r[f] for r in d["rows"] if f in r]) for f in d["fields"]])
def from_columns(d):
    t=d["table"];return [{c["field"]:c["values"][c["ordinals"].index(i)] for c in t["columns"] if i in c["ordinals"]} for i in range(t["row_count"])]
OPS=[
 ("records.gather_ordinal_plan",{"rows":"records","ordinals":"array"},gather),
 ("records.partition_ordinal_mask",{"rows":"records","mask":"array"},partition),
 ("records.compress_equal_runs",{"rows":"records"},compress),
 ("records.expand_equal_runs",{"runs":"records"},expand),
 ("records.partition_by_time_boundaries_int",{"rows":"records","field":"string","boundaries":"array"},buckets),
 ("records.to_sparse_columns",{"rows":"records","fields":"array"},columns),
 ("records.from_sparse_columns",{"table":"object"},from_columns)]
def cases(i,r):
    rows=[r.choice([{},{"x":None},{"x":False},{"x":0},{"x":"0","y":1}]) for _ in range(r.randrange(0,20))]
    if i==0:return dict(rows=rows,ordinals=[r.randrange(len(rows)) for _ in range(15)] if rows else [])
    if i==1:return dict(rows=rows,mask=r.choices([True,False],k=len(rows)))
    if i==2:return dict(rows=rows)
    if i==3:return dict(runs=compress(dict(rows=rows)))
    if i==4:return dict(rows=[dict(at=r.choice([MIN,MAX,-1,0,1]),x=j) for j in range(15)],field="at",boundaries=sorted(r.sample([MIN,MAX,-1,0,1],r.randrange(0,6))))
    d=dict(rows=rows,fields=r.sample(list("xyz"),r.randrange(0,4)))
    return d if i==5 else dict(table=columns(d))
BAD=[
 dict(rows=[{}],ordinals=[1]),dict(rows=[{}],mask=[0]),dict(rows=[None]),
 dict(runs=[dict(count=4097,row={})]),dict(rows=[],field="x",boundaries=[0,0]),
 dict(rows=[],fields=["x","x"]),dict(table=dict(row_count=1,columns=[dict(field="x",ordinals=[1],values=[None])]))
]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(698)
    with tempfile.TemporaryDirectory(prefix="wave7-proof-") as tmp:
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
