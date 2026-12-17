"""Price-only daily check and trade ledger. Never writes a copy of market data."""
import argparse
from collections import defaultdict
from datetime import date
from decimal import Decimal as D
from pathlib import Path
from daily_shock import (ROOT, SAFE, TERMS, SYMBOLS, WINDOWS, KIND, signal, read, save, checked,
                         file_digest, pack, require, COSTS)
from entry_report import trade_statistics


def load(spec,through):
    if through not in ('2025-12-31','2026-11-30'):
        raise ValueError('unregistered date range')
    archive=checked(TERMS/'daily'/(spec['terms']+'.json'),spec['terms'])
    first=min(archive['coveredDays'])
    data={}
    for ticker in SYMBOLS:
        path=ROOT/'data/quant/history'/(ticker+'.json')
        prices=checked(path,spec['history'][ticker])
        by={}
        for bar in prices:
            if not '2016-12-16'<=bar['d']<first:
                continue
            if bar['d'] in by and bar!=by[bar['d']]:
                raise ValueError('conflicting older daily prices')
            by[bar['d']]=bar
        for item in archive['candles'][ticker]:
            day=item['Begin'][:10]
            if day>through:
                continue
            require(day not in by and first<=day)
            by[day]=dict(d=day,o=item['Open'],h=item['High'],l=item['Low'],c=item['Close'],v=item['Volume'])
        data[ticker]=[by[d] for d in sorted(by)]
        for r in data[ticker]:
            require(r['v']>=0 and 0<r['l']<=min(r['o'],r['c'])<=max(r['o'],r['c'])<=r['h'])
    return data


def decisions(data,kind):
    by_date=defaultdict(set)
    for ticker,rows in data.items():
        for i in range(20,len(rows)):
            if signal(kind,rows,i):
                by_date[rows[i]['d']].add(ticker)
    return by_date


def prepare(data):
    calendar=defaultdict(dict)
    anomalies=[]
    for t,rows in data.items():
        for i,r in enumerate(rows):
            calendar[r['d']][t]=r
            if i:
                prev=rows[i-1]
                close=D(str(prev['c']))
                if abs(D(str(r['o']))-close)>=close*D('.2') or (date.fromisoformat(r['d'])-date.fromisoformat(prev['d'])).days>10:
                    anomalies.append((r['d'],t))
    return calendar,set(anomalies)


def evaluate(calendar,anomalies,events,symbols,period,cost):
    if cost not in COSTS:
        raise ValueError('cost level')
    start,end=period
    days=sorted(d for d in calendar if start<=d<=end)
    eligible=set(symbols)
    require(days and len(eligible)==len(symbols))
    rate=D('0.0012') if cost=='base' else D('0.0024')
    capital=cash=equity=peak=D(1000000)
    worst=D(0)
    pnl=[]
    position=None
    pending=None
    missed=0
    stale_marks=0
    ledger=[]
    flagged=[]
    for day in days:
        bars=calendar[day]
        previous=equity
        # The pending decision was made at the previous close. If the ticker
        # does not open today there is no retrospective jump to another stock.
        if position:
            ticker=position['ticker']
            if (day,ticker) in anomalies:
                flagged.append([day,ticker])
            if ticker not in bars:
                stale_marks+=1
            elif position['exit']:
                cash+=D(str(bars[ticker]['o']))*position['shares']*(1-rate)
                ledger.append(dict(ticker=ticker,signal=position['signal'],entered=position['entered'],
                                   exited=day,reason=position['exit'],net=str(cash-position['before'])))
                position=None
        elif pending:
            signal_day,ticker=pending
            if ticker not in bars:
                missed+=1
            else:
                unit=D(str(bars[ticker]['o']))*(1+rate)
                qty=int(previous*D('.05')/unit)
                if qty and qty*unit>=1000:
                    position=dict(ticker=ticker,signal=signal_day,entered=day,before=cash,shares=qty,
                                  paid=qty*unit,held=0,exit='',mark=D(0))
                    cash-=position['paid']
                else:
                    missed+=1
        if position and position['ticker'] in bars:
            bar=bars[position['ticker']]
            position['held']+=1
            position['mark']=position['shares']*D(str(bar['c']))*(1-rate)
            net=position['mark']/position['paid']-1
            position['exit']=('gain' if net>=D('.025') else 'loss' if net<=D('-.025')
                              else 'time' if position['held']>=3 else '')
        equity=cash+(position['mark'] if position else 0)
        pnl.append(equity-previous)
        peak=max(peak,equity)
        worst=min(worst,equity/peak-1)
        pending=None
        if not position:
            leaders=events.get(day,set()) & eligible
            if leaders:
                pending=(day,next(t for t in symbols if t in leaders))
    gains=[D(t['net']) for t in ledger]
    residual=position['mark']-position['paid'] if position else D(0)
    require(abs(sum(gains,D(0))+residual-(equity-capital))<D('1e-10'))
    require(abs(sum(pnl,D(0))-(equity-capital))<D('1e-10'))
    require(all(t['signal']<t['entered']<t['exited'] for t in ledger))
    without=equity-capital-sum(sorted((v for v in pnl if v>0),reverse=True)[:5])
    return dict(start=days[0],end=days[-1],sessions=len(days),closed=len(ledger),
                closedNet=float(sum(gains,D(0))),net=float(equity-capital),without=float(without),
                residual=float(residual),open=position['ticker'] if position else None,
                drawdownPct=float(worst*100),skipped=missed,staleMarks=stale_marks,
                flagged=flagged,trades=ledger,**trade_statistics(gains))


def run(dest):
    spec=read(dest/'plan.json')
    pin=file_digest(dest/'plan.json')
    require(spec['design']==file_digest(dest/'PROTOCOL.md') and pack(spec['windows'])==pack(WINDOWS))
    data=load(spec,'2025-12-31')
    cal,gaps=prepare(data)
    events={k:decisions(data,k) for k in KIND}
    results={}
    for name,sel in spec['selections'].items():
        kind,order=name.split('-')
        require(sel['tickers']==(SYMBOLS if order=='alphabetical' else SYMBOLS[::-1]))
        for window,bounds in WINDOWS.items():
            for cost in COSTS:
                result=evaluate(cal,gaps,events[kind],sel['tickers'],bounds,cost)
                results['/'.join([name,window,cost])]=result
                print(name,window,cost,result['closed'],round(result['net']),round(result['without']),
                      result['staleMarks'],len(result['flagged']))
    require(len(results)==32 and pin==file_digest(dest/'plan.json'))
    save(dest/'daily.json',dict(plan=pin,results=results,history={t:len(v) for t,v in data.items()},
        anomalies=sorted(gaps),**SAFE))


if __name__=='__main__':
    cli=argparse.ArgumentParser()
    cli.add_argument('dest',type=Path)
    run(cli.parse_args().dest)
