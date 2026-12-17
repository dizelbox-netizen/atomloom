"""Compare closed long trades at a fixed purchase notional, without resimulating orders."""
from decimal import Decimal as D, localcontext
from day_consistency import number


def fixed_purchase(closed, amount):
    """Keep each entry/exit VWAP and fee per share. Fractions are allowed for attribution only."""
    size = number(amount)
    if size <= 0:
        raise ValueError("expected a positive notional")
    with localcontext() as ctx:
        ctx.prec = 48
        purchases = proceeds = fees = actual = normalized = D(0)
        top = None
        details = []
        for minute, row in sorted(closed.items()):
            qty = row['shares']
            if type(qty) is not int or qty <= 0 or row['sold'] != qty:
                raise ValueError("expected fully closed positions")
            px, fee, credit, net, gross_sale = (number(row[k]) for k in
                                               ('price', 'fee', 'credit', 'net', 'grossSale'))
            value = px * qty
            if px <= 0 or fee < 0 or gross_sale < credit or credit <= 0 or credit-value-fee != net:
                raise ValueError("unreconciled position")
            rate = net / value
            profit = size * rate
            purchases += size
            proceeds += size * gross_sale / value
            fees += size * (fee + gross_sale - credit) / value
            normalized += profit
            actual += net
            if top is None or top['net'] < net:
                top = dict(minute=minute, net=net)
            details.append(dict(minute=minute, buy=value, net=net, pct=100*rate, scaledNet=profit))
        if abs(proceeds-purchases-fees-normalized) > max(purchases, D(1))*D('1e-35'):
            raise ValueError("unreconciled scaled flows")
        return dict(closed=len(closed), originalNet=actual, scaledNet=normalized,
                    onBuys=100*normalized/purchases if closed else None,
                    onTurnover=100*normalized/(purchases+proceeds) if closed else None,
                    withoutBest=actual-max(D(0),top['net']) if closed else None, best=top, rows=details)


def attach_sales(closed, fills):
    """Recover gross sales before commission, including partial exits, from the same ledger."""
    records = {k:dict(v, grossSale=D(0)) for k,v in closed.items()}
    key = None
    for f in fills:
        if f['Entry']:
            key = f['SourceMinute']
        elif key in records:
            records[key]['grossSale'] += number(f['Price']) * f['Shares']
    return records


def scenario_returns(run, allowed):
    """One denominator per metric, using only commissions and prices from reconciled fills."""
    from stability import ledger
    from turnover import metrics
    book = ledger(run, allowed)
    actual = metrics(book)
    closed = {}
    for i, trade in enumerate(book['trades']):
        px, n = number(trade['entryPrice']), trade['shares']
        fee = number(trade['debitRub']) - n * px
        credit = number(trade['creditRub'])
        closed[i] = dict(price=px, shares=n, sold=n, fee=fee, credit=credit, net=trade['netRub'],
                         grossSale=credit + number(trade['feesRub']) - fee)
    scaled = fixed_purchase(closed, 10000)
    if actual['net'] != scaled['originalNet'] or (closed and
            abs(actual['meanTradePct']-scaled['onBuys']) > D('1e-16')):
        raise ValueError('normalization does not match the closed ledger')
    total = scaled['scaledNet']
    return dict(closed=actual['closed'], openShares=actual['openShares'],
                closedRub=str(actual['net']), purchasesRub=str(actual['buys']),
                turnoverRub=str(actual['turnover']), feesRub=str(actual['fees']),
                onPurchasesPct=str(actual['purchasesPct']) if closed else None,
                onTurnoverPct=str(actual['turnoverPct']) if closed else None,
                equalPurchasePct=str(scaled['onBuys']) if closed else None,
                equalTurnoverPct=str(scaled['onTurnover']) if closed else None,
                equal10000Rub=str(total) if closed else None, equal100000Rub=str(total*10) if closed else None,
                withoutBestTradeRub=str(scaled['withoutBest']) if closed else None,
                positiveOnlyWithUnequalSizes=actual['net']>0 and total<=0,
                dependsOnBestTrade=actual['net']>0 and scaled['withoutBest']<=0)


def portfolio_returns(home, report, order):
    """Read the verified snapshot only. A stale or incomplete ledger has no returns."""
    import json
    import re
    from decimal import DecimalException
    from engine_order import bind_order
    from primary import bind
    from search import PERIODS, checked_receipt, pack, sha
    from stability import pairs
    if order.get('state') != 'verified':
        return dict(state=order.get('state','unverified'))
    root = home/'engine-order'
    try:
        def digest(x):
            if not re.fullmatch('[0-9a-f]{64}', x):
                raise ValueError('invalid snapshot identifier')
            return x
        ptr = json.loads((root/'latest.json').read_bytes())
        folder = root/digest(ptr['scope'])
        raw = (folder/(digest(ptr['result'])+'.json')).read_bytes()
        res = json.loads(raw)
        if (sha(raw) != order['sha256'] or ptr['result'] != order['sha256']
                or sha(pack(res['scope'])) != ptr['scope'] or root.is_symlink() or folder.is_symlink()
                or res['source'] != ptr['source'] or ptr['source'] != sha(pack(report))
                or res['dataKind'] != 'PREVIOUSLY_VIEWED_HISTORY' or res['executionAuthorized'] is not False
                or res['validatedOOS'] is not False or report['scope']['release'] != res['scope']['release']):
            raise ValueError('results changed')
        out = {}
        for label, item in res['portfolios'].items():
            engines = res['scope']['engines']
            selection = bind_order(bind(report['portfolios'][label]['selection'], engines))
            key = sha(pack(selection))
            if (selection['environment'] != 'SANDBOX' or key != item['selection']
                    or len(item['receipts']) != len(PERIODS) or 'coverage' in item['flags']):
                raise ValueError('unverified roster or incomplete history')
            program = 'replay-extra' if 'extraCoverage' in selection else (
                      'replay-long' if 'extendedWarmup' in selection else 'replay')
            out[label] = {}
            for period, expected in zip(PERIODS, item['receipts']):
                path = folder/(key+'.'+period+'.json')
                rec = checked_receipt(path, selection, period, engines[program])
                if not rec or rec['sha256'] != expected:
                    raise ValueError('receipt changed')
                for run in rec['data']['Runs']:
                    code = period + str(run['Delay'])
                    if run['ReceiptSHA256'] != item['metrics'][code]['receipt']:
                        raise ValueError('wrong receipt')
                    out[label][code] = dict(start=run['From'], end=run['Through'],
                                             **scenario_returns(run,set(pairs(selection))))
        if json.loads((root/'latest.json').read_bytes()) != ptr:
            raise ValueError('the study changed while checking')
        return dict(state='verified', portfolios=out, release=res['scope']['release'],
                    snapshot=ptr['result'], executionAuthorized=False, validatedOOS=False,
                    basis='fixedEntryAndExitPricesClosedPositionsOnly')
    except (OSError, KeyError, TypeError, ValueError, AttributeError, IndexError, DecimalException):
        return dict(state='unverified')
