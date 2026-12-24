"""Independent synthetic piecewise-linear exact rational curve operations."""
import argparse
from fractions import Fraction
import hashlib
import json
from pathlib import Path
import random
import subprocess
import tempfile
MIN,MAX=-(1<<63),(1<<63)-1
def wire(v):
    v=Fraction(v);return dict(numerator=str(v.numerator),denominator=str(v.denominator))
def groups(rows):
    return {k:[(r['x'],r['y']) for r in rows if r['key']==k] for k in dict.fromkeys(r['key'] for r in rows)}
def segments(knots):return zip(knots,knots[1:])
def val(knots,x):
    for (a,b),(c,d) in segments(knots):
        if a<=x<=c:return Fraction(b*(c-x)+d*(x-a),c-a)
    raise ValueError(x)
def evaluate(data):
    g=groups(data['knots']);return [dict(ordinal=i,key=q['key'],value=wire(val(g[q['key']],q['x']))) for i,q in enumerate(data['queries'])]
def inverse(data):
    g=groups(data['knots'])
    return [dict(ordinal=i,key=q['key'],value=wire(val(sorted((y,x) for x,y in g[q['key']]),q['y']))) for i,q in enumerate(data['queries'])]
def slopes(data):
    return [dict(key=k,start=a,end=c,slope=wire(Fraction(d-b,c-a))) for k,ps in groups(data['knots']).items() for (a,b),(c,d) in segments(ps)]
def cuts(points,w):return sorted({w['start'],w['end']}|{x for x,y in points if w['start']<x<w['end']})
def integrals(data):
    g=groups(data['knots']);out=[]
    for i,w in enumerate(data['windows']):
        # independent clipped analytic primitive per original linear segment
        s=Fraction(0)
        for (a,b),(c,d) in segments(g[w['key']]):
            lo=max(a,w['start']);hi=min(c,w['end'])
            if hi>lo:s+=b*(hi-lo)+Fraction(d-b,2*(c-a))*((hi-a)**2-(lo-a)**2)
        out.append(dict(ordinal=i,key=w['key'],integral=wire(s)))
    return out
def extrema(data):
    g=groups(data['knots']);out=[]
    for i,w in enumerate(data['windows']):
        ps=g[w['key']];vs=[(val(ps,x),x) for x in cuts(ps,w)];lo,lx=min(vs);hi,nx=max((v,-x) for v,x in vs)
        out.append(dict(ordinal=i,key=w['key'],minimum=wire(lo),maximum=wire(hi),minimum_at=lx,maximum_at=-nx))
    return out
def compare(data):
    l,r=groups(data['left']),groups(data['right']);out=[]
    for i,w in enumerate(data['windows']):
        a,b=l[w['key']],r[w['key']];xs=sorted(set(cuts(a,w)+cuts(b,w)));gap,neg=max((abs(val(a,x)-val(b,x)),-x) for x in xs)
        out.append(dict(ordinal=i,key=w['key'],max_abs_difference=wire(gap),at=-neg))
    return out
OPS=[
 ('records.evaluate_keyed_linear_curves_int',{'knots':'records','queries':'records'},evaluate),
 ('records.integrate_keyed_linear_curves_int',{'knots':'records','windows':'records'},integrals),
 ('records.invert_monotone_keyed_linear_curves_int',{'knots':'records','queries':'records'},inverse),
 ('records.keyed_linear_curve_slopes_int',{'knots':'records'},slopes),
 ('records.keyed_linear_curve_window_extrema_int',{'knots':'records','windows':'records'},extrema),
 ('records.compare_keyed_linear_curves_int',{'left':'records','right':'records','windows':'records'},compare)]
def cases(i,r):
    keys=['a','b'];ticks=[MIN,-4,-2,-1,0,1,2,4,MAX]
    def gen():
        out=[]
        for key in keys:
            xs=[MIN,*sorted(r.sample(ticks[1:-1],r.randrange(8))),MAX]
            ys=[r.choice(ticks) for _ in xs] if i!=2 else sorted(r.sample(ticks,len(xs)),reverse=key=='b')
            out.extend(dict(key=key,x=x,y=y) for x,y in zip(xs,ys))
        return out
    rows=gen()
    if i==0:return dict(knots=rows,queries=[dict(key=r.choice(keys),x=r.choice(ticks)) for _ in range(12)])
    if i==2:
        g=groups(rows);return dict(knots=rows,queries=[dict(key=k,y=r.randint(min(y for x,y in g[k]),max(y for x,y in g[k]))) for k in keys for _ in range(6)])
    if i==3:return dict(knots=rows)
    ws=[]
    for _ in range(12):
        a,b=sorted(r.sample(ticks,2));ws.append(dict(key=r.choice(keys),start=a,end=b))
    return dict(left=rows,right=gen(),windows=ws) if i==5 else dict(knots=rows,windows=ws)
K=[dict(key='a',x=0,y=0),dict(key='a',x=2,y=0)]
BAD=[dict(knots=K,queries=[dict(key='a',x=-1)]),dict(knots=K,windows=[dict(key='a',start=0,end=0)]),dict(knots=K,queries=[]),dict(knots=K[::-1]),dict(knots=K,windows=[dict(key='a',start=0,end=3)]),dict(left=K,right=[],windows=[dict(key='a',start=0,end=1)])]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(1478)
    with tempfile.TemporaryDirectory(prefix="wave34-proof-") as tmp:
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
