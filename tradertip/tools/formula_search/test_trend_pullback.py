import unittest
from trend_pullback import KINDS, formula, leader, signal
from trend_report import rejects, daily_ok, summarize


class TrendSignals(unittest.TestCase):
    def setUp(self):
        self.rows=[dict(c=90,h=101,v=100) for _ in range(18)]
        self.rows.extend([dict(c=100,h=101,v=100),dict(c=99,h=101,v=100),dict(c=98,h=101,v=90)])

    def test_dip_requires_two_strict_decreases(self):
        self.assertTrue(signal('dip',self.rows,20))
        for j in (18,20):
            self.rows[j]['c']=99
            self.assertFalse(signal('dip',self.rows,20))
            self.rows[j]['c']=100 if j==18 else 98

    def test_no_lookahead_and_volume_boundary(self):
        self.rows.append(dict(c=0,h=999999,v=0))
        self.assertTrue(signal('quiet',self.rows,20))
        self.rows[20]['v']=100
        self.assertFalse(signal('quiet',self.rows,20))
        self.assertTrue(signal('dip',self.rows,20))
        self.rows[0]['v']=101
        self.assertTrue(signal('quiet',self.rows,20))

    def test_trend_needs_both_comparisons(self):
        self.rows[0]['c']=98
        self.assertFalse(signal('trend',self.rows,20))
        self.rows[0]['c']=90
        for j in range(1,18):
            self.rows[j]['c']=100
        self.assertFalse(signal('trend',self.rows,20))

    def test_breakout_uses_previous_highs_only(self):
        self.rows[20].update(c=101,h=103)
        self.assertFalse(signal('breakout',self.rows,20))
        self.assertFalse(signal('turn',self.rows,20))
        self.rows[20]['c']=102
        self.assertTrue(signal('breakout',self.rows,20))
        self.rows[0]['h']=103
        self.assertFalse(signal('breakout',self.rows,20))
        self.assertTrue(signal('turn',self.rows,20))
        self.rows[19]['c']=100
        self.assertFalse(signal('turn',self.rows,20))

    def test_invalid_inputs_and_exit_is_fixed(self):
        for i in (19,21):
            with self.assertRaises(ValueError):
                signal('trend',self.rows,i)
        for k in ('',None,'fall'):
            with self.assertRaises(ValueError):
                formula(k,['SBER'])
            with self.assertRaises(ValueError):
                signal(k,self.rows,20)
        rules=[formula(k,['SBER']) for k in KINDS]
        self.assertEqual(len({r['exitFormula'] for r in rules}),1)
        self.assertEqual(len({r['entryFormula'] for r in rules}),5)

    def test_leader_aggregates_closed_trades_and_never_uses_future(self):
        a=dict(ticker='SBER',signal='2020-01-10',entered='2020-01-11',exited='2020-01-13',net='5.8')
        b=dict(a,ticker='AFLT',net='5')
        self.assertEqual(leader([a,b,dict(a,net='-0.8')])['ticker'],'AFLT')
        for trades in ([],[dict(a,exited='2022-01-03')],[dict(a,entered=a['signal'])]):
            with self.assertRaises(ValueError):
                leader(trades)


class Gates(unittest.TestCase):
    def test_only_robust_results_pass(self):
        good=dict(fixed=1,control=-1,net=3,without=1,closed=10,unavailable=0,evaluated=1,checks={'errors':0})
        self.assertFalse(rejects(good,2))
        self.assertEqual(rejects(good,3),['trend'])
        for k,v in [('closed',9),('net',0),('fixed',0),('without',0),('control',3),
                    ('unavailable',1),('checks',{'errors':1}),('evaluated',0)]:
            self.assertTrue(rejects(dict(good,**{k:v})),k)
        old=dict(net=1,closedNet=2,staleMarks=0,flagged=[])
        self.assertTrue(daily_ok(old))
        for k,v in [('net',0),('closedNet',0),('staleMarks',1),('flagged',['x'])]:
            self.assertFalse(daily_ok(dict(old,**{k:v})))
        with self.assertRaises(ValueError):
            summarize({},{})


if __name__=='__main__':
    unittest.main()
