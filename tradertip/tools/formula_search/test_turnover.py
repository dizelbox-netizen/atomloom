from decimal import Decimal as D
import unittest
from stability import ledger
from test_stability import example, fill
from turnover import metrics, select_early


class ReturnsTest(unittest.TestCase):
    def book(self):
        row = example()
        row["Fills"].append(fill(7, 4, True, 50, 1, 0))
        row["Formula"]["Entries"] += 1
        return ledger(row, {(42, "SBER")})

    def test_partial_sale_and_unclosed_purchase(self):
        t = metrics(self.book())
        self.assertEqual((t['closed'], t['splitSales'], t['openShares']), (1, 1, 7))
        self.assertEqual((t['buys'], t['sales'], t['fees'], t['net']), (30, 36, D('.9'), D('5.1')))
        self.assertEqual(t['purchasesPct'], 17)
        self.assertEqual(t['meanTradePct'], 17)
        self.assertAlmostEqual(t['turnoverPct'], D(510)/66)
        self.assertEqual(t['withoutBestDay'], 0)

    def test_proportional_scaling(self):
        book = self.book()
        old = metrics(book)
        row = book['trades'][0]
        row['shares'] *= 20
        for k in ('debitRub','creditRub','feesRub','netRub'):
            row[k] = D(row[k])*20
        book['closedRub'] = old['net']*20
        new = metrics(book)
        for k in ('meanTradePct','purchasesPct','turnoverPct'):
            self.assertEqual(new[k],old[k])

    def test_equal_weight_and_day_concentration(self):
        b = self.book()
        t = b['trades'][0]
        b['trades'].append(dict(t, shares=100, debitRub='1000', creditRub='990', feesRub='0', netRub='-10'))
        b['closedRub'] = '-4.9'
        out = metrics(b)
        self.assertEqual(out['meanTradePct'], 8)
        self.assertLess(out['turnoverPct'], 0)
        self.assertEqual(out['withoutBestDay'], D('-4.9'))

    def test_no_trades_and_broken_total(self):
        self.assertIsNone(metrics(dict(trades=[],closedRub=0,residualShares=3))['turnoverPct'])
        with self.assertRaises(ValueError):
            metrics(dict(self.book(),closedRub=3))

    def test_late_and_missing_scenarios_rejected(self):
        rows = [dict(pair='42-SBER', period='early', lag=lag, cost=c, closed=20, complete=True,
                     meanTradePct=D('.1'), net=10, accountNet=5, control=1, withoutFiveDays=2)
                for lag in (2, 5) for c in ('base', 'double-cost-delay')]
        self.assertEqual(select_early(rows), ['42-SBER'])
        rows[1]['withoutFiveDays'] = -1
        self.assertEqual(select_early(rows), [])
        self.assertEqual(select_early(rows, strict=False), ['42-SBER'])
        with self.assertRaises(ValueError):
            select_early(rows[:-1])
        with self.assertRaises(ValueError):
            select_early(rows + rows)
        rows[1]['period'] = 'late'
        with self.assertRaises(ValueError):
            select_early(rows)
