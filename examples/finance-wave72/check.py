"""Independent exact retrospective financial references; no market or orders."""
from pathlib import Path
from fractions import Fraction as F
import hashlib,itertools,json,random,subprocess,sys,tempfile
root=Path(__file__).resolve().parent
OPS=[
 ('twr','finance.boundary_time_weighted_return_int',dict(periods='records')),
 ('dietz','finance.modified_dietz_return_int',dict(initial='int64',final='int64',horizon='int64',flows='records')),
 ('brinson','finance.brinson_fachler_attribution_int',dict(rows='records',scale='int64')),
 ('variance','finance.portfolio_variance_contributions_int',dict(returns='array',weights='array',scale='int64')),
 ('shortfall','finance.scenario_shortfall_contributions_int',dict(losses='array',weights='array',tail_numerator='int64',tail_denominator='int64')),
 ('tracking','finance.active_tracking_risk_int',dict(portfolio='array',benchmark='array')),
 ('moments','finance.target_partial_moments_int',dict(samples='array',target='int64')),
 ('cashflow','finance.periodic_cashflow_duration_convexity_int',dict(cashflows='records',yield_numerator='int64',yield_denominator='int64')),
 ('execution','finance.saved_execution_shortfall_int',dict(side='string',planned_quantity='int64',decision_price='int64',final_price='int64',fills='records')),
 ('turnover','finance.hypothetical_drift_turnover_int',dict(weights='array',gross_returns='array',target_weights='array',scale='int64',cost_numerator='int64',cost_denominator='int64')),
 ('grid','finance.minimum_variance_weight_grid_int',dict(returns='array',units='int64',minimum_mean='int64')),
]
def field(key,k):
    if k=='weights':return {'variance':'portfolio_weights','shortfall':'scenario_weights','turnover':'starting_weights'}[key]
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
def mean(x):return F(sum(x),len(x))
def var(x):return sum((v-mean(x))**2 for v in x)/(len(x)-1)
def cov(x,y):return sum((a-mean(x))*(b-mean(y)) for a,b in zip(x,y))/(len(x)-1)
def product(x):
    p=1
    for v in x:p*=v
    return p
def twr(d):
    rows=d['periods'];f=[F(r['end']-r['flow'],r['begin']) for r in rows]
    return dict(time_weighted_return=str(product(f)-1),periods=[dict(ordinal=i,period_return=str(v-1),chained_factor=str(product(f[:i+1]))) for i,v in enumerate(f)])
def dietz(d):
    a,b,h=d['initial'],d['final'],d['horizon'];rows=d['flows'];gain=b-a-sum(r['amount'] for r in rows);capital=a+sum(F(h-r['tick'],h)*r['amount'] for r in rows)
    return dict(net_gain=str(gain),weighted_capital=str(capital),modified_dietz_return=str(F(gain)/capital))
def brinson(d):
    s=d['scale'];z=[tuple(F(r[k],s) for k in ('portfolio_weight','benchmark_weight','portfolio_return','benchmark_return')) for r in d['rows']]
    p=sum(a*c for a,b,c,e in z);b=sum(b*e for a,b,c,e in z);out=[];ta=ts=ti=F(0)
    for i,(wp,wb,rp,rb) in enumerate(z):
        a=(wp-wb)*(rb-b);sel=wb*(rp-rb);v=(wp-wb)*(rp-rb);ta+=a;ts+=sel;ti+=v;out.append(dict(ordinal=i,allocation=str(a),selection=str(sel),interaction=str(v)))
    exact(ta+ts+ti,p-b)
    return dict(portfolio_return=str(p),benchmark_return=str(b),active_return=str(p-b),allocation=str(ta),selection=str(ts),interaction=str(ti),groups=out)
def variance(d):
    x=d['returns'];w=[F(v,d['scale']) for v in d['weights']];cols=list(zip(*x));p=[sum(a*b for a,b in zip(r,w)) for r in x]
    # Independent full covariance matrix and Euler row products.
    matrix=[[cov(a,b) for b in cols] for a in cols];cw=[sum(a*b for a,b in zip(row,w)) for row in matrix];cs=[a*b for a,b in zip(cw,w)];v=var(p);exact(sum(cs),v)
    return dict(portfolio_mean=str(mean(p)),sample_variance=str(v),assets=[dict(ordinal=i,asset_mean=str(mean(c)),covariance_with_portfolio=str(cw[i]),variance_contribution=str(cs[i]),variance_share=str(cs[i]/v) if v else None) for i,c in enumerate(cols)])
def shortfall(d):
    x,w=d['losses'],d['weights'];mass=F(sum(w)*d['tail_numerator'],d['tail_denominator']);totals=[sum(r) for r in x]
    boundary=next(v for v in sorted(set(totals),reverse=True) if sum(a for a,b in zip(w,totals) if b>=v)>=mass)
    fraction=F(mass-sum(a for a,b in zip(w,totals) if b>boundary),sum(a for a,b in zip(w,totals) if b==boundary));used=[a*(1 if b>boundary else fraction if b==boundary else 0) for a,b in zip(w,totals)]
    exact(sum(used),mass);parts=[sum(a*v for a,v in zip(used,c))/mass for c in zip(*x)]
    return dict(boundary_loss=str(boundary),boundary_group_fraction=str(fraction),expected_shortfall=str(sum(parts)),components=[dict(ordinal=i,expected_tail_loss_contribution=str(v)) for i,v in enumerate(parts)])
def tracking(d):
    x=[a-b for a,b in zip(d['portfolio'],d['benchmark'])];m=mean(x);v=var(x)
    return dict(mean_active_return=str(m),tracking_error_squared=str(v),information_ratio_squared=str(m*m/v) if v else None,information_ratio_sign=((m>0)-(m<0)) if v else None)
def moments(d):
    x=[v-d['target'] for v in d['samples']];l=[max(-v,0) for v in x];u=[max(v,0) for v in x]
    return dict(below=sum(v<0 for v in x),equal=sum(v==0 for v in x),above=sum(v>0 for v in x),lower_first=str(mean(l)),lower_second=str(mean([v*v for v in l])),upper_first=str(mean(u)),upper_second=str(mean([v*v for v in u])),omega=str(F(sum(u),sum(l))) if sum(l) else None)
def cashflow(d):
    gross=1+F(d['yield_numerator'],d['yield_denominator']);z=[(r['tick'],F(r['amount'])/gross**r['tick']) for r in d['cashflows']];pv=sum(v for t,v in z)
    # Compute direct first and second analytic yield derivatives independently.
    deriv=sum(-t*v/gross for t,v in z);deriv2=sum(t*(t+1)*v/gross**2 for t,v in z)
    return dict(present_value=str(pv),macaulay_duration=str(-deriv*gross/pv),modified_duration=str(-deriv/pv),convexity=str(deriv2/pv))
def execution(d):
    q,price,final=d['planned_quantity'],d['decision_price'],d['final_price'];fills=d['fills'];filled=sum(r['quantity'] for r in fills);left=q-filled;sign=1 if d['side']=='buy' else -1
    # Counterfactual paper notional vs completed valued notional.
    fill=sign*(sum(r['quantity']*r['price'] for r in fills)-filled*price);opp=sign*(left*final-left*price);fees=sum(r['fee'] for r in fills);total=fill+opp+fees
    return dict(filled_quantity=filled,unfilled_quantity=left,fill_slippage=str(fill),opportunity_cost=str(opp),fees=str(fees),total_shortfall=str(total),shortfall_fraction=str(F(total,q*price)))
def turnover(d):
    s=d['scale'];a=[F(w,s)*F(r,s) for w,r in zip(d['weights'],d['gross_returns'])];drift=[v/sum(a) for v in a];delta=[F(t,s)-x for t,x in zip(d['target_weights'],drift)];turn=sum(v for v in delta if v>0);exact(sum(delta),F(0))
    return dict(one_way_turnover=str(turn),hypothetical_cost_fraction=str(turn*F(d['cost_numerator'],d['cost_denominator'])),assets=[dict(ordinal=i,drifted_weight=str(v),target_minus_drift=str(x)) for i,(v,x) in enumerate(zip(drift,delta))])
def grid(d):
    x,u,threshold=d['returns'],d['units'],d['minimum_mean'];dim=len(x[0]);count=0;options=[]
    for w in itertools.product(range(u+1),repeat=dim):
        if sum(w)!=u:continue
        count+=1;p=[sum(F(a*b,u) for a,b in zip(row,w)) for row in x];m=mean(p)
        if m>=threshold:options.append((var(p),w,m))
    if not options:return dict(candidate_count=count,feasible_count=0,weights_units=None,sample_mean=None,sample_variance=None)
    v,w,m=min(options);return dict(candidate_count=count,feasible_count=len(options),weights_units=list(w),sample_mean=str(m),sample_variance=str(v))
ORACLE=dict(twr=twr,dietz=dietz,brinson=brinson,variance=variance,shortfall=shortfall,tracking=tracking,moments=moments,cashflow=cashflow,execution=execution,turnover=turnover,grid=grid)
def period(a,b,c):return dict(begin=a,end=b,flow=c)
def flow(t,a):return dict(tick=t,amount=a)
def group(a,b,c,d):return dict(portfolio_weight=a,benchmark_weight=b,portfolio_return=c,benchmark_return=d)
def fill(q,p,f):return dict(quantity=q,price=p,fee=f)
def cases():
    rng=random.Random(72001);hi=(1<<63)-1;lo=-(1<<63)
    for k in range(8):
        start=100;rows=[]
        for i in range(3):
            flow_=rng.randrange(-10,11);end=start+rng.randrange(-5,6)+flow_;rows.append(period(start,end,flow_));start=end
        yield 'twr',dict(periods=rows)
        yield 'dietz',dict(initial=100,final=start,horizon=3,flows=[flow(i+1,r['flow']) for i,r in enumerate(rows)])
        yield 'brinson',dict(scale=10,rows=[group(3,5,rng.randrange(-8,9),rng.randrange(-8,9)),group(7,5,rng.randrange(-8,9),rng.randrange(-8,9))])
        x=[[rng.randrange(-8,9) for _ in range(3)] for i in range(5)]
        yield 'variance',dict(returns=x,weights=[7,-3,6],scale=10)
        yield 'shortfall',dict(losses=x+[[4,0,0],[0,4,0]],weights=[1,2,3,1,2,4,3],tail_numerator=k+1,tail_denominator=10)
        yield 'tracking',dict(portfolio=[r[0] for r in x],benchmark=[r[1] for r in x])
        yield 'moments',dict(samples=[r[0] for r in x],target=k-3)
        yield 'cashflow',dict(cashflows=[flow(0,1),flow(1,2),flow(3,10)],yield_numerator=k-3,yield_denominator=10)
        yield 'execution',dict(side='buy' if k%2 else 'sell',planned_quantity=10,decision_price=20,final_price=18+k,fills=[fill(4,19,1),fill(3,21,2)])
        yield 'turnover',dict(weights=[2,3,5],gross_returns=[8,10+k,12],target_weights=[3,3,4],scale=10,cost_numerator=1,cost_denominator=100)
        yield 'grid',dict(returns=x,units=4,minimum_mean=k-3)
    yield 'twr',dict(periods=[period(hi,hi,lo)])
    yield 'dietz',dict(initial=hi,final=hi,horizon=hi,flows=[flow(hi,lo)])
    yield 'variance',dict(returns=[[lo,hi],[hi,lo]],weights=[hi,lo+2],scale=1)
    yield 'variance',dict(returns=[[1,2],[1,2]],weights=[1,1],scale=2)
    yield 'shortfall',dict(losses=[[hi,hi], [hi,hi], [lo,lo]],weights=[hi,hi,hi],tail_numerator=1,tail_denominator=2)
    yield 'tracking',dict(portfolio=[lo,hi],benchmark=[hi,lo])
    yield 'tracking',dict(portfolio=[1,1],benchmark=[0,0])
    yield 'moments',dict(samples=[lo,hi],target=lo)
    yield 'cashflow',dict(cashflows=[flow(0,hi),flow(2,hi)],yield_numerator=0,yield_denominator=1)
    yield 'execution',dict(side='sell',planned_quantity=hi,decision_price=hi,final_price=0,fills=[])
    yield 'turnover',dict(weights=[hi,0],gross_returns=[hi,0],target_weights=[0,hi],scale=hi,cost_numerator=1,cost_denominator=1)
    yield 'grid',dict(returns=[[1,1],[1,1]],units=3,minimum_mean=1)
    yield 'grid',dict(returns=[[lo,hi],[hi,lo]],units=2,minimum_mean=hi)
BAD=[
 ('twr',dict(periods=[period(100,110,0),period(109,120,0)])),
 ('twr',dict(periods=[period(1,0,1)])),
 ('dietz',dict(initial=10,final=1,horizon=2,flows=[flow(0,-10)])),
 ('brinson',dict(scale=10,rows=[group(9,10,1,1)])),
 ('variance',dict(returns=[[0,1],[1,0]],weights=[1,1],scale=1)),
 ('shortfall',dict(losses=[[1,2]],weights=[0],tail_numerator=1,tail_denominator=1)),
 ('tracking',dict(portfolio=[1,2],benchmark=[1])),
 ('moments',dict(samples=[False],target=0)),
 ('cashflow',dict(cashflows=[flow(1,1)],yield_numerator=-1,yield_denominator=1)),
 ('execution',dict(side='buy',planned_quantity=1,decision_price=1,final_price=1,fills=[fill(2,1,0)])),
 ('turnover',dict(weights=[1],gross_returns=[0],target_weights=[1],scale=1,cost_numerator=0,cost_denominator=1)),
 ('grid',dict(returns=[[1,2],[2,1]],units=17,minimum_mean=0)),
]
def fixture():
    d=json.loads((root/'input.json').read_bytes());e=json.loads((root/'expected.json').read_bytes())
    for key,_,ports in OPS:exact(ORACLE[key]({k:d[field(key,k)] for k in ports}),e[key])
    exact(e['twr']['time_weighted_return'],'21/100')
    exact(e['shortfall']['expected_shortfall'],'4')
    exact(e['shortfall']['boundary_group_fraction'],'3/4')
    exact(e['execution']['total_shortfall'],'4')
def run():
    fixture();positive=list(cases())
    for key,d in positive:ORACLE[key](d)
    if sys.argv[1:]==['--oracle-only']:print(f'PASS independent finance fixture and {len(positive)} case oracles; native not executed');return
    binary=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(binary.read_bytes()).hexdigest()==sys.argv[2]
    def cli(cmd,f,i,ok):
        p=subprocess.run([str(binary),cmd,str(f),'--input',str(i)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30)
        if ok:assert p.returncode==0 and not p.stderr,(p.returncode,p.stderr);return p.stdout
        assert p.returncode!=0 and not p.stdout,(p.returncode,p.stdout)
    a,b=[cli(cmd,root/f,root/'input.json',True) for cmd,f in [('run','formula.json'),('run-text','formula.loom')]];assert a==b;exact(json.loads(a),json.loads((root/'expected.json').read_bytes()))
    defs={k:(op,ps) for k,op,ps in OPS}
    with tempfile.TemporaryDirectory(prefix='atomloom-finance72-') as t:
        p=Path(t);j=p/'f.json';l=p/'f.loom';i=p/'input.json'
        def check(key,d,ok):
            op,ps=defs[key];j.write_text(json.dumps(dict(schema=1,name='finance_demo',inputs=ps,steps=[dict(id='answer',use=op+'@1.0.0',**{'with':{k:{'ref':'inputs.'+k} for k in ps}})],outputs={'answer':{'ref':'steps.answer'}})))
            l.write_text('loom 1; formula finance_demo; '+' '.join(f'input {k}: {v};' for k,v in ps.items())+' let answer = '+op+'@1.0.0('+','.join(k+'=$inputs.'+k for k in ps)+'); output answer=$steps.answer;')
            i.write_text(json.dumps(d));a,b=[cli(cmd,f,i,ok) for cmd,f in [('run',j),('run-text',l)]]
            if ok:assert a==b;exact(json.loads(a),dict(answer=ORACLE[key](d)))
        for key,d in positive:check(key,d,True)
        for key,d in BAD:check(key,d,False)
    print(f'PASS exact 11-op fixture, {len(positive)} dual-DSL positive and {len(BAD)} whole refusals')
if __name__=='__main__':run()
