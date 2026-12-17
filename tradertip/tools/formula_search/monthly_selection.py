"""Rank long-only research pairs from completed trades known at a Moscow month boundary."""
from datetime import date, datetime, timedelta, timezone
from decimal import Decimal
from fractions import Fraction

MSK = timezone(timedelta(hours=3))


def local_day(value):
    stamp = datetime.fromisoformat(value)
    if stamp.tzinfo is None:
        raise ValueError('execution timestamp needs timezone')
    return stamp.astimezone(MSK).date()


def score(history, start, cutoff):
    """The best trade is subtracted from profit. Capital committed to it remains in the denominator."""
    values = []
    purchases = Decimal(0)
    for t in history:
        day = local_day(t['closed'])
        if not start <= day < cutoff:
            continue
        debit, credit, net = (Decimal(t[k]) for k in ('debitRub', 'creditRub', 'netRub'))
        if (not all(v.is_finite() for v in (debit, credit, net)) or debit <= 0
                or credit < 0 or credit - debit != net or local_day(t['entered']) > day):
            raise ValueError('invalid trade amounts or dates')
        values.append(net)
        purchases += debit
    if len(values) < 5:
        return None
    adjusted = sum(values) - max(values)
    if adjusted <= 0:
        return None
    return Fraction(adjusted) / Fraction(purchases)


def winners(records, cutoff, days=None):
    if cutoff.day != 1 or days is not None and (type(days) is not int or days <= 0):
        raise ValueError('invalid decision boundary')
    start = date.min if days is None else cutoff - timedelta(days=days)
    seen = set()
    best = {}
    for r in records:
        ticker, n = r['ticker'], r['number']
        if (ticker, n) in seen or set(r['samples']) != {'2', '5'}:
            raise ValueError('duplicate pair or incomplete delay set')
        seen.add((ticker, n))
        scores = [score(h, start, cutoff) for h in r['samples'].values()]
        if None in scores:
            continue
        key = min(scores), -n
        if ticker not in best or key > best[ticker]:
            best[ticker] = key
    return {t: dict(number=-k[1], afterBestBp=float(k[0]*10000)) for t, k in sorted(best.items())}


def schedule(records, mode):
    if mode not in ('fixed', 'expanding', 'rolling90'):
        raise ValueError('unknown research protocol')
    return {month: winners(records, date(2026, 6 if mode == 'fixed' else month, 1),
                            90 if mode == 'rolling90' else None) for month in range(6, 12)}


def apply_schedule(selection, decisions):
    """Bind complete per-ticker permissions. Empty month lists disallow new entries only."""
    if set(decisions) != set(range(6, 12)):
        raise ValueError('missing month')
    permitted = {(row['number'], t, month) for month, table in decisions.items() for t, row in table.items()}
    rules = []
    for r in selection['strategies']:
        if 'studyMonths' in r or not r.get('replayRevision') or set(r['modes'].values()) != {'long'}:
            raise ValueError('require unmodified research roster in revision order')
        months = {}
        for t in r['modes']:
            matches = [(r['number'], t, m) for m in sorted(decisions) if (r['number'], t, m) in permitted]
            permitted.difference_update(matches)
            months[t] = [m for _, _, m in matches]
        rules.append(dict(r, studyMonths=months))
    if permitted:
        raise ValueError('decision outside registered universe')
    return dict(selection, strategies=rules)
