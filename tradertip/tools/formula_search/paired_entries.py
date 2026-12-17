"""Evaluate a signal filter on the same filled entries, independently of trade size.

Only fully exited long positions with cash flows reconciled to the replay belong
in the input. Repeated entries for one instrument and instant share one vote.
The entire week is the resampling unit, including all strategies and instruments.
"""
import csv
from collections import defaultdict
from datetime import datetime
from decimal import Decimal
import random
from statistics import mean, median

def percentage(pnl,debit):
    pnl,debit=Decimal(str(pnl)),Decimal(str(debit))
    if not pnl.is_finite() or not debit.is_finite() or debit<=0:
        raise ValueError('A finite positive opening cost and realized P/L are required')
    return 100*pnl/debit

def episodes(rows,filter_name):
    groups=defaultdict(list)
    accepted={}
    seen=set()
    scopes=set()
    for row in rows:
        at=datetime.fromisoformat(row['entry'])
        if at.tzinfo is None:raise ValueError('Missing entry timezone')
        scope=(row['window'],row['minutes'],row['cost'])
        scopes.add(scope)
        if len(scopes)!=1:raise ValueError('Cannot mix periods, delays or cost assumptions')
        key=(at,row['symbol'])
        position=(key,row['seed'])
        if position in seen:raise ValueError('Duplicated round trip')
        seen.add(position)
        value=str(row[filter_name])
        if value not in ('True','False'):raise ValueError('Unknown filter outcome')
        keep=value=='True'
        if accepted.setdefault(key,keep)!=keep:raise ValueError('Filter depends on the strategy')
        groups[key].append(percentage(row['netRub'],row['debitRub']))
    return [(at,ticker,accepted[at,ticker],mean(values)) for (at,ticker),values in sorted(groups.items())]

def compare(rows,filter_name,*,repetitions=4000,seed=3915):
    points=episodes(rows,filter_name)
    accepted=[v for _,_,yes,v in points if yes]
    excluded=[v for _,_,yes,v in points if not yes]
    weeks=defaultdict(lambda:[0.,0,0.,0])
    for at,_,yes,v in points:
        block=weeks[at.isocalendar()[:2]]
        i=0 if yes else 2
        block[i]+=float(v)
        block[i+1]+=1
    def summarize(xs):
        return dict(n=len(xs),positive=sum(v>0 for v in xs),
                    meanPct=mean(xs) if xs else None,medianPct=median(xs) if xs else None)
    result=dict(accepted=summarize(accepted),excluded=summarize(excluded),weeks=len(weeks),
                differencePP=None,interval95PP=None,validResamples=0)
    if not accepted or not excluded:return result
    result['differencePP']=mean(accepted)-mean(excluded)
    if len(weeks)<2 or repetitions<100:return result
    rng=random.Random(seed)
    dist=[]
    blocks=list(weeks.values())
    for _ in range(repetitions):
        s=n=t=m=0
        for a,b,c,d in rng.choices(blocks,k=len(blocks)):
            s+=a;n+=b;t+=c;m+=d
        if n and m:dist.append(s/n-t/m)
    dist.sort()
    result['validResamples']=len(dist)
    if len(dist)>=.95*repetitions:
        result['interval95PP']=[dist[int(.025*len(dist))],dist[int(.975*len(dist))]]
    return result

def report(path):
    with open(path,encoding='utf-8-sig',newline='') as f:
        records=list(csv.DictReader(f))
    groups=defaultdict(list)
    for r in records:groups[r['window'],int(r['minutes']),r['cost']].append(r)
    return [dict(window=w,minutes=m,cost=c,filter=filter_name,positions=len(g),
                 **compare(g,filter_name))
            for (w,m,c),g in sorted(groups.items())for filter_name in ('bounce','confirmed')]

if __name__=='__main__':
    import json,sys
    print(json.dumps(report(sys.argv[1]),ensure_ascii=False,default=str,indent=2))
