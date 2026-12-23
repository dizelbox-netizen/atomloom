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
def build(d):
    rows=d['rows'];out=[]
    for k in dict.fromkeys(r['key'] for r in rows):
        xs=[r['value'] for r in rows if r['key']==k]
        out.append(dict(key=k,count=len(xs),sum=str(sum(xs)),sum_squares=str(sum(x*x for x in xs)),min=min(xs),max=max(xs)))
    return out
def merge(d):
    rows=d['states'];out=[]
    for k in dict.fromkeys(r['key'] for r in rows):
        xs=[r for r in rows if r['key']==k]
        out.append(dict(key=k,count=sum(x['count'] for x in xs),sum=str(sum(int(x['sum']) for x in xs)),sum_squares=str(sum(int(x['sum_squares']) for x in xs)),min=min(x['min'] for x in xs),max=max(x['max'] for x in xs)))
    return out
def finalize(d):
    out=[]
    for r in d['states']:
        n=r['count'];mean=Fraction(int(r['sum']),n);variance=Fraction(int(r['sum_squares']),n)-mean*mean
        out.append(dict(key=r['key'],count=n,min=r['min'],max=r['max'],mean_numerator=str(mean.numerator),mean_denominator=str(mean.denominator),variance_numerator=str(variance.numerator),variance_denominator=str(variance.denominator)))
    return out
def freq(d):
    rows=d['rows'];keys=[(r['key'],canonical(r['value'])) for r in rows]
    return [dict(key=k,value=json.loads(v),count=sum(r['count'] for r,p in zip(rows,keys) if p==(k,v))) for k,v in dict.fromkeys(keys)]
def costs(d):
    rows=d['rows'];return [(k,sum(x['cost'] for x in rows if x['key']==k),[i for i,x in enumerate(rows) if x['key']==k]) for k in dict.fromkeys(x['key'] for x in rows)]
def shards(d):
    out=[]
    for k,c,ords in sorted(costs(d),key=lambda x:(-x[1],x[2][0])):
        shard=min(range(d['shard_count']),key=lambda s:sum(int(x['cost']) for x in out if x['shard']==s))
        load=c+sum(int(x['cost']) for x in out if x['shard']==shard)
        out.append(dict(key=k,shard=shard,cost=str(c),load_after=str(load),ordinals=ords))
    return out
def batches(d):
    g=costs(d);out=[];start=0
    while start<len(g):
        end=max(i for i in range(start+1,len(g)+1) if sum(x[1] for x in g[start:i])<=d['capacity'])
        xs=g[start:end];out.append(dict(batch=len(out),cost=sum(x[1] for x in xs),keys=[x[0] for x in xs],ordinals=[i for x in xs for i in x[2]]));start=end
    return out
OPS=[
 ('records.build_group_moment_states_int',{'rows':'records'},build),
 ('records.merge_group_moment_states_int',{'states':'records'},merge),
 ('records.finalize_group_moment_states_int',{'states':'records'},finalize),
 ('records.merge_group_frequency_tables_int',{'rows':'records'},freq),
 ('records.assign_cost_balanced_group_shards_int',{'rows':'records','shard_count':'int64'},shards),
 ('records.plan_atomic_group_batches_int',{'rows':'records','capacity':'int64'},batches)]
def cases(i,r):
    if i<=2:
        rows=[dict(key=r.choice('abcd'),value=r.choice([MIN,MAX,-3,-1,0,1,4])) for _ in range(r.randrange(20))]
        if i==0:return dict(rows=rows)
        if i==1:
            states=build(dict(rows=rows[::2]))+build(dict(rows=rows[1::2]));r.shuffle(states);return dict(states=states)
        return dict(states=build(dict(rows=rows)))
    if i==3:return dict(rows=[dict(key=r.choice('abc'),value=r.choice([None,False,0,True,1,MAX,'0']),count=r.randrange(1,20)) for _ in range(20)])
    d=dict(rows=[dict(key=r.choice('abcd'),cost=r.choice([0,1,2,MAX] if i==4 else [0,1,2,3])) for _ in range(r.randrange(20))])
    if i==4:d['shard_count']=r.randrange(1,5)
    else:d['capacity']=max([1]+[x[1] for x in costs(d)])+r.randrange(5)
    return d
bad=dict(key='a',count=1,sum='01',sum_squares='1',min=1,max=1)
BAD=[
 dict(rows=[dict(key='a',value=True)]),
 dict(states=[bad]),dict(states=[bad]),
 dict(rows=[dict(key='a',value=None,count=0)]),
 dict(rows=[dict(key='a',cost=-1)],shard_count=1),
 dict(rows=[dict(key='a',cost=2)],capacity=1)]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(1118)
    with tempfile.TemporaryDirectory(prefix="wave22-proof-") as tmp:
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
