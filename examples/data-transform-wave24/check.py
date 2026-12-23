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
def contract(d):
    accepted=[];rejected=[]
    for i,row in enumerate(d['rows']):
        issues=[]
        for rule in d['rules']:
            f=rule['field'];v=row.get(f);k=rule['kind']
            code=('missing' if rule['required'] else None) if f not in row else ('null' if not rule['nullable'] else None) if v is None else ('type' if not {'int64':type(v) is int,'bool':type(v) is bool,'string':type(v) is str,'object':type(v) is dict,'array':type(v) is list,'records':type(v) is list and all(type(x) is dict for x in v)}[k] else None)
            if code:issues.append(dict(field=f,code=code))
        if not d['allow_extra']:
            issues.extend(dict(field=f,code='extra') for f in sorted(row.keys()-{r['field'] for r in d['rules']}))
        x=dict(ordinal=i,row=row)
        if issues:rejected.append(dict(x,issues=issues))
        else:accepted.append(x)
    return dict(accepted=accepted,rejected=rejected)
def parse(d):
    out=[]
    for r in d['rows']:
        row=dict(r)
        for rule in d['rules']:
            f=rule['field']
            if row[f] is not None:row[f]=int(row[f]) if rule['kind']=='int64' else row[f]=='true'
        out.append(row)
    return out
def affine(d):
    out=[]
    for r in d['rows']:
        row=dict(r)
        for rule in d['rules']:
            f=rule['field'];row[f]=(row[f]*rule['numerator']+rule['offset'])//rule['denominator']
        out.append(row)
    return out
def sparse(d):
    fs=d['features'];out=[]
    for i,r in enumerate(d['rows']):
        out.append({'ordinal':i,'true':[j for j,f in enumerate(fs) if f['field'] in r and canonical(r[f['field']])==canonical(f['value'])],'missing':[j for j,f in enumerate(fs) if f['field'] not in r]})
    return dict(features=[f['name'] for f in fs],rows=out)
def dense(d):
    x=d['data'];return [dict(ordinal=r['ordinal'],values={f:None if j in r['missing'] else j in r['true'] for j,f in enumerate(x['features'])}) for r in x['rows']]
def refs(d):
    parents={canonical([r[f] for f in d['parent_fields']]):i for i,r in enumerate(d['parents'])}
    return [dict(child_ordinal=i,parent_ordinal=parents.get(canonical([r[f] for f in d['child_fields']]))) for i,r in enumerate(d['children'])]
OPS=[
 ('records.partition_by_field_contract',{'rows':'records','rules':'records','allow_extra':'bool'},contract),
 ('records.parse_canonical_scalar_columns',{'rows':'records','rules':'records'},parse),
 ('records.convert_affine_integer_fields',{'rows':'records','rules':'records'},affine),
 ('records.materialize_sparse_indicator_features',{'rows':'records','features':'records'},sparse),
 ('records.expand_sparse_indicator_features',{'data':'object'},dense),
 ('records.match_compound_reference_ordinals',{'parents':'records','children':'records','parent_fields':'array','child_fields':'array'},refs)]
def cases(i,r):
    vals=[None,False,0,True,1,'0',MIN,MAX,'ж']
    if i==0:return dict(rows=[{f:r.choice(vals+[{},[],[{}]]) for f in 'abc' if r.randrange(2)} for _ in range(12)],rules=[dict(field=f,kind=r.choice(['int64','bool','string','object','array','records']),required=r.choice([True,False]),nullable=r.choice([True,False])) for f in 'ab'],allow_extra=r.choice([True,False]))
    if i==1:return dict(rows=[dict(x=r.choice([None,str(MIN),str(MAX),'0','-1']),b=r.choice([None,'true','false']),extra=0) for _ in range(10)],rules=[dict(field='x',kind='int64',nullable=True),dict(field='b',kind='bool',nullable=True)])
    if i==2:return dict(rows=[dict(x=r.choice([MIN,MAX,-1,0,1]),y=r.randrange(-10,11)) for _ in range(10)],rules=[dict(field='x',numerator=2,offset=0,denominator=2),dict(field='y',numerator=r.choice([-2,2]),offset=2,denominator=2)])
    if i in (3,4):
        d=dict(rows=[{f:r.choice(vals) for f in 'ab' if r.randrange(2)} for _ in range(15)],features=[dict(name=f'f{j}',field=r.choice('ab'),value=r.choice(vals)) for j in range(6)])
        return d if i==3 else dict(data=sparse(d))
    parents=[dict(a=x,b=y) for x,y in zip(vals,vals[::-1])];r.shuffle(parents)
    return dict(parents=parents,children=[dict(x=r.choice(vals),y=r.choice(vals)) for _ in range(20)],parent_fields=['a','b'],child_fields=['x','y'])
BAD=[
 dict(rows=[],rules=[dict(field='x',kind='unknown',required=True,nullable=False)],allow_extra=True),
 dict(rows=[dict(x='01')],rules=[dict(field='x',kind='int64',nullable=False)]),
 dict(rows=[dict(x=1)],rules=[dict(field='x',numerator=1,offset=0,denominator=2)]),
 dict(rows=[],features=[]),
 dict(data=dict(features=['f'],rows=[{'ordinal':0,'true':[0],'missing':[0]}])),
 dict(parents=[dict(a=None),dict(a=None)],children=[],parent_fields=['a'],child_fields=['x'])]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(1178)
    with tempfile.TemporaryDirectory(prefix="wave24-proof-") as tmp:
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
