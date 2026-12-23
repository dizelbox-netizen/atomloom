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
def block(d):
    out=[]
    for i,a in enumerate(d['left']):
        for j,b in enumerate(d['right']):
            passes=[]
            for p in d['passes']:
                x=[a.get(f) for f in p['left_fields']];y=[b.get(f) for f in p['right_fields']]
                if None not in x and None not in y and canonical(x)==canonical(y):passes.append(p['name'])
            if passes:out.append(dict(left_ordinal=i,right_ordinal=j,passes=passes))
    return out
def score(d):
    out=[]
    for p in d['pairs']:
        a,b=d['left'][p['left_ordinal']],d['right'][p['right_ordinal']]
        m=n=u=s=0
        for r in d['rules']:
            x,y=a.get(r['left_field']),b.get(r['right_field'])
            if x is None or y is None:u+=1
            elif canonical(x)==canonical(y):m+=1;s+=r['match_weight']
            else:n+=1;s+=r['mismatch_weight']
        out.append(dict(p,score=str(s),matches=m,mismatches=n,incomparable=u))
    return out
def resolve(d):
    src={r['id']:r['source'] for r in d['nodes']};groups=[{k} for k in src]
    veto={frozenset((p['left'],p['right'])) for p in d['cannot_link']};decisions=[]
    for i,e in sorted(enumerate(d['edges']),key=lambda x:(-x[1]['score'],x[0])):
        a=next(g for g in groups if e['left'] in g);b=next(g for g in groups if e['right'] in g)
        if a is b:status='already_linked'
        elif any(frozenset((x,y)) in veto for x in a for y in b):status='cannot_link'
        elif {src[x] for x in a}&{src[y] for y in b}:status='source_conflict'
        else:status='accepted';groups.remove(a);groups.remove(b);groups.append(a|b)
        decisions.append(dict(ordinal=i,status=status))
    entities=[]
    for k in src:
        g=next(g for g in groups if k in g);members=[x for x in src if x in g]
        if members[0]==k:entities.append(dict(entity=k,members=members))
    return dict(entities=entities,decisions=decisions)
def compare(d):
    a,b=d['before'],d['after'];out=[]
    for x in a:
        bs=[y for y in b if set(x['members'])&set(y['members'])]
        for y in bs:
            n=sum(bool(set(z['members'])&set(y['members'])) for z in a)
            kind='complex' if len(bs)>1 and n>1 else 'split' if len(bs)>1 else 'merge' if n>1 else 'unchanged'
            out.append(dict(before=x['entity'],after=y['entity'],overlap=len(set(x['members'])&set(y['members'])),before_size=len(x['members']),after_size=len(y['members']),kind=kind))
    return out
def continuity(d):
    a,b=d['before'],d['after'];out=[]
    def best(x,others):
        v=[(len(set(x['members'])&set(y['members'])),y['entity']) for y in others]
        n=max(c for c,_ in v);names=[k for c,k in v if c==n]
        return n,names[0] if len(names)==1 else None
    for y in b:
        n,k=best(y,a);prior=None
        if k is not None and n>=d['min_overlap']:
            _,back=best(next(x for x in a if x['entity']==k),b)
            if back==y['entity']:prior=k
        out.append(dict(entity=y['entity'],previous_entity=prior,best_overlap=n))
    return out
def evidence(d):
    idx={r[d['id_field']]:i for i,r in enumerate(d['rows'])};out=[]
    for g in d['entities']:
        for f in d['fields']:
            ords=[idx[k] for k in g['members']];known=[(i,canonical(d['rows'][i][f])) for i in ords if f in d['rows'][i]]
            vals=[dict(value=json.loads(v),ordinals=[i for i,w in known if w==v]) for v in dict.fromkeys(v for _,v in known)]
            out.append(dict(entity=g['entity'],field=f,values=vals,missing=[i for i in ords if f not in d['rows'][i]]))
    return out
OPS=[
 ('records.generate_compound_block_candidates',{'left':'records','right':'records','passes':'records'},block),
 ('records.score_candidate_field_evidence_int',{'left':'records','right':'records','pairs':'records','rules':'records'},score),
 ('records.resolve_constrained_entity_links',{'nodes':'records','edges':'records','cannot_link':'records'},resolve),
 ('records.compare_entity_partitions',{'before':'records','after':'records'},compare),
 ('records.assign_entity_continuity_labels',{'before':'records','after':'records','min_overlap':'int64'},continuity),
 ('records.materialize_entity_field_evidence',{'rows':'records','entities':'records','id_field':'string','fields':'array'},evidence)]
def cases(i,r):
    vals=[None,False,0,True,1,'0',MIN,MAX]
    def rows():return [{f:r.choice(vals) for f in 'xy' if r.randrange(2)} for _ in range(6)]
    if i==0:return dict(left=rows(),right=rows(),passes=[dict(name='a',left_fields=['x'],right_fields=['y']),dict(name='b',left_fields=['x','y'],right_fields=['x','y'])])
    if i==1:return dict(left=rows(),right=rows(),pairs=[dict(left_ordinal=x,right_ordinal=y) for x,y in r.sample([(x,y) for x in range(6) for y in range(6)],10)],rules=[dict(left_field=f,right_field=f,match_weight=r.choice([MAX,2]),mismatch_weight=r.choice([MIN,-1])) for f in 'xy'])
    ids=list('abcdef')
    if i==2:
        nodes=[dict(id=k,source=r.choice('xyz')) for k in ids];r.shuffle(nodes);pool=[(a,b) for j,a in enumerate(ids) for b in ids[j+1:]]
        return dict(nodes=nodes,edges=[dict(left=a,right=b,score=r.choice([MIN,MAX,0,1])) for a,b in r.sample(pool,8)],cannot_link=[dict(left=a,right=b) for a,b in r.sample(pool,3)])
    def partition(prefix):
        groups={}
        for k in r.sample(ids,len(ids)):groups.setdefault(prefix+str(r.randrange(3)),[]).append(k)
        return [dict(entity=k,members=v) for k,v in groups.items()]
    a,b=partition('a'),partition('b')
    if i==3:return dict(before=a,after=b)
    if i==4:return dict(before=a,after=b,min_overlap=r.randrange(1,4))
    rs=[dict(id=k,**row) for k,row in zip(ids,rows())];r.shuffle(rs);return dict(rows=rs,entities=a,id_field='id',fields=['x','y'])
BAD=[
 dict(left=[],right=[],passes=[]),
 dict(left=[],right=[],pairs=[dict(left_ordinal=0,right_ordinal=0)],rules=[dict(left_field='x',right_field='x',match_weight=1,mismatch_weight=0)]),
 dict(nodes=[dict(id='a',source='s')],edges=[dict(left='a',right='a',score=1)],cannot_link=[]),
 dict(before=[dict(entity='e',members=['a'])],after=[]),
 dict(before=[],after=[],min_overlap=0),
 dict(rows=[],entities=[dict(entity='e',members=['a'])],id_field='id',fields=['x'])]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(1268)
    with tempfile.TemporaryDirectory(prefix="wave27-proof-") as tmp:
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
