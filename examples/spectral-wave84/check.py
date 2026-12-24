"""Independent Fraction matrix algebra and finite solver references."""
from pathlib import Path
from fractions import Fraction as F
import hashlib,itertools,json,random,subprocess,sys,tempfile,math
root=Path(__file__).resolve().parent
OPS=[
 ('plu','math.matrix_pivoted_plu_int',dict(matrix='array')),
 ('minimal','math.matrix_minimal_polynomial_int',dict(matrix='array')),
 ('jordan','math.matrix_integer_spectrum_jordan_blocks_int',dict(matrix='array',eigenvalues='array')),
 ('drazin','math.matrix_drazin_inverse_int',dict(matrix='array')),
 ('projectors','math.matrix_distinct_spectrum_projectors_int',dict(matrix='array',eigenvalues='array')),
 ('cg','math.conjugate_gradient_exact_trace_int',dict(matrix='array',rhs='array',initial='array',iterations='int64')),
 ('sor','math.sequential_sor_exact_trace_int',dict(matrix='array',rhs='array',initial='array',iterations='int64',omega_numerator='int64',omega_denominator='int64')),
 ('lanczos','math.symmetric_lanczos_rational_basis_int',dict(matrix='array',seed='array',iterations='int64')),
 ('gersh','math.symmetric_gershgorin_interval_components_int',dict(matrix='array')),
 ('exponential','math.nilpotent_matrix_exponential_int',dict(matrix='array')),
 ('schur','math.matrix_leading_block_schur_complement_int',dict(matrix='array',split='int64')),
]
def exact(a,b):
    assert type(a) is type(b),(a,b)
    if isinstance(a,dict):
        assert a.keys()==b.keys()
        for k in a:exact(a[k],b[k])
    elif isinstance(a,list):
        assert len(a)==len(b)
        for x,y in zip(a,b):exact(x,y)
    else:assert a==b,(a,b)
def mat(a):return [list(map(F,r)) for r in a]
def eye(n):return mat([[int(i==j) for j in range(n)] for i in range(n)])
def zero(n,p=None):return mat([[0]*(p or n) for _ in range(n)])
def transpose(a):return list(map(list,zip(*a)))
def dot(a,b):return sum((x*y for x,y in zip(a,b)),F(0))
def mul(a,b):return [[dot(r,c) for c in transpose(b)] for r in a]
def add(a,b):return [[x+y for x,y in zip(r,s)] for r,s in zip(a,b)]
def scale(a,k):return [[v*k for v in r] for r in a]
def sub(a,b):return add(a,scale(b,-1))
def power(a,k):
    z=eye(len(a))
    for _ in range(k):z=mul(z,a)
    return z
def flat(a):return sum(a,[])
def wire(a):return [list(map(str,r)) for r in a]
def det(a):
    n=len(a);return sum(((-1)**sum(p[i]>p[j] for i in range(n) for j in range(i+1,n))*math.prod(a[i][p[i]] for i in range(n)) for p in itertools.permutations(range(n))),F(0))
def minor(a,rows,cols):return [[a[i][j] for j in cols] for i in rows]
def inverse(a):
    n=len(a);den=det(a);assert den
    return [[(-1)**(i+j)*det(minor(a,[k for k in range(n) if k!=j],[k for k in range(n) if k!=i]))/den for j in range(n)] for i in range(n)]
def rank_minor(a):
    for k in range(min(len(a),len(a[0])),0,-1):
        for rows in itertools.combinations(range(len(a)),k):
            for cols in itertools.combinations(range(len(a[0])),k):
                if det(minor(a,rows,cols)):return k,rows,cols
    return 0,(),()
def plu(d):
    a=mat(d['matrix']);n=len(a);p=list(range(n));l=eye(n);u=zero(n)
    # Doolittle from original permuted rows, pivot computed by prior factors.
    for k in range(n):
        k2=next(i for i in range(k,n) if a[p[i]][k]-sum(l[i][j]*u[j][k] for j in range(k)))
        p[k],p[k2]=p[k2],p[k]
        for j in range(k):l[k][j],l[k2][j]=l[k2][j],l[k][j]
        for j in range(k,n):u[k][j]=a[p[k]][j]-sum(l[k][i]*u[i][j] for i in range(k))
        for i in range(k+1,n):l[i][k]=(a[p[i]][k]-sum(l[i][j]*u[j][k] for j in range(k)))/u[k][k]
    assert mul(l,u)==[a[i] for i in p]
    return dict(permutation=p,lower=wire(l),upper=wire(u))
def minimal(d):
    a=mat(d['matrix']);n=len(a)
    for k in range(1,n+1):
        cols=transpose([flat(power(a,i)) for i in range(k)]);b=[-v for v in flat(power(a,k))]
        # Gram normal equations; prior powers are independent before first dependence.
        g=mul(transpose(cols),cols);c=[r[0] for r in mul(inverse(g),mul(transpose(cols),[[v] for v in b]))]
        if [dot(r,c) for r in cols]==b:return dict(degree=k,coefficients_ascending=list(map(str,c+[F(1)])))
    raise AssertionError('Cayley-Hamilton')
def jordan(d):
    a=mat(d['matrix']);n=len(a);out=[]
    for v in sorted(d['eigenvalues']):
        z=sub(a,scale(eye(n),v));nullity=[0]+[n-rank_minor(power(z,k))[0] for k in range(1,n+1)];nullity.append(nullity[-1])
        counts=[dict(size=k,count=(nullity[k]-nullity[k-1])-(nullity[k+1]-nullity[k])) for k in range(1,n+1) if 2*nullity[k]>nullity[k-1]+nullity[k+1]]
        out.append(dict(eigenvalue=v,algebraic_multiplicity=nullity[n],blocks=counts))
    assert sum(r['algebraic_multiplicity'] for r in out)==n
    return dict(eigenvalues=out)
def drazin(d):
    a=mat(d['matrix']);n=len(a);k=next(i for i in range(n+1) if rank_minor(power(a,i))[0]==rank_minor(power(a,i+1))[0]);ak=power(a,k);m=power(a,2*k+1);r,rows,cols=rank_minor(m);g=zero(n)
    # Generalized inverse from nonsingular rank minor, not image/kernel basis.
    if r:
        inv=inverse(minor(m,rows,cols))
        for i,c in enumerate(cols):
            for j,t in enumerate(rows):g[c][t]=inv[i][j]
    assert mul(mul(m,g),m)==m
    z=mul(mul(ak,g),ak);assert mul(a,z)==mul(z,a) and mul(mul(z,a),z)==z and mul(power(a,k+1),z)==ak
    return dict(index=k,stable_rank=r,inverse=wire(z))
def projectors(d):
    a=mat(d['matrix']);n=len(a);values=sorted(d['eigenvalues']);p=[]
    # Solve Vandermonde interpolation for polynomial basis independently.
    vand=mat([[v**j for j in range(len(values))] for v in values]);vi=inverse(vand)
    for i,v in enumerate(values):
        z=zero(n)
        for j in range(len(values)):z=add(z,scale(power(a,j),vi[j][i]))
        assert mul(z,z)==z and mul(a,z)==scale(z,v)
        p.append(z)
    accum=zero(n)
    for z in p:accum=add(accum,z)
    assert accum==eye(n)
    return dict(projectors=[dict(eigenvalue=v,projector=wire(z)) for v,z in zip(values,p)])
def mv(a,x):return [dot(r,x) for r in a]
def vp(a,b,k=1):return [x+k*y for x,y in zip(a,b)]
def record(x,r):return dict(solution=list(map(str,x)),residual_squared_norm=str(dot(r,r)))
def cg(d):
    a=mat(d['matrix']);b=list(map(F,d['rhs']));x0=list(map(F,d['initial']));r0=vp(b,mv(a,x0),-1);r=r0;x=x0;out=[record(x,r)];basis=[]
    # CG iterate is Galerkin solution in Krylov subspace K_k(A,r0).
    for k in range(1,d['iterations']+1):
        if not any(r):break
        basis.append(r0 if k==1 else mv(a,basis[-1]));K=transpose(basis);g=mul(mul(transpose(K),a),K);c=mv(inverse(g),mv(transpose(K),r0));x=vp(x0,mv(K,c));r=vp(b,mv(a,x),-1);out.append(record(x,r))
    return dict(trace=out,solved=not any(r))
def sor(d):
    a=mat(d['matrix']);b=list(map(F,d['rhs']));x=list(map(F,d['initial']));n=len(a);omega=F(d['omega_numerator'],d['omega_denominator']);out=[record(x,vp(b,mv(a,x),-1))]
    # Simultaneous lower-triangular solve equivalent to sequential updates.
    L=mat([[a[i][j]*(1 if i==j else omega if j<i else 0) for j in range(n)] for i in range(n)]);R=mat([[a[i][j]*(1-omega if i==j else -omega if j>i else 0) for j in range(n)] for i in range(n)])
    Linv=inverse(L)
    for _ in range(d['iterations']):
        x=mv(Linv,vp(mv(R,x),b,omega));out.append(record(x,vp(b,mv(a,x),-1)))
    return dict(trace=out,solved=not any(vp(b,mv(a,x),-1)))
def lanczos(d):
    a=mat(d['matrix']);q=list(map(F,d['seed']));out=[];basis=[];norms=[];stop=False
    for _ in range(d['iterations']):
        norm=dot(q,q);v=mv(a,q);alpha=dot(q,v)/norm;beta=norm/norms[-1] if norms else F(0);basis.append(q);norms.append(norm);out.append(dict(vector=list(map(str,q)),squared_norm=str(norm),alpha=str(alpha),beta=str(beta)))
        # Full exact orthogonal projection on all Krylov vectors.
        nextq=v[:]
        for u,s in zip(basis,norms):nextq=vp(nextq,u,-dot(u,v)/s)
        assert all(dot(nextq,u)==0 for u in basis)
        if not any(nextq):stop=True;break
        q=nextq
    return dict(basis=out,exact_breakdown=stop)
def gersh(d):
    a=mat(d['matrix']);intervals=[(a[i][i]-sum(abs(v) for j,v in enumerate(row) if i!=j),a[i][i]+sum(abs(v) for j,v in enumerate(row) if i!=j)) for i,row in enumerate(a)];groups=[{i} for i in range(len(a))]
    # Connected components from interval-overlap graph, no sorted sweep.
    while True:
        match=next(((i,j) for i in range(len(groups)) for j in range(i+1,len(groups)) if any(max(intervals[u][0],intervals[v][0])<=min(intervals[u][1],intervals[v][1]) for u in groups[i] for v in groups[j])),None)
        if match is None:break
        i,j=match;groups[i]|=groups.pop(j)
    tuples=sorted((min(intervals[i][0] for i in g),max(intervals[i][1] for i in g),sorted(g)) for g in groups)
    return dict(components=[dict(lower=str(lo),upper=str(hi),row_ordinals=ids,eigenvalue_count=len(ids)) for lo,hi,ids in tuples])
def exponential(d):
    a=mat(d['matrix']);n=len(a);k=next(i for i in range(1,n+1) if not any(flat(power(a,i))));z=zero(n)
    for i in range(k):z=add(z,scale(power(a,i),F(1,math.factorial(i))))
    return dict(nilpotency_index=k,exponential=wire(z))
def schur(d):
    a=mat(d['matrix']);n=len(a);k=d['split'];u=list(range(k));v=list(range(k,n));lead=minor(a,u,u);delta=det(lead);s=[]
    # Each Schur entry is ratio of a bordered determinant.
    for i in v:s.append([det(minor(a,u+[i],u+[j]))/delta for j in v])
    assert delta*det(s)==det(a)
    return dict(complement=wire(s),leading_determinant=str(delta),complement_determinant=str(det(s)),matrix_determinant=str(det(a)))
ORACLE=dict(plu=plu,minimal=minimal,jordan=jordan,drazin=drazin,projectors=projectors,cg=cg,sor=sor,lanczos=lanczos,gersh=gersh,exponential=exponential,schur=schur)
def cases():
    rng=random.Random(84001)
    for i in range(8):
        a=[[0,i+1,2],[1,2,0],[0,0,1]];yield 'plu',dict(matrix=a)
        b=[[i%3,1,0],[0,i%3,1],[0,0,i%3]];yield 'minimal',dict(matrix=b);yield 'jordan',dict(matrix=b,eigenvalues=[i%3])
        c=[[i%3,1,0],[0,i%3,0],[0,0,0]];yield 'drazin',dict(matrix=c)
        c=[[i+1,2,0],[0,-1,0],[0,0,-1]];yield 'projectors',dict(matrix=c,eigenvalues=[i+1,-1])
        a=[[4,i%2+1],[i%2+1,3]];rhs=[rng.randrange(-4,5),rng.randrange(-4,5)];yield 'cg',dict(matrix=a,rhs=rhs,initial=[0,0],iterations=2)
        yield 'sor',dict(matrix=a,rhs=rhs,initial=[1,0],iterations=1+i%4,omega_numerator=i%3+1,omega_denominator=2)
        yield 'lanczos',dict(matrix=a,seed=[1,i%3],iterations=2)
        yield 'gersh',dict(matrix=[[i+2,1,0],[1,4,0],[0,0,-3]])
        yield 'exponential',dict(matrix=[[0,i-3,1],[0,0,2],[0,0,0]])
        yield 'schur',dict(matrix=[[i+1,1,2],[3,4,5],[4,5,6]],split=1)
    yield 'plu',dict(matrix=[[1]])
    yield 'minimal',dict(matrix=[[0,0],[0,0]])
    yield 'jordan',dict(matrix=[[1,0],[0,2]],eigenvalues=[2,1])
    yield 'drazin',dict(matrix=[[0,1],[0,0]])
    yield 'drazin',dict(matrix=[[0,1],[0,2]])
    yield 'projectors',dict(matrix=[[2,0],[0,2]],eigenvalues=[2])
    yield 'cg',dict(matrix=[[2]],rhs=[4],initial=[2],iterations=1)
    yield 'sor',dict(matrix=[[2]],rhs=[4],initial=[0],iterations=1,omega_numerator=1,omega_denominator=1)
    yield 'lanczos',dict(matrix=[[2,0],[0,2]],seed=[1,1],iterations=2)
    yield 'gersh',dict(matrix=[[0,1],[1,2]])
    yield 'exponential',dict(matrix=[[0,(1<<63)-1,0],[0,0,-(1<<63)],[0,0,0]])
    yield 'schur',dict(matrix=[[1,1],[1,1]],split=1)
BAD=[
 ('plu',dict(matrix=[[1,2],[2,4]])),
 ('minimal',dict(matrix=[[1,2]])),
 ('jordan',dict(matrix=[[0,0],[0,1]],eigenvalues=[0])),
 ('drazin',dict(matrix=[[True]])),
 ('projectors',dict(matrix=[[0,1],[0,0]],eigenvalues=[0])),
 ('cg',dict(matrix=[[0,1],[1,0]],rhs=[1,1],initial=[0,0],iterations=2)),
 ('sor',dict(matrix=[[0]],rhs=[1],initial=[0],iterations=2,omega_numerator=1,omega_denominator=1)),
 ('lanczos',dict(matrix=[[1]],seed=[0],iterations=1)),
 ('gersh',dict(matrix=[[1,1],[0,1]])),
 ('exponential',dict(matrix=[[1]])),
 ('schur',dict(matrix=[[0,1],[1,0]],split=1)),
]
def field(key,k):return key+'_'+k
def fixture():
    d=json.loads((root/'input.json').read_bytes());e=json.loads((root/'expected.json').read_bytes())
    for key,_,ports in OPS:exact(ORACLE[key]({k:d[field(key,k)] for k in ports}),e[key])
    exact(e['minimal']['coefficients_ascending'],['1','-2','1'])
    exact(e['drazin']['index'],1)
    exact(e['cg']['solved'],True)
    exact(e['exponential']['exponential'],[['1','1','1/2'],['0','1','1'],['0','0','1']])
def run():
    fixture();positive=list(cases())
    for key,d in positive:ORACLE[key](d)
    if sys.argv[1:]==['--oracle-only']:print(f'PASS independent spectral/iterative fixture and {len(positive)} case oracles; native not executed');return
    binary=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(binary.read_bytes()).hexdigest()==sys.argv[2]
    def cli(cmd,f,i,ok):
        p=subprocess.run([str(binary),cmd,str(f),'--input',str(i)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30)
        if ok:assert p.returncode==0 and not p.stderr,(p.returncode,p.stderr);return p.stdout
        assert p.returncode!=0 and not p.stdout,(p.returncode,p.stdout)
    a,b=[cli(cmd,root/f,root/'input.json',True) for cmd,f in [('run','formula.json'),('run-text','formula.loom')]];assert a==b;exact(json.loads(a),json.loads((root/'expected.json').read_bytes()))
    defs={k:(op,ps) for k,op,ps in OPS}
    with tempfile.TemporaryDirectory(prefix='atomloom-spectral84-') as t:
        p=Path(t);j=p/'f.json';l=p/'f.loom';i=p/'input.json'
        def check(key,d,ok):
            op,ps=defs[key];j.write_text(json.dumps(dict(schema=1,name='spectral_demo',inputs=ps,steps=[dict(id='answer',use=op+'@1.0.0',**{'with':{k:{'ref':'inputs.'+k} for k in ps}})],outputs={'answer':{'ref':'steps.answer'}})))
            l.write_text('loom 1; formula spectral_demo; '+' '.join(f'input {k}: {v};' for k,v in ps.items())+' let answer = '+op+'@1.0.0('+','.join(k+'=$inputs.'+k for k in ps)+'); output answer=$steps.answer;')
            i.write_text(json.dumps(d));a,b=[cli(cmd,f,i,ok) for cmd,f in [('run',j),('run-text',l)]]
            if ok:assert a==b;exact(json.loads(a),dict(answer=ORACLE[key](d)))
        for key,d in positive:check(key,d,True)
        for key,d in BAD:check(key,d,False)
    print(f'PASS exact 11-op fixture, {len(positive)} dual-DSL positive and {len(BAD)} whole refusals')
if __name__=='__main__':run()
