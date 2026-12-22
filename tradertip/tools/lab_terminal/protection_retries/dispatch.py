"""Replay dispatch from eligible minutes. The observer has no effect on the baseline."""
from decimal import Decimal as D


def dispatch(times, priority, limits, lag, multiple, prices, quote, shares, paid, mode):
    if mode not in ('all','first_only','miss_first'):
        raise ValueError('dispatch mode')
    if list(times) != sorted(set(times)) or list(priority) != sorted(set(priority)):
        raise ValueError('timestamps')
    if set(times).intersection(priority):
        raise ValueError('order during priority')
    sequence = times if mode=='all' else times[:1] if mode=='first_only' else times[1:]
    finish = 0
    attempts = []
    fee = D('.0005')*multiple
    for t in sequence:
        if t < finish:
            continue
        due = t+(lag+1)*60
        limit, tick = limits[t]
        conflict = next((u for u in priority if t < u < due), None)
        finish = conflict or due
        # Even when a cancellation is modelled, check whether a late
        # cancellation could have met price and size at the original open.
        bar = prices(due-60)
        volume = bar[4] if bar else 0
        if isinstance(volume, float) and volume.is_integer():
            volume = int(volume)
        if type(volume) is not int or volume < 0:
            raise ValueError('invalid exchange quantity')
        px = quote(bar[0],tick,multiple) if volume else D(0)
        enough = volume >= shares*20
        if not volume:
            result = 'no_print'
        elif px >= limit:
            result = 'filled' if enough else 'volume'
        else:
            result = 'price' if enough else 'both'
        state = 'conflict' if conflict else result
        net = (px*(1-fee)-paid*(1+fee))*shares if state=='filled' else D(0)
        attempts.append(dict(At=t, Due=due, Resolved=finish, Limit=limit, State=state, Net=net,
                             Price=px if not conflict else D(0), Volume=volume if not conflict else 0,
                             atOpen=finish==due-60, exposed=bool(conflict and result=='filled')))
        if state=='filled':
            break
    return attempts


def account_net(attempts, before, payments, day):
    if not attempts or attempts[-1]['State']!='filled':
        return before
    sold = attempts[-1]
    return sold['Net']+sum(D(p['Rub']) for p in payments if p['Day']<=day(sold['Resolved']))
