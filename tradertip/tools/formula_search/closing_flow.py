"""Research-only closing flow rules. Emit formulas and check fills on a shared long account."""
from datetime import datetime, timedelta
from decimal import Decimal
import json

ENTRY = {
    'lead': 'move>=0.012 and bars.close>=top-0.2*(top-bottom)',
    'bounce': 'move<=-0.012 and bars.close>=bottom*1.005',
    'liquid': 'true',
}
EXIT = ('(clock.hour_msk>=10 and clock.hour_msk<18 and '
        'clock.hour_msk*60+clock.minute_msk>=630) or position.age_seconds>=86400')
GUARD = ('position.net_return<=-0.01 or (position.peak_net_return>=0.005 '
         'and position.net_return<=position.peak_net_return-0.0025)')
MODES = ('timed', 'guarded')


def formulas(kind, mode, symbols):
    if (kind not in ENTRY or mode not in MODES or not symbols or
            len(symbols)!=len(set(symbols)) or any(not s.isascii() or not s.isalnum() or not s.isupper() for s in symbols)):
        raise ValueError('unknown rule or ticker')
    # 10:00 to 18:00 has 32 complete M15 bars. Ignore opening and evening phases.
    bindings = [('tod','clock.hour_msk*60+clock.minute_msk'),
                ('turn','bars.close*bars.volume'), ('flow','sumw(turn,4)'),
                ('move','bars.close/max(lag(bars.open,31),0.000001)-1')]
    conditions = ['tod==1080','lag(tod,31)==615','low(bars.volume,32)>0','abs(move)<=0.15']
    if kind=='liquid':
        strength='flow/(flow+1000000000)'
    else:
        bindings.extend([('top','high(bars.high,32)'),('bottom','low(bars.low,32)')])
        conditions.extend(['flow>=4*lag(median(turn,28),4)','bars.close>bars.open',
                           'bars.close>lag(bars.close,4)',ENTRY[kind]])
        strength='abs(move)'
    body='when('+' and '.join(conditions)+','+strength+',0)'
    for name,expr in reversed(bindings):
        body='let('+name+','+expr+','+body+')'
    return dict(universeFormula='bars(15, '+', '.join(map(json.dumps,symbols))+')',
                entryFormula='signal('+body+')',exitFormula=EXIT+(' or '+GUARD if mode=='guarded' else ''),
                formulaSources='{}',atomRegistrySHA256='')


def eligible(metrics, control):
    """All eight cost/time combinations must be comparable. Missing data is never a win."""
    reasons=set(metrics['double-cost-delay']['flags'])
    keys={'early2','early5','late2','late5'}
    for scenario in ('base','double-cost-delay'):
        m=metrics[scenario]['metrics']
        ref=control[scenario]['metrics']
        if set(m)!=keys or set(ref)!=keys:
            raise ValueError('incomplete study')
        for key,row in m.items():
            other=ref[key]
            if any(row[k]!=other[k] for k in ('From','Through','Sessions')):
                raise ValueError('unmatched calendars')
            if any(z is None for z in [row['NetRub'],row['ClosedNetRub'],other['NetRub']]):
                reasons.add('coverage')
                continue
            if min(Decimal(row[k]) for k in ('NetRub','ClosedNetRub'))<=0:
                reasons.add('loss')
            if Decimal(row['NetRub'])<=Decimal(other['NetRub']):
                reasons.add('liquidity_control')
            if row['Entries']!=row['Closed']:
                reasons.add('open')
    return sorted(reasons)


def audit_clock(orders):
    for order in orders:
        time=datetime.fromisoformat(order['At'])
        if time.utcoffset()!=timedelta(hours=3) or (time.hour,time.minute,time.second,time.microsecond)!=(18,0,0,0):
            raise ValueError('decision outside 18:00 MSK')
