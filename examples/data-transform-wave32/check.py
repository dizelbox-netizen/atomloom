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
def canonical(x):return json.dumps(x,sort_keys=True,separators=(',',':'))
def rollup(d):
    rows=d['rows'];out=[]
    for fs in d['groupings']:
        keys=[canonical([r[f] for f in fs]) for r in rows];ordered=list(dict.fromkeys(keys))
        if not fs and not rows:ordered=['[]']
        for k in ordered:
            xs=[r[d['value_field']] for r,v in zip(rows,keys) if v==k]
            out.append(dict(fields=fs,key=json.loads(k),count=len(xs),sum=str(sum(xs))))
    return out
def ratio(d):
    rows=d['rows'];out=[]
    for k in dict.fromkeys(r['key'] for r in rows):
        xs=[r for r in rows if r['key']==k];n=sum(r['numerator'] for r in xs);den=sum(r['denominator'] for r in xs);f=Fraction(n,den) if den else None
        out.append(dict(key=k,count=len(xs),numerator_sum=str(n),denominator_sum=str(den),ratio=dict(numerator=str(f.numerator),denominator=str(f.denominator)) if f is not None else None))
    return out
def distinct(d):
    rows=d['states'];return [dict(key=k,values=list(map(json.loads,dict.fromkeys(canonical(v) for r in rows if r['key']==k for v in r['values'])))) for k in dict.fromkeys(r['key'] for r in rows)]
def hist(d):
    rows=d['rows'];edges=d['edges'];out=[]
    for k in dict.fromkeys(r['key'] for r in rows):
        xs=[r['value'] for r in rows if r['key']==k]
        counts=[sum(sum(x>=v for v in edges)==i for x in xs) for i in range(len(edges)+1)]
        out.append(dict(key=k,counts=counts,total=len(xs)))
    return dict(edges=edges,states=out)
def merge(d):
    edges=d['tables'][0]['edges'];states=[s for t in d['tables'] for s in t['states']];out=[]
    for k in dict.fromkeys(r['key'] for r in states):
        xs=[r for r in states if r['key']==k];out.append(dict(key=k,counts=[sum(r['counts'][i] for r in xs) for i in range(len(edges)+1)],total=sum(r['total'] for r in xs)))
    return dict(edges=edges,states=out)
def coarsen(d):
    old=d['table']['edges'];new=d['edges'];out=[]
    # Each fine bin is identified by how many coarse edges precede its lower bound.
    idx=[0]+[sum(x>=v for v in new) for x in old]
    for s in d['table']['states']:
        out.append(dict(key=s['key'],counts=[sum(n for n,j in zip(s['counts'],idx) if j==i) for i in range(len(new)+1)],total=s['total']))
    return dict(edges=new,states=out)
OPS=[
 ('records.rollup_grouping_sets_int',{'rows':'records','groupings':'array','value_field':'string'},rollup),
 ('records.group_ratio_of_sums_int',{'rows':'records'},ratio),
 ('records.merge_group_distinct_states',{'states':'records'},distinct),
 ('records.build_group_histogram_states_int',{'rows':'records','edges':'array'},hist),
 ('records.merge_group_histogram_states_int',{'tables':'array'},merge),
 ('records.coarsen_group_histogram_states_int',{'table':'object','edges':'array'},coarsen)]
def cases(i,r):
    vals=[None,False,0,True,1,'0',MIN,MAX,'ж']
    if i==0:return dict(rows=[dict(a=r.choice(vals),b=r.choice(vals),x=r.choice([MIN,MAX,-1,0,1])) for _ in range(r.randrange(20))],groupings=[['a','b'],['b'],['a'],[]],value_field='x')
    if i==1:return dict(rows=[dict(key=r.choice('abc'),numerator=r.choice([MIN,MAX,-1,0,1]),denominator=r.choice([0,1,MAX])) for _ in range(r.randrange(20))])
    if i==2:return dict(states=[dict(key=r.choice('abc'),values=r.sample(vals,r.randrange(len(vals)+1))) for _ in range(r.randrange(12))])
    xs=[dict(key=r.choice('abc'),value=r.choice([MIN,MAX,-2,-1,0,1,2])) for _ in range(r.randrange(30))]
    edges=sorted(r.sample([MIN,MAX,-2,-1,0,1,2],r.randrange(8)))
    if i==3:return dict(rows=xs,edges=edges)
    if i==4:return dict(tables=[hist(dict(rows=xs[::2],edges=edges)),hist(dict(rows=xs[1::2],edges=edges))])
    return dict(table=hist(dict(rows=xs,edges=edges)),edges=sorted(r.sample(edges,r.randrange(len(edges)+1))))
t=dict(edges=[0],states=[dict(key='a',counts=[1,1],total=2)])
BAD=[
 dict(rows=[dict(x=1)],groupings=[['missing']],value_field='x'),
 dict(rows=[dict(key='a',numerator=1,denominator=-1)]),
 dict(states=[dict(key='a',values=[None,None])]),
 dict(rows=[],edges=[0,0]),
 dict(tables=[t,dict(edges=[],states=[])]),
 dict(table=t,edges=[1])]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(1448)
    with tempfile.TemporaryDirectory(prefix="wave32-proof-") as tmp:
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
