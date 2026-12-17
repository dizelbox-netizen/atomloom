"""Simulate long-only weekly selection. Selection cannot inspect this function's execution feed."""
from collections import defaultdict
from decimal import Decimal as D
from pathlib import Path
import argparse
import csv
from weekly_selection import (SYMBOLS, RULES, WINDOWS, SAFE, offset, require, checked, sha, pack, file_digest, read,
                              save, register, load)

BUDGET=D(50000)
START=D(1000000)
COSTS=(1,2)


def table(path, rows):
    with path.open('w',encoding='utf-8-sig',newline='') as stream:
        writer=csv.DictWriter(stream,fieldnames=list(rows[0]),delimiter=';')
        writer.writeheader()
        writer.writerows(rows)


def pick(row,rule,omit):
    choice=row[rule]
    if not omit:
        return choice
    if rule!='model':
        raise ValueError('leave-one-out is registered for the model only')
    return next((t for t in row['ranked'] if t!=omit),None)


def schedule(rows,rule,window,omit=''):
    start,end=window
    for d,choice in sorted(rows.items()):
        enter=offset(d,1)
        target=offset(d,7)
        if not start<=enter<target<=end:
            continue
        t=pick(choice,rule,omit)
        if t is not None:
            yield dict(ticker=t,signal=d,entered=enter,due=target)


def summarize(trades,misses,*,mark=D(0),opened=False):
    pnl=[D(t['net']) for t in trades]
    result=sum(pnl,D(0))
    purchases=sum((D(t['purchase']) for t in trades),D(0))
    sales=sum((D(t['sale']) for t in trades),D(0))
    fees=sum((D(t['fees']) for t in trades),D(0))
    require(abs(sales-purchases-fees-result)<D('1e-12'))
    pct=[100*v/D(t['purchase']) for t,v in zip(trades,pnl)]
    require(all(t['signal']<t['entered']<t['due']<=t['closed'] for t in trades))
    require(all(a['closed']<b['entered'] for a,b in zip(trades,trades[1:])))
    return dict(closed=len(pnl),wins=sum(v>0 for v in pnl),misses=len(misses),open=int(opened),
        net=str(result),account=str(result+mark),accountPct=str(100*(result+mark)/START),
        purchasesPct=str(100*result/purchases) if purchases else None,
        turnoverPct=str(100*result/(sales+purchases)) if purchases else None,
        meanPct=str(sum(pct)/len(pct)) if pct else None,
        withoutFive=str(result-sum(sorted([v for v in pnl if v>0],reverse=True)[:5])),
        commissionOrCost=str(fees),tradesHash=sha(pack(trades)))


def daily(rows,rule,window,mult,data,omit=''):
    fee=D('.0012')*mult
    cash=START
    trades=[]
    misses=[]
    last=''
    opened=False
    mark=D(0)
    for attempt in schedule(rows,rule,window,omit):
        t,entry,due=attempt['ticker'],attempt['entered'],attempt['due']
        if opened or entry<=last:
            misses.append(dict(attempt,reason='held'))
            continue
        bars=data[t]
        if entry not in bars or bars[entry]['v']<=0:
            misses.append(dict(attempt,reason='noOpen'))
            continue
        purchase=BUDGET/(1+fee)
        shares=purchase/D(str(bars[entry]['o']))
        require(cash>=BUDGET)
        exit_day=next((k for k,b in bars.items() if due<=k<=window[1] and b['v']>0),None)
        if exit_day is None:
            opened=True
            latest=max(k for k in bars if entry<=k<=window[1])
            mark=shares*D(str(bars[latest]['c']))*(1-fee)-BUDGET
            misses.append(dict(attempt,reason='unclosed',last=latest))
            continue
        last=exit_day
        sale=shares*D(str(bars[exit_day]['o']))
        fees=(sale+purchase)*fee
        net=sale-purchase-fees
        cash+=net
        trades.append(dict(attempt,closed=exit_day,purchase=str(purchase),sale=str(sale),fees=str(fees),net=str(net)))
    result=summarize(trades,misses,mark=mark,opened=opened)
    require(abs(D(result['account'])-(cash+mark-START))<D('1e-12'))
    return result,trades,misses


def leader(trades):
    gain=defaultdict(D)
    for tr in trades:
        require(WINDOWS[0][0]<=tr['entered']<=tr['closed']<=WINDOWS[0][1])
        gain[tr['ticker']]+=D(tr['net'])
    if not gain:
        raise ValueError('no training-period trades')
    return min(gain,key=lambda t:(-gain[t],t))


def source(dest):
    plan=register(dest)
    signals=read(dest/'signals.json')
    require(signals['plan']==sha(pack(plan)) and all(signals[k] is False for k in SAFE))
    return signals,load(plan)[0]


def audit(dest):
    signals,data=source(dest)
    outputs=[]
    ledgers=[]
    missing=[]
    leaders={}
    for universe,rows in signals['choices'].items():
        _,trades,_=daily(rows,'model',WINDOWS[0],2,data)
        leaders[universe]=leader(trades)
        for window in WINDOWS:
            for rule in (*RULES,'omit'):
                omit=leaders[universe] if rule=='omit' else ''
                for mult in COSTS:
                    summary,book,misses=daily(rows,'model' if omit else rule,window,mult,data,omit)
                    desc=dict(universe=universe,rule=rule,omitted=omit,start=window[0],end=window[1],cost=mult)
                    outputs.append(dict(desc,**summary))
                    ledgers.extend(dict(desc,**v) for v in book)
                    missing.extend(dict(desc,**v) for v in misses)
    table(dest/'daily.csv',outputs)
    table(dest/'daily-trades.csv',ledgers)
    save(dest/'daily.json',dict(choices=sha(pack(signals)),module=file_digest(Path(__file__)),leaders=leaders,
        observations=outputs,misses=missing,trades=file_digest(dest/'daily-trades.csv'),**SAFE))
    print('daily',len(outputs),len(ledgers),leaders)
    for row in outputs:
        if row['cost']==2 and row['universe']=='core':
            print(row['start'],row['rule'],row['closed'],row['misses'],round(float(row['net'])),round(float(row['withoutFive'])))


if __name__=='__main__':
    cli=argparse.ArgumentParser()
    cli.add_argument('dest',type=Path)
    audit(cli.parse_args().dest)
