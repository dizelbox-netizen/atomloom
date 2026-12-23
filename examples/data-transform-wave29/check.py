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
def extract(d):
    from copy import deepcopy
    out=[]
    for row in d['rows']:
        r=deepcopy(row);cells=[]
        for c in d['columns']:
            path=c['path'];parent=r
            for p in path[:-1]:
                if p not in parent:parent=None;break
                parent=parent[p]
            p=parent is not None and path[-1] in parent
            v=parent.pop(path[-1]) if p else None
            cells.append(dict(present=p,value=v))
        out.append(dict(residual=r,cells=cells))
    return dict(columns=d['columns'],rows=out)
def restore(d):
    from copy import deepcopy
    data=d['data'];out=[]
    for row in data['rows']:
        r=deepcopy(row['residual'])
        for c,cell in zip(data['columns'],row['cells']):
            if not cell['present']:continue
            parent=r
            for p in c['path'][:-1]:parent=parent[p]
            parent[c['path'][-1]]=cell['value']
        out.append(r)
    return out
def partition(d):
    out=dict(matched=[],unmatched=[],unknown=[]);needles=set(map(canonical,d['needles']))
    for i,r in enumerate(d['rows']):
        x=dict(ordinal=i,row=r);f=d['field']
        if r.get(f) is None:out['unknown'].append(dict(x,reason='null' if f in r else 'missing'));continue
        values=set(map(canonical,r[f]));mode=d['mode']
        match=bool(values&needles) if mode=='any' else needles<=values if mode=='all' else not bool(values&needles)
        out['matched' if match else 'unmatched'].append(x)
    return out
def counts(d):
    from collections import Counter
    pairs=[(r[d['group_field']],canonical(v)) for r in d['rows'] for v in r[d['array_field']]]
    out=[]
    for (k,v),n in Counter(pairs).items():
        out.append(dict(key=k,value=json.loads(v),occurrences=n,row_count=sum(r[d['group_field']]==k and v in map(canonical,r[d['array_field']]) for r in d['rows'])))
    return out
def align(d):
    out=[]
    for p,r in enumerate(d['rows']):
        a,b=r[d['left_array']],r[d['right_array']]
        ak=[canonical([x[f] for f in d['left_fields']]) for x in a];bk=[canonical([x[f] for f in d['right_fields']]) for x in b]
        for i,k in enumerate(ak):
            j=bk.index(k) if k in bk else None
            out.append(dict(parent_ordinal=p,left_ordinal=i,right_ordinal=j,left=a[i],right=b[j] if j is not None else None))
        out.extend(dict(parent_ordinal=p,left_ordinal=None,right_ordinal=j,left=None,right=b[j]) for j,k in enumerate(bk) if k not in ak)
    return out
def tensor(d):
    def flat(x):
        if type(x) is list:return [v for y in x for v in flat(y)]
        return [x]
    return [dict(ordinal=i,values=flat(r[d['field']])) for i,r in enumerate(d['rows'])]
OPS=[
 ('records.extract_nested_object_columns',{'rows':'records','columns':'records'},extract),
 ('records.restore_nested_object_columns',{'data':'object'},restore),
 ('records.partition_scalar_collections',{'rows':'records','field':'string','needles':'array','mode':'string'},partition),
 ('records.group_array_category_counts',{'rows':'records','group_field':'string','array_field':'string'},counts),
 ('records.align_nested_child_arrays',{'rows':'records','left_array':'string','right_array':'string','left_fields':'array','right_fields':'array'},align),
 ('records.flatten_rectangular_tensor_field_int',{'rows':'records','field':'string','shape':'array'},tensor)]
def cases(i,r):
    vals=[None,False,0,True,1,'0',MIN,MAX,'ж']
    if i<=1:
        rows=[]
        for _ in range(12):
            x={}
            if r.randrange(2):x['a']={k:r.choice(vals+[[None,True],{'x':MAX}]) for k in 'bc' if r.randrange(2)}
            if r.randrange(2):x['z']=r.choice(vals)
            rows.append(x)
        d=dict(rows=rows,columns=[dict(name='b',path=['a','b']),dict(name='c',path=['a','c']),dict(name='z',path=['z'])])
        return d if i==0 else dict(data=extract(d))
    if i==2:
        rows=[dict(x=[r.choice(vals) for _ in range(r.randrange(8))]) if r.randrange(3) else r.choice([{},dict(x=None)]) for _ in range(15)]
        return dict(rows=rows,field='x',needles=r.sample(vals,r.randrange(0,5)),mode=r.choice(['any','all','none']))
    if i==3:return dict(rows=[dict(g=r.choice('abc'),x=[r.choice(vals) for _ in range(r.randrange(8))]) for _ in range(15)],group_field='g',array_field='x')
    if i==4:
        def child():return [dict(id=k,v=r.choice(vals)) for k in r.sample(vals,r.randrange(len(vals)+1))]
        return dict(rows=[dict(a=child(),b=child()) for _ in range(5)],left_array='a',right_array='b',left_fields=['id'],right_fields=['id'])
    shape=[r.randrange(1,4) for _ in range(r.randrange(1,5))]
    def value(s):return [value(s[1:]) for _ in range(s[0])] if s else r.choice([MIN,MAX,-1,0,1])
    return dict(rows=[dict(x=value(shape)) for _ in range(5)],field='x',shape=shape)
cols=[dict(name='b',path=['a','b'])]
BAD=[
 dict(rows=[dict(a=None)],columns=cols),
 dict(data=dict(columns=cols,rows=[dict(residual={},cells=[dict(present=True,value=None)])])),
 dict(rows=[dict(x=[{}])],field='x',needles=[],mode='all'),
 dict(rows=[dict(g='a')],group_field='g',array_field='x'),
 dict(rows=[dict(a=[dict(id=None),dict(id=None)],b=[])],left_array='a',right_array='b',left_fields=['id'],right_fields=['id']),
 dict(rows=[dict(x=[True])],field='x',shape=[1])]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(1328)
    with tempfile.TemporaryDirectory(prefix="wave29-proof-") as tmp:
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
