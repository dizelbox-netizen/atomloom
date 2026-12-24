"""Independent finite calendar interval/ratio oracle; no actual exchange history."""
import copy
import hashlib
import json
import subprocess
import sys
import tempfile
from datetime import datetime, timezone
from fractions import Fraction
from pathlib import Path

HERE = Path(__file__).resolve().parent
MAX = 10**12
REGIMES = ('regular', 'weekend', 'unknown')

def exact(a,b):
    return type(a) is type(b) and (a.keys()==b.keys() and all(exact(a[k],b[k]) for k in a) if isinstance(a,dict) else len(a)==len(b) and all(exact(x,y) for x,y in zip(a,b)) if isinstance(a,list) else a==b)

def textkey(k):
    return type(k) is str and 0<len(k.encode('utf8'))<=256 and '\ufffd' not in k

def integer(n):
    return type(n) is int and -2**63<=n<2**63

def interval(x):
    if not textkey(x['key']) or not integer(x['start']) or not integer(x['end']) or x['start']>=x['end']:
        raise ValueError('interval')

def oracle(inp):
    obs,cal=inp['observations'],inp['calendar']
    if len(obs)>64 or len(cal)>64:
        raise ValueError('cap')
    for c in cal:
        if set(c)!={'key','start','end','regime'} or c['regime'] not in REGIMES[:2]:
            raise ValueError('calendar')
        interval(c)
    # Quadratic direct intersection of all pairs, independent of sorted sweep.
    for i,a in enumerate(cal):
        for b in cal[i+1:]:
            if a['key']==b['key'] and max(a['start'],b['start'])<min(a['end'],b['end']):
                raise ValueError('overlap')
    annotated=[]
    ids=set()
    for o in obs:
        if set(o)!={'id','key','start','end','traded','gross_delta','charged_fee','capital'}: raise ValueError('shape')
        interval(o)
        if type(o['id']) is not str or not 0<len(o['id'])<=64 or o['id'] in ids: raise ValueError('id')
        ids.add(o['id'])
        g,f,c=o['gross_delta'],o['charged_fee'],o['capital']
        if not all(integer(v) for v in (g,f,c)) or not (-MAX<=g<=MAX and 0<=f<=MAX and 0<=c<=MAX) or type(o['traded']) is not bool:
            raise ValueError('amount')
        if not (c>0 if o['traded'] else g==f==c==0): raise ValueError('trade')
        same=[x for x in cal if x['key']==o['key']]
        cover=[x for x in same if x['start']<=o['start'] and o['end']<=x['end']]
        overlap=[x for x in same if max(x['start'],o['start'])<min(x['end'],o['end'])]
        label=cover[0]['regime'] if cover else 'unknown'
        reason='contained' if cover else 'crossing' if overlap else 'gap' if same else 'unknown_key'
        annotated.append(dict(o,net_delta=g-f,regime=label,coverage_reason=reason))
    summaries=[]
    for label in REGIMES:
        rows=[x for x in annotated if x['regime']==label]
        sums={k+'_sum':sum(x[k] for x in rows) for k in ('gross_delta','charged_fee','net_delta','capital')}
        ratio=None
        if sums['capital_sum']:
            q=Fraction(sums['net_delta_sum'],sums['capital_sum'])
            ratio={'numerator':str(q.numerator),'denominator':str(q.denominator)}
        summaries.append(dict(key=label,ratio=ratio,observation_count=len(rows),trade_count=sum(x['traded'] for x in rows),**sums))
    return dict(annotated=annotated,summaries=summaries,coverage_complete=not any(x['regime']=='unknown' for x in annotated))

def tick(s):
    # Date names only label this intentionally synthetic fixture, not calendar inference.
    return int(datetime.fromisoformat(s).replace(tzinfo=timezone.utc).timestamp())

def session(start,end,regime,key='XYZ'):
    return dict(key=key,start=tick(start),end=tick(end),regime=regime)

def obs(id,start,end,g=0,f=0,c=0,key='XYZ',traded=False):
    return dict(id=id,key=key,start=tick(start),end=tick(end),traded=traded,gross_delta=g,charged_fee=f,capital=c)

SAMPLE=dict(calendar=[
    session('2026-12-18T10:00','2026-12-18T11:00','regular'),
    session('2026-12-19T10:00','2026-12-19T10:30','weekend')],
    observations=[
    obs('f1','2026-12-18T10:00','2026-12-18T10:15',20,2,100,traded=True),
    obs('f2','2026-12-18T10:45','2026-12-18T11:00',-7,3,100,traded=True),
    obs('s1','2026-12-19T10:00','2026-12-19T10:15',12,2,200,traded=True),
    obs('s2','2026-12-19T10:15','2026-12-19T10:30'),
    obs('cross','2026-12-19T10:25','2026-12-19T10:40',100,5,100,traded=True),
    obs('gap','2026-12-19T10:30','2026-12-19T10:45',-8,2,100,traded=True),
    obs('missing','2026-12-19T10:00','2026-12-19T10:15',1,1,100,key='OTHER',traded=True)])
def positives():
    yield SAMPLE
    x=copy.deepcopy(SAMPLE); x['calendar'][1]['regime']='regular'; yield x
    x=copy.deepcopy(SAMPLE); x['calendar'].reverse(); yield x
    x=copy.deepcopy(SAMPLE); x['calendar']=[]; yield x
    x=copy.deepcopy(SAMPLE); x['observations']=[]; yield x
    x=copy.deepcopy(SAMPLE); x['observations']=x['observations'][:4]; yield x
    x=copy.deepcopy(SAMPLE); x['calendar'][1]['end']=tick('2026-12-19T10:45'); yield x
    # Touching intervals allowed, but a row spanning both is crossing even when labels equal.
    yield {'calendar':[dict(key='k',start=0,end=2,regime='regular'),dict(key='k',start=2,end=4,regime='regular')],'observations':[dict(id='x',key='k',start=1,end=3,traded=False,gross_delta=0,charged_fee=0,capital=0)]}
    yield {'calendar':[dict(key='k',start=-2**63,end=2**63-1,regime='weekend')],'observations':[dict(id='x',key='k',start=-2**63,end=2**63-1,traded=True,gross_delta=-MAX,charged_fee=MAX,capital=MAX)]}
    yield {'calendar':[dict(key='k',start=0,end=64,regime='regular')],'observations':[dict(id=str(i),key='k',start=i,end=i+1,traded=True,gross_delta=MAX,charged_fee=MAX,capital=MAX) for i in range(64)]}

def refusals():
    for field,value in [('id',''),('id','z'*65),('id','f2'),('traded',1),('capital',0),('capital',MAX+1),('gross_delta',-MAX-1),('charged_fee',-1),('gross_delta',True),('start',SAMPLE['observations'][0]['end']),('key','')]:
        x=copy.deepcopy(SAMPLE); x['observations'][0][field]=value; yield x
    for field,value in [('regime','unknown'),('start',SAMPLE['calendar'][0]['end']),('key','')]:
        x=copy.deepcopy(SAMPLE); x['calendar'][0][field]=value; yield x
    x=copy.deepcopy(SAMPLE); x['observations'][0]['extra']=0; yield x
    x=copy.deepcopy(SAMPLE); x['calendar'][0]['extra']=0; yield x
    x=copy.deepcopy(SAMPLE); x['observations'][3]['gross_delta']=1; yield x
    x=copy.deepcopy(SAMPLE); x['calendar'].append(dict(x['calendar'][0])); yield x
    x=copy.deepcopy(SAMPLE); x['calendar'] += [dict(key='UNQUERIED',start=0,end=2,regime='regular'),dict(key='UNQUERIED',start=1,end=3,regime='weekend')]; yield x
    x=copy.deepcopy(SAMPLE); x['observations']=[dict(x['observations'][0],id=str(i)) for i in range(65)]; yield x
    x=copy.deepcopy(SAMPLE); x['calendar']=[dict(key=str(i),start=0,end=1,regime='regular') for i in range(65)]; yield x

def validate():
    assert exact(json.loads((HERE/'input.json').read_text()),SAMPLE)
    a=oracle(SAMPLE);assert exact(a,json.loads((HERE/'expected.json').read_text()))
    assert [x['ratio'] for x in a['summaries']]==[dict(numerator='1',denominator='25'),dict(numerator='1',denominator='20'),dict(numerator='17',denominator='60')]
    assert [x['coverage_reason'] for x in a['annotated']]==['contained']*4+['crossing','gap','unknown_key']
    ps=list(positives());rs=list(refusals())
    for p in ps:oracle(p)
    for r in rs:
        try:oracle(r)
        except ValueError:pass
        else:raise AssertionError('invalid oracle fixture')
    print('Independent synthetic oracle:',len(ps),'positive',len(rs),'refusal cases')
    return ps,rs

def main():
    ps,rs=validate()
    if sys.argv[1:]==['--oracle-only']:return
    cli=Path(sys.argv[1]).resolve()
    assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=30)
    with tempfile.TemporaryDirectory(prefix='session-proof-') as td:
        t=Path(td); i=t/'input.json';c=call('compile-text',HERE/'flow.loom')
        assert c.returncode==0 and not c.stderr,c.stderr
        # Semantic parity of checked-in JSON and text-compiled JSON, exact type and raw output equality.
        assert exact(json.loads(c.stdout),json.loads((HERE/'flow.loom.json').read_text()))
        for p,reject in [(x,False) for x in ps]+[(x,True) for x in rs]:
            i.write_text(json.dumps(p,separators=(',',':')))
            a=call('run-text',HERE/'flow.loom','--input',i)
            b=call('run',HERE/'flow.loom.json','--input',i)
            if reject:
                assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(a,b)
            else:
                assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(a,b)
                assert exact(json.loads(a.stdout),oracle(p)),(a.stdout,oracle(p))
    print('Native dual DSL synthetic audit PASS')
if __name__=='__main__':main()
