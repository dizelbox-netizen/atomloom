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
def presence(d):
    obs={(x['key'],x['at']) for x in d['observed']}
    return [dict(key=k,at=s['at'],status='present' if (k,s['at']) in obs else 'absent' if s['complete'] else 'unknown') for s in d['snapshots'] for k in d['keys']]
def status(d):return {(r['key'],r['at']):r['status'] for r in d['rows']}
def spells(d):
    from itertools import groupby
    m=status(d);ticks=d['ticks'];out=[]
    for k in d['keys']:
        for s,g in groupby(range(len(ticks)),key=lambda i:m[k,ticks[i]]):
            g=list(g)
            if s=='present':
                stop=g[-1]+1;out.append(dict(key=k,start=ticks[g[0]],end=ticks[stop] if stop<len(ticks) else d['end'],present_count=len(g),boundary=m[k,ticks[stop]] if stop<len(ticks) else 'horizon'))
    return out
def transitions(d):
    from collections import Counter
    m=status(d);out=[]
    for a,b in zip(d['ticks'],d['ticks'][1:]):
        c=Counter((m[k,a],m[k,b]) for k in d['keys'])
        out.append(dict(before=a,after=b,gained=c['absent','present'],lost=c['present','absent'],retained=c['present','present'],absent=c['absent','absent'],unknown=sum(n for (x,y),n in c.items() if 'unknown' in (x,y))))
    return out
def cohorts(d):
    from collections import Counter
    m=status(d);groups={}
    for k in d['keys']:
        first=next((t for t in d['ticks'] if m[k,t]=='present'),None)
        if first is not None:groups.setdefault(first,[]).append(k)
    out=[]
    for t,ks in sorted(groups.items()):
        for a in d['ticks']:
            if a<t:continue
            c=Counter(m[k,a] for k in ks)
            out.append(dict(cohort=t,at=a,cohort_size=len(ks),present=c['present'],absent=c['absent'],unknown=c['unknown']))
    return out
def align(d):
    a,b=d['before'],d['after'];out=[]
    for i,k in enumerate(a):
        j=b.index(k) if k in b else None
        out.append(dict(key=k,before=i,after=j,status='removed' if j is None else 'unchanged' if i==j else 'moved'))
    return out+[dict(key=k,before=None,after=j,status='added') for j,k in enumerate(b) if k not in a]
def reorder(d):
    from itertools import combinations
    a,b=d['before'],d['after'];p=[a.index(k) for k in b]
    # Exhaustively enumerate increasing subsequences; among maximum length choose smallest reversed value tuple.
    valid=[seq for n in range(len(p)+1) for seq in combinations(p,n) if list(seq)==sorted(seq)]
    best=min(valid,key=lambda s:(-len(s),tuple(reversed(s))))
    kept=[a[i] for i in best];current=list(a);moves=[]
    for i,k in reversed(list(enumerate(b))):
        if k in kept:continue
        f=current.index(k);current.pop(f);t=current.index(b[i+1]) if i+1<len(b) else len(current);current.insert(t,k);moves.append(dict(key=k,**{'from':f,'to':t}))
    assert current==b and len(moves)==len(a)-len(best)
    return dict(moves=moves,kept=kept)
OPS=[
 ('records.materialize_snapshot_presence_int',{'keys':'array','snapshots':'records','observed':'records'},presence),
 ('records.extract_presence_spell_windows_int',{'keys':'array','ticks':'array','rows':'records','end':'int64'},spells),
 ('records.count_snapshot_presence_transitions_int',{'keys':'array','ticks':'array','rows':'records'},transitions),
 ('records.build_observed_presence_cohorts_int',{'keys':'array','ticks':'array','rows':'records'},cohorts),
 ('records.align_ranked_list_positions',{'before':'array','after':'array'},align),
 ('records.plan_keyed_rank_reorder',{'before':'array','after':'array'},reorder)]
def cases(i,r):
    if i<=3:
        keys=r.sample(list('abcde'),r.randrange(1,6));ticks=sorted(r.sample([MIN,-2,-1,0,1,2,MAX-1],r.randrange(1,8)))
        d=dict(keys=keys,snapshots=[dict(at=t,complete=r.choice([True,False])) for t in ticks],observed=[dict(key=k,at=t) for t in ticks for k in keys if r.randrange(2)])
        r.shuffle(d['observed'])
        if i==0:return d
        x=dict(keys=keys,ticks=ticks,rows=presence(d))
        if i==1:x['end']=MAX
        return x
    a=r.sample(list('abcdefgh'),r.randrange(9));b=r.sample(list('abcdefgh') if i==4 else a,r.randrange(9) if i==4 else len(a))
    return dict(before=a,after=b)
BAD=[
 dict(keys=['a'],snapshots=[dict(at=1,complete=True)],observed=[dict(key='b',at=1)]),
 dict(keys=['a'],ticks=[1],rows=[dict(key='a',at=1,status='present')],end=1),
 dict(keys=['a'],ticks=[1],rows=[]),
 dict(keys=['a'],ticks=[1],rows=[dict(key='a',at=1,status='sold')]),
 dict(before=['a','a'],after=[]),
 dict(before=['a'],after=['b'])]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(1238)
    with tempfile.TemporaryDirectory(prefix="wave26-proof-") as tmp:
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
