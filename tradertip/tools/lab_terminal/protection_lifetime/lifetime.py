"""A minute belongs to a position only after one complete candle and before final settlement."""
from bisect import bisect_right
from collections import Counter
import csv
from datetime import datetime
from functools import lru_cache
import gzip
from hashlib import sha256
import io
import json
from pathlib import Path
import re
import sys

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE))
from ledger import DATA, collect, ensure, ns
from review import MSK
from exposure import candles
from schedule import RAW, ARCHIVE, MINUTE, load, combined

EV=DATA.parent
CAL=EV/'protection-sessions-2026-12-21'
GAPS=EV/'protection-gaps-2026-12-21'
DOC=EV/'protection-lifetime-2026-12-21'


def intervals(points):
    left=points[0][0]
    start=((left+MINUTE-1)//MINUTE+1)*MINUTE
    stop=points[-1][0]
    for close in range(start,stop,MINUTE):
        yield close,min(close+MINUTE,stop)


def stable(points,begin,end):
    ensure(begin<=end,'reversed interval')
    idx=bisect_right(points,[begin,-1])
    if idx==0 or idx>=len(points) or points[idx][0]<=end:
        return None
    return points[idx-1][1]


def validate(t,points):
    ensure(len(points)==t['cashFlow']['Events']==t['cashFlow']['NativeEvents']>=2 and
           all(type(x) is int and type(q) is int for x,q in points) and
           all(a[0]<b[0] and a[1]>0 for a,b in zip(points,points[1:])) and
           points[0][0]==ns(t['entryTime']) and points[-1]==[ns(t['exitTime']),0] and
           sum(max(0,b[1]-a[1]) for a,b in zip([[0,0]]+points,points))==t['qty'],
           'inconsistent position history')


def calendar(day,symbol):
    # Reconstruct what was received at that point. Do not project the last
    # publication backwards or use the current trading hours as a fallback.
    prefix=day.strftime('%Y/%m/%d')
    result=[]
    for path in (ARCHIVE/'receipts'/prefix).glob('[a-f0-9]*.json'):
        ensure(re.fullmatch('[a-f0-9]{64}',path.stem),'receipt name')
        r,_=load(path,path.stem)
        pin=r['PublicationSHA256']
        ensure(re.fullmatch('[a-f0-9]{64}',pin),'publication name')
        doc,_=load(ARCHIVE/'publications'/prefix/(pin+'.json'),pin)
        observed,when,until=ns(r['ObservedAt']),ns(r['ReceivedAt']),ns(doc['ValidUntil'])
        ensure(doc['Schema']=='tqbr-runtime-schedule-v1' and doc['Calendar']['Board']=='TQBR' and
               ns(doc['ObservedAt'])==observed<=when<until,'invalid calendar')
        phases={}
        for row in doc['Calendar']['Records']:
            name=row.get('Ticker','')
            if name not in ('',symbol):
                continue
            ensure(name not in phases and row['Day']==str(day) and
                   ns(row['PublishedAt'])<=ns(row['KnownAt'])<=observed,'invalid phase publication')
            key=row['SourceSHA256']
            ensure(re.fullmatch('[a-f0-9]{64}',key),'source key')
            source=ARCHIVE/'sources'/(key+'.source')
            ensure(source.resolve()==source and sha256(source.read_bytes()).hexdigest()==key,'calendar source')
            phases[name]=[]
            for phase in row['Phases'] or []:
                a,b=ns(phase['From']),ns(phase['Until'])
                ensure(a<b and phase['Mode']=='CONTINUOUS' and a%MINUTE==b%MINUTE==0 and
                       (not phases[name] or phases[name][-1][1]<=a),'unsupported schedule phase')
                phases[name].append((a,b))
        ensure('' in phases,'missing board')
        result.append((when,observed,until,phases))
    result.sort(key=lambda r:r[0])
    ensure(all(a[0]<b[0] and a[1]<b[1] for a,b in zip(result,result[1:])),'ambiguous receipts')
    return result


def eligible(versions,ticker,close,stop):
    parts=[]
    for i,(receipt,_,expires,phases) in enumerate(versions):
        start=max(close,receipt)
        limit=min(stop,expires,versions[i+1][0] if i+1<len(versions) else stop)
        if start>=limit:
            continue
        if not all(any(a<=close-MINUTE and limit<=b for a,b in phases.get(name,[])) for name in ('',ticker)):
            continue
        if parts and parts[-1][1]==start:
            parts[-1][1]=limit
        else:
            parts.append([start,limit])
    return parts


def reference():
    def packed(path):
        return json.loads(gzip.decompress(path.read_bytes()))
    base=csv.DictReader(io.StringIO(gzip.decompress((CAL/'minutes.csv.gz').read_bytes()).decode()))
    oracle=packed(CAL/'decisions.json.gz')
    positions=packed(GAPS/'clocks.json.gz')['positions']
    ensure(len(positions)==20 and len(oracle)==5805,'unexpected scope')
    return positions,iter(zip(base,oracle,strict=True))


def check_cycles(p,points,index,qty):
    stages=[]
    errors=0
    ensure(p['index']==index,'wrong position')
    for c in p['cycles']:
        if not c.get('index'):
            ensure(c['issue']=='decision_capture_unavailable','unknown issue')
            errors+=1
            continue
        a,b=c['after_rebalance'],c['execution_candidates']
        ensure(c['index']==index and c['read']<=c['decision']<=a<=b and
               stable(points,c['read'],b)==qty,'share change during cycle')
        stages.append((a,b))
    return stages,errors


def analyze(trades,histories,control):
    if control:
        positions,base=reference()
    read_calendar=lru_cache(maxsize=32)(calendar)
    read_bars=lru_cache(maxsize=32)(lambda ticker,day:candles(RAW,ticker,day))
    summary=Counter(dict.fromkeys(('closed','changes','multiEvent','windows','noRow','zeroVolume',
            'traded','tradedEligible','partialWindow','withoutPriceEligible','changedDuringWindow'),0))
    if control:
        summary.update(dict.fromkeys(('cycles','incomplete','tradedOverlap','withoutPriceOverlap'),0))
    last={}
    for index,(trade,points) in enumerate(zip(trades,histories,strict=True),1):
        validate(trade,points)
        ticker=trade['ticker']
        ensure(last.get(ticker,0)<points[0][0],'overlapping holdings')
        last[ticker]=points[-1][0]
        summary.update(closed=1,changes=len(points),multiEvent=int(len(points)>2))
        if control:
            stages,errors=check_cycles(positions[index-1],points,index,trade['qty'])
            summary.update(cycles=len(stages),incomplete=errors)
        for close,stop in intervals(points):
            dt=datetime.fromtimestamp(close//10**9,MSK)
            day=datetime.fromtimestamp((close-MINUTE)//10**9,MSK).date()
            bar=(read_bars(ticker,day) or {}).get(dt)
            traded=bool(bar and bar[2]>0)
            parts=eligible(read_calendar(dt.date(),ticker),ticker,close,stop)
            duration=sum(b-a for a,b in parts)
            summary['windows']+=1
            summary['traded' if traded else 'noRow' if bar is None else 'zeroVolume']+=1
            summary['changedDuringWindow']+=stable(points,close,stop-1) is None
            if parts:
                summary['tradedEligible' if traded else 'withoutPriceEligible']+=1
                summary['partialWindow']+=duration<stop-close
            if control:
                row,expected=next(base)
                expected=[[x['From'],x['To']] for x in combined(expected) if x['State']=='eligible']
                hit=any(a<hi and b>=lo for lo,hi in parts for a,b in stages)
                ensure((int(row['index']),row['ticker'],ns(row['end']),ns(row['until']),int(row['traded']),
                       int(row['eligibleNs']),int(row['eligibleCycle']))==(index,ticker,close,stop,traded,duration,hit)
                       and parts==expected,'control interval differs')
                summary['tradedOverlap' if traded else 'withoutPriceOverlap']+=hit
    if control:
        ensure(next(base,None) is None and len(trades)==len(positions),'incomplete calendar')
    ensure(summary['windows']==summary['traded']+summary['noRow']+summary['zeroVolume'],'window totals')
    return dict(summary)


def report(week):
    counts=collect(week,lambda t,p:analyze(t,p,week))
    return dict(period='14-20 December' if week else 'from 21 December',environment='SANDBOX',
                state='settled' if counts else 'no_settled_positions',counts=counts or {'closed':0},
                coveragePercent=None,evaluatedMinutes=None,executionAuthorized=False,installed=False)


if __name__=='__main__':
    args=sys.argv[1:]
    ensure(args in ([],['--week'],['--week','--save']),'use [--week [--save]]')
    data=report(bool(args))
    raw=(json.dumps(data,indent=2,sort_keys=True)+'\n').encode()
    if args==['--week','--save']:
        with (DOC/'week.json').open('xb') as f:
            f.write(raw)
    if args==['--week']:
        ensure(raw==(DOC/'week.json').read_bytes(),'control changed')
    sys.stdout.buffer.write(raw)
