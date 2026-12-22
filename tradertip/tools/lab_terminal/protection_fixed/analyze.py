"""Independently price the passive limit orders from pinned minute bars."""
from pathlib import Path
from collections import Counter,defaultdict
from decimal import Decimal as D,ROUND_FLOOR,ROUND_HALF_UP
from datetime import datetime as DT
from fractions import Fraction as Q
import gzip,json,runpy,sys

HERE=Path(__file__).resolve().parent
v=runpy.run_path(str(HERE/'capture.py'))
study,trial,ap,EV=(v[k] for k in ('study','trial','ap','EV'))
old=runpy.run_path(str(HERE.parent/'protection_match/analyze.py'))
MSK,check,stamp,number=(old[k] for k in ('MSK','check','stamp','number'))
MATCH=EV/'protection-match-2026-12-21'
NAMES=('Weak','Persistent')
KEYS=('period','delay','cost')
STATES=('filled','volume','price','both','no_print','conflict')


def at(t):
    return DT.fromtimestamp(t,MSK)


def ts(s):
    return int(stamp(s).timestamp())


def key(r):
    return tuple(r[k] for k in KEYS)


def day(t):
    return str(at(t).date())


def tape(pins,ticker,t):
    date=day(t)
    check('2026-02-01'<=date<='2026-11-30','research dates')
    pin=pins[date][ticker]
    return ap.pl.tape(ticker,date,pin).get(at(t).isoformat())


def quote(price,tick,multiple):
    raw=D(str(price))*(1-D('0.0007')*multiple)
    return (raw/tick).to_integral_value(rounding=ROUND_FLOOR)*tick


def candidates(r,multiple,lag,prices):
    # Reconstruct both pre-recovery tests independently. The observation
    # intervals include every Adaptive call, also those with no proposal.
    num=0
    opened=r['Opened']
    S=r['Spread']
    previous_step=None
    paid=D(r['Price'])
    entry=float(paid)
    fee=D('.0005')*multiple
    pricesByTime={}
    seen={name:[] for name in NAMES}
    native=set(r['Native'] or [])
    below=0
    last=0
    low=top=None
    recent=[]
    for interval in r['Samples'] or []:
        step=D(str(interval['Tick']))
        tick=float(step)
        eps=tick*1e-8
        start,n=interval['At'],interval['Count']
        check(start>=opened+60 and n>0 and start>last and step>0 and (not last or start>last+60 or previous_step!=step),'overlap in observations')
        previous_step=step
        for t in range(start,start+n*60,60):
            c=prices(t-60)
            check(c and c[4]>0 and t%60==0,'invalid observed minute')
            price=c[3]
            limit=quote(price,step,multiple)
            net=float(((limit*(1-fee)-paid*(1+fee))/paid).quantize(D('1e-16'),rounding=ROUND_HALF_UP))
            if t-last>300 or price<=low:
                low=top=price
            else:
                top=max(top,price)
            if t-last!=60:
                recent=[]
                below=0
            below=below+1 if entry-price+eps>=entry*.005 and net<=-.005 else 0
            recent=(recent+[price])[-3:]
            last=t
            num+=1
            if len(recent)<3 or t-opened<600 or t in native:
                continue
            local=at(t)
            if local.hour*60+local.minute+lag>=r['End']:
                continue
            under=entry-low+eps>=entry*.005
            if under and top-low+eps>=(entry-low)*.8:
                continue
            x,y,z=recent
            weak=x-y>=tick*(1-1e-8) and y-z>=tick*(1-1e-8) and z/entry-1<=-.005*.7 and net<=-.005
            persistent=under and below>=10 and x-y+eps>=tick and y-z+eps>=tick and z*(1-S)<y
            if weak or persistent:
                pricesByTime[t]=(limit,step)
                for name,flag in zip(NAMES,(weak,persistent)):
                    if flag:
                        seen[name].append(t)
    for name in NAMES:
        check(seen[name]==(r[name]['Signals'] or []),f'signal mismatch {name} {r["Ticker"]} {opened}')
    return num,pricesByTime


def execution(r,name,limits,multiple,lag,prices):
    # Compare orders in signal order, without referring to a future sale
    # to decide whether to attempt a limit. Priority precedes any later
    # opening print, while a fill already confirmed at priority time wins.
    book=r[name]
    attempts=book['Attempts'] or []
    native=r['Native'] or []
    count=0
    finish=0
    lock=False
    fee=D('.0005')*multiple
    q=r['Shares']
    for t in book['Signals'] or []:
        if lock or t<finish:
            continue
        limit,tick=limits[t]
        due=t+(lag+1)*60
        check(count<len(attempts) and t not in native and day(due-60)==day(t),'unexpected order')
        a=attempts[count]
        count+=1
        check(a['At']==t and a['Due']==due and D(a['Limit'])==limit,'wrong request')
        price=net=D(0)
        volume=0
        conflict=next((s for s in native if t<s<due),None)
        finish=conflict or due
        if conflict:
            flag='conflict'
        else:
            bar=prices(due-60)
            if not bar or not bar[4]:
                flag='no_print'
            else:
                volume=bar[4]
                price=quote(bar[0],tick,multiple)
                enough=volume>=q*20
                ok=price>=limit
                flag=('filled' if enough else 'volume') if ok else ('price' if enough else 'both')
                if flag=='filled':
                    net=(price*(1-fee)-D(r['Price'])*(1+fee))*q
                    lock=True
        check(a['State']==flag and a['Resolved']==finish and D(a['Price'])==price and
              a['Volume']==volume and D(a['Net'])==net,'order outcome')
    check(len(attempts)==count,'extra or missing attempts')
    return attempts



def tick_for(terms,ticker,date,shares):
    term=terms[date][ticker]
    check(not term['Issue'] and term['Lot']>0 and shares%term['Lot']==0 and D(term['Tick'])>0,'invalid terms')
    return D(term['Tick'])


def check_dates(terms,r):
    ticker,n=r['Ticker'],r['Shares']
    initial=tick_for(terms,ticker,day(r['Opened']),n)
    check(initial==D(str(r['Tick'])),'opening tick')
    changes=False
    for span in r['Samples'] or []:
        date=day(span['At'])
        tick=tick_for(terms,ticker,date,n)
        check(day(span['At']+60*(span['Count']-1))==date and D(str(span['Tick']))==tick,'observation tick')
        changes |= tick!=initial
    return int(changes)


def compare(run,current,roster,pins,terms):
    # Rebuild original cash from every execution and terminal position.
    check(current['receipt']==run['pin'] and key(current)==key(run),'unpaired control')
    positions=old['ledger'](run,roster)
    multiplier=1 if run['cost']=='base' else 2
    fee=Q(multiplier,2000)
    lag=run['delay']
    native=defaultdict(set)
    for f in run['fills']:
        date=day(ts(f['SourceMinute']))
        t=f['Ticker']
        step=tick_for(terms,t,date,f['Shares'])
        check(terms[date][t]['Lot']==f['Lot'] and D(str(f['Tick']))==step,'original market terms')
    for s in run['signals']:
        native[ts(s['opened'])].add(ts(s['signal']))
    residual=0
    total=Q()
    records=[]
    for p,r in zip(positions.values(),current['positions'],strict=True):
        owner,ticker,when,unit=p['key']
        opened=int(when.timestamp())
        n=p['shares']
        check((r['Ticker'],r['Owner'],r['Opened'],Q(r['Price']),r['Shares'])==(ticker,owner,opened,unit,n),'entry mismatch')
        check(r['Spread']==.0004*multiplier and r['Tick']>0 and r['End'] in (0,1120),'pricing')
        tick_changed=check_dates(terms,r)
        if p['sold']:
            native[opened].add(int(p['sold'][0][1].timestamp())-lag*60)
        check(sorted(native[opened])==(r['Native'] or []),f'original priority {ticker} {opened}')
        def prices(t):
            return tape(pins,ticker,t)
        observations,limits=candidates(r,multiplier,lag,prices)
        finished=p['closed']
        check(not finished or all(a['At']+(a['Count']-1)*60<finished.timestamp() for a in r['Samples'] or []),'post-exit sample')
        booked=p['net']
        mark=Q()
        if p['left']:
            residual+=1
            check(r['MarkDay']==('2026-11-30' if run['period']=='late' else '2026-05-31') and Q(r['Mark'])>0,'open mark')
            step=tick_for(terms,ticker,r['MarkDay'],p['left'])
            final=prices(ts(r['MarkDay']+'T18:39:00+03:00'))
            check(final and quote(final[3],step,multiplier)==D(r['Mark']),'terminal quote')
            mark=p['left']*(Q(r['Mark'])*(1-fee)-unit*(1+fee))
        payments=r['Accruals'] or []
        check(all(day(opened)<i['Day']<=(str(finished.date()) if finished else r['MarkDay']) and Q(i['Rub'])>0 for i in payments),'dividends')
        dividends=sum((Q(x['Rub']) for x in payments),Q())
        original=booked+mark+dividends
        total+=original
        for name in NAMES:
            attempts=execution(r,name,limits,multiplier,lag,prices)
            counts=Counter(o['State'] for o in attempts)
            check(counts['filled']<=1 and set(counts)<=set(STATES),'execution case')
            changed=original
            lostDividend=Q()
            sent=closed=''
            if counts['filled']:
                a=attempts[-1]
                check(a['State']=='filled' and (not p['sold'] or a['Resolved']<p['sold'][0][0].timestamp()),'after first sale')
                sent=at(a['At']).isoformat()
                closed=at(a['Resolved']).isoformat()
                lostDividend=sum((Q(x['Rub']) for x in payments if x['Day']>day(a['Resolved'])),Q())
                changed=Q(a['Net'])+dividends-lostDividend
            diff=changed-original
            records.append(dict(mode=name.lower(),period=run['period'],delay=lag,cost=run['cost'],ticker=ticker,strategy=owner,
                opened=when.isoformat(),shares=n,entryPrice=number(unit),tickChanged=tick_changed,observations=observations,
                originalClose=finished.isoformat() if finished else '',originalParts=len(p['sold']),remaining=p['left'],
                signals=len(r[name]['Signals'] or []),attempts=len(attempts),**{k:counts[k] for k in STATES},
                sent=sent,earlyClose=closed,originalNet=number(original),afterNet=number(changed),difference=number(diff),
                originalDividends=number(dividends),lostDividends=number(lostDividend),originalMarkNet=number(mark),
                firstOnly=number(diff if len(attempts)==1 else Q()),conflictFree=number(diff if not counts['conflict'] else Q())))
    check(total==Q(run['total']) and residual==int(run['remaining']>0),f'marked result {number(total)} vs {run["total"]}')
    return records


def inputs(source):
    earlier=gzip.decompress((MATCH/'replay.json.gz').read_bytes())
    check(study.sha(earlier)=='4f8b2ceefcc258b5a01fbcc58853bc9475e87e5616d73f07efa63c179330d5c7','prior tape')
    base=json.loads(earlier)
    roster=set(map(tuple,base['roster']))
    full=study.sim.cases()['active']
    selection=study.st.remove(full,set(study.st.pairs(full))-roster)
    data=json.loads(gzip.decompress(source.read_bytes()))
    check(data['selection']==base['selection']==study.sha(study.pack(selection))==trial.ASSIGNMENTS and len(roster)==93,'selection')
    check(data['protocol']==v['PROTOCOL']==study.file_digest(v['DOC']/'PROTOCOL.md') and
          data['readOnly'] and not any(data[k] for k in ('installed','executionAuthorized','validatedOOS')),'scope')
    controls={key(r):r for r in base['runs'] if r['mode']=='baseline'}
    actual={key(r):r for r in data['runs']}
    check(len(actual)==len(data['runs'])==8 and controls.keys()==actual.keys(),'scenarios')
    pins={k:ap.a.ledger.minute_pins(k,selection) for k in study.sim.PERIODS}
    raw=gzip.decompress((source.parent/'terms.json.gz').read_bytes())
    check(study.sha(raw)=='337e3d4bbd2d3eaa05eeaf7fea79562135939a8a2079517172bb6346f3403a5d','dated trading terms')
    return controls,actual,roster,pins,json.loads(raw)



def take(rows,original,prior):
    first=rows[0]
    out={k:first[k] for k in ('mode',*KEYS)}
    def total(field):
        return sum((D(r[field]) for r in rows),D(0))
    check(total('originalNet')==D(original['total'])==D(prior['original']),'financial baseline')
    changed=[r for r in rows if r['filled']]
    differences=[D(r['difference']) for r in changed]
    gains=sorted(x for x in differences if x>0)
    losses=sorted(x for x in differences if x<0)
    delta=total('difference')
    recovered=sum(D(r['originalNet'])<0<D(r['afterNet']) for r in changed)
    reversedWins=sum(D(r['afterNet'])<0<D(r['originalNet']) for r in changed)
    out.update(buys=len(rows),sampled=sum(r['observations']>0 for r in rows),candidates=sum(r['signals']>0 for r in rows),
               withConflict=sum(r['conflict']>0 for r in rows),withDividend=sum(D(r['originalDividends'])!=0 for r in rows),
               remaining=sum(r['remaining']>0 for r in rows),affectedOpen=sum(r['remaining']>0 for r in changed),
               earlierBetter=len(gains),earlierWorse=len(losses),equal=len(changed)-len(gains)-len(losses),
               lossToProfit=recovered,profitToLoss=reversedWins)
    for k in ('tickChanged','observations','signals','attempts',*STATES):
        out[k]=sum(r[k] for r in rows)
    check(sum(out[k] for k in STATES)==out['attempts']<=out['signals'] and out['filled']==len(changed),'orders total')
    out.update(originalRub=D(original['total']),fixedRub=total('afterNet'),fixedChangeRub=delta,
               firstOnlyRub=total('firstOnly'),conflictFreeRub=total('conflictFree'),
               dividendsRub=total('originalDividends'),lostDividendsRub=total('lostDividends'),
               marksRub=total('originalMarkNet'),openChangeRub=sum((D(r['difference']) for r in changed if r['remaining']),D(0)),
               gainsRub=sum(gains,D(0)),lossesRub=sum(losses,D(0)),
               withoutBestFiveRub=delta-sum(gains[-5:],D(0)),withoutWorstFiveRub=delta-sum(losses[:5],D(0)),
               sharedChangeRub=D(prior['difference']),restRub=D(prior['difference'])-delta)
    check(out['originalRub']+delta==out['fixedRub'] and out['gainsRub']+out['lossesRub']==delta,'sum mismatch')
    return out


def analyze(source):
    controls,actual,roster,pins,terms=inputs(source)
    prior={}
    for label,name in [('weak','protection-weak-2026-12-20/results.json'),('persistent','proactive-week-2026-12-20/defense.json')]:
        data=study.read(EV/name)
        check(data['selection']==trial.ASSIGNMENTS and not data['passed'],'prior version')
        for r in data['results']:
            prior[label,key(r)]=r
    details=[]
    totals=[]
    for k in sorted(controls):
        run=controls[k]
        rows=compare(run,actual[k],roster,pins[k[0]],terms)
        for name in NAMES:
            own=[r for r in rows if r['mode']==name.lower()]
            totals.append(take(own,run,prior[name.lower(),k]))
            details.extend(own)
        print('Сверено',*k,len(rows)//2,flush=True)
    check(len(totals)==16 and len(details)==6432,'incomplete coverage')
    return {'effects.csv':old['table'](totals),'positions.csv.gz':gzip.compress(old['table'](details),mtime=0)}


if __name__=='__main__':
    path=Path(sys.argv[1])
    for name,raw in analyze(path/'observations.json.gz').items():
        if sys.argv[2:]==['--save']:
            with (path/name).open('xb') as f:
                f.write(raw)
        else:
            check(not sys.argv[2:] and (path/name).read_bytes()==raw,'different table')

