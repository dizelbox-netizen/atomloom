"""Returns for reconciled long positions. All amounts use actual simulated fills."""
from collections import defaultdict
from decimal import Decimal as D, localcontext
from day_consistency import number
from capacity import stamp


def metrics(book):
    """Use one observation per flat-to-flat position. Leave open marks outside the ratios."""
    with localcontext() as context:
        context.prec = 44
        buys = sells = fees = closed = equal = overnight = D(0)
        days = defaultdict(lambda: D(0))
        multi = carried = wins = 0
        for trade in book["trades"]:
            qty = trade["shares"]
            price, debit, credit, charged, gain = (number(trade[k]) for k in
                ("entryPrice", "debitRub", "creditRub", "feesRub", "netRub"))
            if type(qty) is not int or qty <= 0 or price <= 0:
                raise ValueError("expected a positive long position")
            purchase = price * qty
            sale = credit + charged - (debit - purchase)
            if not (0 <= debit - purchase <= charged and sale > 0 and credit - debit == gain):
                raise ValueError("unreconciled cash flows")
            opening, closing = stamp(trade["entered"]), stamp(trade["closed"])
            if opening > closing:
                raise ValueError("exit precedes entry")
            days[str(closing.date())] += gain
            if closing.date() > opening.date():
                carried += 1
                overnight += gain
            multi += int(trade["partialExits"] > 0)
            wins += int(gain > 0)
            buys += purchase
            sells += sale
            fees += charged
            closed += gain
            equal += gain / purchase
        if closed != number(book["closedRub"]) or sells - buys - fees != closed:
            raise ValueError("unreconciled total")
        count = len(book["trades"])
        best = sorted((v for v in days.values() if v > 0), reverse=True)
        return dict(closed=count, wins=wins, openShares=book["residualShares"], splitSales=multi,
                    carried=carried, carriedNet=overnight, buys=buys, sales=sells, turnover=buys+sells,
                    fees=fees, gross=sells-buys, net=closed,
                    purchasesPct=100*closed/buys if count else None,
                    turnoverPct=100*closed/(buys+sells) if count else None,
                    meanTradePct=100*equal/count if count else None,
                    closeDays=len(days), positiveDays=len(best),
                    withoutBestDay=closed-sum(best[:1]), withoutFiveDays=closed-sum(best[:5]))


def eligibility(row, *, strict=True):
    """Diagnostics on observed windows. No trading authorization."""
    return bool(row["complete"] and row["closed"] >= 20 and row["meanTradePct"] is not None
                and row["meanTradePct"] > 0 and row["net"] > 0
                and row["accountNet"] is not None and row["accountNet"] > 0
                and (not strict or (row["withoutFiveDays"] > 0 and row["control"] is not None
                                    and row["accountNet"] > row["control"])))


def select_early(rows, *, strict=True):
    by_pair = defaultdict(dict)
    for r in rows:
        if r["period"] != "early":
            raise ValueError("only early observations may select pairs")
        key = r["lag"], r["cost"]
        if key in by_pair[r["pair"]]:
            raise ValueError("duplicate scenario")
        by_pair[r["pair"]][key] = eligibility(r, strict=strict)
    expected = {(lag, cost) for lag in (2, 5) for cost in ("base", "double-cost-delay")}
    if any(set(group) != expected for group in by_pair.values()):
        raise ValueError("incomplete scenario set")
    return sorted(k for k, group in by_pair.items() if all(group.values()))
