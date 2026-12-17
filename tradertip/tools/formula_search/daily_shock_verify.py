"""Recreate decisions directly from D1 candles and verify each submitted simulated entry."""
import argparse
from bisect import bisect_left
from collections import Counter
from datetime import datetime, timedelta, timezone
import json
from pathlib import Path

from daily_shock import (SAFE, EVIDENCE, HOME, KIND, SYMBOLS, PERIODS, COSTS, read, checked, save, sha,
                         pack, file_digest, require, offline, signal, row)
from daily_shock_history import load
from expanded import calendar
from stability import pairs

MSK=timezone(timedelta(hours=3))


def frame(ticker,rows,pin,held=0,net=0):
    candles=[]
    for b in rows:
        start=datetime.fromisoformat(b['d']).replace(tzinfo=MSK)
        end=start+timedelta(days=1)
        candles.append(dict(fromAt=start.isoformat(),eventAt=end.isoformat(),knownAt=end.isoformat(),
            evidenceSHA256=pin,values=dict(open=b['o'],high=b['h'],low=b['l'],close=b['c'],volume=b['v'])))
    first=datetime.fromisoformat(candles[0]['fromAt'])
    days=[(first+timedelta(days=i)).date().isoformat() for i in range((end-first).days+1)]
    feeds=dict(bars=dict(instrument=ticker,anchorAt=first.isoformat(),rows=candles))
    if held:
        opened=datetime.fromisoformat(candles[-held]['fromAt'])+timedelta(hours=10,minutes=7)
        position=dict(candles[-1],values=dict(side=1,age_seconds=(end-opened).total_seconds(),net_return=net))
        feeds['position']=dict(rows=[position])
    return dict(at=(end+timedelta(hours=10,minutes=5)).isoformat(),eventThrough=end.isoformat(),
                ticker=ticker,days=days,feeds=feeds)


def compare(spec,exe,history,*,kinds=KIND,predicate=signal):
    checks,errors=Counter(),[]
    tasks=[]
    def flush():
        raw=offline(str(exe),stdin=b''.join(pack(t[1])+b'\n' for t in tasks))
        answers=list(map(json.loads,raw.splitlines()))
        require(len(tasks)==len(answers))
        for (tag,msg,want,version),reply in zip(tasks,answers):
            result=reply.get('result',{})
            if (result.get('matched')!=want or result.get('strategyVersionSHA256')!=version
                    or not msg['holding'] and want and result.get('number')!=1):
                errors.append((tag,want,result.get('matched'),result.get('number'),str(reply.get('error',''))[:120]))
        tasks.clear()
        if len(errors)>8:
            raise ValueError(errors[:3])
    def add(tag,rule,frame,want,holding=False):
        tasks.append((tag,dict(op='decide',rules=rule['rules'],holding=holding,input=frame),want,rule['version']))
        checks['exit' if holding else 'entryPositive' if want else 'entryNegative']+=1
        if len(tasks)>=160:
            flush()
    for ticker in SYMBOLS:
        rs=history[ticker]
        for i,b in enumerate(rs):
            if i<20 or not '2026-02-01'<=b['d']<'2026-11-30':
                continue
            # Evaluate each closed bar on the whole panel independently of
            # account occupancy, including the bars that produced no entry.
            f=frame(ticker,rs[i-20:i+1],spec['terms'])
            for kind in kinds:
                rule=spec['selections'][kind+'-alphabetical']['strategies'][0]
                add((ticker,b['d'],kind),rule,f,predicate(kind,rs,i))
        print(ticker,sum(checks.values()),len(errors),flush=True)
    for name,sel in spec['selections'].items():
        for held,net,want in [(1,.025,True),(1,-.025,True),(2,-.0249,False),(2,.0249,False),(3,0,True)]:
            rule=sel['strategies'][0]
            add((name,held,net),rule,frame('SBER',history['SBER'][-21:],spec['terms'],held,net),want,True)
    if tasks:
        flush()
    if errors:
        raise ValueError((len(errors),errors[:3]))
    return dict(checks)


def verify(dest,exe):
    pin=file_digest(exe)
    require(pin==read(EVIDENCE/'range-recovery-2026-12-16/crosscheck.json')['formula'])
    results=read(dest/'minutes.json')
    spec=checked(dest/'plan.json',results['plan'])
    hist=load(spec,'2026-11-30')
    counts,examples,_=inspect_runs(results,spec,hist)
    require(counts['scenarios']==64)
    rank=read(dest/'rank-results.json')
    ranking=checked(dest/'rank-plan.json',rank['plan'])
    require(ranking['parent']==results['plan'] and ranking['selectionDesign']==file_digest(dest/'RANKING.md'))
    other,_,_=inspect_runs(rank,ranking,hist)
    checks=compare(spec,exe,hist)
    require(file_digest(exe)==pin)
    save(dest/'audit.json',dict(plan=results['plan'],rank=rank['plan'],compiler=pin,matched=checks,totals=counts,
            ranked=other,examples=examples,mismatches=0,**SAFE))


def inspect_runs(results,spec,hist,*,predicate=signal):
    require(sha(pack(spec))==results['plan'])
    rows={}
    days={t:[b['d'] for b in rs] for t,rs in hist.items()}
    counts=Counter()
    examples={}
    for name,sel in spec['selections'].items():
        kind=name.split('-')[0]
        key=sha(pack(sel))
        output=results['results'][name]
        for period,expected in zip(PERIODS,output['pins']):
            path=HOME/'daily-shock'/results['plan']/(key+'.'+period+'.json')
            raw=read(path)
            require(sha(pack(raw['data']))==raw['digest']==expected and raw['engine']==spec['build']['program'])
            sessions=calendar(period,False)['days']
            for run in raw['data']['Runs']:
                for cost in COSTS:
                    v=row(run,sel,cost)
                    saved=output['scores'][cost]['metrics'][period+str(run['Delay'])]
                    require(saved['tradesSHA256']==sha(pack(v['trades'])))
                    require(all(saved[k]==item for k,item in v.items() if k!='trades'))
                    require(saved['controlNetRub']==run['BaseControl' if cost=='base' else 'UnconditionalControl']['NetRub'])
                    rows['/'.join([name,period,cost,str(run['Delay'])])]=dict(v,active=pairs(sel),control=float(saved['controlNetRub']))
                    attempts=run['EntryBudgetCounts'][cost]['formula']['Study'] or {}
                    for event in attempts.get('Orders') or []:
                        at=datetime.fromisoformat(event['At'])
                        day=at.date().isoformat()
                        t=event['Ticker']
                        i=bisect_left(days[t],day)-1
                        require(day in sessions and at.strftime('%H:%M:%S%z')=='10:05:00+0300')
                        require(i>=20 and days[t][i]<day and predicate(kind,hist[t],i))
                        counts['attempts']+=1
                    counts['entries']+=v['entries']
                    counts['closed']+=v['closed']
                    counts['scenarios']+=1
                    counts['withDividends']+=bool(v['dividends'])
                    if name.startswith('volume-') and period=='late' and cost=='base' and run['Delay']==2:
                        examples[name]=[dict(ticker=t[1],decision=t[2],entry=t[3],exit=t[4],shares=t[5],
                                        net=t[9],dividend=t[15],eligible=t[13]) for t in v['trades']]
    require(len(rows)==counts['scenarios']==len(spec['selections'])*8)
    print('reconciled',counts,flush=True)
    return counts,examples,rows


if __name__=='__main__':
    p=argparse.ArgumentParser()
    p.add_argument('dest',type=Path)
    p.add_argument('compiler',type=Path)
    args=p.parse_args()
    verify(args.dest,args.compiler.resolve())
