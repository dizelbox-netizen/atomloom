"""Independent exact finite sensor-sample digital signal references."""
from pathlib import Path
from fractions import Fraction as F
import hashlib,itertools,json,random,subprocess,sys,tempfile,math
root=Path(__file__).resolve().parent
OPS=[
 ('fir','signal.fir_stream_chunk_int',dict(samples='array',coefficients='array',scale='int64',input_history='array')),
 ('iir','signal.iir_stream_chunk_exact_int',dict(samples='array',numerator='array',denominator='array',input_history='array',output_history='array')),
 ('resample','signal.polyphase_rational_resample_int',dict(samples='array',coefficients='array',scale='int64',up='int64',down='int64',phase='int64')),
 ('cdf','signal.reversible_multilevel_cdf53_lifting_int',dict(values='array',inverse='bool',levels='int64')),
 ('correlation','signal.lagged_overlap_correlation_squared_int',dict(left='array',right='array',max_lag='int64')),
 ('magnitude','signal.fir_magnitude_squared_cosine_int',dict(coefficients='array',scale='int64',cosine_numerator='int64',cosine_denominator='int64')),
 ('delay','signal.fir_group_delay_cosine_int',dict(coefficients='array',cosine_numerator='int64',cosine_denominator='int64')),
 ('wiener','signal.wiener_hopf_finite_filter_int',dict(autocorrelation='array',crosscorrelation='array',target_variance='int64')),
 ('deconv','signal.finite_convolution_deconvolution_int',dict(observed='array',kernel='array')),
 ('fb','signal.forward_backward_fir_reflection_int',dict(samples='array',coefficients='array',scale='int64')),
 ('quant','signal.error_feedback_scalar_quantization_int',dict(samples='array',step='int64',minimum='int64',maximum='int64',initial_error='int64')),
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
def wire(a):return list(map(str,a))
def conv(a,b):
    out=[F(0)]*(len(a)+len(b)-1)
    for i,x in enumerate(a):
        for j,y in enumerate(b):out[i+j]+=x*y
    return out
def tail(x,n):return x[-n:] if n else []
def fir(d):
    x=d['input_history']+d['samples'];h=d['coefficients'];n=len(d['samples']);k=len(d['input_history'])
    z=conv(x,h)[k:k+n]
    return dict(output=wire([v/d['scale'] for v in z]),next_input_history=tail(x,k))
def det(a):
    n=len(a);return sum(((-1)**sum(p[i]>p[j] for i in range(n) for j in range(i+1,n))*math.prod(a[i][p[i]] for i in range(n)) for p in itertools.permutations(range(n))),F(0))
def solve(a,b):
    n=len(a);den=det(a);assert den
    return [det([[b[i] if j==k else a[i][j] for j in range(n)] for i in range(n)])/den for k in range(n)]
def iir(d):
    x=d['input_history']+d['samples'];b=d['numerator'];a=d['denominator'];n=len(d['samples']);past=list(map(F,d['output_history']));k=len(d['input_history'])
    # Solve full finite lower-triangular convolution equations for the chunk.
    bx=conv(x,b)[k:k+n];rhs=[v-sum(a[j]*past[len(past)+i-j] for j in range(i+1,len(a))) for i,v in enumerate(bx)]
    M=[[F(a[i-j]) if 0<=i-j<len(a) else F(0) for j in range(n)] for i in range(n)]
    y=solve(M,rhs)
    return dict(output=wire(y),next_input_history=tail(x,k),next_output_history=wire(tail(past+y,len(past))))
def resample(d):
    x=d['samples'];up=d['up'];z=[0]*((len(x)-1)*up+1)
    for i,v in enumerate(x):z[i*up]=v
    full=conv(z,d['coefficients'])
    return dict(samples=[dict(upsampled_tick=t,value=str(full[t]/d['scale'])) for t in range(d['phase'],len(full),d['down'])])
def cdf(d):
    x=d['values'];n=len(x);sizes=[];k=n
    for _ in range(d['levels']):
        assert k>=2;sizes.append(k);k=(k+1)//2
    def extension(a,i):return a[0] if i<0 else a[-1] if i>=len(a) else a[i]
    def forward(x):
        even=x[::2];raw=x[1::2];detail=[v-(even[i]+extension(even,i+1))//2 for i,v in enumerate(raw)]
        smooth=[v+(extension(detail,i-1)+extension(detail,i)+2)//4 for i,v in enumerate(even)]
        return smooth+detail
    def inverse(x):
        n=len(x);k=(n+1)//2;smooth=x[:k];detail=x[k:]
        even=[v-(extension(detail,i-1)+extension(detail,i)+2)//4 for i,v in enumerate(smooth)]
        odd=[v+(even[i]+extension(even,i+1))//2 for i,v in enumerate(detail)]
        return [even[i//2] if i%2==0 else odd[i//2] for i in range(n)]
    def run(x,inv):
        z=x[:]
        for k in reversed(sizes) if inv else sizes:
            z[:k]=(inverse if inv else forward)(z[:k])
        return z
    z=run(x,d['inverse']);assert run(z,not d['inverse'])==x
    return dict(values=z,prefix_lengths=sizes)
def correlation(d):
    out=[]
    for lag in range(-d['max_lag'],d['max_lag']+1):
        xy=[(a,b) for i,a in enumerate(d['left']) for j,b in enumerate(d['right']) if j-i==lag];sign=score=None
        # Pairwise-difference identity for centered inner products.
        dx=[a-c for (a,b),(c,d) in itertools.combinations(xy,2)];dy=[b-d for (a,b),(c,d) in itertools.combinations(xy,2)];xx=sum(v*v for v in dx);yy=sum(v*v for v in dy)
        if xx and yy:z=sum(a*b for a,b in zip(dx,dy));sign=(z>0)-(z<0);score=str(F(z*z,xx*yy))
        out.append(dict(lag=lag,overlap=len(xy),sign=sign,correlation_squared=score))
    return dict(lags=out)
def response(d):
    c=F(d['cosine_numerator'],d['cosine_denominator']);ss=1-c*c
    # Represent real + imaginary coefficient*i*sin(omega), exact algebra over Q.
    def multiply(a,b):return (a[0]*b[0]-ss*a[1]*b[1],a[0]*b[1]+a[1]*b[0])
    h=(F(0),F(0));moment=(F(0),F(0));z=(F(1),F(0))
    for i,b in enumerate(d['coefficients']):
        h=tuple(a+b*v for a,v in zip(h,z));moment=tuple(a+i*b*v for a,v in zip(moment,z));z=multiply(z,(c,F(-1)))
    return multiply(h,(h[0],-h[1]))[0],multiply(moment,(h[0],-h[1]))[0]
def magnitude(d):
    p,_=response(d);return dict(magnitude_squared=str(p/d['scale']**2))
def delay(d):
    p,m=response(d);return dict(group_delay=str(m/p))
def wiener(d):
    r=d['autocorrelation'];p=d['crosscorrelation'];n=len(r);M=[[F(r[abs(i-j)]) for j in range(n)] for i in range(n)];h=solve(M,p)
    # Direct model quadratic error.
    mse=d['target_variance']-2*sum(x*y for x,y in zip(p,h))+sum(h[i]*M[i][j]*h[j] for i in range(n) for j in range(n));assert mse>=0
    return dict(coefficients=wire(h),model_minimum_mse=str(mse))
def deconv(d):
    y=d['observed'];h=d['kernel'];n=len(y)-len(h)+1
    M=[[F(h[i-j]) if 0<=i-j<len(h) else F(0) for j in range(n)] for i in range(n)];x=solve(M,y[:n]);res=[v-w for v,w in zip(y,conv(x,h))]
    return dict(reconstructed=wire(x),residual=wire(res),exact_convolution=not any(res))
def fb(d):
    x=d['samples'];h=d['coefficients'];n=len(x)
    # Explicit reflection mapping via a repeated index pattern, construct finite operator matrix.
    pattern=list(range(n))+list(range(n-2,0,-1))
    M=[[sum(F(v,d['scale']) for j,v in enumerate(h) if pattern[(i-j)%len(pattern)]==k) for k in range(n)] for i in range(n)]
    def apply(x):return [sum(F(v)*w for v,w in zip(x,r)) for r in M]
    a=apply(x);b=apply(a[::-1])[::-1]
    return dict(forward=wire(a),output=wire(b))
def quant(d):
    step=d['step'];lo=d['minimum'];hi=d['maximum'];err=d['initial_error'];out=[];errors=[]
    for x in d['samples']:
        u=x+err;k=(u-lo)//step;q=min((lo+k*step,lo+(k+1)*step),key=lambda v:(abs(v-u),v));assert lo<=q<=hi and abs(q-u)*2<=step
        err=u-q;out.append(q);errors.append(err)
    assert sum(d['samples'])+d['initial_error']==sum(out)+err
    return dict(quantized=out,error_trace=errors,next_error=err)
ORACLE=dict(fir=fir,iir=iir,resample=resample,cdf=cdf,correlation=correlation,magnitude=magnitude,delay=delay,wiener=wiener,deconv=deconv,fb=fb,quant=quant)
def cases():
    rng=random.Random(88001)
    for i in range(8):
        x=[rng.randrange(-6,7) for _ in range(3+i%3)];h=[1,-2,3];yield 'fir',dict(samples=x,coefficients=h,scale=2,input_history=[1,-1])
        yield 'iir',dict(samples=x,numerator=[1,2],denominator=[2,-1,1],input_history=[1],output_history=['1/3','-1/2'])
        yield 'resample',dict(samples=x,coefficients=h,scale=3,up=1+i%3,down=1+i%4,phase=i%(1+i%4))
        yield 'cdf',dict(values=x,inverse=False,levels=2);yield 'cdf',dict(values=cdf(dict(values=x,inverse=False,levels=2))['values'],inverse=True,levels=2)
        yield 'correlation',dict(left=x,right=[rng.randrange(-5,6) for _ in range(5)],max_lag=4)
        p=dict(coefficients=[2,1,3],cosine_numerator=i-3,cosine_denominator=5)
        yield 'magnitude',dict(p,scale=2);yield 'delay',p
        yield 'wiener',dict(autocorrelation=[4,1],crosscorrelation=[i%3,1],target_variance=5)
        y=[int(v) for v in conv(x,h)];y[-1]+=i%2;yield 'deconv',dict(observed=y,kernel=h)
        yield 'fb',dict(samples=x,coefficients=h,scale=2)
        yield 'quant',dict(samples=x,step=3,minimum=-12,maximum=12,initial_error=i%3-1)
    yield 'fir',dict(samples=[-(1<<63),(1<<63)-1],coefficients=[(1<<63)-1],scale=1,input_history=[])
    yield 'iir',dict(samples=[1],numerator=[2],denominator=[-3],input_history=[],output_history=[])
    yield 'resample',dict(samples=[1],coefficients=[1],scale=1,up=1,down=2,phase=1)
    yield 'cdf',dict(values=[-(1<<63)]*3,inverse=False,levels=2)
    yield 'cdf',dict(values=list(range(256)),inverse=False,levels=8)
    yield 'cdf',dict(values=cdf(dict(values=list(range(256)),inverse=False,levels=8))['values'],inverse=True,levels=8)
    yield 'correlation',dict(left=[1,1],right=[2,3],max_lag=0)
    yield 'magnitude',dict(coefficients=[1,-1],scale=1,cosine_numerator=1,cosine_denominator=1)
    yield 'delay',dict(coefficients=[0,5],cosine_numerator=0,cosine_denominator=1)
    yield 'wiener',dict(autocorrelation=[2],crosscorrelation=[2],target_variance=2)
    yield 'deconv',dict(observed=[2,4],kernel=[2,4])
    yield 'fb',dict(samples=[7],coefficients=[2,1],scale=3)
    yield 'quant',dict(samples=[1,-1,1,-1],step=2,minimum=-4,maximum=4,initial_error=0)
    yield 'quant',dict(samples=[5],step=2,minimum=-4,maximum=4,initial_error=0)
    yield 'quant',dict(samples=[-4],step=2,minimum=-4,maximum=4,initial_error=0)
    yield 'quant',dict(samples=[-1],step=2,minimum=-4,maximum=4,initial_error=0)
BAD=[
 ('fir',dict(samples=[1],coefficients=[1,1],scale=1,input_history=[])),
 ('iir',dict(samples=[1],numerator=[1],denominator=[1,1],input_history=[],output_history=['2/4'])),
 ('resample',dict(samples=[1],coefficients=[1],scale=1,up=1,down=2,phase=2)),
 ('cdf',dict(values=[-(1<<63),(1<<63)-1,-(1<<63)],inverse=False,levels=2)),
 ('cdf',dict(values=[1,2,3],inverse=False,levels=3)),
 ('cdf',dict(values=[1,2,3],inverse=False,levels=1)),
 ('correlation',dict(left=[1],right=[1],max_lag=-1)),
 ('magnitude',dict(coefficients=[1],scale=1,cosine_numerator=2,cosine_denominator=1)),
 ('delay',dict(coefficients=[1,-1],cosine_numerator=1,cosine_denominator=1)),
 ('wiener',dict(autocorrelation=[1,2],crosscorrelation=[0,0],target_variance=1)),
 ('deconv',dict(observed=[1,2],kernel=[0,1])),
 ('fb',dict(samples=[1],coefficients=[1],scale=0)),
 ('quant',dict(samples=[20],step=2,minimum=-4,maximum=4,initial_error=0)),
 ('quant',dict(samples=[-5],step=2,minimum=-4,maximum=4,initial_error=0)),
 ('quant',dict(samples=[6],step=2,minimum=-4,maximum=4,initial_error=0)),
]
def field(key,k):return key+'_'+k
def fixture():
    d=json.loads((root/'input.json').read_bytes());e=json.loads((root/'expected.json').read_bytes())
    for key,_,ports in OPS:exact(ORACLE[key]({k:d[field(key,k)] for k in ports}),e[key])
    exact(e['fir']['output'],['1/2','3/2','5/2'])
    exact(e['magnitude']['magnitude_squared'],'2')
    exact(e['delay']['group_delay'],'1/2')
    exact(e['deconv']['exact_convolution'],True)
    q=dict(step=2,minimum=-4,maximum=4,initial_error=0)
    exact(quant(dict(q,samples=[5])),dict(quantized=[4],error_trace=[1],next_error=1))
    exact(quant(dict(q,samples=[-1])),dict(quantized=[-2],error_trace=[1],next_error=1))
    for v in (-5,6):
        try:quant(dict(q,samples=[v]))
        except AssertionError:pass
        else:raise AssertionError("infinite grid saturation must refuse")
    exact(e['cdf'],dict(values=[3,5,0,3,4],prefix_lengths=[5,3]))

def run():
    fixture();positive=list(cases())
    for key,d in positive:ORACLE[key](d)
    if sys.argv[1:]==['--oracle-only']:print(f'PASS independent sensor/DSP fixture and {len(positive)} case oracles; native not executed');return
    binary=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(binary.read_bytes()).hexdigest()==sys.argv[2]
    def cli(cmd,f,i,ok):
        p=subprocess.run([str(binary),cmd,str(f),'--input',str(i)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30)
        if ok:assert p.returncode==0 and not p.stderr,(p.returncode,p.stderr);return p.stdout
        assert p.returncode!=0 and not p.stdout,(p.returncode,p.stdout)
    a,b=[cli(cmd,root/f,root/'input.json',True) for cmd,f in [('run','formula.json'),('run-text','formula.loom')]];assert a==b;exact(json.loads(a),json.loads((root/'expected.json').read_bytes()))
    defs={k:(op,ps) for k,op,ps in OPS}
    with tempfile.TemporaryDirectory(prefix='atomloom-dsp88-') as t:
        p=Path(t);j=p/'f.json';l=p/'f.loom';i=p/'input.json'
        def check(key,d,ok):
            op,ps=defs[key];j.write_text(json.dumps(dict(schema=1,name='dsp_demo',inputs=ps,steps=[dict(id='answer',use=op+'@1.0.0',**{'with':{k:{'ref':'inputs.'+k} for k in ps}})],outputs={'answer':{'ref':'steps.answer'}})))
            l.write_text('loom 1; formula dsp_demo; '+' '.join(f'input {k}: {v};' for k,v in ps.items())+' let answer = '+op+'@1.0.0('+','.join(k+'=$inputs.'+k for k in ps)+'); output answer=$steps.answer;')
            i.write_text(json.dumps(d));a,b=[cli(cmd,f,i,ok) for cmd,f in [('run',j),('run-text',l)]]
            if ok:assert a==b;exact(json.loads(a),dict(answer=ORACLE[key](d)))
        for key,d in positive:check(key,d,True)
        for key,d in BAD:check(key,d,False)
    print(f'PASS exact 11-op fixture, {len(positive)} dual-DSL positive and {len(BAD)} whole refusals')
if __name__=='__main__':run()
