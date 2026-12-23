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
def segments(rows):
    for k in sorted({x['key'] for x in rows}):
        ticks=sorted({r[f] for r in rows if r['key']==k for f in ['start','end']})
        for a,b in zip(ticks,ticks[1:]):
            active=[i for i,r in enumerate(rows) if r['key']==k and r['start']<=a<r['end']]
            if active:yield k,a,b,active
def sweep(d):
    return [dict(key=k,start=a,end=b,ordinals=active) for k,a,b,active in segments(d['intervals'])]
def overlay(d):
    rows=d['intervals'];out=[]
    for k,a,b,active in segments(rows):
        p=max(rows[i]['priority'] for i in active);top=[i for i in active if rows[i]['priority']==p]
        out.append(dict(key=k,start=a,end=b,winner_ordinal=top[0] if len(top)==1 else None,priority=p,top_count=len(top)))
    return out
def fulljoin(d):
    n=len(d['left']);return [dict(key=k,start=a,end=b,left_ordinal=next((i for i in active if i<n),None),right_ordinal=next((i-n for i in active if i>=n),None)) for k,a,b,active in segments(d['left']+d['right'])]
def patterns(d):
    from itertools import combinations
    rows=d['rows'];out=[];pattern=d['pattern']
    for i,x in enumerate(rows):
        if x['token']!=pattern[0]:continue
        pool=[j for j in range(i+1,len(rows)) if rows[j]['key']==x['key']]
        for rest in combinations(pool,len(pattern)-1):
            ids=(i,)+rest;xs=[rows[j] for j in ids]
            if [x['token'] for x in xs]==pattern and xs[-1]['at']-xs[0]['at']<=d['max_span'] and all(b['at']-a['at']<=d['max_gap'] for a,b in zip(xs,xs[1:])):
                out.append(dict(key=x['key'],ordinals=list(ids)));break
    return out
def weighted(d):
    rows=d['intervals'];out=[]
    for k,v in dict.fromkeys((r['key'],canonical(r['value'])) for r in rows):
        g=[r for r in rows if r['key']==k and canonical(r['value'])==v]
        out.append(dict(key=k,value=json.loads(v),duration=str(sum(r['end']-r['start'] for r in g)),interval_count=len(g)))
    return out
def fsm(d):
    table={(r['state'],r['event']):r['next'] for r in d['transitions']};states={};out=[]
    for i,r in enumerate(d['rows']):
        old=states.get(r['key'],d['initial']);new=table[old,r['event']];states[r['key']]=new
        out.append(dict(ordinal=i,key=r['key'],before=old,after=new,changed=old!=new))
    return out
OPS=[
 ('records.sweep_keyed_interval_memberships_int',{'intervals':'records'},sweep),
 ('records.overlay_keyed_interval_priorities_int',{'intervals':'records'},overlay),
 ('records.full_join_keyed_interval_timelines_int',{'left':'records','right':'records'},fulljoin),
 ('records.match_keyed_timed_event_patterns_int',{'rows':'records','pattern':'array','max_gap':'int64','max_span':'int64'},patterns),
 ('records.group_time_weighted_categories_int',{'intervals':'records'},weighted),
 ('records.fold_grouped_state_machine',{'rows':'records','transitions':'records','initial':'string'},fsm)]
def cases(i,r):
    ticks=[MIN,-2,-1,0,1,2,MAX]
    def any_intervals():return [dict(key=r.choice('abc'),**dict(zip(['start','end'],sorted(r.sample(ticks,2))))) for _ in range(r.randrange(15))]
    def disjoint():
        rows=[dict(key=k,start=a,end=b) for k in 'abc' for a,b in zip(ticks,ticks[1:]) if r.randrange(2)];r.shuffle(rows);return rows
    if i==0:return dict(intervals=any_intervals())
    if i==1:return dict(intervals=[dict(x,priority=r.choice([MIN,MAX,-1,0,1])) for x in any_intervals()])
    if i==2:return dict(left=disjoint(),right=disjoint())
    if i==3:return dict(rows=[dict(key=k,at=t,token=r.choice('xyz')) for t in ticks for k in 'ab' if r.randrange(2)],pattern=[r.choice('xyz') for _ in range(r.randrange(1,4))],max_gap=r.choice([0,1,2,MAX]),max_span=r.choice([0,1,4,MAX]))
    if i==4:return dict(intervals=[dict(x,value=r.choice([None,False,0,True,1,'x'])) for x in disjoint()])
    states=['a','b','c'];events=['x','y'];return dict(rows=[dict(key=r.choice('abc'),event=r.choice(events)) for _ in range(20)],transitions=[dict(state=s,event=e,next=r.choice(states)) for s in states for e in events],initial=r.choice(states))
a=dict(key='a',start=0,end=2)
BAD=[
 dict(intervals=[dict(key='a',start=1,end=1)]),
 dict(intervals=[a]),
 dict(left=[a,a],right=[]),
 dict(rows=[],pattern=[],max_gap=0,max_span=0),
 dict(intervals=[dict(a,value=None),dict(a,value=False)]),
 dict(rows=[dict(key='a',event='go')],transitions=[],initial='idle')]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(1298)
    with tempfile.TemporaryDirectory(prefix="wave28-proof-") as tmp:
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
