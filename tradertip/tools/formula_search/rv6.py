"""Causal M15 prototypes for offline Laboratory compilation. No orders or state changes."""
from typing import NamedTuple


class Setup(NamedTuple):
    code: str
    title: str
    entry: str
    exit: str


EXIT = ('position.net_return<=-0.009 or position.net_return>=0.024 or '
        'position.age_seconds>=10800 or clock.hour_msk>=18')


def make(code, title, direction, opposite, same_bar=False):
    bindings = [
        ('tod', 'clock.hour_msk*60+clock.minute_msk'),
        ('rng', '(bars.high-bars.low)/max(bars.close,0.000000001)'),
        ('normal', 'max(lag(median(rng,34),1),0.001)'),
        ('liquid', 'lag(median(bars.volume,34),1)'),
        ('vol', 'bounded(bars.volume/max(liquid,1),0,10)'),
        ('loc', '(bars.close-bars.low)/max(bars.high-bars.low,0.000000001)'),
        ('body', '(bars.close-bars.open)/max(bars.high-bars.low,0.000000001)'),
        ('burst', 'when(liquid>0 and bars.low>0 and rng>=max(0.006,1.8*normal) and vol>=2,1,0)'),
        ('weight', 'bounded(0.1+0.04*vol+0.07*min(rng/normal,6),0,1)'),
    ]
    if code == '04':
        bindings.extend([
            ('sweepdown', 'when(burst>0 and bars.low<lag(low(bars.low,12),1) and '
                          'bars.close>lag(low(bars.low,12),1) and loc>=0.65 and body<=0.4,1,0)'),
            ('sweepup', 'when(burst>0 and bars.high>lag(high(bars.high,12),1) and '
                        'bars.close<lag(high(bars.high,12),1) and loc<=0.35 and body>=-0.4,1,0)'),
        ])
    else:
        bindings.extend([
            ('upmove', 'when(burst>0 and body>=0.55 and loc>=0.8,1,0)'),
            ('downmove', 'when(burst>0 and body<=-0.55 and loc<=0.2,1,0)'),
        ])
    gate = 'tod>=630 and tod<=900 and bars.volume>0 and bars.low>0'
    if not same_bar:
        gate += ' and tod-lag(tod,1)==15'
    strength = 'weight' if same_bar else 'lag(weight,1)'
    raw = f'when({gate},when({direction},{strength},when({opposite},0-{strength},0)),0)'
    for name, value in reversed(bindings):
        raw = f'let({name},{value},{raw})'
    formula = 'signal(' + raw + ')'
    if len(formula) > 4096:
        raise ValueError('Formula budget exceeded')
    return Setup(code, title, formula, EXIT)


def variants():
    return (
        make('01', 'Импульс на объёме', 'upmove>0', 'downmove>0', True),
        make('02', 'Продолжение импульса', 'lag(upmove,1)>0 and bars.close>lag(bars.high,1) and loc>0.6',
             'lag(downmove,1)>0 and bars.close<lag(bars.low,1) and loc<0.4'),
        make('03', 'Возврат за середину импульса',
             'lag(downmove,1)>0 and bars.close>lag((bars.open+bars.close)/2,1) and loc>=0.65',
             'lag(upmove,1)>0 and bars.close<lag((bars.open+bars.close)/2,1) and loc<=0.35'),
        make('04', 'Ложный пробой и подтверждение',
             'lag(sweepdown,1)>0 and bars.close>lag(bars.close,1) and bars.low>lag(bars.low,1) and loc>=0.6',
             'lag(sweepup,1)>0 and bars.close<lag(bars.close,1) and bars.high<lag(bars.high,1) and loc<=0.4'),
    )

