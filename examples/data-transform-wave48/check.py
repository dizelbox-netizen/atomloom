"""Independent exact provider policy and outage evidence oracle."""
import argparse,json,hashlib,random,subprocess
from pathlib import Path
from tempfile import TemporaryDirectory
NAMES=['project_source_field_fallback_paths','audit_source_failure_policy_scenarios','audit_resolved_tuple_source_witnesses','group_source_field_admissibility_counts_int']
def oracle(i,d):
    rows={(r['key'],r['source']):r['values'] for r in d['rows']}
    keys=sorted(d['keys']);rules=sorted(d['rules'],key=lambda r:r['field']);sources=sorted({s for r in rules for s in r['sources']})
    def cell(k,r,s):
        if (k,s) not in rows:return 'unsupplied_row',None
        values=rows[k,s]
        if r['field'] not in values:return 'missing_field',None
        v=values[r['field']]
        return ('skipped_null' if r['null_policy']=='skip' else 'eligible_null',None) if v is None else ('eligible_value',v)
    def choice(k,r,excluded=()):
        cs=[(s,cell(k,r,s)[1]) for s in r['sources'] if s not in excluded and cell(k,r,s)[0].startswith('eligible_')]
        if not cs:return dict(state='missing',source=None,value=None),0
        s,v=cs[0];return dict(state='null' if v is None else 'value',source=s,value=v),len(cs)
    out=[]
    if i==0:
        for k in keys:
            for r in rules:
                out.append(dict(key=k,field=r['field'],baseline=choice(k,r)[0],candidates=[dict(source=s,reason=cell(k,r,s)[0],value=cell(k,r,s)[1],rank=j) for j,s in enumerate(r['sources'])]))
    elif i==1:
        for q in d['scenarios']:
            for k in keys:
                for r in rules:
                    a,_=choice(k,r);b,n=choice(k,r,q['excluded_sources'])
                    out.append(dict(scenario=q['id'],key=k,field=r['field'],baseline=a,after=b,value_or_state_changed=(a['state'],a['value'])!=(b['state'],b['value']),provenance_changed=a['source']!=b['source'],eligible_count=n))
    elif i==2:
        for k in keys:
            selected=[dict(field=r['field'],**choice(k,r)[0]) for r in rules];complete=all(x['state']!='missing' for x in selected)
            witnesses=[];matching=[]
            for s in sources:
                match=[];mismatch=[];unavailable=[]
                for r,c in zip(rules,selected):
                    reason,v=cell(k,r,s);f=r['field']
                    if s not in r['sources'] or not reason.startswith('eligible_') or c['state']=='missing':unavailable.append(f)
                    elif v==c['value']:match.append(f)
                    else:mismatch.append(f)
                witnesses.append(dict(source=s,matching_fields=match,mismatching_fields=mismatch,unavailable_fields=unavailable))
                if complete and len(match)==len(rules):matching.append(s)
            out.append(dict(key=k,selected_fields=selected,complete=complete,matching_sources=matching,source_witnesses=witnesses,jointly_witnessed=bool(matching)))
    else:
        for r in rules:
            for s in r['sources']:
                cs=[cell(k,r,s) for k in keys];selected=[choice(k,r)[0] for k in keys]
                row=dict(field=r['field'],source=s)
                for reason in ('unsupplied_row','missing_field','skipped_null','eligible_null','eligible_value'):row[reason]=sum(p==reason for p,v in cs)
                row['selected_count']=sum(x['source']==s for x in selected)
                row['same_as_selected_count']=sum(p.startswith('eligible_') and v==x['value'] for (p,v),x in zip(cs,selected))
                row['different_from_selected_count']=sum(p.startswith('eligible_') and v!=x['value'] for (p,v),x in zip(cs,selected))
                out.append(row)
    return out
def rules():
    return [dict(field='status',kind='string',null_policy='prefer',sources=['B','A']),dict(field='price',kind='int64',null_policy='skip',sources=['A','B']),dict(field='active',kind='bool',null_policy='skip',sources=['A','C'])]
def cases(i):
    def row(k,s,**v):return dict(key=k,source=s,values=v)
    def extra(d):
        return dict(d,scenarios=[dict(id='none',excluded_sources=[]),dict(id='A-out',excluded_sources=['A']),dict(id='all',excluded_sources=['A','B','C'])]) if i==1 else d
    yield extra(dict(keys=['empty','mixed','joint','б'],rows=[row('mixed','A',price=0,active=False,status='different'),row('mixed','B',price=9,status=''),row('mixed','C',active=True),row('joint','A',price=1,active=False,status='x'),row('joint','B',price=1,status='x'),row('б','A',price=None,status='x'),row('б','B',status=None)],rules=rules()))
    yield extra(dict(keys=[],rows=[],rules=rules()))
    yield extra(dict(keys=['k'],rows=[row('k','A',price=-(2**63),active=False,status=''),row('k','B',price=2**63-1,status=None)],rules=rules()))
    rng=random.Random(1948)
    for _ in range(22):
        keys=['a','б','🍊'][:rng.randrange(4)];rr=rules();rows=[]
        for k in keys:
            for s in ['A','B','C']:
                if rng.randrange(3)==0:continue
                vals={}
                for r in rr:
                    if s in r['sources'] and rng.randrange(4):
                        vals[r['field']]=rng.choice({'price':[None,0,-1,10],'status':[None,'','x','y'],'active':[None,False,True]}[r['field']])
                rows.append(row(k,s,**vals))
        rng.shuffle(rows);rng.shuffle(keys);rng.shuffle(rr)
        yield extra(dict(keys=keys,rows=rows,rules=rr))
def bad(i):
    g=dict(keys=['k'],rows=[dict(key='k',source='A',values=dict(price=0))],rules=rules())
    variants=[dict(g,keys=['k','k']),dict(g,keys=['x']),dict(g,rows=g['rows']*2),dict(g,rows=[dict(key='k',source='unknown',values={})]),dict(g,rows=[dict(key='k',source='C',values={'price':0})]),dict(g,rows=[dict(key='k',source='A',values={'price':True})]),dict(g,rows=[dict(key='k',source='A',values={'unknown':0})]),dict(g,rules=[]),dict(g,rules=rules()+rules()),dict(g,keys=[str(j) for j in range(129)],rows=[]),dict(g,rules=[dict(rules()[0],sources=['A','A'])]),dict(g,rows=[dict(key='k',source='A',values={'status':'x'*4097})])]
    if i==1:
        sc=[dict(id='ok',excluded_sources=[])]
        variants=[dict(x,scenarios=sc) for x in variants]+[dict(g,scenarios=[]),dict(g,scenarios=sc*2),dict(g,scenarios=[dict(id='bad',excluded_sources=['missing'])]),dict(g,scenarios=[dict(id='bad',excluded_sources=['A','A'])])]
    return variants
def main():
    p=argparse.ArgumentParser();p.add_argument('cli',type=Path);p.add_argument('--expected-cli-sha256',required=True);a=p.parse_args()
    cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=25)
    with TemporaryDirectory() as tmp:
        t=Path(tmp);src=t/'flow.loom';pjson=t/'flow.json';inp=t/'input.json'
        for i,name in enumerate(NAMES):
            ports={'keys':'array','rows':'records','rules':'records'}
            if i==1:ports['scenarios']='records'
            src.write_text('loom 1;\nformula proof;\n'+''.join(f'input {k}: {v};\n' for k,v in ports.items())+f'let result = records.{name}@1.0.0('+','.join(f'{k}=$inputs.{k}' for k in ports)+');\noutput result=$steps.result;\n')
            c=call('compile-text',src);assert c.returncode==0,c.stderr;pjson.write_bytes(c.stdout)
            for d in cases(i):
                inp.write_text(json.dumps(d,ensure_ascii=False));x,y=call('run-text',src,'--input',inp),call('run',pjson,'--input',inp)
                assert x.returncode==y.returncode==0 and not x.stderr and not y.stderr and x.stdout==y.stdout and json.loads(x.stdout)=={'result':oracle(i,d)},(name,d,x.stdout,y.stdout,x.stderr,y.stderr,oracle(i,d))
            tests=bad(i)
            for d in tests:
                inp.write_text(json.dumps(d,ensure_ascii=False));x,y=call('run-text',src,'--input',inp),call('run',pjson,'--input',inp)
                assert x.returncode==y.returncode==1 and not x.stdout and not y.stdout,(name,d,x.stdout,y.stdout,x.stderr,y.stderr)
            print(f'records.{name} PASS 25 exact/{len(tests)} whole refusals both DSL')
if __name__=='__main__':main()
