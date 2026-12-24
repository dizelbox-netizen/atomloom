"""Independent synthetic vector-clock evidence and delivery-plan oracle."""
import argparse
from collections import Counter
import hashlib
import json
from pathlib import Path
import random
import subprocess
import tempfile
MAX=(1<<63)-1
def relation(a,b):
    aa,bb=zip(*[(a.get(k,0),b.get(k,0)) for k in set(a)|set(b)]) if a or b else ([],[])
    le=all(x<=y for x,y in zip(aa,bb));ge=all(x>=y for x,y in zip(aa,bb))
    return 'equal' if le and ge else 'before' if le else 'after' if ge else 'concurrent'
def compare(d):return [dict(ordinal=i,relation=relation(p['left'],p['right'])) for i,p in enumerate(d['pairs'])]
def merge(d):
    return {k:max(v.get(k,0) for v in d['vectors']) for k in set().union(*d['vectors'])}
def replay(d):
    # Build explicit transitive ancestry sets rather than propagating counters.
    history=[];last={};sent={};out=[]
    for i,r in enumerate(d['events']):
        actor=r['actor'];anc={i}
        if actor in last:anc|=history[last[actor]]
        if r['kind']=='receive':anc|=history[sent[r['message']]]
        history.append(anc);last[actor]=i
        if r['kind']=='send':sent[r['message']]=i
        out.append(dict(ordinal=i,actor=actor,clock=dict(Counter(d['events'][j]['actor'] for j in anc))))
    return out
def maximal(d):
    return [r for r in d['rows'] if not any(q['key']==r['key'] and relation(r['clock'],q['clock'])=='before' for q in d['rows'])]
def missing(v,f):
    req={k:n-(k==v['actor']) for k,n in v['clock'].items()}
    return [dict(actor=k,required=n,available=f.get(k,0)) for k,n in sorted(req.items()) if n>f.get(k,0)]
def gaps(d):
    return [dict(ordinal=i,status='covered_counter' if v['counter']<=d['frontier'].get(v['actor'],0) else 'waiting' if missing(v,d['frontier']) else 'ready',missing=missing(v,d['frontier'])) for i,v in enumerate(d['events'])]
def plan(d):
    rows=d['events'];f=d['frontier'].copy();covered=[i for i,v in enumerate(rows) if v['counter']<=f.get(v['actor'],0)]
    remaining=set(range(len(rows)))-set(covered);batches=[]
    while remaining:
        ready=sorted(i for i in remaining if rows[i]['counter']==f.get(rows[i]['actor'],0)+1 and all(n<=f.get(k,0) for k,n in rows[i]['clock'].items() if k!=rows[i]['actor']))
        if not ready:break
        batches.append(ready);remaining-=set(ready)
        f.update({rows[i]['actor']:rows[i]['counter'] for i in ready})
    return dict(batches=batches,covered=covered,blocked=[dict(ordinal=i,missing=missing(rows[i],f)) for i in sorted(remaining)],frontier=f)
OPS=[
 ('records.compare_version_vector_pairs_int',{'pairs':'records'},compare),
 ('records.merge_version_vectors_int',{'vectors':'array'},merge),
 ('records.replay_vector_clock_events_int',{'events':'records'},replay),
 ('records.select_causally_maximal_versions_int',{'rows':'records'},maximal),
 ('records.find_version_vector_delivery_gaps_int',{'frontier':'object','events':'records'},gaps),
 ('records.plan_causal_delivery_batches_int',{'frontier':'object','events':'records'},plan)]
def cases(i,r):
    actors='abc'
    def clk():return {k:r.choice([1,2,3,MAX]) for k in r.sample(list(actors),r.randrange(4))}
    if i==0:return dict(pairs=[dict(left=clk(),right=clk()) for j in range(r.randrange(10))])
    if i==1:return dict(vectors=[clk() for j in range(r.randrange(10))])
    if i==2:
        es=[];sent=[];received=set()
        for j in range(r.randrange(20)):
            a=r.choice(actors);can=[m for m,b in sent if b!=a and (a,m) not in received];kind=r.choice(['send','local']+(['receive'] if can else []))
            if kind=='send':m=str(j);sent.append((m,a))
            elif kind=='receive':m=r.choice(can);received.add((a,m))
            else:m=''
            es.append(dict(actor=a,kind=kind,message=m))
        return dict(events=es)
    if i==3:return dict(rows=[dict(key=r.choice('xy'),id=str(j),clock=clk(),value=dict(x=j)) for j in range(r.randrange(15))])
    f={k:r.choice([1,2,MAX]) for k in r.sample(list(actors),r.randrange(4))}
    stamps=r.sample([(a,n) for a in actors for n in (1,2,3,MAX)],r.randrange(13));rows=[dict(actor=a,counter=n,clock=clk()|{a:n}) for a,n in stamps]
    return dict(frontier=f,events=rows)
BAD=[dict(pairs=[dict(left={'a':0},right={})]),dict(vectors=[{'a':False}]),dict(events=[dict(actor='a',kind='receive',message='missing')]),dict(rows=[dict(key='k',id='x',clock={},value=1),dict(key='k',id='x',clock={},value=2)]),dict(frontier={},events=[dict(actor='a',counter=1,clock={'a':2})]),dict(frontier={},events=[dict(actor='a',counter=1,clock={'a':1})]*2)]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(1748)
    with tempfile.TemporaryDirectory(prefix="wave42-proof-") as tmp:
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
