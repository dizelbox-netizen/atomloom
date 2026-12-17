"""Regression cases for daily signals, order timing, priority and income."""
from decimal import Decimal as D
import unittest

from daily_shock import KIND, formula, signal
from daily_shock_history import evaluate, prepare
from daily_shock_rank import rank, train
from entry_report import dividends_by_trade


class ShockSignalTest(unittest.TestCase):
    def setUp(self):
        self.bars=[dict(o=100,h=101,l=99,c=100,v=100) for _ in range(20)]
        self.bars.append(dict(o=100,h=150,l=97,c=98.5,v=150))

    def test_average_excludes_signal_and_future(self):
        self.bars.append(dict(o=10,h=10000,l=1,c=1,v=99999))
        for kind in KIND:
            self.assertTrue(signal(kind,self.bars,20))
        self.bars[0]['h']=102
        self.assertFalse(signal('scaled',self.bars,20))
        self.assertTrue(signal('fixed',self.bars,20))
        with self.assertRaises(ValueError):
            signal('scaled',self.bars,19)

    def test_two_percent_and_strict_red_close(self):
        self.bars[-1].update(l=98,c=99)
        self.assertTrue(signal('fixed',self.bars,20))
        self.bars[-1].update(l=98.01)
        self.assertFalse(signal('fixed',self.bars,20))
        self.bars[-1].update(l=95,c=100)
        for kind in KIND:
            self.assertFalse(signal(kind,self.bars,20))

    def test_both_scaled_limits_required(self):
        self.bars[-1].update(l=97.01)
        self.assertFalse(signal('scaled',self.bars,20))
        for b in self.bars[:20]:
            b.update(l=100,h=100.5)
        self.bars[-1].update(l=98.5,c=99)
        self.assertTrue(signal('scaled',self.bars,20))
        self.bars[-1].update(l=98.51)
        self.assertFalse(signal('scaled',self.bars,20))

    def test_recovery_and_volume_boundaries(self):
        self.bars[-1]['v']=149
        self.assertTrue(signal('recovery',self.bars,20))
        self.assertFalse(signal('volume',self.bars,20))
        self.bars[-1].update(c=98.49,v=150)
        self.assertFalse(signal('recovery',self.bars,20))
        self.assertFalse(signal('volume',self.bars,20))
        self.assertTrue(signal('scaled',self.bars,20))

    def test_invalid_universe(self):
        for tickers in ([],['A','A']):
            with self.assertRaises(ValueError):
                formula('fixed',tickers)


class DailyBookTest(unittest.TestCase):
    def setUp(self):
        self.days=['2020-02-0'+str(i) for i in range(1,7)]
        self.calendar={d:{t:dict(o=100,c=100) for t in ('AAA','BBB')} for d in self.days}
        self.events={self.days[0]:{'AAA','BBB'}}

    def simulate(self,symbols=('AAA','BBB'),last=5,gaps=()):
        return evaluate(self.calendar,gaps,self.events,symbols,(self.days[0],self.days[last]),'base')

    def test_next_open_three_closes_then_next_open(self):
        self.calendar[self.days[0]]['AAA']['c']=30
        self.calendar[self.days[4]]['AAA']['o']=102
        obs=self.simulate()
        t,=obs['trades']
        self.assertEqual((t['signal'],t['entered'],t['exited'],t['reason']),
                         (self.days[0],self.days[1],self.days[4],'time'))
        self.assertEqual(D(t['net']),499*(D('102')*D('.9988')-100*D('1.0012')))
        self.assertIsNone(obs['open'])

    def test_stop_and_target_use_following_price(self):
        for mark,reason in [(103,'gain'),(97,'loss')]:
            self.calendar[self.days[1]]['AAA']['c']=mark
            t,=self.simulate()['trades']
            self.assertEqual((t['exited'],t['reason']),(self.days[2],reason))
            self.assertLess(D(t['net']),0)

    def test_no_retroactive_alternative(self):
        del self.calendar[self.days[1]]['AAA']
        obs=self.simulate()
        self.assertEqual((obs['skipped'],obs['closed'],obs['open']),(1,0,None))
        self.assertEqual(self.simulate(['BBB'])['trades'][0]['ticker'],'BBB')
        self.assertEqual(self.simulate([])['closed'],0)

    def test_stale_mark_and_residual(self):
        del self.calendar[self.days[2]]['AAA']
        obs=self.simulate(last=4,gaps={(self.days[3],'AAA')})
        self.assertEqual(obs['flagged'],[[self.days[3],'AAA']])
        self.assertEqual((obs['staleMarks'],obs['open'],obs['closed']),(1,'AAA',0))
        self.assertEqual(obs['net'],obs['residual'])
        self.assertLess(obs['net'],0)

    def test_gap_thresholds(self):
        rows=[dict(d='2020-01-01',o=100,c=100),dict(d='2020-01-11',o=119,c=100),
              dict(d='2020-01-12',o=80,c=100),dict(d='2020-01-13',o=120,c=100),
              dict(d='2020-01-24',o=100,c=100)]
        self.assertEqual(prepare({'A':rows})[1],{(b['d'],'A') for b in rows[2:]})


class SelectionTest(unittest.TestCase):
    def test_both_periods_and_minimum_count(self):
        good=dict(n=10,net='10')
        order,picks=rank({'C':[good,dict(n=9,net='100')],'Z':[good,good],'A':[good,good],
                          'D':[dict(n=11,net='0'),good],'B':[good,dict(n=10,net='-1')]})
        self.assertEqual(order,['C','A','Z','D','B'])
        self.assertEqual(picks,['A','Z'])

    def test_rejects_later_date_and_malformed_training(self):
        with self.assertRaisesRegex(ValueError,'later day'):
            train({'AAA':[dict(d='2022-01-01')]})
        for invalid in ([],[dict(n=1,net='1')],[dict(n=-15,net='10')]*2,[dict(n=10,net='NaN')]*2):
            with self.assertRaises(ValueError):
                rank({'AAA':invalid})


class DividendTest(unittest.TestCase):
    @staticmethod
    def fill(day,entry,qty):
        return dict(SourceMinute='2026-07-0'+str(day)+'T10:08',Entry=entry,Ticker='MOEX',Shares=qty)

    def test_ex_date_precedes_sale_and_reentry(self):
        fills=[self.fill(8,True,80),self.fill(9,False,80),self.fill(9,True,10)]
        events=[('2026-07-09','MOEX',D('19.57')),('2026-07-09','SBER',D('100'))]
        self.assertEqual(dividends_by_trade(fills,events,'2026-07-01','2026-07-10'),[D('1565.60'),0])

    def test_only_held_quantity_and_within_period(self):
        fills=[self.fill(2,True,50),self.fill(3,False,45)]
        events=[('2026-07-11','MOEX',D(50)),('2026-07-09','MOEX',D(3)),('2026-07-03','MOEX',D(1))]
        self.assertEqual(dividends_by_trade(fills,events,'2026-07-01','2026-07-10'),[D(65)])


if __name__=='__main__':
    unittest.main()
