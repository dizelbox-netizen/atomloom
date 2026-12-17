import unittest
from decimal import Decimal as D
from equal_purchases import fixed_purchase, attach_sales


class EqualPurchasesTest(unittest.TestCase):
    def test_equal_sizes_and_partial_exits(self):
        closed = {'a':dict(price=10,shares=100,sold=100,fee=1,credit=1049,net=48),
                  'b':dict(price=10,shares=1,sold=1,fee='.01',credit='9.01',net=-1)}
        fills = [dict(Entry=True,SourceMinute='a'),dict(Entry=False,Price=11,Shares=50),
                 dict(Entry=False,Price=10,Shares=50),dict(Entry=True,SourceMinute='b'),
                 dict(Entry=False,Price='9.02',Shares=1),dict(Entry=True,SourceMinute='c')]
        data = attach_sales(closed, fills)
        a,b = (fixed_purchase(data, size) for size in [10000,100000])
        self.assertEqual((a['originalNet'],a['withoutBest'],a['scaledNet'],a['onBuys']), (47,-1,-520,D('-2.6')))
        self.assertEqual(a['onTurnover'], b['onTurnover'])
        self.assertEqual(a['onBuys'], b['onBuys'])
        self.assertEqual(a['scaledNet'] * 10, b['scaledNet'])
        self.assertEqual(data['a']['grossSale'],1050)
        self.assertNotIn('grossSale',closed['a'])

    def test_empty_and_invalid_amounts(self):
        self.assertIsNone(fixed_purchase({},10000)['onBuys'])
        for amt in (0,-1,'NaN',1.2):
            with self.assertRaises(ValueError):
                fixed_purchase({},amt)

    def test_bad_ledger(self):
        line = dict(price=10,shares=1,sold=1,fee=1,credit=13,net=2,grossSale=14)
        for k,v in [('sold',0),('grossSale',12),('net',3),('shares',True),('fee',-1)]:
            with self.assertRaises(ValueError):
                fixed_purchase({'x':dict(line, **{k:v})}, 100)


class PortfolioReturnTest(unittest.TestCase):
    def test_position_not_each_sale_and_no_open_performance(self):
        from test_stability import example, fill
        from equal_purchases import scenario_returns
        r = example()
        r['Fills'].append(fill(7,4,True,50,1,0))
        r['Formula']['Entries'] += 1
        data = scenario_returns(r, {(42,'SBER')})
        self.assertEqual((data['openShares'],data['closed']), (7,1))
        self.assertEqual(D(data['onPurchasesPct']), 17)
        self.assertEqual(D(data['equal10000Rub']), 1700)
        self.assertEqual(D(data['equal100000Rub']), 17000)
        self.assertAlmostEqual(D(data['equalTurnoverPct']), D(510)/66)
        self.assertTrue(data['dependsOnBestTrade'])
        r['Formula']['ClosedNetRub']='9.99'
        with self.assertRaises(ValueError):
            scenario_returns(r, {(42,'SBER')})

    def test_no_closed_position(self):
        from test_stability import example
        from equal_purchases import scenario_returns
        r=example()
        r['Fills']=r['Fills'][:1]
        r['Formula'].update(Closed=0,ClosedNetRub='0')
        out=scenario_returns(r,{(42,'SBER')})
        self.assertEqual((out['closed'],out['openShares']),(0,3))
        self.assertIsNone(out['equalPurchasePct'])
        self.assertIsNone(out['equal10000Rub'])

    def test_missing_or_stale_receipts_do_not_publish(self):
        from equal_purchases import portfolio_returns
        from tempfile import TemporaryDirectory
        from pathlib import Path
        with TemporaryDirectory() as d:
            self.assertEqual(portfolio_returns(Path(d), {}, {'state':'snapshot_changed'}),{'state':'snapshot_changed'})
            self.assertEqual(portfolio_returns(Path(d), {}, {'state':'verified'}),{'state':'unverified'})
