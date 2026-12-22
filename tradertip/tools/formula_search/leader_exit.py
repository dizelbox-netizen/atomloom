"""M15 long-only comparison. The decision at 17:45 can only see marks known by that time."""
from tools.formula_search.hold_period import proposals as hold_rules


def proposals(symbols):
    base = dict(hold_rules(symbols))
    for method in ('day', 'carry'):
        yield method, base['leader_' + method]
    carry = base['leader_carry']
    tod = 'clock.hour_msk*60+clock.minute_msk'
    first = 'position.age_seconds<64800'
    for name, predicate in (
        ('positive', f'{tod}==1065 and position.net_return<=0'),
        ('protected', f'{tod}>=1065 and (position.net_return<=0 or '
                      'position.net_return<=position.peak_net_return-0.004)'),
    ):
        extra = f' or ({first} and {predicate})'
        yield name, dict(carry, exitFormula=carry['exitFormula'] + extra)
