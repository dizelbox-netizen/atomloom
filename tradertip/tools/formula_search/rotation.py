"""Monthly long-only baskets. Signals have no access to the execution tape."""
from bisect import bisect_right
from collections import defaultdict
from datetime import date
from decimal import Decimal as D
from math import log
from statistics import fmean, median, pstdev

RULES = ('liquid','impulse','trend','breadth')
WINDOWS = (('2017-01-01','2019-12-31'),('2020-01-01','2021-12-31'),
           ('2022-01-01','2023-12-31'),('2024-01-01','2025-12-31'),('2026-01-01','2026-11-30'))
START = D(1_000_000)


def unusual(a,b):
    days = (date.fromisoformat(b['d'])-date.fromisoformat(a['d'])).days
    return days > 10 or abs(D(str(b['o']))/D(str(a['c']))-1) >= D('.20')


def observe(rows, day):
    if len(rows)<127 or rows[-1]['d']!=day or rows[-1]['v']<=0:
        return None
    rows=rows[-127:]
    if any(a['d']>=b['d'] or unusual(a,b) for a,b in zip(rows,rows[1:])):
        return None
    liquid=median(r['c']*r['v'] for r in rows[-20:])
    if liquid<50_000_000:
        return None
    price=[r['c'] for r in rows]
    impulse=price[-22]/price[-127]-1
    vol=pstdev(log(b/a) for a,b in zip(price[-64:-1],price[-63:]))
    return dict(liquid=liquid, impulse=impulse, up=price[-1]>fmean(price[-100:]),
                score=impulse/vol if vol>0 else None)


def select(group):
    if len(group)<10:
        return {k:[] for k in RULES}
    def ranked(key, names):
        return sorted(names,key=lambda t:(-group[t][key],t))[:10]
    trend=ranked('score',[t for t,v in group.items() if v['up'] and v['impulse']>0 and v['score'] is not None])
    return dict(liquid=ranked('liquid',group),impulse=ranked('impulse',group),trend=trend,
                breadth=trend.copy() if 100*sum(v['up'] for v in group.values())>=55*len(group) else [])


def signals(data,core):
    calendar=defaultdict(dict)
    for t,rows in data.items():
        for d,r in rows.items():
            if date.fromisoformat(d).weekday()<5:
                calendar[d][t]=r
    past=defaultdict(list)
    seen=set()
    result={}
    for d,bars in sorted(calendar.items()):
        for t,r in bars.items():
            past[t].append(r)
        if d<'2017-01-01' or d[8:]<'10' or len(bars)<20 or d[:7] in seen:
            continue
        seen.add(d[:7])
        group={t:v for t in bars if (v:=observe(past[t],d)) is not None}
        result[d]={}
        for universe,keys in (('all',group),('core',core)):
            g={t:group[t] for t in keys if t in group}
            result[d][universe]=dict(eligible=len(g),above=sum(v['up'] for v in g.values()),choices=select(g))
    return dict(calendar),result


def instructions(schedule,dates,universe,rule):
    orders={}
    for signal,row in sorted(schedule.items()):
        if signal<dates[0] or signal>=dates[-1]:
            continue
        idx=bisect_right(dates,signal)
        if idx>=len(dates) or dates[idx]>=dates[-1][:7]+'-24':
            continue
        if dates[idx] in orders:
            raise ValueError('more than one rebalance per session')
        orders[dates[idx]]=(signal,row[universe]['choices'][rule])
    close=next(d for d in dates if d>=dates[-1][:7]+'-24')
    orders[close]=('scheduled',[])
    return orders


def summarize(trades, cash, holdings, drawdown, skipped, stale, events, extra, retained, exposure, day_count):
    closed=[p['net'] for p in trades]
    net=sum(closed,D(0))
    basis=sum((pos['paid']-pos['sales'] for pos in holdings.values()),D(0))
    if abs(cash + basis - START - net)>D('1e-12'):
        raise ValueError('ledger mismatch')
    best=sum(sorted((p for p in closed if p>0),reverse=True)[:5],D(0))
    gross=sum((p['net']+p['fees'] for p in trades),D(0))
    dividends=sum((p['dividend'] for p in trades),D(0))
    return dict(closed=len(trades), wins=sum(n>0 for n in closed), net=net, gross=gross,
                expenses=gross-net, returnPct=100*net/START, withoutBestFive=net-best,
                open=len(holdings), drawdownPct=100*drawdown, skipped=skipped, stale=stale,
                jumps=events, kept=retained, extraCost=extra, dividends=dividends,
                investedPct=100*exposure/day_count)


def replay(calendar, schedule, universe, rule, bounds, cost, execution):
    """Orders are determined before the session. A later sale cannot fund an earlier purchase."""
    dates=sorted(d for d in execution.dates if bounds[0]<=d<=bounds[1])
    orders=instructions(schedule,dates,universe,rule)
    positions={}
    ledger=[]
    pending=set()
    capital=cash=peak=START
    drawdown=exposure=extra=D(0)
    skipped=stale=events=retained=0
    for day in dates:
        if day not in calendar:
            raise ValueError('missing daily observations '+day)
        bars=calendar[day]
        # Freeze the per-stock budget on the preceding close. Cash after late exits is unavailable.
        budget=min(D(50000),capital*D('.05'))
        opening_cash=cash
        old_count=len(positions)
        for t,pos in positions.items():
            pos['dividend']+=pos['shares']*execution.dividend(t,day)
            if t in bars and unusual(pos['last'],bars[t]):
                events+=1
        selected=[]
        if day in orders:
            signal,selected=orders[day]
            if len(set(selected))!=len(selected) or len(selected)>10:
                raise ValueError('invalid selection')
            for t,pos in positions.items():
                if t not in selected:
                    pending.add(t)
                elif t not in pending:
                    estimate=execution.turnover(day,t,cost,pos['shares'])
                    if estimate is not None:
                        retained+=1
                        extra+=estimate
        exited=set()
        slots=10-old_count
        for t in sorted(pending):
            pos=positions[t]
            for q,px,fee,early in execution.sell(day,t,cost,pos['shares'],pos['exiting']):
                if q<=0 or q>pos['shares'] or px<=0 or fee<0:
                    raise ValueError('invalid exit')
                pos['sales']+=q*px-fee
                pos['fees']+=fee
                pos['shares']-=q
                cash+=q*px-fee
                if early:
                    opening_cash+=q*px-fee
            pos['exiting']=True
            if pos['shares']==0:
                if early:
                    slots+=1
                ledger.append(dict(ticker=t,signal=pos['signal'],entry=pos['entry'],exit=day,
                                   quantity=pos['quantity'],costBasis=pos['paid'],saleNet=pos['sales'],
                                   net=pos['sales']-pos['paid'],fees=pos['fees'],dividend=pos['dividend']))
                exited.add(t)
                del positions[t]
        pending-=exited
        for t in selected:
            if t in positions or t in exited:
                continue
            if slots<=0:
                skipped+=1
                continue
            fill=execution.buy(day,t,cost,budget)
            if not fill:
                skipped+=1
                continue
            q,px,fee=fill
            debit=q*px+fee
            if debit<=0 or q<=0 or debit>budget or signal>=day:
                raise ValueError('invalid purchase')
            if debit>opening_cash:
                skipped+=1
                continue
            cash-=debit
            opening_cash-=debit
            slots-=1
            positions[t]=dict(entry=day,signal=signal,quantity=q,shares=q,paid=debit,fees=fee,
                              sales=D(0),dividend=D(0),last=dict(d=day,c=float(px)),exiting=False)
        if cash<0 or len(positions)>10:
            raise ValueError('risk cap')
        mark=D(0)
        for t,pos in positions.items():
            if t in bars:
                pos['last']=bars[t]
            else:
                stale+=1
            mark+=pos['shares']*D(str(pos['last']['c']))
        capital=cash+mark
        peak=max(peak,capital)
        drawdown=max(drawdown,1-capital/peak)
        exposure+=mark/capital
    return summarize(ledger,cash,positions,drawdown,skipped,stale,events,extra,retained,exposure,len(dates)),ledger


class Daily:
    def __init__(self,calendar):
        self.calendar=calendar
        self.dates=sorted(calendar)

    def price(self,d,t):
        bar=self.calendar[d].get(t)
        return D(str(bar['o'])) if bar and bar['v']>0 else None

    def dividend(self,t,d):
        return D(0)

    def turnover(self,d,t,cost,shares):
        price=self.price(d,t)
        return 2*price*shares*D('.0012')*cost if price else None

    def buy(self,d,t,cost,budget):
        price=self.price(d,t)
        if price:
            qty=int(budget/(price*(1+D('.0012')*cost)))
            if qty:
                return qty,price,qty*price*D('.0012')*cost

    def sell(self,d,t,cost,available,carried):
        price=self.price(d,t)
        if price:
            yield available,price,available*price*D('.0012')*cost,True
