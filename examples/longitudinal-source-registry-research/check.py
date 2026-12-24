"""Independent exact longitudinal registry evidence oracle, no live access."""
import argparse,json,hashlib,random,itertools,subprocess
from pathlib import Path
from tempfile import TemporaryDirectory
NAMES=['group_source_pair_capture_agreement_int','project_source_conflict_capture_runs_int','audit_source_value_reversals_int','project_source_transition_pair_overlaps_int']
def oracle(i,d):
    out=[]
    for k in sorted({r['entity'] for r in d['rows']}):
        ss={s:dict((r['tick'],r['value']) for r in d['rows'] if r['entity']==k and r['source']==s) for s in sorted({r['source'] for r in d['rows'] if r['entity']==k})}
        if i==2:
            for s,a in ss.items():
                z=sorted(a)
                for t,u,v in zip(z,z[1:],z[2:]):
                    if a[t]==a[v]!=a[u]:out.append(dict(entity=k,source=s,first_tick=t,middle_tick=u,last_tick=v,returned_value=a[t],middle_value=a[u]))
            continue
        for l,r in itertools.combinations(ss,2):
            a,b=ss[l],ss[r];base=dict(entity=k,left_source=l,right_source=r)
            union=sorted(a.keys()|b.keys());both=a.keys()&b.keys()
            if i==0:
                out.append(dict(base,left_only=len(a.keys()-b.keys()),right_only=len(b.keys()-a.keys()),agreed=sum(a[t]==b[t] for t in both),disagreed=sum(a[t]!=b[t] for t in both)))
            elif i==1:
                for disagree,g in itertools.groupby(union,key=lambda t:t in both and a[t]!=b[t]):
                    z=list(g)
                    if disagree:out.append(dict(base,first_tick=z[0],last_tick=z[-1],joint_disagreement_count=len(z)))
            else:
                def changes(x):
                    z=sorted(x);return [(t,u,x[t],x[u]) for t,u in zip(z,z[1:]) if x[t]!=x[u]]
                for t,u,p,q in changes(a):
                    for v,w,f,g in changes(b):
                        if (p,q)==(f,g) and max(t,v)<min(u,w):
                            out.append(dict(base,before_value=p,after_value=q,left_before_tick=t,left_after_tick=u,right_before_tick=v,right_after_tick=w,overlap_start_exclusive=max(t,v),overlap_end_inclusive=min(u,w)))
    return out
def cases(rng):
    def rows(v):return dict(rows=[dict(entity=k,source=s,tick=t,value=a) for k,s,t,a in v])
    a=[('e','a',0,'x'),('e','a',1,'y'),('e','a',2,'x'),('e','a',3,'y'),('e','a',5,'y'),('e','b',0,'y'),('e','b',1,'x'),('e','b',3,'x'),('e','b',4,'y'),('e','b',5,'y'),('e','c',6,'x')]
    yield rows(a[::-1]);yield rows([]);yield rows([('e','a',-(2**63),'x'),('e','a',2**63-1,'y'),('e','b',-1,'x'),('e','b',2**63-1,'y')])
    yield rows([('e',str(i),0,'x') for i in range(16)])
    for _ in range(21):
        v=[(k,s,t,rng.choice(['a','b','зима'])) for k in ['e','🍊','z'][:rng.randrange(4)] for s in ['a','b','с'][:rng.randrange(4)] for t in rng.sample(range(-8,9),rng.randrange(7))]
        rng.shuffle(v);yield rows(v)
def bad():
    row=dict(entity='e',source='a',tick=0,value='x')
    return [dict(rows=x) for x in [[row,row],[dict(row,tick=True)],[dict(row,value='')],[dict(row,entity='')],[dict(row,source='')],[dict(row,extra=0)],[dict(row,tick=i) for i in range(257)],[dict(row,entity=str(i)) for i in range(65)],[dict(row,source=str(i)) for i in range(17)]]]

HERE=Path(__file__).resolve().parent
def lab(d):
    pair,conflict,reversal,overlap=[oracle(i,d) for i in range(4)]
    disagreed=[x for x in pair if x['disagreed']>0]
    left_only=[x for x in pair if x['left_only']>0]
    right_only=[x for x in pair if x['right_only']>0]
    agreed=[x for x in pair if x['agreed']>0]
    pair_entities={x['entity'] for x in pair}
    seen=set();unpaired=[]
    for x in d['rows']:
        k=x['entity']
        if k not in pair_entities and k not in seen:unpaired.append(dict(entity=k));seen.add(k)
    counts=dict(observation_count=len(d['rows']),pair_count=len(pair),disagreement_pair_count=len(disagreed),left_only_pair_count=len(left_only),right_only_pair_count=len(right_only),reversal_count=len(reversal),unpaired_entity_count=len(unpaired))
    review=not counts['observation_count'] or any(counts[x] for x in ('disagreement_pair_count','left_only_pair_count','right_only_pair_count','reversal_count','unpaired_entity_count'))
    return dict(**counts,pair_agreement=pair,observed_conflict_runs=conflict,observed_reversals=reversal,compatible_transition_brackets=overlap,agreed_capture_pairs=agreed,disagreement_pair_review=disagreed,left_only_pair_review=left_only,right_only_pair_review=right_only,unpaired_entity_review=unpaired,review_required=review,review_status='review_saved_source_evidence' if review else 'no_flags_in_supplied_pairs')
def lab_cases():
    def make(v):return dict(rows=[dict(entity=k,source=s,tick=t,value=x) for k,s,t,x in v])
    # Synthetic registry: one-sided reports, A–B–A, overlapping price/state-change brackets,
    # single-source entity, and exact agreement without asserting accuracy.
    yield make([('home-17','feed-b',30,'listed'),('home-17','feed-a',10,'listed'),('home-17','feed-a',20,'price-changed'),('home-17','feed-a',30,'listed'),('home-17','feed-b',10,'listed'),('home-17','feed-b',20,'listed'),('home-17','feed-b',25,'price-changed'),('home-17','feed-a',35,'explicit-removal-report'),('home-29','feed-b',10,'listed'),('home-45','feed-a',10,'listed'),('home-45','feed-b',10,'listed')])
    yield make([('service','a',0,'up'),('service','b',0,'up'),('service','a',10,'up'),('service','b',10,'up')])
    yield make([('single','z',0,'reported')])
    yield from cases(random.Random(1948))

def main():
    p=argparse.ArgumentParser();p.add_argument('cli',type=Path);p.add_argument('--expected-cli-sha256',required=True);a=p.parse_args()
    assert __debug__
    cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    src=HERE/'flow.loom';portable=HERE/'flow.loom.json'
    sample=json.loads((HERE/'input.json').read_bytes());expected=json.loads((HERE/'expected.json').read_bytes())
    ws=json.loads((HERE/'workspace.json').read_bytes())
    assert ws['formula']==src.read_text() and ws['inputs']==(HERE/'input.json').read_text()
    assert sample==next(lab_cases()) and expected==lab(sample)
    with TemporaryDirectory() as tmp:
        t=Path(tmp);inp=t/'input.json'
        def run(*args,refused=False):
            x=subprocess.run([str(cli),*map(str,args)],cwd=t,stdin=subprocess.DEVNULL,capture_output=True,timeout=25)
            if refused:assert x.returncode==1 and not x.stdout,(args,x.returncode,x.stdout,x.stderr)
            else:assert x.returncode==0 and not x.stderr,(args,x.returncode,x.stderr)
            return x.stdout
        assert json.loads(run('compile-text',src))==json.loads(portable.read_bytes())
        good=list(lab_cases())
        for d in good:
            inp.write_text(json.dumps(d,ensure_ascii=False))
            x=run('run-text',src,'--input',inp);y=run('run',portable,'--input',inp)
            assert x==y and json.loads(x)==lab(d),(d,x,y,lab(d))
        refusals=bad()
        for d in refusals:
            inp.write_text(json.dumps(d,ensure_ascii=False))
            run('run-text',src,'--input',inp,refused=True);run('run',portable,'--input',inp,refused=True)
        print(f'PASS longitudinal source registry research: {len(good)} exact/{len(refusals)} whole refusals both DSL')
if __name__=='__main__':main()
