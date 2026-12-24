"""Independent keyed rectangle coverage oracle using exact fractional cell midpoints."""
import argparse
from collections import Counter
from fractions import Fraction
import hashlib
import itertools
import json
from pathlib import Path
import random
import subprocess
import tempfile
MIN,MAX=-(1<<63),(1<<63)-1
def contains(r,x,y):return r['x0']<=x<r['x1'] and r['y0']<=y<r['y1']
def point(d):
    out=[]
    for i,p in enumerate(d['points']):
        m=[j for j,r in enumerate(d['rectangles']) if r['key']==p['key'] and contains(r,p['x'],p['y'])]
        out.append(dict(ordinal=i,key=p['key'],matches=m,status='matched' if m else 'gap' if any(r['key']==p['key'] for r in d['rectangles']) else 'unknown_key'))
    return out
def intersect(a,b):
    xs=sorted([a['x0'],a['x1'],b['x0'],b['x1']]);ys=sorted([a['y0'],a['y1'],b['y0'],b['y1']])
    x0,x1=xs[1:3];y0,y1=ys[1:3]
    if a['key']!=b['key'] or x0==x1 or y0==y1:return None
    if not all(contains(r,Fraction(x0+x1,2),Fraction(y0+y1,2)) for r in (a,b)):return None
    return dict(key=a['key'],x0=x0,x1=x1,y0=y0,y1=y1)
def intersects(d):
    out=[]
    for (i,a),(j,b) in itertools.product(enumerate(d['left']),enumerate(d['right'])):
        r=intersect(a,b)
        if r is not None:out.append(dict(r,left_ordinal=i,right_ordinal=j))
    return out
def split(rs):
    if not rs:return
    xs=sorted({r[k] for r in rs for k in ('x0','x1')});ys=sorted({r[k] for r in rs for k in ('y0','y1')})
    for (a,b),(c,d) in itertools.product(zip(xs,xs[1:]),zip(ys,ys[1:])):
        yield dict(key=rs[0]['key'],x0=a,x1=b,y0=c,y1=d),Fraction(a+b,2),Fraction(c+d,2)
def subtract(d):
    out=[]
    for i,s in enumerate(d['subjects']):
        clipped=[x for c in d['cutters'] if (x:=intersect(s,c)) is not None]
        for cell,x,y in split([s]+clipped):
            if contains(s,x,y) and not any(contains(c,x,y) for c in clipped):out.append(dict(cell,subject_ordinal=i))
    return out
def cells(d):
    rs=d['rectangles'];out=[]
    for k in dict.fromkeys(r['key'] for r in rs):
        for cell,x,y in split([r for r in rs if r['key']==k]):
            ms=[i for i,r in enumerate(rs) if r['key']==k and contains(r,x,y)]
            if ms:out.append(dict(cell,members=ms))
    return out
def area(c):return (c['x1']-c['x0'])*(c['y1']-c['y0'])
def depth(d):
    rs=d['rectangles'];out=[]
    for k in dict.fromkeys(r['key'] for r in rs):
        counts=Counter()
        group=[r for r in rs if r['key']==k]
        for c,x,y in split(group):
            n=sum(contains(r,x,y) for r in group)
            if n:counts[n]+=area(c)
        out.append(dict(key=k,depths=[dict(depth=n,area=str(v)) for n,v in sorted(counts.items())]))
    return out
def compare(d):
    l,r=d['left'],d['right'];out=[]
    for k in dict.fromkeys(x['key'] for x in l+r):
        a=[x for x in l if x['key']==k];b=[x for x in r if x['key']==k];counts=Counter()
        for c,x,y in split(a+b):
            s=any(contains(q,x,y) for q in a);t=any(contains(q,x,y) for q in b)
            counts[s,t]+=area(c)
        out.append(dict(key=k,left_only=str(counts[True,False]),right_only=str(counts[False,True]),both=str(counts[True,True])))
    return out
OPS=[
 ('records.match_keyed_rectangle_points_int',{'rectangles':'records','points':'records'},point),
 ('records.intersect_keyed_rectangles_int',{'left':'records','right':'records'},intersects),
 ('records.subtract_keyed_rectangles_int',{'subjects':'records','cutters':'records'},subtract),
 ('records.materialize_keyed_rectangle_cells_int',{'rectangles':'records'},cells),
 ('records.group_rectangle_depth_area_int',{'rectangles':'records'},depth),
 ('records.compare_keyed_rectangle_coverage_int',{'left':'records','right':'records'},compare)]
def cases(i,r):
    vs=[MIN,-2,-1,0,1,2,MAX]
    def gen():
        rows=[]
        for j in range(r.randrange(7)):
            a,b=sorted(r.sample(vs,2));c,d=sorted(r.sample(vs,2));rows.append(dict(key=r.choice('ab'),x0=a,x1=b,y0=c,y1=d))
        return rows
    rows=gen()
    if i==0:return dict(rectangles=rows,points=[dict(key=r.choice('abc'),x=r.choice(vs),y=r.choice(vs)) for _ in range(12)])
    if i==1 or i==5:return dict(left=rows,right=gen())
    if i==2:return dict(subjects=rows,cutters=gen())
    return dict(rectangles=rows)
B=dict(key='a',x0=0,x1=0,y0=0,y1=1)
BAD=[dict(rectangles=[],points=[dict(key='a',x=True,y=1)]),dict(left=[B],right=[]),dict(subjects=[],cutters=[B]),dict(rectangles=[B]),dict(rectangles=[dict(B,x1=1,extra=1)]),dict(left=[],right=[B])]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(1628)
    with tempfile.TemporaryDirectory(prefix="wave38-proof-") as tmp:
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
