"""Evaluate completed M15 bars at 17:45 MSK. No fill-bar information in the signal."""
from tools.formula_search.hold_period import proposals as hold_rules


def proposals(symbols):
    base = dict(hold_rules(symbols))['leader_carry']
    for mode in ('delay', 'confirm', 'fresh'):
        if mode == 'fresh':
            closing, opening = 'bars.close', 'bars.open'
            floor, ceiling = 'low(bars.low,31)', 'high(bars.high,31)'
        else:
            closing, opening = 'lag(bars.close,13)', 'lag(bars.open,13)'
            floor, ceiling = 'lag(low(bars.low,18),13)', 'lag(high(bars.high,18),13)'
        confirm = ' and bars.close>=refp*1.0025' if mode == 'confirm' else ''
        entry = (
            'signal(bounded(let(tod,clock.hour_msk*60+clock.minute_msk,'
            'let(start,lag(bars.open,30),'
            f'let(refp,{closing},let(floorp,{floor},'
            'when(tod==1065 and lag(tod,30)==615 and sumw(when(tod-lag(tod,1)==15,1,0),30)==30 '
            f'and low(bars.volume,31)>0 and refp>{opening} and refp>=start*1.005 '
            f'and refp>=floorp+0.75*({ceiling}-floorp){confirm},refp/start-1,0))))),0,1))'
        )
        yield mode, dict(base, entryFormula=entry)
