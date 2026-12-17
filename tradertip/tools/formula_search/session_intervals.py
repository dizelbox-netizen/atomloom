"""Prospective decisions from completed prior sessions. No trading APIs or credentials."""
from collections import deque
from decimal import Decimal as D, ROUND_FLOOR, ROUND_CEILING
from math import sqrt,isfinite
from statistics import fmean,stdev

TIMES=tuple(range(630,1006,75))
COSTS=(1,2)
LAGS=(2,5)
RULES=('leader','cost','cautious')
THRESHOLD=(1+.0014)*(1+.001)/((1-.0014)*(1-.001))-1+.001
START=D(1_000_000)

class History:
    """The selection interface never accepts the current session's tape."""
    def __init__(self,symbols):
        self.symbols=tuple(symbols)
        if len(set(symbols))!=len(symbols) or not self.symbols:
            raise ValueError('invalid universe')
        self.days=deque(maxlen=40)
    def close(self,day,moves):
        if self.days and self.days[-1][0]>=day:
            raise ValueError('days must increase')
        frozen={}
        for (at,symbol),value in moves.items():
            if at not in TIMES or symbol not in self.symbols or not isfinite(value) or value<=-1:
                raise ValueError('invalid hourly change')
            frozen[at,symbol]=min(.04,max(-.04,value))
        self.days.append((day,frozen))
    def select(self,day):
        if self.days and self.days[-1][0]>=day:
            raise ValueError('current session cannot enter its own score')
        out={}
        if len(self.days)<40:return out
        for at in TIMES:
            peers=[]
            for symbol in self.symbols:
                samples=[moves[at,symbol] for _,moves in self.days if (at,symbol) in moves]
                if len(samples)<30:continue
                mean=fmean(samples)
                score=mean-1.645*stdev(samples)/sqrt(len(samples))
                peers.append((symbol,mean,score,len(samples)))
            if not peers:continue
            for rule in RULES:
                j=2 if rule=='cautious' else 1
                choice=min(peers,key=lambda x:(-x[j],x[0]))
                if rule=='leader' or choice[j]>THRESHOLD:
                    out[rule,at]=choice
        return out


def trade_price(opening,tick,cost,buy):
    if cost not in COSTS or not opening>0 or not tick>0:raise ValueError('bad execution price')
    direction=1 if buy else -1
    q=D(str(opening))*(1+direction*D('.0007')*cost)/tick
    return tick*q.to_integral_value(rounding=ROUND_CEILING if buy else ROUND_FLOOR)


def execute(cash,at,quotes,term,cost,delay):
    """Notional order at a fixed time. Any residual must exit before another position opens."""
    if at not in TIMES or delay not in LAGS or cost not in COSTS or cash<=0:
        raise ValueError('bad order')
    lot,tick=term['Lot'],D(term['Tick'])
    if lot<=0 or term['Issue']:raise ValueError('unverified terms')
    moment=at+delay
    if moment not in quotes:return None
    opening,volume=quotes[moment]
    px=trade_price(opening,tick,cost,True)
    rate=D('.0005')*cost
    qty=min(int(cash*D('.05')/(lot*px)),int(volume)//(20*lot))*lot
    if px*qty<1000:return None
    debit=px*qty*(1+rate)
    charged=px*qty*rate
    remaining=qty
    credit=D(0)
    parts=[]
    for t in range(moment+60,1120):
        if t not in quotes:continue
        sale,volume=quotes[t]
        n=min(remaining,int(volume)//(20*lot)*lot)
        if not n:continue
        sell=trade_price(sale,tick,cost,False)
        credit+=sell*n*(1-rate)
        charged+=sell*n*rate
        remaining-=n
        parts.append((t,n,str(sell)))
        if remaining==0:break
    return dict(buy=moment,quantity=qty,price=str(px),debit=str(debit),credit=str(credit),fees=str(charged),
                net=str(credit-debit) if not remaining else None,remaining=remaining,parts=parts)


def summary(days,initial):
    if not days:raise ValueError('missing sessions')
    net=[D(r['change']) for r in days]
    removed=sum(sorted((x for x in net if x>0),reverse=True)[:5],D(0))
    closes=sum(r['closed'] for r in days)
    return dict(days=len(days),prior=initial,closed=closes,positiveDays=sum(x>0 for x in net),net=sum(net),
                returnPct=100*sum(net)/initial,withoutFive=sum(net)-removed,passed=closes>=10 and sum(net)>removed,
                fees=sum(D(r['fees']) for r in days),signals=sum(r['signals'] for r in days),occupied=sum(r['occupied'] for r in days),
                unfilled=sum(r['unfilled'] for r in days),worstDay=min(net))
