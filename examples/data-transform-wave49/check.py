"""Exact independent categorical partition evidence oracle."""
import argparse,json,hashlib,random,itertools,subprocess
from collections import Counter
from pathlib import Path
from tempfile import TemporaryDirectory
NAMES=['audit_cross_partition_signature_overlap','audit_cross_partition_hamming_signatures_int','audit_partition_feature_support_gaps','project_partition_nearest_label_evidence_int']
def oracle(i,d):
    rows=d['rows'];ps=d['partitions'];fs=d['feature_names'];out=[]
    if i==0:
        groups={}
        for r in rows:groups.setdefault(tuple(r['features']),{}).setdefault(r['partition'],[]).append(r['id'])
        return [dict(features=list(f),partitions=[dict(partition=p,ids=g[p]) for p in ps if p in g]) for f,g in groups.items() if len(g)>1]
    if i==1:
        for a,b in itertools.combinations(rows,2):
            if a['partition']==b['partition']:continue
            diff=[f for f,x,y in zip(fs,a['features'],b['features']) if x!=y]
            if len(diff)<=d['max_distance']:
                out.append(dict(left_id=a['id'],right_id=b['id'],left_partition=a['partition'],right_partition=b['partition'],distance=len(diff),different_features=diff,same_label=a['label']==b['label']))
        return out
    ref=d['reference_partition'];rr=[r for r in rows if r['partition']==ref]
    if i==2:
        for j,f in enumerate(fs):
            known={r['features'][j] for r in rr}
            for p in ps:
                if p==ref:continue
                cs=Counter(r['features'][j] for r in rows if r['partition']==p and r['features'][j] not in known)
                out += [dict(reference_partition=ref,target_partition=p,feature=f,category=x,target_count=n) for x,n in sorted(cs.items())]
        return out
    for a in rows:
        if a['partition']==ref:continue
        distances=[(sum(x!=y for x,y in zip(a['features'],b['features'])),b) for b in rr]
        closest=min((n for n,b in distances),default=None)
        nearest=[b for n,b in distances if n==closest];counts=Counter(b['label'] for b in nearest)
        out.append(dict(id=a['id'],target_partition=a['partition'],reference_partition=ref,distance=closest,nearest_ids=[b['id'] for b in nearest],label_evidence=[dict(label=l,count=n) for l,n in sorted(counts.items())],unanimous=len(counts)==1))
    return out
def cases(i):
    def row(j,p,features,label):return dict(id=str(j),partition=p,features=features,label=label)
    def extra(d):return dict(d,max_distance=min(2,len(d['feature_names']))) if i==1 else dict(d,reference_partition='train') if i>=2 else d
    yield extra(dict(partitions=['holdout','train','validation'],feature_names=['color','size','token'],rows=[row(1,'train',['red','small',''],'yes'),row(2,'train',['red','small',''],'no'),row(3,'validation',['red','small',''],'yes'),row(4,'holdout',['blue','small','🍊'],'no'),row(5,'holdout',['red','large',''],'no'),row(6,'train',['blue','large',''],'no')]))
    yield extra(dict(partitions=['train','holdout'],feature_names=['a'],rows=[]))
    yield extra(dict(partitions=['train','holdout'],feature_names=['a'],rows=[row(1,'holdout',[''],'one'),row(2,'holdout',['x'],'two')]))
    yield extra(dict(partitions=['train','holdout'],feature_names=[str(j) for j in range(32)],rows=[row(1,'train',['x']*32,'a'),row(2,'holdout',['x']*31+['y'],'b')]))
    rng=random.Random(1949)
    for _ in range(21):
        fs=[str(j) for j in range(rng.randrange(1,6))];ps=['train','holdout','validation'];rng.shuffle(ps)
        rows=[row(j,rng.choice(ps),[rng.choice(['a','b','','б','🍊']) for f in fs],rng.choice(['yes','no','unknown'])) for j in range(rng.randrange(15))]
        rng.shuffle(rows);yield extra(dict(partitions=ps,feature_names=fs,rows=rows))
def bad(i):
    r=dict(id='x',partition='train',features=['x'],label='y');d=dict(partitions=['train','holdout'],feature_names=['a'],rows=[r])
    out=[dict(d,partitions=['train']),dict(d,partitions=['train','train']),dict(d,feature_names=[]),dict(d,feature_names=['a','a']),dict(d,feature_names=[str(j) for j in range(33)],rows=[]),dict(d,rows=[r,r]),dict(d,rows=[dict(r,partition='unknown')]),dict(d,rows=[dict(r,features=[])]),dict(d,rows=[dict(r,features=[True])]),dict(d,rows=[dict(r,features=['x'*257])]),dict(d,rows=[dict(r,label='')]),dict(d,rows=[dict(r,extra=1)]),dict(d,rows=[dict(r,id=str(j)) for j in range(257)])]
    if i==1:out=[dict(x,max_distance=0) for x in out]+[dict(d,max_distance=-1),dict(d,max_distance=2)]
    if i>=2:out=[dict(x,reference_partition='train') for x in out]+[dict(d,reference_partition='missing')]
    return out
def main():
    p=argparse.ArgumentParser();p.add_argument('cli',type=Path);p.add_argument('--expected-cli-sha256',required=True);a=p.parse_args()
    cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=25)
    with TemporaryDirectory() as tmp:
        t=Path(tmp);src=t/'flow.loom';portable=t/'flow.json';inp=t/'input.json'
        for i,name in enumerate(NAMES):
            ports={'rows':'records','partitions':'array','feature_names':'array'}
            if i==1:ports['max_distance']='int64'
            if i>=2:ports['reference_partition']='string'
            src.write_text('loom 1;\nformula proof;\n'+''.join(f'input {k}: {v};\n' for k,v in ports.items())+f'let result = records.{name}@1.0.0('+','.join(f'{k}=$inputs.{k}' for k in ports)+');\noutput result=$steps.result;\n')
            c=call('compile-text',src);assert c.returncode==0,c.stderr;portable.write_bytes(c.stdout)
            for data in cases(i):
                inp.write_text(json.dumps(data,ensure_ascii=False));x,y=call('run-text',src,'--input',inp),call('run',portable,'--input',inp)
                assert x.returncode==y.returncode==0 and not x.stderr and not y.stderr and x.stdout==y.stdout and json.loads(x.stdout)=={'result':oracle(i,data)},(name,data,x.stdout,y.stdout,x.stderr,y.stderr,oracle(i,data))
            tests=bad(i)
            for data in tests:
                inp.write_text(json.dumps(data,ensure_ascii=False));x,y=call('run-text',src,'--input',inp),call('run',portable,'--input',inp)
                assert x.returncode==y.returncode==1 and not x.stdout and not y.stdout,(name,data,x.stdout,y.stdout,x.stderr,y.stderr)
            print(f'records.{name} PASS 25 exact/{len(tests)} whole refusals both DSL')
if __name__=='__main__':main()
