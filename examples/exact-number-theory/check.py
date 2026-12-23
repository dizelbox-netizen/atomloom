"""Independent deterministic, exact synthetic integer/rational checks for both DSLs."""
from pathlib import Path
from fractions import Fraction as F
from itertools import permutations
from math import prod
import json, random, subprocess, sys, tempfile
cli=Path(sys.argv[1]).resolve()
rng=random.Random(908)
lo,hi=-(1<<63),(1<<63)-1
def trim(p):
    p=list(p)
    while len(p)>1 and p[-1]==0:p.pop()
    return p
def mul(a,b):
    p=[0]*(len(a)+len(b)-1)
    for i,x in enumerate(a):
        for j,y in enumerate(b):p[i+j]+=x*y
    return trim(p)
def compose(a,b):
    out=[0]*((len(a)-1)*(len(b)-1)+1)
    cur=[1]
    for coeff in a:
        for i,v in enumerate(cur):out[i]+=coeff*v
        cur=mul(cur,b)
    return trim(out)
def resultant(a,b):
    a,b=trim(a),trim(b);m,n=len(a)-1,len(b)-1
    s=[[0]*(m+n) for _ in range(m+n)]
    for i in range(n):s[i][i:i+m+1]=reversed(a)
    for i in range(m):s[i+n][i:i+n+1]=reversed(b)
    # Independent Leibniz permutation expansion (tiny fixture degrees only).
    return sum((-1)**sum(p[i]>p[j] for i in range(len(p)) for j in range(i+1,len(p)))*prod(s[i][j] for i,j in enumerate(p)) for p in permutations(range(len(s))))
def horner(p,x):
    return sum(v*x**i for i,v in enumerate(p))
def continued(q):
    # Fraction recurrence reconstructs canonical simple terms from floor.
    out=[]
    while True:
        z=q.numerator//q.denominator;out.append(str(z));q-=z
        if not q:return out
        q=1/q
ports={
    "polynomial_compose_int":{"outer":"array","inner":"array"},
    "polynomial_resultant_int":{"left":"array","right":"array"},
    "polynomial_deflate_int":{"coefficients":"array","root":"int64"},
    "integer_nth_root_int":{"value":"int64","degree":"int64"},
    "rational_continued_fraction_int":{"numerator":"int64","denominator":"int64"},
    "bounded_diophantine_count_int":{k:"int64" for k in ["a","b","c","x_min","x_max","y_min","y_max"]},
}
with tempfile.TemporaryDirectory(prefix="exact-number-theory-") as tmp:
    pp=Path(tmp);count=refused=0
    def run(name,inputs,reject=False):
        global count,refused
        op="math."+name+"@1.0.0";p=ports[name];j=pp/"flow.json";t=pp/"flow.loom";q=pp/"input.json"
        j.write_text(json.dumps({"schema":1,"name":"probe","inputs":p,"steps":[{"id":"r","use":op,"with":{k:{"ref":"inputs."+k} for k in p}}],"outputs":{"report":{"ref":"steps.r"}}}))
        t.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in p.items())+f"let r = {op}("+",".join(f"{k}=$inputs.{k}" for k in p)+");\noutput report=$steps.r;\n")
        q.write_text(json.dumps(inputs))
        rs=[subprocess.run([cli,cmd,path,"--input",q],capture_output=True,timeout=20) for cmd,path in [("run",j),("run-text",t)]]
        if reject:
            assert all(r.returncode!=0 and not r.stdout.strip() for r in rs),(name,inputs,[(r.returncode,r.stdout,r.stderr) for r in rs])
            refused+=1;return None
        assert all(r.returncode==0 for r in rs),(name,inputs,[r.stderr for r in rs])
        assert rs[0].stdout==rs[1].stdout;count+=1;return json.loads(rs[0].stdout)["report"]
    for case in range(16):
        a=[rng.choice([lo,hi,-3,0,2]) for _ in range(rng.randrange(1,6))]
        b=[rng.choice([lo,hi,0,1,2]) for _ in range(rng.randrange(1,6))]
        r=run("polynomial_compose_int",{"outer":a,"inner":b})
        assert r==list(map(str,compose(a,b)))
        a=[rng.randrange(-5,6) for _ in range(rng.randrange(0,4))]+[rng.choice([-3,1,2])]
        b=[rng.randrange(-5,6) for _ in range(rng.randrange(0,4))]+[rng.choice([-3,1,2])]
        assert run("polynomial_resultant_int",{"left":a,"right":b})==str(resultant(a,b))
        root=rng.randrange(-3,4);q=[rng.randrange(-5,6),rng.choice([-2,1,4])]
        if not horner(q,root):q[0]+=1
        m=rng.randrange(0,7);p=q
        for _ in range(m):p=mul(p,[-root,1])
        got=run("polynomial_deflate_int",{"coefficients":p,"root":root})
        assert got=={"multiplicity":m,"coefficients":list(map(str,q))}
        value=rng.choice([0,1,hi,rng.randrange(0,hi)]);degree=rng.randrange(1,64)
        r=run("integer_nth_root_int",{"value":value,"degree":degree})
        z=r["root"];assert 0<=z and z**degree<=value<(z+1)**degree and r["remainder"]==value-z**degree
        n=rng.choice([lo,hi,0,rng.randrange(lo,hi)]);d=rng.choice([lo,hi,1,-1,rng.randrange(1,hi)])
        r=run("rational_continued_fraction_int",{"numerator":n,"denominator":d})
        assert r==continued(F(n,d))
        v=F(int(r[-1]))
        for k in reversed(r[:-1]):v=int(k)+1/v
        assert v==F(n,d)
        a,b,c=[rng.randrange(-5,6) for _ in range(3)];xl,yl=rng.randrange(-6,1),rng.randrange(-6,1);xh,yh=rng.randrange(0,7),rng.randrange(0,7)
        inp=dict(a=a,b=b,c=c,x_min=xl,x_max=xh,y_min=yl,y_max=yh)
        assert run("bounded_diophantine_count_int",inp)==str(sum(a*x+b*y==c for x in range(xl,xh+1) for y in range(yl,yh+1)))
    for a,b,c,expected in [(0,0,0,2**128),(1,-1,0,2**64),(0,1,hi,2**64),(lo,0,lo,2**64),(2,4,1,0),(0,0,1,0)]:
        inp=dict(a=a,b=b,c=c,x_min=lo,x_max=hi,y_min=lo,y_max=hi)
        assert run("bounded_diophantine_count_int",inp)==str(expected)
    for name,inp in [
        ("polynomial_compose_int",{"outer":[],"inner":[1]}),
        ("polynomial_compose_int",{"outer":[1]*18,"inner":[1]}),
        ("polynomial_compose_int",{"outer":[1.5],"inner":[1]}),
        ("polynomial_resultant_int",{"left":[0],"right":[1]}),
        ("polynomial_resultant_int",{"left":[1]*10,"right":[1]}),
        ("polynomial_deflate_int",{"coefficients":[0,0],"root":2}),
        ("polynomial_deflate_int",{"coefficients":[1]*66,"root":2}),
        ("integer_nth_root_int",{"value":-1,"degree":2}),
        ("integer_nth_root_int",{"value":1,"degree":0}),
        ("integer_nth_root_int",{"value":1,"degree":64}),
        ("rational_continued_fraction_int",{"numerator":1,"denominator":0}),
        ("bounded_diophantine_count_int",dict(a=1,b=1,c=1,x_min=1,x_max=0,y_min=0,y_max=1)),
    ]:run(name,inp,reject=True)
    print(f"PASS {count} independent exact number theory cases/{refused} refusals both DSL")
