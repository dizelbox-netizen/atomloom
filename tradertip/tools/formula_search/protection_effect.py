"""Separate changed exits on identical purchases from changes in portfolio composition."""
from decimal import Decimal


def _index(rows):
    result = {}
    for row in rows:
        key = row['strategy'], row['symbol'], row['opened']
        if key in result:
            raise ValueError('Повтор закрытой позиции в журнале')
        qty = int(row['qty'])
        paid, received, net = (Decimal(str(row[k])) for k in ('paid', 'received', 'net'))
        if (not all(v.is_finite() for v in (paid, received, net))
                or qty <= 0 or qty != Decimal(str(row['qty'])) or paid <= 0 or received < 0
                or received - paid != net or not row['decision'] < row['opened'] <= row['closed']):
            raise ValueError('Некорректное время или сумма закрытия')
        result[key] = (row['decision'], qty, paid), net
    return result


def compare_closed(active, baseline):
    """Compare two closed long books from one calendar, delay and cost profile.

    The caller verifies the protocol and supplies normalized exchange times.
    Match only the same decision, purchase time, strategy, ticker, number
    of shares and debit. A change in order size is a different investment.
    Dividends and open positions must be reconciled at account level.
    """
    a, b = _index(active), _index(baseline)
    common = {k for k in a.keys() & b.keys() if a[k][0] == b[k][0]}
    changes = {k: a[k][1] - b[k][1] for k in sorted(common)}

    def other_net(positions):
        return sum((item[1] for k, item in positions.items() if k not in common), Decimal(0))

    return dict(changes=changes, samePurchaseDelta=sum(changes.values(), Decimal(0)),
                otherTradesDelta=other_net(a)-other_net(b),
                better=sum(delta > 0 for delta in changes.values()),
                worse=sum(delta < 0 for delta in changes.values()))
