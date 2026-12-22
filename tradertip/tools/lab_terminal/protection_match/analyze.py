"""Exact allocation on common executed shares. No matching on a nearby time or price."""
from datetime import datetime as DT,timedelta,timezone
from decimal import Decimal as D, ROUND_FLOOR,ROUND_CEILING,localcontext
from fractions import Fraction as Q
from itertools import product
from pathlib import Path
import csv,gzip,json,sys,hashlib
from collections import Counter

ROOT=Path(__file__).resolve().parents[3]
EV=ROOT/'docs/ui-audit/evidence'
KEYS=('period','delay','cost')
MODES=('baseline','weak','persistent')
MSK=timezone(timedelta(hours=3))
M=timedelta(minutes=1)
ZERO=Q(0)


def check(ok,why):
    if not ok:
        raise ValueError(why)


def stamp(s):
    t=DT.fromisoformat(s)
    check(t.tzinfo is not None,'naive date')
    return t.astimezone(MSK)


def number(q):
    with localcontext() as context:
        context.prec=48
        return format((D(q.numerator)/D(q.denominator)).quantize(D('.000000000001')),'f').rstrip('0').rstrip('.') or '0'


def ledger(run,roster):
    # Recalculate price, cost, volume and all cash changes from the fills.
    positions={}
    current=None
    previous=None
    mult=1 if run['cost']=='base' else 2
    fee=Q(mult,2000)
    lag=run['delay']
    for f in run['fills']:
        t,n=f['Ticker'],int(f['strategyID'])
        q,p=f['Shares'],Q(f['Price'])
        at,src,eligible=(stamp(f[k]) for k in ('KnownAt','SourceMinute','EligibleAt'))
        bound=(2,5) if run['period']=='early' else (6,11)
        check(src.year==2026 and bound[0]<=src.month<=bound[1] and (n,t) in roster and
            eligible<=src==at-M and (previous is None or previous<=at),'time, period or pair')
        previous=at
        tick=D(str(f['Tick']))
        sign=1 if f['Entry'] else -1
        raw=D(str(f['CandleOpen']))*(1+sign*mult*D('.0007'))
        mark=(raw/tick).to_integral_value(rounding=ROUND_CEILING if sign==1 else ROUND_FLOOR)*tick
        check(Q(mark)==p and q>0 and q%f['Lot']==0 and q*20<=f['MinuteVolume'] and
            Q(f['CommissionRub'])==fee*p*q and len(f['DataSHA256'])==64,'price, fees or liquidity')
        if f['Entry']:
            k=n,t,at,p
            check(current is None and k not in positions and not Q(f['RealizedNetRub']),'overlap')
            current=positions[k]=dict(key=k,shares=q,left=q,sold=[],net=ZERO,kind='ordinary',closed=None)
        else:
            check(current and current['key'][:2]==(n,t) and current['left']>=q,'unmatched sale')
            profit=q*(p*(1-fee)-current['key'][3]*(1+fee))
            check(profit==Q(f['RealizedNetRub']),'net')
            current['left']-=q
            current['sold'].append((at,eligible,p,q))
            current['net']+=profit
            if not current['left']:
                current['closed']=at
                current=None
    index={k[:3]:pos for k,pos in positions.items()}
    check(len(index)==len(positions),'ambiguous entries')
    for s in run['signals']:
        pos=index[int(s['number']),s['ticker'],stamp(s['opened'])]
        decision=stamp(s['signal'])
        check(pos['key'][2]<decision and s['result'] in ('filled','expired'),'signal')
        if s['result']=='filled':
            check(len(pos['sold'])==1 and pos['kind']=='ordinary' and not pos['left'],'duplicate signal')
            at,eligible,price,count=pos['sold'][0]
            check(stamp(s['known'])==at==eligible+M==decision+(lag+1)*M and price>=Q(s['limit']) and count==pos['shares'],'signal timing')
            pos['kind']=s['kind']
    check(sum(x['left'] for x in positions.values())==run['remaining'] and
        sum((x['net'] for x in positions.values() if x['closed']),ZERO)==Q(run['closed']),'ledger')
    return positions


def split(a,b):
    # Use average proceeds per share for split sales. No assumptions about which
    # individual lot would have executed first at a different order size.
    if not a or not a['closed']:
        return 0,ZERO,ZERO,b['net'] if b and b['closed'] else ZERO,ZERO
    if not b or not b['closed']:
        return 0,ZERO,ZERO,ZERO,-a['net']
    q=min(a['shares'],b['shares'])
    x,y=a['net']/a['shares'],b['net']/b['shares']
    return q,q*(y-x),(b['shares']-q)*y-(a['shares']-q)*x,ZERO,ZERO


def compare(ref,cur,old,new,prior):
    mode=cur['mode']
    signal=mode+'_exit'
    row=dict(mode=mode,**{k:cur[k] for k in KEYS})
    cnt=Counter()
    amt=Counter()
    lines=[]
    for key in sorted(old.keys()|new.keys(),key=lambda k:(k[2],k[0],k[1],k[3])):
        a,b=old.get(key),new.get(key)
        n,t,when,price=key
        q,sale,size,added,removed=split(a,b)
        effect=sale+size+added+removed
        check(effect==(b['net'] if b and b['closed'] else ZERO)-(a['net'] if a and a['closed'] else ZERO),'per trade')
        amt.update(dict(sale=sale,size=size,added=added,removed=removed))
        if a and b and bool(a['closed'])!=bool(b['closed']):
            cnt['differentStatus']+=1
        if q:
            cnt['paired']+=1
            cnt['sizeChanged']+=a['shares']!=b['shares']
            cnt['splitSales']+=len(a['sold'])>1 or len(b['sold'])>1
            if b['kind']==signal:
                cnt['newRule']+=1
                time='earlier' if b['closed']<a['closed'] else 'later' if b['closed']>a['closed'] else 'sameTime'
                cnt[time]+=1
                amt[time]+=sale
                if time=='earlier':
                    cnt['better' if sale>0 else 'worse' if sale<0 else 'flat']+=1
                    cnt['saved']+=a['net']<0<b['net']
                    cnt['lost']+=b['net']<0<a['net']
                    amt['help']+=max(sale,ZERO)
                    amt['harm']+=min(sale,ZERO)
            else:
                amt['otherSales']+=sale
        else:
            cnt['added']+=bool(b and b['closed'])
            cnt['removed']+=bool(a and a['closed'])
        d=dict(**row,number=n,ticker=t,entered=when.isoformat(),price=number(price),matched=q,
               sale=number(sale),size=number(size),added=number(added),removed=number(removed))
        for label,pos in [('old',a),('new',b)]:
            d[label+'Shares']=pos['shares'] if pos else ''
            d[label+'Closed']=pos['closed'].isoformat() if pos and pos['closed'] else ''
            d[label+'Net']=number(pos['net']) if pos and pos['closed'] else ''
            d[label+'Kind']=pos['kind'] if pos and pos['closed'] else 'open' if pos else ''
        lines.append(d)
    closed=Q(cur['closed'])-Q(ref['closed'])
    total=Q(cur['total'])-Q(ref['total'])
    amt['unclosed']=total-closed
    amt['mix']=amt['added']+amt['removed']
    amt['total']=total
    amt['closed']=closed
    check(amt['sale']==amt['earlier']+amt['later']+amt['sameTime']+amt['otherSales'] and
        amt['earlier']==amt['help']+amt['harm'] and
        amt['sale']+amt['size']+amt['mix']==closed,'components')
    check(ref['pin']==prior['baselineSHA'] and cur['pin']==prior['sha'] and Q(prior['difference'])==total and
        Q(prior['closedDifference'])==closed and Q(ref['total'])==Q(prior['original']) and Q(cur['total'])==Q(prior['defense'])
        and cnt['paired']+cnt['added']==prior['trades'] and cnt['paired']+cnt['removed']==prior['oldTrades'],'prior receipt')
    cuts=[s for s in cur['signals'] if s['kind']==signal]
    check(len(cuts)==prior['signals'] and sum(s['result']=='filled' for s in cuts)==prior['filled'],'order count')
    row.update(old=prior['oldTrades'],new=prior['trades'],triggerFills=prior['filled'])
    row.update({k:cnt[k] for k in ('paired','sizeChanged','splitSales','added','removed','differentStatus','newRule',
                                'earlier','later','sameTime','better','worse','flat','saved','lost')})
    row.update({k+'Rub':number(Q(amt[k])) for k in ('total','closed','sale','size','mix','added','removed','unclosed',
                                              'earlier','later','sameTime','otherSales','help','harm')})
    return row,lines


def read(path):
    return json.loads(path.read_bytes())


def table(rows):
    import io
    out=io.StringIO()
    writer=csv.DictWriter(out,fieldnames=list(rows[0]),lineterminator='\n')
    writer.writeheader()
    writer.writerows(rows)
    return out.getvalue().encode()


def analyze(source):
    data=json.loads(gzip.decompress((source/'replay.json.gz').read_bytes()))
    check(data['protocol']==hashlib.sha256((EV/'protection-match-2026-12-21/PROTOCOL.md').read_bytes()).hexdigest()
        and not any(data[k] for k in ('installed','executionAuthorized','validatedOOS')),'protocol')
    roster=set(map(tuple,data['roster']))
    check(len(roster)==len(data['roster'])==93,'roster')
    def key(row):
        return tuple(row[k] for k in KEYS)
    prior={}
    for mode,file in [('weak','protection-weak-2026-12-20/results.json'),('persistent','proactive-week-2026-12-20/defense.json')]:
        original=read(EV/file)
        check(original['selection']==data['selection'] and not original['passed'],'reference roster')
        prior.update({(mode,key(r)):r for r in original['results']})
    runs={(r['mode'],key(r)):r for r in data['runs']}
    grid=list(product(('early','late'),(2,5),('base','double-cost-delay')))
    check(set(runs)==set(product(MODES,grid)) and len(data['runs'])==24 and len(prior)==16,'coverage')
    summary=[]
    positions=[]
    for k in grid:
        ref=runs['baseline',k]
        old=ledger(ref,roster)
        for mode in MODES[1:]:
            cur=runs[mode,k]
            new=ledger(cur,roster)
            r,rows=compare(ref,cur,old,new,prior[mode,k])
            summary.append(r)
            positions.extend(rows)
    return {'effects.csv':table(summary),'positions.csv.gz':gzip.compress(table(positions),mtime=0)}


def main(source,dest):
    results=analyze(source)
    for name,body in results.items():
        if dest:
            with (dest/name).open('xb') as f:
                f.write(body)
        else:
            check((source/name).read_bytes()==body,'changed '+name)
    print('Сверены 24 набора исполнений и 16 разложений результата.')


if __name__=='__main__':
    main(Path(sys.argv[1]),Path(sys.argv[2]) if len(sys.argv)==3 else None)
