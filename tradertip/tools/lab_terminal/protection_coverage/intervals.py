"""Bound where the protection stage could fall, without inferring it ran."""
from datetime import timedelta
from decimal import Decimal as D
import json
from pathlib import Path
import sys
sys.path.insert(0,str(Path(__file__).resolve().parent.parent/'proactive_week'))
from decisions import frames,at,DATA,ensure,write

M=timedelta(minutes=1)


def measure():
    read=lambda name:json.loads((DATA/name).read_bytes())
    cases=read('trades.json')['cases']
    bars=read('minutes.json')
    evidence=read('decisions.json')
    periods=[(at(x['opened']),at(x['closed']),x['ticker'],x['qty']) for x in cases]
    active={}
    seen=set()
    cycles=[[] for _ in cases]
    events=('decision','after_rebalance','execution_candidates','cycle_end')
    for t,x in frames():
        if x['Stage'] not in events or x['Digest'] in seen:continue
        seen.add(x['Digest'])
        key=x['Session'],x['Cycle']
        stage=x['Stage']
        if stage=='decision':
            for n,(start,end,ticker,qty) in enumerate(periods):
                if start<=t<=end:
                    pos=(x['Envelope']['Input']['State']['Positions'] or {}).get(ticker,0)
                    if pos<=0:continue
                    ensure(key not in active and pos==qty,'position change')
                    active[key]=n,[t]
        elif key in active:
            n,times=active[key]
            ensure(events[len(times)]==stage and times[-1]<=t,'invalid candidate ordering')
            if stage=='execution_candidates':
                ensure('LabProtection' not in x,'direct evidence now available')
            times.append(t)
            if stage=='cycle_end':
                cycles[n].append(tuple(times))
                del active[key]
    ensure(not active,'incomplete cycle')
    result=[]
    for trade,seq,checks,rows,period in zip(cases,bars,evidence,cycles,periods,strict=True):
        start,end,_,_=period
        rows.sort()
        ensure(len(rows)==checks['decisions'],'decision coverage')
        floor=lambda t:t.replace(second=0,microsecond=0)
        labels={floor(r[0]) for r in rows}
        missing=[]
        contained=[]
        overlaps=[]
        for i,bar in enumerate(seq):
            minute=at(bar[0])
            until=min(end,minute+M)
            ensure(minute-M>=start and minute<until,'invalid calendar')
            inside=any(minute<=p<=q<until for _,p,q,_ in rows)
            related=any(p<until and q>=minute for _,p,q,_ in rows)
            if inside:contained.append(i)
            if related:overlaps.append(i)
            if minute not in labels:
                prev=max((r for r in rows if r[2]<minute),default=None)
                following=min((r for r in rows if r[1]>=until),default=None)
                missing.append(dict(index=i,end=minute,anyOverlap=related,contained=inside,
                                    priorCandidate=prev[2] if prev else None,
                                    priorCycleEnd=prev[3] if prev else None,
                                    nextDecision=following[0] if following else None,
                                    nextRebalance=following[1] if following else None))
        ensure([x['index'] for x in missing]==checks['withoutMatchingMinute'],'unexpected alignment')
        result.append(dict(index=trade['index'],ticker=trade['ticker'],strategy=trade['number'],
                           loss=D(trade['net'])<0,minutes=len(seq),cycles=len(rows),
                           decision=len(seq)-len(missing),candidateWithin=len(contained),
                           candidateOverlap=len(overlaps),unmatched=missing,within=contained,overlap=overlaps))
    return dict(rows=result,bookCoverage=None,evaluatedMinutes=None,executionAuthorized=False,validatedOOS=False)


if __name__=='__main__':
    data=measure()
    write(Path(sys.argv[1]),data)
    for group in (data['rows'],[r for r in data['rows'][12:] if r['loss']]):
        print(len(group),{k:sum(r[k] for r in group) for k in ('minutes','cycles','decision','candidateWithin','candidateOverlap')})
    for r in data['rows'][12:]:
        if r['loss'] and r['unmatched']: print(r['ticker'],r['unmatched'])
