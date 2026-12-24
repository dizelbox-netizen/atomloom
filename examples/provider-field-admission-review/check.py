"""Exact independent oracle for saved provider field pre-admission quality."""
import argparse,json,hashlib,random,subprocess
from pathlib import Path
from tempfile import TemporaryDirectory
from collections import defaultdict
HERE=Path(__file__).resolve().parent
def oracle(d):
    shape=[];rejected=[]
    kinds={'key':str,'source':str,'price_minor':int,'status':str}
    for i,r in enumerate(d['rows']):
        issues=[]
        for field,kind in kinds.items():
            if field not in r:
                if field in ('key','source'):issues.append(dict(field=field,code='missing'))
            elif r[field] is None:
                if field in ('key','source'):issues.append(dict(field=field,code='null'))
            elif type(r[field])!=kind:issues.append(dict(field=field,code='type'))
        issues += [dict(field=f,code='extra') for f in sorted(set(r)-kinds.keys())]
        if issues:rejected.append(dict(ordinal=i,row=r,issues=issues))
        else:shape.append(r)
    groups=defaultdict(list)
    for i,r in enumerate(shape):groups[(r['key'],r['source'])].append(i)
    collisions=[dict(key=list(k),ordinals=ordinals) for k,ordinals in groups.items() if len(ordinals)>1]
    duplicate=[r for r in shape if len(groups[(r['key'],r['source'])])>1]
    unique=[r for r in shape if len(groups[(r['key'],r['source'])])==1]
    by_key=defaultdict(dict)
    for r in unique:by_key[r['key']][r['source']]=r
    resolved=[];cells=[]
    for key,providers in sorted(by_key.items()):
        fields=[]
        for rule in d['rules']:
            f=rule['field']
            eligible=[(s,providers[s][f]) for s in rule['sources'] if s in providers and f in providers[s] and (providers[s][f] is not None or rule['null_policy']=='prefer')]
            source,value=eligible[0] if eligible else (None,None)
            cell=dict(field=f,source=source,value=value,state=('missing' if not eligible else 'null' if value is None else 'value'),eligible_count=len(eligible),disagrees=any(v!=value for _,v in eligible))
            cells.append(dict(key=key,**cell));fields.append(cell)
        resolved.append(dict(key=key,fields=fields))
    conflict=[c for c in cells if c['disagrees']]
    missing=[c for c in cells if c['state']=='missing']
    null=[c for c in cells if c['state']=='null']
    price=[c for c in cells if c['field']=='price_minor' and c['state']=='value' and not 1<=c['value']<=10**12]
    status=[c for c in cells if c['field']=='status' and c['state']=='value' and not c['value']]
    review=not unique or bool(rejected or duplicate or conflict or missing or null or price or status)
    return dict(schema_review=rejected,collision_groups=collisions,duplicate_review=duplicate,unique_rows=unique,resolution_candidates=resolved,field_provenance=cells,disagreement_review=conflict,missing_review=missing,null_review=null,price_review=price,status_review=status,schema_reject_count=len(rejected),duplicate_row_count=len(duplicate),disagreement_field_count=len(conflict),missing_field_count=len(missing),null_field_count=len(null),invalid_price_count=len(price),invalid_status_count=len(status),unique_row_count=len(unique),needs_review=review,decision='manual_review_required' if review else 'no_flags_in_supplied_data')
def rules(price=('A','B'),status=('B','A'),null='prefer'):
    return [dict(field='price_minor',kind='int64',null_policy='skip',sources=list(price)),dict(field='status',kind='string',null_policy=null,sources=list(status))]
def cases():
    def r(k,s,**v):return dict(key=k,source=s,**v)
    yield dict(rows=[r('h1','A',price_minor=100,status='listed'),r('h1','B',price_minor=120,status=None),r('h2','A',price_minor=0),r('h2','B',status=''),r('h3','A',price_minor=3,status='listed'),r('h3','A',price_minor=4,status='listed'),r('h3','B',price_minor=5,status='reported-removed'),r('h4','A',price_minor='invalid'),dict(source='A',extra=True)],rules=rules())
    yield dict(rows=[r('h','A',price_minor=10,status='listed'),r('h','B',price_minor=10,status='listed')],rules=rules())
    yield dict(rows=[],rules=rules())
    yield dict(rows=[r('h','B',price_minor=-(2**63),status='\n'),r('h','A',price_minor=2**63-1,status=None)],rules=rules(('B','A'),('A','B'),'skip'))
    rng=random.Random(1948)
    for _ in range(20):
        rows=[]
        for k in ['a','б','🍊'][:rng.randrange(4)]:
            for s in ['A','B']:
                if rng.randrange(3)==0:continue
                x=r(k,s)
                if rng.randrange(4):x['price_minor']=rng.choice([None,-1,0,1,10**12,10**12+1,'wrong'])
                if rng.randrange(4):x['status']=rng.choice([None,'','listed','reported-removed',True])
                if rng.randrange(8)==0:x['extra']=0
                rows.append(x)
                if rng.randrange(5)==0:rows.append(dict(x))
        rng.shuffle(rows)
        yield dict(rows=rows,rules=rules(rng.sample(['A','B'],2),rng.sample(['A','B'],2),rng.choice(['skip','prefer'])))
def bad():
    row=dict(key='h',source='A',price_minor=1,status='listed');good=dict(rows=[row],rules=rules())
    yield dict(good,rules=[])
    yield dict(good,rules=list(reversed(rules())))
    yield dict(good,rules=[dict(rules()[0],kind='string'),rules()[1]])
    yield dict(good,rules=[dict(rules()[0],sources=['A','A']),rules()[1]])
    yield dict(good,rules=[dict(rules()[0],null_policy='wrong'),rules()[1]])
    yield dict(good,rules=[dict(rules()[0],extra=1),rules()[1]])
    yield dict(good,rows=[dict(row,source='unknown')])
    yield dict(good,rows=[dict(row,key='')])
    yield dict(good,rules=[dict(rules()[0],sources=['B']),rules()[1]])
def main():
    p=argparse.ArgumentParser();p.add_argument('cli',type=Path);p.add_argument('--expected-cli-sha256',required=True);a=p.parse_args()
    assert __debug__
    cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    flow=HERE/'flow.loom';portable=HERE/'flow.loom.json';sample=json.loads((HERE/'input.json').read_bytes())
    ws=json.loads((HERE/'workspace.json').read_bytes())
    assert ws['formula']==flow.read_text() and ws['inputs']==(HERE/'input.json').read_text()
    assert sample==next(cases()) and oracle(sample)==json.loads((HERE/'expected.json').read_bytes())
    with TemporaryDirectory() as tmp:
        inp=Path(tmp)/'input.json'
        def run(*args,refused=False):
            x=subprocess.run([str(cli),*map(str,args)],cwd=tmp,stdin=subprocess.DEVNULL,capture_output=True,timeout=25)
            if refused:assert x.returncode==1 and not x.stdout,(x.returncode,x.stdout,x.stderr)
            else:assert x.returncode==0 and not x.stderr,(x.returncode,x.stderr)
            return x.stdout
        assert json.loads(run('compile-text',flow))==json.loads(portable.read_bytes())
        good=list(cases());refuse=list(bad())
        for d in good:
            inp.write_text(json.dumps(d,ensure_ascii=False));x=run('run-text',flow,'--input',inp);y=run('run',portable,'--input',inp)
            assert x==y and json.loads(x)==oracle(d),(d,x,y,oracle(d))
        for d in refuse:
            inp.write_text(json.dumps(d,ensure_ascii=False));run('run-text',flow,'--input',inp,refused=True);run('run',portable,'--input',inp,refused=True)
        print(f'PASS provider pre-admission lab: {len(good)} exact/{len(refuse)} whole refusals both DSL')
if __name__=='__main__':main()
