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
def overlaps(d):
    return [dict(left_ordinal=i,right_ordinal=j,start=max(x['start'],y['start']),end=min(x['end'],y['end'])) for i,x in enumerate(d['left']) for j,y in enumerate(d['right']) if x['key']==y['key'] and max(x['start'],y['start'])<min(x['end'],y['end'])]
def subtract(d):
    out=[]
    for i,x in enumerate(d['candidates']):
        b=[y for y in d['blockers'] if y['key']==x['key'] and y['start']<x['end'] and x['start']<y['end']]
        edges=sorted({x['start'],x['end']}|{max(x['start'],y['start']) for y in b}|{min(x['end'],y['end']) for y in b})
        for a,z in zip(edges,edges[1:]):
            if any(y['start']<=a<y['end'] for y in b):continue
            if out and out[-1]['candidate_ordinal']==i and out[-1]['end']==a:out[-1]['end']=z
            else:out.append(dict(candidate_ordinal=i,start=a,end=z))
    return out
def lanes(d):
    rows=d['intervals'];out=[None]*len(rows)
    for i in sorted(range(len(rows)),key=lambda i:(rows[i]['key'],rows[i]['start'],i)):
        x=rows[i];busy={out[j]['lane'] for j,y in enumerate(rows) if out[j] is not None and y['key']==x['key'] and y['end']>x['start']}
        lane=next(k for k in range(len(rows)) if k not in busy)
        out[i]=dict(ordinal=i,lane=lane)
    return out
def hysteresis(d):
    out=[]
    def state(history):
        return next((r[d['value_field']]>=d['high'] for r in reversed(history) if r[d['value_field']]<=d['low'] or r[d['value_field']]>=d['high']),d['initial'])
    for i,x in enumerate(d['rows']):
        old=[r for r in d['rows'][:i] if r[d['group_field']]==x[d['group_field']]]
        before=state(old);after=state(old+[x]);out.append(dict(ordinal=i,active=after,changed=before!=after))
    return out
def transition(d):
    out=[]
    for i,x in enumerate(d['rows']):
        prev=[(j,y) for j,y in enumerate(d['rows'][:i]) if x[d['group_field']]==y[d['group_field']]]
        if prev:
            j,y=prev[-1];a,b=y[d['value_field']],x[d['value_field']]
            if canonical(a)!=canonical(b):out.append(dict(key=x[d['group_field']],before_ordinal=j,after_ordinal=i,before=a,after=b))
    return out
def runs(d):
    from itertools import groupby
    rows=d['rows'];out=[]
    for k in sorted(set(x[d['group_field']] for x in rows)):
        seq=[(i,x[d['value_field']]) for i,x in enumerate(rows) if x[d['group_field']]==k]
        for _,grp in groupby(seq,key=lambda x:canonical(x[1])):
            g=list(grp);out.append(dict(key=k,value=g[0][1],ordinals=[i for i,_ in g]))
    return sorted(out,key=lambda r:r['ordinals'][0])
OPS=[
 ('records.match_keyed_interval_overlaps_int',{'left':'records','right':'records'},overlaps),
 ('records.subtract_keyed_intervals_int',{'candidates':'records','blockers':'records'},subtract),
 ('records.assign_interval_lanes_int',{'intervals':'records'},lanes),
 ('records.group_hysteresis_int',{'rows':'records','group_field':'string','value_field':'string','low':'int64','high':'int64','initial':'bool'},hysteresis),
 ('records.group_value_transition_pairs',{'rows':'records','group_field':'string','value_field':'string'},transition),
 ('records.group_materialize_value_runs',{'rows':'records','group_field':'string','value_field':'string'},runs)]
def cases(i,r):
    def intervals():return [dict(key=r.choice('abc'),**dict(zip(['start','end'],sorted(r.sample([MIN,MAX,-2,-1,0,1,2],2))))) for _ in range(r.randrange(15))]
    if i==0:return dict(left=intervals(),right=intervals())
    if i==1:return dict(candidates=intervals(),blockers=intervals())
    if i==2:return dict(intervals=intervals())
    vals=[MIN,MAX,-1,0,1] if i==3 else [None,False,0,True,1,'0',MIN,MAX]
    d=dict(rows=[dict(g=r.choice('abc'),v=r.choice(vals)) for _ in range(20)],group_field='g',value_field='v')
    if i==3:d.update(low=-1,high=1,initial=r.choice([True,False]))
    return d
BAD=[
 dict(left=[dict(key='x',start=1,end=1)],right=[]),
 dict(candidates=[],blockers=[dict(key='x',start=1,end=1)]),
 dict(intervals=[dict(key='x',start=1,end=1)]),
 dict(rows=[],group_field='g',value_field='v',low=1,high=1,initial=False),
 dict(rows=[dict(g='a')],group_field='g',value_field='v'),
 dict(rows=[dict(g='a')],group_field='g',value_field='v')]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(968)
    with tempfile.TemporaryDirectory(prefix="wave16-proof-") as tmp:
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
