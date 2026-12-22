"""The denominator comes from the position lifetime, never from engine cycles."""
from collections import Counter
from datetime import timedelta
from decimal import Decimal as D
import json,re
from tools.lab_terminal.decision_audit.audit import at,ensure
from events import M

FIELDS=('wall','missing','silent','traded','decision','within','overlap','straddledOnly','absent',
        'sending','sendingWithoutOverlap','candidateCount','protectiveCount','attempted','accepted','errors',
        'held','noOutcome','unresolved','bracketed','cycles','dataDaysMissing','incompleteDays')
PROTECT={'profitLock','rescue'}


def minutes(begin,end):
    # A full candle after the entry, plus a non-empty interval for a check.
    first=begin.replace(second=0,microsecond=0)
    if first!=begin:first+=M
    close=first+M
    while close<end:
        yield close,min(close+M,end)
        close+=M


def candles(raw,ticker,date):
    ensure(re.fullmatch('[A-Z0-9-]{1,20}',ticker),'invalid ticker')
    f=raw/date.strftime('%Y/%m/%d')/(ticker+'.txt')
    ensure(f.resolve()==f,'redirected candle file')
    if not f.exists():return None
    bars={}
    prev=None
    for line in f.read_text(encoding='utf-8-sig').splitlines():
        stamp,*prices,volume,meta=line.split('\t')
        t=at(stamp)
        ensure(len(prices)==4 and t.second==t.microsecond==0 and t.date()==date and (not prev or t>prev),'invalid calendar')
        ensure(meta.startswith('@raw:') and json.loads(meta[5:])==dict(schema='raw_ohlcv_shares_v2',intervalMinutes=1),'bar source')
        o,h,l,c=map(D,prices)
        v=D(volume)
        ensure(all(x.is_finite() for x in (o,h,l,c,v)) and 0<l<=min(o,c)<=max(o,c)<=h and v>=0 and v==int(v),'invalid bar')
        bars[t+M]=(h,c,int(v))
        prev=t
    return bars


def orders(p,stats):
    sending=[]
    for order in p['orders']:
        stats['candidateCount']+=1
        stats['protectiveCount']+=order['kind'] in PROTECT
        steps=order['steps']
        if not steps:
            stats['noOutcome']+=1
            continue
        start,first=steps[0]
        if first!='placement_attempt':
            ensure(len(steps)==1 and first in ('manual_proposal','proposal_unavailable'),'orphan outcome')
            stats['held']+=1
            continue
        stats['attempted']+=1
        if len(steps)==1:
            stats['unresolved']+=1
            continue
        ensure(len(steps)==2 and steps[1][1] in ('placement_returned_success','placement_returned_error'),'unrecognized order sequence')
        stop,result=steps[1]
        ensure(order['signal']<=start<=stop,'invalid request window')
        sending.append((start,stop))
        if result=='placement_returned_error':
            stats['errors']+=1
            continue
        stats['accepted']+=1
        if (p['closed'] and order['qty']==p['qty'] and order['kind']==p['exit'] and
                start<=p['end']<=stop):
            stats['bracketed']+=1
    ensure(stats['candidateCount']==stats['attempted']+stats['held']+stats['noOutcome'] and
           stats['attempted']==stats['accepted']+stats['errors']+stats['unresolved'],'order totals')
    return sending


def coverage(p,load,reference=None):
    stats=Counter(dict.fromkeys(FIELDS,0))
    stats['cycles']=len(p['cycles'])
    sending=orders(p,stats)
    labels={s.replace(second=0,microsecond=0) for s,*rest in p['cycles']}
    windows=[(a,b) for _,a,b,_ in p['cycles']]
    name=p['ticker']
    day=None
    gaps=[]
    bars=[]
    incomplete=set()
    for t,end in minutes(p['begin'],p['end']):
        stats['wall']+=1
        date=(t-M).date()
        if date!=day:
            day=date
            series=load(name,date)
            stats['dataDaysMissing']+=series is None
        if not series or t not in series:
            stats['missing']+=1
            incomplete.add(day)
            continue
        high,close,vol=series[t]
        if not vol:
            stats['silent']+=1
            continue
        bars.append((t,high,close,vol))
        within=any(t<=a<=b<end for a,b in windows)
        overlap=any(a<end and b>=t for a,b in windows)
        pending=any(a<end and b>t and a<b for a,b in sending)
        stats['traded']+=1
        stats['decision']+=t in labels
        stats['within']+=within
        stats['overlap']+=overlap
        stats['straddledOnly']+=overlap and not within
        stats['absent']+=not overlap
        stats['sending']+=pending
        stats['sendingWithoutOverlap']+=pending and not overlap
        if not overlap:
            gaps.append(dict(minuteEnd=t.isoformat(),duringSubmission=pending))
    if reference is not None:
        ensure(bars==[(at(t),D(str(h)),D(str(c)),v) for t,h,c,v in reference],'archived candles changed')
    stats['incompleteDays']=len(incomplete)
    ensure(stats['wall']==stats['traded']+stats['missing']+stats['silent'] and
           stats['traded']==stats['within']+stats['straddledOnly']+stats['absent'],'minute totals')
    return dict(index=p['index'],ticker=name,closed=p['closed'],exit=p['exit'],counts=dict(stats),issues=dict(p['issues']),
                unmatched=gaps,priced=None,evaluated=None,brokerLinkByID=None)
