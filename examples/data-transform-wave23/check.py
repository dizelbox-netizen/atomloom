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
def nested(d):
    rows=d['rows']
    def children(parent):
        return [dict(id=r['id'],ordinal=i,record=r['record'],children=children(r['id'])) for i,r in enumerate(rows) if r['parent']==parent]
    return children(None)
def flatten(d):
    pending=[(None,n) for n in d['forest']];out=[]
    while pending:
        parent,n=pending.pop()
        out.append((n['ordinal'],dict(id=n['id'],parent=parent,record=n['record'])))
        pending.extend((n['id'],x) for x in n['children'])
    return [r for _,r in sorted(out)]
def path(rows,id):
    m={r['id']:r['parent'] for r in rows};p=[]
    while id is not None:p.append(id);id=m[id]
    return p[::-1]
def paths(d):
    return [dict(ordinal=i,id=r['id'],depth=len(p)-1,path=p) for i,r in enumerate(d['rows']) for p in [path(d['rows'],r['id'])]]
def subtotals(d):
    rows=d['rows'];pathsById={r['id']:path(rows,r['id']) for r in rows}
    return [dict(ordinal=i,id=r['id'],subtotal=str(sum(x['record'][d['amount_field']] for x in rows if r['id'] in pathsById[x['id']])),node_count=sum(r['id'] in p for p in pathsById.values())) for i,r in enumerate(rows)]
def preorder(d):
    rows=d['rows'];index={r['id']:i for i,r in enumerate(rows)};ps={r['id']:path(rows,r['id']) for r in rows}
    ordered=sorted(rows,key=lambda r:tuple(index[k] for k in ps[r['id']]))
    pre={r['id']:i for i,r in enumerate(ordered)}
    return [dict(ordinal=i,id=r['id'],depth=len(ps[r['id']])-1,preorder=pre[r['id']],subtree_end=pre[r['id']]+sum(r['id'] in p for p in ps.values())) for i,r in enumerate(rows)]
def extract(d):
    return [dict(r,parent=None if r['id'] in d['roots'] else r['parent']) for r in d['rows'] if any(k in path(d['rows'],r['id']) for k in d['roots'])]
OPS=[
 ('records.build_nested_record_forest',{'rows':'records'},nested),
 ('records.flatten_nested_record_forest',{'forest':'records'},flatten),
 ('records.materialize_record_tree_paths',{'rows':'records'},paths),
 ('records.aggregate_record_tree_subtotals_int',{'rows':'records','amount_field':'string'},subtotals),
 ('records.index_record_tree_preorder',{'rows':'records'},preorder),
 ('records.extract_record_tree_subforest',{'rows':'records','roots':'array'},extract)]
def cases(i,r):
    rows=[]
    for j in range(r.randrange(15)):
        parent=r.choice([None]+[x['id'] for x in rows]);rows.append(dict(id=f'id{j}',parent=parent,record=dict(amount=r.choice([MIN,MAX,-1,0,1]),payload=[None,False,'ж'])))
    r.shuffle(rows);d=dict(rows=rows)
    if i==1:return dict(forest=nested(d))
    if i==3:d['amount_field']='amount'
    if i==5:
        chosen=[]
        for x in rows:
            if r.randrange(2) and all(k not in path(rows,x['id']) and x['id'] not in path(rows,k) for k in chosen):chosen.append(x['id'])
        r.shuffle(chosen);d['roots']=chosen
    return d
bad=[dict(id='a',parent='b',record={}),dict(id='b',parent='a',record={})]
good=[dict(id='a',parent=None,record={}),dict(id='b',parent='a',record={})]
BAD=[
 dict(rows=bad),
 dict(forest=[dict(id='a',ordinal=1,record={},children=[])]),
 dict(rows=bad),
 dict(rows=good,amount_field='missing'),
 dict(rows=bad),
 dict(rows=good,roots=['a','b'])]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(1148)
    with tempfile.TemporaryDirectory(prefix="wave23-proof-") as tmp:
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
