"""Independent finite combinatorial references; native checks use exact dual DSL."""
from pathlib import Path
from itertools import permutations,product,combinations
from collections import Counter
import hashlib,json,subprocess,sys,tempfile,math,random
root=Path(__file__).resolve().parent
OPS=[
 ('standard','math.standard_young_tableau_count_int',dict(shape='array'),'c96Standard'),
 ('semi','math.semistandard_young_tableau_count_int',dict(shape='array',alphabet='int64'),'c96Semi'),
 ('rsk','math.robinson_schensted_permutation_tableaux_int',dict(permutation='array'),'c96RSK'),
 ('inversions','math.multiset_inversion_distribution_int',dict(multiset='array'),'c96Inversions'),
 ('rooks','math.forbidden_board_rook_polynomial_int',dict(board='array'),'c96Rooks'),
 ('orbits','math.generated_permutation_group_orbits_int',dict(degree='int64',generators='array'),'c96GroupOrbits'),
 ('cycle','math.generated_permutation_group_cycle_index_int',dict(degree='int64',generators='array'),'c96CycleIndex'),
 ('color','math.fixed_content_coloring_orbits_int',dict(degree='int64',generators='array',counts='array'),'c96Color'),
 ('matroid','math.matroid_base_family_axiom_rank_int',dict(ground_size='int64',bases='array'),'c96MatroidReport'),
 ('greedy','optimization.matroid_maximum_weight_basis_int',dict(ground_size='int64',bases='array',weights='array'),'c96Greedy'),
 ('intersection','optimization.matroid_maximum_common_independent_set_int',dict(ground_size='int64',left_bases='array',right_bases='array'),'c96Intersection'),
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
def tableau(d,semi=False):
    cells=[(i,j) for i,w in enumerate(d['shape']) for j in range(w)]
    n=len(cells);positions={c:k for k,c in enumerate(cells)}
    hooks=math.prod(sum(1 for x,y in cells if (x==i and y>=j) or (y==j and x>i)) for i,j in cells)
    count=0
    words=product(range(d['alphabet']),repeat=n) if semi else permutations(range(n))
    for w in words:
        if all(((i,j+1) not in positions or (w[k]<=w[positions[i,j+1]] if semi else w[k]<w[positions[i,j+1]])) and ((i+1,j) not in positions or w[k]<w[positions[i+1,j]]) for k,(i,j) in enumerate(cells)):count+=1
    return dict(cells=n,count=str(count),hook_product=str(hooks))
def rsk(d):
    # Reference via reverse row insertion on all standard tableaux pairs:
    # for small n enumerate shapes and all valid tableaux, then recover input.
    seq=d['permutation'];n=len(seq)
    def shapes(total,m):
        if total==0:yield []
        else:
            for k in range(1,min(total,m)+1):
                for tail in shapes(total-k,k):yield [k]+tail
    for shape in shapes(n,n):
        cells=[(i,j) for i,w in enumerate(shape) for j in range(w)];pos={c:k for k,c in enumerate(cells)}
        ts=[]
        for w in permutations(range(n)):
            if all(((i,j+1) not in pos or w[k]<w[pos[i,j+1]]) and ((i+1,j) not in pos or w[k]<w[pos[i+1,j]]) for k,(i,j) in enumerate(cells)):
                ts.append([list(w[sum(shape[:i]):sum(shape[:i+1])]) for i in range(len(shape))])
        for P,Q in product(ts,repeat=2):
            rows=[r[:] for r in P];q=[r[:] for r in Q];out=[]
            for t in reversed(range(n)):
                i=next(i for i,r in enumerate(q) if r and r[-1]==t);q[i].pop();x=rows[i].pop()
                for j in reversed(range(i)):
                    k=max(k for k,v in enumerate(rows[j]) if v<x);rows[j][k],x=x,rows[j][k]
                out.append(x)
            if out[::-1]==seq:return dict(insertion=P,recording=Q,shape=shape)
    raise AssertionError(seq)
def inversions(d):
    c=Counter(sum(a>b for i,a in enumerate(w) for b in w[i+1:]) for w in set(permutations(d['multiset'])))
    return dict(coefficients=[c[i] for i in range(max(c)+1)])
def rooks(d):
    b=d['board'];m,n=len(b),len(b[0]);out=[]
    for k in range(min(m,n)+1):
        out.append(sum(all(b[i][j] for i,j in zip(rows,cols)) for rows in combinations(range(m),k) for cols in permutations(range(n),k)))
    return dict(coefficients=out)
def group(d):
    # Independent closure by repeated right multiplication from all current
    # elements, until set stabilization (implementation uses BFS left action).
    n=d['degree'];g={tuple(range(n))}
    while True:
        h=g|{tuple(x[y[i]] for i in range(n)) for x in g for y in d['generators']}
        if h==g:return sorted(g)
        g=h
def orbits(d):
    g=group(d);left=set(range(d['degree']));out=[]
    while left:
        x=min(left);row=sorted({p[x] for p in g});left.difference_update(row);out.append(row)
    return dict(order=len(g),orbits=out)
def cycle(d):
    n=d['degree'];g=group(d);c=Counter()
    for p in g:
        # cycle length for point by repeated powers; divide counts by length
        counts=Counter()
        for i in range(n):
            j=p[i];k=1
            while j!=i:j=p[j];k+=1
            counts[k]+=1
        c[tuple(k for k in sorted(counts) for _ in range(counts[k]//k))]+=1
    return dict(order=len(g),terms=[dict(cycle_lengths=list(k),elements=c[k]) for k in sorted(c)])
def color(d):
    g=group(d);words=set(permutations([j for j,c in enumerate(d['counts']) for _ in range(c)]))
    reps={min(tuple(w[p[i]] for i in range(len(w))) for p in g) for w in words}
    return dict(group_order=len(g),fixed_sum=sum(all(w[p[i]]==w[i] for i in range(len(w))) for p in g for w in words),orbits=len(reps))
def independent(n,bases):
    return {tuple(x) for b in bases for k in range(len(b)+1) for x in combinations(b,k)}
def mask(x):return sum(1<<i for i in x)
def matroid(d):
    n=d['ground_size'];b=sorted(map(tuple,d['bases']),key=mask);bs=set(b)
    for a in b:
        for z in b:
            for x in sorted(set(a)-set(z)):
                if not any(tuple(sorted((set(a)-{x})|{y})) in bs for y in set(z)-set(a)):
                    return dict(valid=False,witness=dict(left=list(a),right=list(z),removed=x))
    I=independent(n,b)
    return dict(valid=True,rank=len(b[0]),rank_by_mask=[max(len(x) for x in I if mask(x)&m==mask(x)) for m in range(1<<n)])
def greedy(d):
    # Exhaustively maximize basis weight; tie uses priority-order
    # incidence vector, matching greedy's descending weight and index order.
    order=sorted(range(d['ground_size']),key=lambda i:(-d['weights'][i],i))
    b=max(d['bases'],key=lambda x:(sum(d['weights'][i] for i in x),tuple(i in x for i in order)))
    return dict(basis=b,weight=str(sum(d['weights'][i] for i in b)))
def intersection(d):
    n=d['ground_size'];I=independent(n,d['left_bases'])&independent(n,d['right_bases'])
    b=min(I,key=lambda x:(-len(x),x));return dict(elements=list(b),cardinality=len(b))
ORACLE=dict(standard=tableau,semi=lambda d:tableau(d,True),rsk=rsk,inversions=inversions,rooks=rooks,orbits=orbits,cycle=cycle,color=color,matroid=matroid,greedy=greedy,intersection=intersection)
def uniform(n,k):return [list(x) for x in combinations(range(n),k)]
def partition(n,groups):
    return sorted([sorted(x) for x in product(*groups)])
def cases():
    rng=random.Random(96)
    for i in range(9):
        shape=[[2,1],[3,2],[1,1],[3],[2,2],[2],[3,1],[1],[]][i]
        yield 'standard',dict(shape=shape)
        yield 'semi',dict(shape=shape,alphabet=i%5)
        n=i%6;p=list(range(n));rng.shuffle(p);yield 'rsk',dict(permutation=p)
        yield 'inversions',dict(multiset=[rng.randrange(3) for _ in range(i%7)])
        yield 'rooks',dict(board=[[rng.randrange(2) for _ in range(1+i%4)] for _ in range(1+i%3)])
        n=2+i%4;g=[list(range(1,n))+[0]] if i%3 else []
        if i%3==2 and n>2:g.append([1,0]+list(range(2,n)))
        gd=dict(degree=n,generators=g)
        yield 'orbits',gd;yield 'cycle',gd;yield 'color',dict(**gd,counts=[i%n,n-i%n])
        n=i%5;k=i%(n+1);b=uniform(n,k)
        yield 'matroid',dict(ground_size=n,bases=b)
        yield 'greedy',dict(ground_size=n,bases=b,weights=[rng.randint(-4,4) for _ in range(n)])
        yield 'intersection',dict(ground_size=n,left_bases=b,right_bases=uniform(n,n-k))
    yield 'matroid',dict(ground_size=4,bases=[[0,1],[2,3]])
    yield 'greedy',dict(ground_size=4,bases=partition(4,[[0,1],[2,3]]),weights=[5,5,-1,-2])
    yield 'intersection',dict(ground_size=4,left_bases=partition(4,[[0,1],[2,3]]),right_bases=partition(4,[[0,2],[1,3]]))
BAD=[
 ('standard',dict(shape=[1,2])),
 ('semi',dict(shape=[2],alphabet=-1)),
 ('rsk',dict(permutation=[0,0])),
 ('inversions',dict(multiset=[0]*13)),
 ('rooks',dict(board=[[1,0],[1]])),
 ('orbits',dict(degree=3,generators=[[0,0,2]])),
 ('cycle',dict(degree=3,generators=[[1,2,0],[1,2,0]])),
 ('color',dict(degree=3,generators=[],counts=[1,1])),
 ('matroid',dict(ground_size=3,bases=[[0],[0]])),
 ('greedy',dict(ground_size=4,bases=[[0,1],[2,3]],weights=[1,2,3,4])),
 ('intersection',dict(ground_size=4,left_bases=[[0,1],[2,3]],right_bases=[[0,1]])),
]
def fixture():
    d=json.loads((root/'input.json').read_bytes());e=json.loads((root/'expected.json').read_bytes())
    for key,_,ports,_ in OPS:exact(ORACLE[key]({k:d[key+'_'+k] for k in ports}),e[key])
    exact(e['standard']['count'],'5');exact(e['color']['orbits'],2);exact(e['intersection']['elements'],[0,3])
def run():
    fixture();positive=list(cases())
    for key,d in positive:ORACLE[key](d)
    if sys.argv[1:]==['--oracle-only']:print(f'PASS independent combinatorial fixture and {len(positive)} reference cases; native not executed');return
    binary=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(binary.read_bytes()).hexdigest()==sys.argv[2]
    def cli(cmd,f,i,ok):
        p=subprocess.run([str(binary),cmd,str(f),'--input',str(i)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30)
        if ok:assert p.returncode==0 and not p.stderr,(p.returncode,p.stderr);return p.stdout
        assert p.returncode!=0 and not p.stdout,(p.returncode,p.stdout)
    a,b=[cli(c,root/f,root/'input.json',True) for c,f in [('run','formula.json'),('run-text','formula.loom')]];assert a==b;exact(json.loads(a),json.loads((root/'expected.json').read_bytes()))
    defs={k:(op,ps) for k,op,ps,_ in OPS}
    with tempfile.TemporaryDirectory(prefix='atomloom-combinatorial96-') as t:
        p=Path(t);j=p/'f.json';l=p/'f.loom';i=p/'input.json'
        def check(key,d,ok):
            op,ps=defs[key];j.write_text(json.dumps(dict(schema=1,name='combinatorial_demo',inputs=ps,steps=[dict(id='answer',use=op+'@1.0.0',**{'with':{k:{'ref':'inputs.'+k} for k in ps}})],outputs={'answer':{'ref':'steps.answer'}})))
            l.write_text('loom 1; formula combinatorial_demo; '+' '.join(f'input {k}: {v};' for k,v in ps.items())+' let answer = '+op+'@1.0.0('+','.join(k+'=$inputs.'+k for k in ps)+'); output answer=$steps.answer;')
            i.write_text(json.dumps(d));a,b=[cli(c,f,i,ok) for c,f in [('run',j),('run-text',l)]]
            if ok:assert a==b;exact(json.loads(a),dict(answer=ORACLE[key](d)))
        for key,d in positive:check(key,d,True)
        for key,d in BAD:check(key,d,False)
    print(f'PASS exact 11-op fixture, {len(positive)} dual-DSL positive and {len(BAD)} whole refusals')
if __name__=='__main__':run()
