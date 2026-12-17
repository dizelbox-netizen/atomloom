"""Deterministic checks with synthetic observations. No data directories required."""
from decimal import Decimal as D
import unittest
import session_drift as drift
import session_intervals as intraday


class TestDrift(unittest.TestCase):
    def test_direction_and_outlier(self):
        stats=drift.drift([{'o':100,'c':101}]*11+[{'o':100,'c':999}]+[{'o':100,'c':100}]*8)
        self.assertAlmostEqual(stats[0],.0075)
        self.assertEqual(stats[1:],(12,0))
        self.assertEqual(drift.strength('pressure',stats),stats[0])
        self.assertEqual(drift.strength('reversal',stats),0)
        self.assertEqual(drift.strength('reversal',(-.012,8,12)),.012)
        self.assertEqual(drift.strength('reversal',(-.005,0,20)),0)
        self.assertEqual(drift.strength('pressure',(.02,11,0)),0)

    def test_invalid_history(self):
        for window in ([],[{'o':100,'c':float('nan')}]*20,[{'o':0,'c':1}]*20):
            with self.assertRaises(ValueError):drift.drift(window)

    def test_compiler_inputs(self):
        for syms in ([],['SBER','SBER'],['A")'],'SBER'):
            with self.assertRaises(ValueError):drift.formula('pressure','confirmed',syms)
        rule=drift.formula('reversal','confirmed',['A','B'])
        self.assertIn('drift< -0.005',rule['entryFormula'])
        self.assertIn('bars.close<lag(bars.open,1)*1.015',rule['entryFormula'])
        self.assertNotIn('daily',drift.formula('turnover','plain',['A'])['entryFormula'])

    def test_reference_respects_time_order(self):
        self.assertEqual(drift.hindsight([(1,100,200),(2,10,11)]),(D(2),1,1))
        self.assertEqual(drift.hindsight([(1,100,100),(2,90,90)]),(D(1),None,None))


class TestIntervals(unittest.TestCase):
    def history(self,n=30,value=.01):
        h=intraday.History(['B','A'])
        for day in range(40):
            self.assertFalse(h.select(day))
            tape={(630,s):value for s in h.symbols} if day<n else {}
            h.close(day,tape)
            tape.clear()
        return h

    def test_today_never_enters_score(self):
        hist=self.history()
        self.assertEqual(hist.select(40)['leader',630],('A',.01,.01,30))
        with self.assertRaises(ValueError):hist.select(39)
        with self.assertRaises(ValueError):hist.close(38,{})
        hist.close(40,{})
        self.assertEqual(hist.select(41),{})
        self.assertEqual(self.history(29).select(40),{})

    def test_threshold_and_cap(self):
        self.assertEqual(set(self.history(40,.0058).select(40)),{('leader',630)})
        self.assertEqual(len(self.history(40,.0059).select(40)),3)
        self.assertAlmostEqual(self.history(40,.9).select(40)['leader',630][1],.04)
        with self.assertRaises(ValueError):self.history(value=float('nan'))

    def test_uncertainty_filter_and_missing_slots(self):
        hist=intraday.History(['A'])
        for i in range(40):hist.close(i,{(630,'A'):.03 if i%2 else -.01})
        picks=hist.select(40)
        self.assertEqual(set(picks),{('leader',630),('cost',630)})

    def test_unfavorable_tick_and_delay(self):
        tick=D('.05')
        self.assertEqual(intraday.trade_price(100,tick,1,True),D('100.10'))
        self.assertEqual(intraday.trade_price(100,tick,1,False),D('99.90'))
        terms={'Issue':'','Tick':'0.05','Lot':10}
        quotes={632:(100,400),692:(102,200),694:(101,200)}
        order=intraday.execute(D(1_000_000),630,quotes,terms,1,2)
        self.assertIsNone(intraday.execute(D(1_000_000),630,quotes,terms,1,5))
        self.assertEqual((order['quantity'],order['remaining']),(20,0))
        self.assertEqual(order['parts'],[(692,10,'101.90'),(694,10,'100.90')])
        self.assertEqual(D(order['net']),D('26')-D(order['fees']))
        del quotes[694]
        quotes[1120]=(150,500)
        order=intraday.execute(D(1_000_000),630,quotes,terms,1,2)
        self.assertEqual((order['remaining'],order['net']),(10,None))
        quotes[632]=(100,199)
        self.assertIsNone(intraday.execute(D(1_000_000),630,quotes,terms,1,2))

    def test_concentration(self):
        def summary(values):
            return intraday.summary([dict(change=x,closed=2,fees=1,signals=2,occupied=0,unfilled=0)
                                     for x in values],D(1_000_000))
        self.assertFalse(summary([100]*5+[-1])['passed'])
        self.assertTrue(summary([100]*6)['passed'])


if __name__=='__main__':
    unittest.main()
