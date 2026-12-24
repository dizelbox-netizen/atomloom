"""Exact saved multi-source temporal evidence oracle, synthetic rows."""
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
def main():
    p=argparse.ArgumentParser();p.add_argument('cli',type=Path);p.add_argument('--expected-cli-sha256',required=True);a=p.parse_args()
    cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=20)
    with TemporaryDirectory() as tmp:
        t=Path(tmp);src=t/'flow.loom';pjson=t/'flow.json';inp=t/'input.json'
        for i,name in enumerate(NAMES):
            src.write_text(f'loom 1;\nformula proof;\ninput rows: records;\nlet result = records.{name}@1.0.0(rows=$inputs.rows);\noutput result=$steps.result;\n')
            c=call('compile-text',src);assert c.returncode==0,c.stderr;pjson.write_bytes(c.stdout)
            for d in cases(random.Random(1928)):
                inp.write_text(json.dumps(d,ensure_ascii=False));x,y=call('run-text',src,'--input',inp),call('run',pjson,'--input',inp)
                assert x.returncode==y.returncode==0 and not x.stderr and not y.stderr and x.stdout==y.stdout and json.loads(x.stdout)=={'result':oracle(i,d)},(name,d,x.stdout,y.stdout,x.stderr,y.stderr,oracle(i,d))
            for d in bad():
                inp.write_text(json.dumps(d,ensure_ascii=False));x,y=call('run-text',src,'--input',inp),call('run',pjson,'--input',inp)
                assert x.returncode==y.returncode==1 and not x.stdout and not y.stdout,(name,d,x.stdout,y.stdout,x.stderr,y.stderr)
            print(f'records.{name} PASS 25 exact/9 whole refusals both DSL')
if __name__=='__main__':main()
