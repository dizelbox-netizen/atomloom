"""Compare a same-day exit with one overnight hold using identical entry rules."""
from tools.formula_search.absorption import proposals as base_proposals


def proposals(symbols):
    base = next(base_proposals(symbols))[1]
    for label in ('leader', 'rebound'):
        if label == 'leader':
            condition = 'bars.close>=start*1.005 and bars.close>=floorp+0.75*(high(bars.high,18)-floorp)'
            score = 'bars.close/start-1'
        else:
            condition = 'floorp<=start*0.99 and bars.close>=(start+floorp)/2 and bars.close<start'
            score = '1-floorp/start'
        entry = ('signal(bounded(let(tod,clock.hour_msk*60+clock.minute_msk,'
                 'let(start,lag(bars.open,17),let(floorp,low(bars.low,18),'
                 'when(tod==870 and lag(tod,17)==615 and sumw(when(tod-lag(tod,1)==15,1,0),17)==17 '
                 'and low(bars.volume,18)>0 and bars.close>bars.open and '+condition+','+score+',0)))),0,1))')
        for horizon in ('day','carry'):
            deadline = ('clock.hour_msk*60+clock.minute_msk>=1065' if horizon=='day' else
                        '(position.age_seconds>=64800 and clock.hour_msk*60+clock.minute_msk>=840)')
            exit_rule = ('position.net_return<=-0.015 or (position.peak_net_return>=0.02 '
                         'and position.net_return<=position.peak_net_return-0.006) or '+deadline)
            yield label+'_'+horizon,dict(base,entryFormula=entry,exitFormula=exit_rule)
