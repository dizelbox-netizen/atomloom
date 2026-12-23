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
def matrix(rows,cols,values):
    return dict(rows=rows,columns=cols,cells=[dict(row=i,column=j,value=str(v)) for i,line in enumerate(values) for j,v in enumerate(line) if v])
def dense(m):
    x=[[0 for _ in m['columns']] for _ in m['rows']]
    for c in m['cells']:x[c['row']][c['column']]=int(c['value'])
    return x
def build(d):
    entries={(x['row'],x['column']):x['value'] for x in d['entries']}
    return matrix(d['rows'],d['columns'],[[entries.get((r,c),0) for c in d['columns']] for r in d['rows']])
def materialize(d):
    m=d['matrix'];return dict(rows=m['rows'],columns=m['columns'],values=[list(map(str,l)) for l in dense(m)])
def add(d):
    a,b=d['left'],d['right'];return matrix(a['rows'],a['columns'],[[x+y for x,y in zip(l,r)] for l,r in zip(dense(a),dense(b))])
def multiply(d):
    a,b=d['left'],d['right'];x,y=dense(a),dense(b)
    return matrix(a['rows'],b['columns'],[[sum(x[i][k]*y[k][j] for k in range(len(a['columns']))) for j in range(len(b['columns']))] for i in range(len(a['rows']))])
def slice_(d):
    m=d['matrix'];x=dense(m);return matrix(d['rows'],d['columns'],[[x[m['rows'].index(r)][m['columns'].index(c)] for c in d['columns']] for r in d['rows']])
def tiles(d):
    vals={}
    for m in d['tiles']:
        for c in m['cells']:vals[m['rows'][c['row']],m['columns'][c['column']]]=int(c['value'])
    return matrix(d['rows'],d['columns'],[[vals.get((r,c),0) for c in d['columns']] for r in d['rows']])
OPS=[
 ('records.build_labeled_sparse_matrix_int',{'rows':'array','columns':'array','entries':'records'},build),
 ('records.materialize_labeled_sparse_matrix_int',{'matrix':'object'},materialize),
 ('records.add_labeled_sparse_matrices_int',{'left':'object','right':'object'},add),
 ('records.multiply_labeled_sparse_matrices_int',{'left':'object','right':'object'},multiply),
 ('records.slice_labeled_sparse_matrix_int',{'matrix':'object','rows':'array','columns':'array'},slice_),
 ('records.merge_labeled_sparse_matrix_tiles_int',{'tiles':'array','rows':'array','columns':'array'},tiles)]
def cases(i,r):
    rows=r.sample(list('abcde'),r.randrange(6));cols=r.sample(list('vwxyz'),r.randrange(6));vals=[MIN,MAX,-1,0,0,1]
    def gen(a,b):return matrix(a,b,[[r.choice(vals) for _ in b] for _ in a])
    if i==0:
        entries=[dict(row=a,column=b,value=r.choice(vals)) for a in rows for b in cols if r.randrange(2)];r.shuffle(entries)
        return dict(rows=rows,columns=cols,entries=entries)
    a=gen(rows,cols)
    if i==1:return dict(matrix=a)
    if i==2:return dict(left=a,right=gen(rows,cols))
    if i==3:return dict(left=a,right=gen(cols,r.sample(list('pqrs'),r.randrange(5))))
    if i==4:return dict(matrix=a,rows=r.sample(rows,r.randrange(len(rows)+1)),columns=r.sample(cols,r.randrange(len(cols)+1)))
    # Partition cells by row; tiles may reorder declared column roster, no coordinate overlaps.
    tiles=[]
    for row in rows:
        tc=r.sample(cols,len(cols));tiles.append(gen([row],tc))
    r.shuffle(tiles);return dict(rows=rows,columns=cols,tiles=tiles)
m=dict(rows=['a'],columns=['b'],cells=[dict(row=0,column=0,value='1')])
BAD=[
 dict(rows=['a','a'],columns=[],entries=[]),
 dict(matrix=dict(rows=['a'],columns=['b'],cells=[dict(row=0,column=0,value='01')])),
 dict(left=m,right=dict(rows=['b'],columns=['b'],cells=[])),
 dict(left=m,right=m),
 dict(matrix=m,rows=['missing'],columns=[]),
 dict(tiles=[m,m],rows=['a'],columns=['b'])]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(1388)
    with tempfile.TemporaryDirectory(prefix="wave31-proof-") as tmp:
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
