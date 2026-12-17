"""Day-session drift. Pure signal construction and an isolated perfect-information comparison."""
from decimal import Decimal as D
from math import fsum, isfinite
import json
import re

TYPES = ('pressure','reversal','turnover')
MODES = ('plain','confirmed')
THRESHOLD = 0.005


def drift(window):
    """Use 20 completed daily observations, with the latest observation last."""
    if len(window)!=20:
        raise ValueError('Expected 20 completed sessions')
    if any(not isfinite(x) or x<=0 for row in window for x in (row['o'],row['c'])):
        raise ValueError('Invalid prices')
    moves=[max(-.04,min(.04,r['c']/r['o']-1)) for r in window]
    return fsum(moves)/20, sum(r>0 for r in moves), sum(r<0 for r in moves)


def strength(kind, stats):
    avg, up, down=stats
    if kind=='pressure':
        return avg if up>=12 and avg>THRESHOLD else 0
    if kind=='reversal':
        return -avg if down>=12 and avg< -THRESHOLD else 0
    raise ValueError('Unknown drift direction')


def formula(kind,mode,symbols):
    if (kind not in TYPES or mode not in MODES or not symbols or isinstance(symbols,str) or
            len(set(symbols))!=len(symbols) or any(not re.fullmatch('[A-Z0-9]+',s) for s in symbols)):
        raise ValueError('Invalid universe or signal')
    tests=['tod==630','lag(tod,1)==615','low(bars.volume,2)>0']
    bindings=[('tod','clock.hour_msk*60+clock.minute_msk')]
    if mode=='confirmed':
        tests += ['bars.close>lag(bars.open,1)','bars.close<lag(bars.open,1)*1.015']
    if kind=='turnover':
        bindings += [('flow','sumw(bars.close*bars.volume,2)')]
        score='flow/(flow+1000000000)'
        source='{}'
    else:
        bindings += [('body','bounded(daily.close/max(daily.open,0.000001)-1,-0.04,0.04)'),
                     ('drift','sumw(body,20)/20')]
        if kind=='pressure':
            tests += ['drift>0.005','sumw(when(body>0,1,0),20)>=12']
            score='drift'
        else:
            tests += ['drift< -0.005','sumw(when(body<0,1,0),20)>=12']
            score='-drift'
        source='{"daily":{"open":"RUB","close":"RUB"}}'
    body='when('+' and '.join(tests)+','+score+',0)'
    for label,expression in reversed(bindings):
        body=f'let({label},{expression},{body})'
    return dict(universeFormula='bars(15, '+', '.join(map(json.dumps,symbols))+')',
                entryFormula='signal('+body+')',
                exitFormula='clock.hour_msk>=18 or position.age_seconds>=86400',
                formulaSources=source,atomRegistrySHA256='')


def hindsight(prices):
    """Not a signal. Fractional lots, favorable order within a minute, zero fees."""
    best=D(1)
    entry=exit_at=None
    low=lowest=None
    for time, lo, hi in prices:
        lo,hi=D(str(lo)),D(str(hi))
        if not 0<lo<=hi:
            raise ValueError('Bad price interval')
        if low is None or lo<low:
            low,lowest=lo,time
        if hi/low>best:
            best,entry,exit_at=hi/low,lowest,time
    return best,entry,exit_at
