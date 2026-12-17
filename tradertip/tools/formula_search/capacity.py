"""Offline attribution of long D1 executions on a single-slot Laboratory account."""
from collections import defaultdict
from datetime import datetime, timedelta, timezone
from decimal import Decimal as D

MSK = timezone(timedelta(hours=3))


def check(ok, why):
    if not ok:
        raise ValueError(why)


def stamp(text):
    value = datetime.fromisoformat(text)
    check(value.tzinfo is not None and not (value.second or value.microsecond), 'expected a timestamped minute')
    return value.astimezone(MSK)


def reconcile(days, totals, fills, scenario, policy):
    """Reconstruct debits, sale proceeds, partial sales, dividends and the final open mark.

    Reject missing dates, overlapping positions, unpriced long exits and inconsistent portfolio marks.
    Does not infer what would have been bought with free cash.
    """
    check(scenario in ('base','double-cost-delay') and not policy.get('allowShort'), 'expected a long-only account')
    calendar = [d['day'] for d in days]
    check(calendar and sorted(set(calendar)) == calendar, 'invalid session order')
    tape = defaultdict(list)
    fee_rate = D(str(policy['CommissionBP'])) / 10000 * (1 if scenario == 'base' else 2)
    share = D(str(policy['VolumeShare']))
    last = None
    for f in fills:
        t = stamp(f['SourceMinute'])
        check(f['Scenario'] == scenario and f['Arm'] == 'formula' and f['Entry'] == f['Buy'],
              'different execution path')
        check((last is None or t > last) and t >= stamp(f['EligibleAt']) and
              t + timedelta(minutes=1) == stamp(f['KnownAt']), 'non-causal or repeated minute')
        last = t
        qty = f['Shares']
        price = D(f['Price'])
        check(type(qty) is int and qty > 0 and f['Lot'] > 0 and qty % f['Lot'] == 0, 'invalid share count')
        check(price > 0 and qty <= D(f['MinuteVolume']) * share, 'price or minute volume mismatch')
        check(price * qty * fee_rate == D(f['CommissionRub']), 'fee mismatch')
        tape[str(t.date())].append(f)
    check(set(tape).issubset(calendar), 'fill outside the calendar')

    held = None
    remaining = 0
    net = dividends = D(0)
    trades = []
    history = []
    for record in days:
        d = record['day']
        score = record['scenarios'][scenario]['formula']
        check(score['state'] in ('COMPLETE','OPEN_POSITION') and score.get('netRub') is not None,
              'incomplete daily amount')
        realized = D(0)
        entries = closed = 0
        for f in tape[d]:
            price, fee, qty = D(f['Price']), D(f['CommissionRub']), f['Shares']
            if f['Entry']:
                check(held is None and D(f['RealizedNetRub']) == 0, 'overlapping purchase')
                held = dict(ticker=f['Ticker'], entry=d, shares=qty, price=str(price),
                            debitRub=str(price*qty+fee), sales=0, exit=None, netRub='0')
                remaining = qty
                entries += 1
            else:
                check(held and f['Ticker'] == held['ticker'] and qty <= remaining, 'unmatched sale')
                gain = qty * price - fee - qty * D(held['debitRub']) / held['shares']
                check(gain == D(f['RealizedNetRub']), 'sale P/L mismatch')
                remaining -= qty
                realized += gain
                held['netRub'] = str(D(held['netRub']) + gain)
                held['sales'] += 1
                if not remaining:
                    held['exit'] = d
                    trades.append(held)
                    closed += 1
                    held = None
        income = D(score.get('dividendNetRub','0'))
        dividends += income
        net += realized + income
        mark = D(score.get('markedNetRub','0'))
        check(realized+income == D(score['netRub']) and (entries,closed) == (score['entries'],score['closed']),
              'daily receipts differ from fills')
        check(score['residualShares'] == remaining and (held is not None) == (score['state']=='OPEN_POSITION'),
              'unexpected open position')
        if held is not None:
            check(held['ticker'] == score['residualTicker'] and 'markedNetRub' in score, 'unpriced residual')
        else:
            check(mark == 0, 'unexpected open mark')
        history.append(dict(day=d, ticker=held['ticker'] if held else None, netRub=str(net+mark)))
    check(len(trades)==totals['closed'] and net==D(totals['observedNetRub']) and
          net+mark==D(totals.get('withMarksNetRub',net)), 'portfolio totals differ')
    closed = sum((D(t['netRub']) for t in trades), D(0))
    check(closed+dividends+(D(held['netRub']) if held else 0)==net, 'unbound proceeds')
    best = sorted((D(t['netRub']) for t in trades if D(t['netRub'])>0),reverse=True)
    return dict(trades=trades, held=held, remaining=remaining, history=history, closed=len(trades),
                winners=len(best), closedRub=str(closed), dividendsRub=str(dividends), markedRub=str(mark),
                netRub=str(net+mark), withoutFiveRub=str(closed-sum(best[:5])))


def compare_omission(original, changed, index):
    """Describe every change after skipping exactly one historical purchase."""
    def entries(book):
        return [(t['entry'],t['ticker']) for t in book['trades']+([book['held']] if book['held'] else [])]
    before, after = entries(original), entries(changed)
    check(0 <= index < len(before), 'unknown purchase')
    omitted = before[index]
    check(omitted not in after and after[:index] == before[:index] and
          all(day > omitted[0] or (day == omitted[0] and symbol != omitted[1])
              for day,symbol in after[index:]), 'not a single omission')
    a,b = original['history'],changed['history']
    check([r['day'] for r in a]==[r['day'] for r in b] and
          [r for r in a if r['day']<omitted[0]]==[r for r in b if r['day']<omitted[0]],
          'history changed before the omitted entry')
    return dict(omitted=omitted, added=[k for k in after if k not in before],
                lost=[k for k in before if k not in after and k!=omitted],
                netRub=changed['netRub'], deltaRub=str(D(changed['netRub'])-D(original['netRub'])))
