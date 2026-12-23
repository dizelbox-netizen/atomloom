"""Independent synthetic oracle for six inverse and relational transforms."""
import argparse
import hashlib
import json
from pathlib import Path
import random
import subprocess
import tempfile
MIN,MAX=-(1<<63),(1<<63)-1
def arrays(d):
    return [{f:[r["values"][f] for r in d["rows"] if r["row_ordinal"]==i] for f in d["fields"]} for i in range(d["row_count"])]
def pieces(d):
    return [dict(start=min(x["start"] for x in d["pieces"] if x["interval_ordinal"]==i),end=max(x["end"] for x in d["pieces"] if x["interval_ordinal"]==i)) for i in sorted({x["interval_ordinal"] for x in d["pieces"]})]
def unfactor(d):
    return [{**d["data"]["shared"],**r} for r in d["data"]["residual"]]
def columns(d):
    return dict(row_count=d["tables"][0]["row_count"],columns=[c for t in d["tables"] for c in t["columns"]])
def pivot(d):
    out=[]
    for k in sorted({r["key"] for r in d["rows"]}):
        cells=[]
        for c in d["columns"]:
            v=[r["value"] for r in d["rows"] if r["key"]==k and r["column"]==c]
            cells.append(dict(column=c,count=len(v),sum=str(sum(v)) if v else None))
        out.append(dict(key=k,cells=cells))
    return out
def windows(d):
    return [dict(window_ordinal=i,rows=[dict(ordinal=j,row=r) for j,r in enumerate(d["rows"]) if w["start"]<=r[d["field"]]<w["end"]]) for i,w in enumerate(d["windows"])]
OPS=[
 ("records.reassemble_parallel_arrays",{"rows":"records","row_count":"int64","fields":"array"},arrays),
 ("records.reassemble_interval_pieces_int",{"pieces":"records"},pieces),
 ("records.unfactor_common_fields",{"data":"object"},unfactor),
 ("records.merge_sparse_column_tables",{"tables":"array"},columns),
 ("records.pivot_sum_int",{"rows":"records","columns":"array"},pivot),
 ("records.select_rows_in_windows_int",{"rows":"records","field":"string","windows":"records"},windows)]
def cases(i,r):
    if i==0:
        n=r.randrange(0,8);return dict(row_count=n,fields=["a","b"],rows=[dict(row_ordinal=i,element_ordinal=j,values=dict(a=r.choice([None,False,0]),b=r.choice(["","x",None]))) for i in range(n) for j in range(r.randrange(0,5))])
    if i==1:
        out=[]
        for k in range(r.randrange(0,6)):
            cuts=sorted(r.sample([MIN,MAX,-2,-1,0,1,2],r.randrange(2,8)))
            out.extend(dict(interval_ordinal=k,piece=j,start=a,end=b) for j,(a,b) in enumerate(zip(cuts,cuts[1:])))
        return dict(pieces=out)
    if i==2:
        residual=[dict(y=r.choice([0,None,False])) for _ in range(r.randrange(1,8))]
        return dict(data=dict(shared=dict(x=r.choice([None,False,0])),residual=residual))
    if i==3:
        n=r.randrange(0,10);tables=[]
        for s in "abc":
            indices=sorted(r.sample(range(n),r.randrange(0,n+1)))
            tables.append(dict(row_count=n,columns=[dict(field=s,ordinals=indices,values=[r.choice([None,False,0]) for _ in indices])]))
        return dict(tables=tables)
    if i==4:return dict(rows=[dict(key=r.choice("ab"),column=r.choice("AB"),value=r.choice([MIN,MAX,0,-1,1])) for _ in range(12)],columns=["B","A","C"])
    return dict(rows=[dict(t=r.choice([MIN,MAX,-1,0,1]),j=j) for j in range(15)],field="t",
                windows=[dict(zip(["start","end"],sorted(r.sample([MIN,MAX,-2,-1,0,1,2],2)))) for _ in range(8)])
BAD=[
 dict(rows=[dict(row_ordinal=0,element_ordinal=1,values=dict(a=None))],row_count=1,fields=["a"]),
 dict(pieces=[dict(interval_ordinal=0,piece=1,start=0,end=1)]),
 dict(data=dict(shared=dict(a=None),residual=[dict(a=None)])),
 dict(tables=[dict(row_count=0,columns=[]),dict(row_count=1,columns=[])]),
 dict(rows=[dict(key="x",column="B",value=0)],columns=["A"]),
 dict(rows=[],field="t",windows=[dict(start=0,end=0)])]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(848)
    with tempfile.TemporaryDirectory(prefix="wave12-proof-") as tmp:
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
