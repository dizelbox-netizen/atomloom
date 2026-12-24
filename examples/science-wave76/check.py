"""Independent finite scientific simulation references; synthetic only."""
from pathlib import Path
from fractions import Fraction as F
import hashlib,itertools,json,math,random,subprocess,sys,tempfile
root=Path(__file__).resolve().parent
OPS=[
 ('branch','science.galton_watson_population_pmf_int',dict(initial='int64',offspring_weights='array',generations='int64')),
 ('wright_fisher','science.neutral_wright_fisher_mutation_pmf_int',dict(population='int64',initial_count='int64',mutation_forward='int64',mutation_backward='int64',scale='int64',generations='int64')),
 ('leslie','science.leslie_age_projection_int',dict(initial='array',fecundity='array',survival='array',scale='int64',terminal_retains='bool',steps='int64')),
 ('consumer','science.density_consumer_resource_steps_int',dict(resource='int64',consumer='int64',capacity='int64',growth='object',encounter='object',conversion='object',mortality='object',steps='int64')),
 ('sir','science.sir_mass_conserving_steps_int',dict(susceptible='int64',infectious='int64',removed='int64',contact='object',removal='object',steps='int64')),
 ('diffusion','science.conservative_graph_diffusion_steps_int',dict(initial='array',capacities='array',edges='records',scale='int64',steps='int64')),
 ('heat','science.crank_nicolson_heat_steps_int',dict(initial='array',ratio='object',steps='int64')),
 ('transport','science.periodic_upwind_transport_steps_int',dict(initial='array',courant='object',steps='int64')),
 ('extent','science.audit_stoichiometric_extent_replay_int',dict(initial='array',changes='array',conservation_vectors='array',events='records')),
 ('automaton','science.elementary_cellular_ring_steps_int',dict(initial='array',rule='int64',steps='int64')),
 ('verlet','science.harmonic_verlet_steps_int',dict(position='int64',momentum='int64',stiffness='object',step_size='object',steps='int64')),
]
def field(key,k):
    if k=='initial':return key+'_initial'
    if k=='steps':return key+'_steps'
    if k=='scale':return key+'_scale'
    if k=='generations':return key+'_generations'
    return k
def exact(a,b):
    assert type(a) is type(b),(a,b)
    if isinstance(a,dict):
        assert a.keys()==b.keys(),(a,b)
        for k in a:exact(a[k],b[k])
    elif isinstance(a,list):
        assert len(a)==len(b)
        for x,y in zip(a,b):exact(x,y)
    else:assert a==b,(a,b)
def rat(v):return F(v['numerator'],v['denominator'])
def strs(x):return [str(v) for v in x]
def branch(d):
    w=d['offspring_weights'];g=d['generations'];n=d['initial'];m=max(i for i,v in enumerate(w) if v);p=[F(v,sum(w)) for v in w[:m+1]]
    # Independent generating function composition G_{g+1}(z)=G_g(F(z)).
    def conv(a,b):
        z=[F(0)]*(len(a)+len(b)-1)
        for i,x in enumerate(a):
            for j,y in enumerate(b):z[i+j]+=x*y
        return z
    state=[F(0)]*n+[F(1)];out=[]
    for step in range(g+1):
        exact(sum(state),F(1));out.append(dict(generation=step,probabilities_by_count=strs(state),extinction_probability=str(state[0])))
        if step==g:break
        next_=[F(0)]* ((len(state)-1)*m+1);pw=[F(1)]
        for i,v in enumerate(state):
            for j,x in enumerate(pw):next_[j]+=v*x
            if i+1<len(state):pw=conv(pw,p)
        state=next_
    return out
def wright_fisher(d):
    n=d['population'];u=F(d['mutation_forward'],d['scale']);v=F(d['mutation_backward'],d['scale']);z=[F(i==d['initial_count']) for i in range(n+1)];out=[]
    for g in range(d['generations']+1):
        exact(sum(z),F(1));out.append(dict(generation=g,probabilities_by_count=strs(z),expected_count=str(sum(i*a for i,a in enumerate(z)))))
        if g==d['generations']:break
        new=[F(0)]*(n+1)
        for i,mass in enumerate(z):
            p=F(i,n)*(1-v)+F(n-i,n)*u
            # Direct independent Bernoulli convolution, no binomial powers.
            q=[F(1)]
            for _ in range(n):
                nxt=[F(0)]*(len(q)+1)
                for j,x in enumerate(q):nxt[j]+=x*(1-p);nxt[j+1]+=x*p
                q=nxt
            for j,x in enumerate(q):new[j]+=mass*x
        z=new
    return out
def leslie(d):
    p=list(map(F,d['initial']));n=len(p);s=d['scale'];fec=[F(v,s) for v in d['fecundity']];surv=[F(v,s) for v in d['survival']];out=[]
    mat=[[F(0)]*n for _ in range(n)];mat[0]=fec
    for i in range(n-1):mat[i+1][i]=surv[i]
    if d['terminal_retains']:mat[-1][-1]=surv[-1]
    births=deaths=F(0)
    for k in range(d['steps']+1):
        out.append(dict(step=k,ages=strs(p),total=str(sum(p)),births=str(births),deaths=str(deaths)))
        if k==d['steps']:break
        z=[sum(a*b for a,b in zip(row,p)) for row in mat];births=z[0];deaths=sum(p)+births-sum(z);p=z
    return out
def consumer(d):
    R,C=F(d['resource']),F(d['consumer']);a,b,c,m=map(rat,[d['growth'],d['encounter'],d['conversion'],d['mortality']]);K=d['capacity'];out=[]
    for k in range(d['steps']+1):
        out.append(dict(step=k,resource=str(R),consumer=str(C)))
        if k==d['steps']:break
        R,C=R*(1+a-a*R/K-b*C),C*(1-m+c*b*R);assert R>=0 and C>=0
    return out
def sir(d):
    s,i,r=map(F,[d['susceptible'],d['infectious'],d['removed']]);total=s+i+r;b,g=rat(d['contact']),rat(d['removal']);out=[]
    for k in range(d['steps']+1):
        exact(s+i+r,total);out.append(dict(step=k,susceptible=str(s),infectious=str(i),removed=str(r)))
        if k==d['steps']:break
        s2=s*(1-b*i/total);r2=r+g*i;i=total-s2-r2;s,r=s2,r2
    return out
def diffusion(d):
    p=list(map(F,d['initial']));n=len(p);c=d['capacities'];s=d['scale'];total=sum(p);a=[[F(i==j) for j in range(n)] for i in range(n)]
    for e in d['edges']:
        i,j,w=e['from'],e['to'],e['conductance'];a[i][i]-=F(w,s*c[i]);a[j][j]-=F(w,s*c[j]);a[i][j]+=F(w,s*c[j]);a[j][i]+=F(w,s*c[i])
    out=[]
    for t in range(d['steps']+1):
        exact(sum(p),total);assert all(v>=0 for v in p);out.append(dict(step=t,masses=strs(p),total=str(total)))
        p=[sum(v*w for v,w in zip(row,p)) for row in a]
    return out
def heat(d):
    p=list(map(F,d['initial']));r=rat(d['ratio']);n=len(p);out=[]
    # Include fixed endpoints as equations, independent Thomas forward/back solve.
    for t in range(d['steps']+1):
        out.append(dict(step=t,values=strs(p)))
        if t==d['steps']:break
        lo=[F(0)]+[-r/2]*(n-2)+[F(0)];hi=[F(0)]+[-r/2]*(n-2)+[F(0)];di=[F(1)]+[1+r]*(n-2)+[F(1)]
        b=[p[0]]+[p[i]+r/2*(p[i-1]-2*p[i]+p[i+1]) for i in range(1,n-1)]+[p[-1]]
        for i in range(1,n):
            w=lo[i]/di[i-1];di[i]-=w*hi[i-1];b[i]-=w*b[i-1]
        z=[F(0)]*n;z[-1]=b[-1]/di[-1]
        for i in reversed(range(n-1)):z[i]=(b[i]-hi[i]*z[i+1])/di[i]
        exact(z[0],p[0]);exact(z[-1],p[-1])
        assert all(z[i]-p[i]==r/2*(z[i-1]-2*z[i]+z[i+1]+p[i-1]-2*p[i]+p[i+1]) for i in range(1,n-1))
        p=z
    return out
def transport(d):
    p=list(map(F,d['initial']));c=rat(d['courant']);h=abs(c);n=len(p);total=sum(p);out=[]
    for t in range(d['steps']+1):
        exact(sum(p),total);out.append(dict(step=t,values=strs(p),total=str(total)))
        # Scatter upstream mass instead of gather neighbors.
        z=[F(0)]*n
        for i,v in enumerate(p):z[i]+=(1-h)*v;z[(i+(c>0)-(c<0))%n]+=h*v
        p=z
    return out
def extent(d):
    x=d['initial'];c=d['changes'];v=d['conservation_vectors'];ev=d['events'];out=[]
    for k in range(len(ev)+1):
        # Reconstruct from cumulative extents, not incremental mutation.
        amounts=[a+sum(c[r['reaction']][i]*r['extent'] for r in ev[:k]) for i,a in enumerate(x)];assert min(amounts)>=0
        conserved=[sum(a*b for a,b in zip(row,amounts)) for row in v]
        if out:exact(strs(conserved),out[0]['conserved'])
        out.append(dict(step=k,inventory=strs(amounts),conserved=strs(conserved)))
    return out
def automaton(d):
    p=d['initial'];n=len(p);rule=d['rule'];out=[];seen={};repeat=None
    for k in range(d['steps']+1):
        s=''.join(map(str,p));out.append(s)
        if s in seen and repeat is None:repeat=dict(first_step=seen[s],repeat_step=k,period=k-seen[s])
        seen.setdefault(s,k)
        # Rule truth table using binary triples, not shifts.
        table=dict(zip(itertools.product((0,1),repeat=3),reversed([int(v) for v in f'{rule:08b}'])))
        p=[table[p[(i-1)%n],v,p[(i+1)%n]] for i,v in enumerate(p)]
    return dict(states=out,first_repeat=repeat)
def verlet(d):
    q,p=F(d['position']),F(d['momentum']);k,h=rat(d['stiffness']),rat(d['step_size']);out=[]
    # Closed linear map equivalent to kick-drift-kick, not algorithm replay.
    a=1-k*h*h/2;b=h;c=-k*h*(1-k*h*h/4)
    for i in range(d['steps']+1):
        out.append(dict(step=i,position=str(q),momentum=str(p),energy=str((p*p+k*q*q)/2)))
        q,p=a*q+b*p,c*q+a*p
    return out
ORACLE=dict(branch=branch,wright_fisher=wright_fisher,leslie=leslie,consumer=consumer,sir=sir,diffusion=diffusion,heat=heat,transport=transport,extent=extent,automaton=automaton,verlet=verlet)
def ratio(n,d=1):return dict(numerator=n,denominator=d)
def edge(i,j,w):return {'from':i,'to':j,'conductance':w}
def event(i,x):return dict(reaction=i,extent=x)
def cases():
    rng=random.Random(76001);hi=(1<<63)-1;lo=-(1<<63)
    for i in range(8):
        yield 'branch',dict(initial=i%3,offspring_weights=[1,2,1+i%3],generations=i%3)
        yield 'wright_fisher',dict(population=2+i%4,initial_count=i%2,mutation_forward=i%3,mutation_backward=i%2,scale=4,generations=2)
        yield 'leslie',dict(initial=[i+1,2,3],fecundity=[0,2,1],survival=[3,2,1 if i%2 else 0],scale=4,terminal_retains=bool(i%2),steps=3)
        yield 'consumer',dict(resource=5+i,consumer=1,capacity=20,growth=ratio(1,4),encounter=ratio(1,20),conversion=ratio(1,2),mortality=ratio(1,4),steps=2)
        yield 'sir',dict(susceptible=9+i,infectious=1,removed=0,contact=ratio(1,2),removal=ratio(1,4),steps=2)
        yield 'diffusion',dict(initial=[rng.randrange(10) for _ in range(3)],capacities=[1,2,1],edges=[edge(0,1,1),edge(1,2,1)],scale=2,steps=3)
        yield 'heat',dict(initial=[rng.randrange(-8,9) for _ in range(3+i%3)],ratio=ratio(i%4,4),steps=2)
        yield 'transport',dict(initial=[rng.randrange(10) for _ in range(4)],courant=ratio(i%5-2,2),steps=3)
        yield 'extent',dict(initial=[5,2,0],changes=[[-1,1,0],[0,-1,1]],conservation_vectors=[[1,1,1]],events=[event(0,i%5),event(1,1)])
        yield 'automaton',dict(initial=[rng.randrange(2) for _ in range(5)],rule=rng.randrange(256),steps=8)
        yield 'verlet',dict(position=i,momentum=1,stiffness=ratio(i%4,2),step_size=ratio(1,2),steps=3)
    yield 'branch',dict(initial=3,offspring_weights=[1],generations=3)
    yield 'branch',dict(initial=0,offspring_weights=[0,0,1],generations=4)
    yield 'wright_fisher',dict(population=3,initial_count=0,mutation_forward=0,mutation_backward=0,scale=1,generations=3)
    yield 'leslie',dict(initial=[hi,hi],fecundity=[hi,hi],survival=[hi,hi],scale=hi,terminal_retains=True,steps=1)
    yield 'sir',dict(susceptible=hi,infectious=hi,removed=hi,contact=ratio(1),removal=ratio(1),steps=1)
    yield 'diffusion',dict(initial=[hi,0],capacities=[1,1],edges=[edge(0,1,1)],scale=1,steps=2)
    yield 'heat',dict(initial=[lo,0,hi],ratio=ratio(1),steps=1)
    yield 'transport',dict(initial=[hi,0,0],courant=ratio(-1),steps=3)
    yield 'extent',dict(initial=[hi,0],changes=[[-1,1]],conservation_vectors=[[hi,hi]],events=[event(0,hi)])
    yield 'automaton',dict(initial=[0,0],rule=255,steps=4)
    yield 'verlet',dict(position=lo,momentum=hi,stiffness=ratio(0),step_size=ratio(1),steps=1)
BAD=[
 ('branch',dict(initial=64,offspring_weights=[0,0,1],generations=1)),
 ('branch',dict(initial=1,offspring_weights=[0,0],generations=1)),
 ('wright_fisher',dict(population=2,initial_count=3,mutation_forward=0,mutation_backward=0,scale=1,generations=1)),
 ('leslie',dict(initial=[1,1],fecundity=[1,1],survival=[1,1],scale=1,terminal_retains=False,steps=1)),
 ('consumer',dict(resource=1,consumer=2,capacity=1,growth=ratio(0),encounter=ratio(1),conversion=ratio(1),mortality=ratio(0),steps=1)),
 ('sir',dict(susceptible=0,infectious=0,removed=0,contact=ratio(1),removal=ratio(1),steps=1)),
 ('diffusion',dict(initial=[1,0],capacities=[1,1],edges=[edge(0,1,2)],scale=1,steps=1)),
 ('heat',dict(initial=[0,1,0],ratio=ratio(2),steps=1)),
 ('transport',dict(initial=[0,1],courant=ratio(-2),steps=1)),
 ('extent',dict(initial=[1,0],changes=[[-1,1]],conservation_vectors=[[1,0]],events=[event(0,1)])),
 ('extent',dict(initial=[1,0],changes=[[-1,1]],conservation_vectors=[[1,1]],events=[event(0,2)])),
 ('automaton',dict(initial=[0,2],rule=30,steps=1)),
 ('verlet',dict(position=1,momentum=0,stiffness=ratio(4),step_size=ratio(1),steps=1)),
]
def fixture():
    d=json.loads((root/'input.json').read_bytes());e=json.loads((root/'expected.json').read_bytes())
    for key,_,ports in OPS:exact(ORACLE[key]({k:d[field(key,k)] for k in ports}),e[key])
    exact(e['branch'][1]['probabilities_by_count'],['1/2','0','1/2'])
    exact(e['heat'][1]['values'],['0','1/3','0'])
    exact(e['transport'][1]['values'],['0','1','0'])
def run():
    fixture();positive=list(cases())
    for key,d in positive:ORACLE[key](d)
    if sys.argv[1:]==['--oracle-only']:print(f'PASS independent scientific fixture and {len(positive)} case oracles; native not executed');return
    binary=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(binary.read_bytes()).hexdigest()==sys.argv[2]
    def cli(cmd,f,i,ok):
        p=subprocess.run([str(binary),cmd,str(f),'--input',str(i)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30)
        if ok:assert p.returncode==0 and not p.stderr,(p.returncode,p.stderr);return p.stdout
        assert p.returncode!=0 and not p.stdout,(p.returncode,p.stdout)
    a,b=[cli(cmd,root/f,root/'input.json',True) for cmd,f in [('run','formula.json'),('run-text','formula.loom')]];assert a==b;exact(json.loads(a),json.loads((root/'expected.json').read_bytes()))
    defs={k:(op,ps) for k,op,ps in OPS}
    with tempfile.TemporaryDirectory(prefix='atomloom-science76-') as t:
        p=Path(t);j=p/'f.json';l=p/'f.loom';i=p/'input.json'
        def check(key,d,ok):
            op,ps=defs[key];j.write_text(json.dumps(dict(schema=1,name='science_demo',inputs=ps,steps=[dict(id='answer',use=op+'@1.0.0',**{'with':{k:{'ref':'inputs.'+k} for k in ps}})],outputs={'answer':{'ref':'steps.answer'}})))
            l.write_text('loom 1; formula science_demo; '+' '.join(f'input {k}: {v};' for k,v in ps.items())+' let answer = '+op+'@1.0.0('+','.join(k+'=$inputs.'+k for k in ps)+'); output answer=$steps.answer;')
            i.write_text(json.dumps(d));a,b=[cli(cmd,f,i,ok) for cmd,f in [('run',j),('run-text',l)]]
            if ok:assert a==b;exact(json.loads(a),dict(answer=ORACLE[key](d)))
        for key,d in positive:check(key,d,True)
        for key,d in BAD:check(key,d,False)
    print(f'PASS exact 11-op fixture, {len(positive)} dual-DSL positive and {len(BAD)} whole refusals')
if __name__=='__main__':run()
