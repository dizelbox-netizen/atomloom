"""Separate price moves, execution costs, constrained quantities and same-day rebuys."""
from collections import defaultdict
from decimal import Decimal as D, ROUND_CEILING, ROUND_FLOOR
from fractions import Fraction as Q
from pathlib import Path
import gzip
import sys

sys.path.insert(0,str(Path(__file__).resolve().parent))
from minute_audit import DOC, review, ensure, read, save, workspace
from baseline import ap, study, trial

ZERO = D(0)
MONEY = ('gross','spread','slip','rounding','fees','net','mark','dividends')
SIGNALS = ('price','volume','both','no_print','filled')


def price(value, step, buy, mult):
    raw = value*(1+(1 if buy else -1)*mult*D('.0007'))
    return (raw/step).to_integral_value(rounding=ROUND_CEILING if buy else ROUND_FLOOR)*step


def execution(f, mult):
    buy, shares = f['Entry'],f['Shares']
    original, unit, tick = D(str(f['CandleOpen'])),D(f['Price']),D(str(f['Tick']))
    volume = f['MinuteVolume']//(20*f['Lot'])*f['Lot']
    ensure(0<shares<=volume and shares%f['Lot']==0 and unit==price(original,tick,buy,mult),'execution')
    fee=D(f['CommissionRub'])
    ensure(fee==shares*unit*D('.0005')*mult,'commission')
    spread,slip=shares*original*D('.0004')*mult,shares*original*D('.0003')*mult
    sign=-1 if buy else 1
    rounding=sign*(original-unit)*shares-spread-slip
    ensure(0<=rounding<tick*shares,'rounding')
    if buy:
        requested=int(f['EntryOrder']['Shares'])
        ensure(shares==min(volume,requested),'size')
    return dict(gross=sign*original*shares,fees=fee,spread=spread,slip=slip,rounding=rounding)


def account(run, header, purchases, pins, terms):
    part, mode, cost=header['period'],header['mode'],header['cost']
    mult=1 if cost=='base' else 2
    arm=ap.a.ledger.arm(run,cost)
    signals=[]
    ap.verify_trace(run,part,'active',cost,pins,signals)
    events=defaultdict(list)
    for s in signals:
        events[s['ticker'],s['opened']].append('filled' if s['result']=='filled' else s['cause'])
    groups=[]
    for f in arm['Fills']:
        if f['Entry']:
            groups.append([])
        groups[-1].append(f)
    equity=D(1000000)
    closed={}
    rows=[]
    for i,(fills,b) in enumerate(zip(groups,purchases,strict=True)):
        first=fills[0]
        t=first['Ticker']
        q=first['Shares']
        ensure(b['opened']==first['KnownAt'] and b['ticker']==t and int(b['shares'])==q and
               b['strategy']==first['strategyID'] and equity==D(first['EntryOrder']['EquityRub']),'cash or binding')
        sold=sum(x['Shares'] for x in fills[1:])
        ensure(sold==q or (not sold and i==len(groups)-1),'partial position at end')
        prev=closed.get(t)
        ensure(not prev or prev['closed']<=b['at'],'sale after decision')
        repeat=bool(prev and prev['closed'][:10]==b['at'][:10])
        outcomes=events.pop((t,b['opened']),[])
        ensure(set(outcomes)<=set(SIGNALS) and outcomes.count('filled')<=1,'unknown signal')
        row=dict(**{k:b[k] for k in ('period','delay','cost','mode','ticker','strategy','at','opened','state')},
                 unit=first['Price'],shares=q,requested=first['EntryOrder']['Shares'],
                 clipped=int(q<int(first['EntryOrder']['Shares'])),parts=len(fills)-1,
                 closed=fills[-1]['KnownAt'] if sold else '',rebuy=int(repeat),
                 afterProtection=int(repeat and prev['filled']),sameStrategy=int(repeat and b['strategy']==prev['strategy']),
                 **{s:outcomes.count(s) for s in SIGNALS},**{k:ZERO for k in MONEY})
        payments=[execution(f,mult) for f in fills]
        if sold:
            for item in payments:
                for k,value in item.items():
                    row[k]+=value
            row['net']=row['gross']-row['spread']-row['slip']-row['rounding']-row['fees']
            ensure(row['net']==sum(D(f['RealizedNetRub']) for f in fills),'sale')
            closed[t]=row
        else:
            day=arm['Through']
            raw=ap.pl.tape(t,day,pins[day][t])[day+'T18:39:00+03:00']
            ensure(raw[4]>0 and q==int(header['residualShares']),'mark')
            unit=price(D(str(raw[3])),D(terms[day][t]['Tick']),False,mult)
            fee=mult*D('.0005')
            row['mark']=q*(unit*(1-fee)-D(first['Price'])*(1+fee))
        # Check zero distributions against each subsequent equity snapshot,
        # including the last marked balance. Never assign unexplained cash to fees.
        equity+=row['net']+row['mark']
        if mode=='baseline':
            ensure(D(b['originalNet'])==row['net']+row['mark'],'baseline payment')
        rows.append(row)
    ensure(not events and equity==D(1000000)+D(header['net']),'unreconciled distribution, cash or mark')
    ensure(sum(r['gross'] for r in rows)==D(header['gross']) and
           sum(r['net'] for r in rows)==D(header['closedRub']) and
           sum(r['filled'] for r in rows)==int(header['protected']),'totals')
    return rows


def summary(rows):
    head=rows[0]
    for label,subset in (
        ('all',rows),('above',[r for r in rows if r['state']=='above']),
        ('short',[r for r in rows if r['state']=='insufficient']),
        ('below',[r for r in rows if r['state']=='not_above']),
        ('aboveFirst',[r for r in rows if r['state']=='above' and not r['rebuy']]),
        ('aboveRebuy',[r for r in rows if r['state']=='above' and r['rebuy']]),
        ('aboveAfterProtection',[r for r in rows if r['state']=='above' and r['afterProtection']]),
        ('aboveClipped',[r for r in rows if r['state']=='above' and r['clipped']]),
        ('aboveFull',[r for r in rows if r['state']=='above' and not r['clipped']]),
        ('aboveVKCO135',[r for r in rows if r['state']=='above' and r['ticker']=='VKCO' and r['strategy']=='135'])):
        lost=[r for r in subset if r['net']<0]
        yield dict(**{k:head[k] for k in ('period','delay','cost','mode')},group=label,entries=len(subset),
                   closed=sum(bool(r['closed']) for r in subset),losses=len(lost),
                   costLosses=sum(r['gross']>=0 for r in lost),noSignalLosses=sum(not any(r[k] for k in SIGNALS) for r in lost),
                   expiredOnlyLosses=sum(not r['filled'] and any(r[k] for k in SIGNALS) for r in lost),
                   protectedLosses=sum(r['filled'] for r in lost),split=sum(r['parts']>1 for r in subset),
                   **{k:sum(r[k] for r in subset) for k in ('rebuy','afterProtection','clipped')+SIGNALS+MONEY})


def allocation(a,b):
    def index(rows):
        positions={(r['ticker'],r['strategy'],r['opened'],r['unit']):r for r in rows if r['closed']}
        ensure(len(positions)==sum(bool(r['closed']) for r in rows),'duplicate fill')
        return positions
    x,y=index(a),index(b)
    common=x.keys()&y.keys()
    # Mean net per share includes all partial exits. Attribute the shared
    # quantity to execution and the difference in quantity to position size.
    size=exit_delta=Q()
    for k in sorted(common):
        p,q=x[k],y[k]
        matched=min(p['shares'],q['shares'])
        u,v=Q(p['net'])/p['shares'],Q(q['net'])/q['shares']
        size+=(q['shares']-matched)*v-(p['shares']-matched)*u
        exit_delta+=matched*(v-u)
    removed=-sum((x[k]['net'] for k in x.keys()-common),ZERO)
    added=sum((y[k]['net'] for k in y.keys()-common),ZERO)
    change=sum(r['net'] for r in b)-sum(r['net'] for r in a)
    mark=sum(r['mark'] for r in b)-sum(r['mark'] for r in a)
    ensure(size+exit_delta+Q(removed+added)==Q(change),'unmatched delta')
    def amount(value):
        return (D(value.numerator)/value.denominator).quantize(D('.000000001'))
    return dict(**{k:a[0][k] for k in ('period','delay','cost')},same=len(common),
                resized=sum(x[k]['shares']!=y[k]['shares'] for k in common),size=amount(size),
                sale=amount(exit_delta),added=added,removed=removed,closed=change,mark=mark,total=change+mark)


def run(root):
    purchases=read(gzip.decompress((DOC/'purchases.csv.gz').read_bytes()))
    accounts=read((DOC/'accounts.csv').read_bytes())
    keys=('period','delay','cost','mode')
    def key(r):
        return tuple(r[k] for k in keys)
    inputs=defaultdict(list)
    for b in purchases:
        inputs[key(b)].append(b)
    headers={key(r):r for r in accounts}
    scope=study.read(DOC/'scope.json')
    _,terms=review.controls()
    sel=trial.plan(root/'compare')[0]['control']
    all_rows,totals,diff=[],[],[]
    for receipt in scope['receipts']:
        part=receipt['period']
        pins=ap.a.ledger.minute_pins(part,sel)
        for mode,label in (('baseline','baseline'),('trend','filtered_run')):
            rec=study.fetch(root/label,trial.ASSIGNMENTS,part)
            ensure(rec['sha']==receipt[mode],'receipt')
            policy=rec['data']['Policy']
            ensure([policy[k] for k in ('CapitalRub','CommissionBP','HalfSpreadBP','SlipBP','VolumeShare','SessionFrom','EntryFrom')]
                   ==[1000000,5,4,3,.05,600,605],'policy')
            for case in rec['data']['Runs']:
                for cost in study.sim.COSTS:
                    k=part,str(case['Delay']),cost,mode
                    rows=account(case,headers.pop(k),inputs.pop(k),pins,terms)
                    all_rows.extend(rows)
                    totals.extend(summary(rows))
    ensure(not headers and not inputs and len(accounts)==16,'missing cash audit')
    for c in read((DOC/'comparison.csv').read_bytes()):
        group=[r for r in all_rows if all(r[k]==c[k] for k in keys[:3])]
        delta=allocation(*([r for r in group if r['mode']==mode] for mode in ('baseline','trend')))
        ensure(delta['total']==D(c['sharedChange']),'total delta')
        diff.append(delta)
    return {'positions.csv.gz':gzip.compress(review.output(all_rows),mtime=0),
            'components.csv':review.output(totals),'changes.csv':review.output(diff)}


if __name__=='__main__':
    save(run(workspace()))
