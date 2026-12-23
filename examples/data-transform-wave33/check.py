"""Independent synthetic grouped delta, reference block, interval and row contract oracle."""
import argparse
import hashlib
import json
from pathlib import Path
import random
import subprocess
import tempfile
MIN,MAX=-(1<<63),(1<<63)-1
def encode(d):
    rows=d['rows']
    return [dict(key=x['key'],delta=str(x['value']-next((y['value'] for y in rows[:i][::-1] if y['key']==x['key']),0))) for i,x in enumerate(rows)]
def decode(d):
    rows=d['rows']
    return [dict(key=x['key'],value=sum(int(y['delta']) for y in rows[:i+1] if y['key']==x['key'])) for i,x in enumerate(rows)]
def pack(d):
    values=d['values'];n=d['block_size'];blocks=[values[i:i+n] for i in range(0,len(values),n)]
    return [dict(base=min(xs),offsets=[str(x-min(xs)) for x in xs]) for xs in blocks]
def unpack(d):
    return [b['base']+int(x) for b in d['blocks'] for x in b['offsets']]
# Exact endpoint-order taxonomy independently keyed by rank pattern, independent of magnitudes.
patterns={}
for name,seq in [('before',(0,1,2,3)),('meets',(0,1,1,2)),('overlaps',(0,2,1,3)),('starts',(0,1,0,2)),('during',(1,2,0,3)),('finishes',(1,2,0,2)),('equal',(0,1,0,1))]:
    patterns[seq]=name
    if name!='equal': patterns[seq[2:]+seq[:2]]=dict(before='after',meets='met_by',overlaps='overlapped_by',starts='started_by',during='contains',finishes='finished_by')[name]
def intervals(d):
    out=[]
    for i,row in enumerate(d['pairs']):
        a=[row[k] for k in ('left_start','left_end','right_start','right_end')];sorted_unique=sorted(set(a))
        out.append(dict(ordinal=i,relation=patterns[tuple(sorted_unique.index(x) for x in a)]))
    return out
def partition(d):
    import operator
    cmp={'lt':operator.lt,'le':operator.le,'eq':operator.eq,'ne':operator.ne,'ge':operator.ge,'gt':operator.gt}
    failures=[(i,row,[j for j,r in enumerate(d['rules']) if not cmp[r['op']](row[r['left']],row[r['right']])]) for i,row in enumerate(d['rows'])]
    return dict(accepted=[row for _,row,bad in failures if not bad],rejected=[dict(ordinal=i,row=row,failed_rules=bad) for i,row,bad in failures if bad])
OPS=[
 ('records.encode_grouped_integer_deltas_int',{'rows':'records'},encode),
 ('records.decode_grouped_integer_deltas_int',{'rows':'records'},decode),
 ('records.pack_integer_reference_blocks_int',{'values':'array','block_size':'int64'},pack),
 ('records.unpack_integer_reference_blocks_int',{'blocks':'records'},unpack),
 ('records.classify_interval_pairs_int',{'pairs':'records'},intervals),
 ('records.partition_integer_field_constraints',{'rows':'records','rules':'records'},partition)]
def cases(i,r):
    nums=[MIN,MAX,-2,-1,0,1,2]
    if i<2:
        rows=[dict(key=r.choice(['a','b','é','é']),value=r.choice(nums)) for _ in range(r.randrange(25))]
        return dict(rows=rows if i==0 else encode(dict(rows=rows)))
    if i<4:
        d=dict(values=[r.choice(nums) for _ in range(r.randrange(40))],block_size=r.randrange(1,9))
        return d if i==2 else dict(blocks=pack(d))
    if i==4:
        a=[]
        for _ in range(25):
            l,r1=sorted(r.sample(nums,2));q,s=sorted(r.sample(nums,2));a.append(dict(left_start=l,left_end=r1,right_start=q,right_end=s))
        return dict(pairs=a)
    return dict(rows=[dict(x=r.choice(nums),y=r.choice(nums),z=r.choice(nums),note='preserved') for _ in range(r.randrange(20))],rules=[dict(left=r.choice('xyz'),right=r.choice('xyz'),op=r.choice(['lt','le','eq','ne','ge','gt'])) for _ in range(r.randrange(1,5))])
BAD=[dict(rows=[dict(key='a',value=False)]),dict(rows=[dict(key='a',delta='01')]),dict(values=[True],block_size=1),dict(blocks=[dict(base=0,offsets=['1'])]),dict(pairs=[dict(left_start=1,left_end=1,right_start=0,right_end=2)]),dict(rows=[dict(x=1)],rules=[dict(left='x',right='y',op='lt')])]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(1478)
    with tempfile.TemporaryDirectory(prefix="wave33-proof-") as tmp:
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
