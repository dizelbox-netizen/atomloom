import unittest
from datetime import date,timedelta
from decimal import Decimal as D
import numpy as np
from weekly_selection import FIELDS, THRESHOLD, offset, ranks, observation, fit, decisions
from weekly_replay import daily, leader, schedule, summarize


def week():
    return dict(model='A',liquid='B',ranked=['A','B'])


class WeeklySelectionTest(unittest.TestCase):
    def test_tied_market_ranks(self):
        got=ranks(np.array([[3.,4.],[3.,5.],[3.,5.],[3.,7.]]))
        np.testing.assert_array_equal(got,[[0,-1],[0,0],[0,0],[0,1]])
        with self.assertRaises(ValueError):
            ranks(np.array([[1.],[np.inf]]))

    def test_stale_calendar_rejected_and_flat_range_safe(self):
        d=date(2025,12,30)
        rows=[dict(d=str(d-timedelta(days=i)),o=10,h=10,l=10,c=10,v=100) for i in reversed(range(61))]
        self.assertEqual(observation(rows)['raw'][6],.5)
        rows[0]['d']='2025-01-01'
        self.assertIsNone(observation(rows))

    def test_training_cutoff_uses_exit_not_signal(self):
        vec=np.zeros(3+2*len(FIELDS));vec[0]=1
        obs={};bars={}
        start='2019-12-31'
        for j in range(62):
            d=offset(start,-7*j)
            obs[d]={'A':dict(x=vec)}
            bars[offset(d,1)]=dict(o=100)
            bars[offset(d,7)]=dict(o=101)
        a=fit(2020,obs,{'A':bars})
        self.assertEqual((a['n'],a['lastOutcome']),(61,'2019-12-31'))
        bars['2020-01-07']['o']=900
        self.assertEqual(a,fit(2020,obs,{'A':bars}))
        self.assertAlmostEqual(a['coefficients'][0],.01)

    def test_margin_and_breadth_use_pretrade_values(self):
        d='2026-10-13'
        obs={d:{s:dict(x=[1.],breadth=.4,liquidity=liq,momentum=m)
                for s,liq,m in [('B',100.,.2),('A',99.,.3)]}}
        model=dict(year=2026,lastOutcome='2025-12-30',coefficients=[THRESHOLD])
        r=decisions(2026,obs,model,{'A','B'})[d]
        self.assertEqual((r['model'],r['margin'],r['liquid']),('A',None,'B'))
        model['coefficients']=[THRESHOLD+1e-7]
        r=decisions(2026,obs,model,{'A','B'})[d]
        self.assertEqual((r['margin'],r['marginControl'],r['breadth']),('A','B',None))
        model['lastOutcome']='2026-01-01'
        with self.assertRaises(ValueError):
            decisions(2026,obs,model,{'A','B'})

    def test_no_substitution_after_missing_entry_or_late_sale(self):
        rows={d:week() for d in ['2026-06-02','2026-06-09','2026-06-16']}
        q=dict(v=1,o=100,c=100)
        data={'A':{'2026-06-10':q,'2026-06-17':q},'B':{'2026-06-03':q}}
        out,book,misses=daily(rows,'model',('2026-06-01','2026-06-30'),1,data)
        self.assertEqual([x['reason'] for x in misses],['noOpen','held'])
        self.assertEqual(book[0]['closed'],'2026-06-17')
        self.assertEqual(out['closed'],1)
        self.assertLess(D(out['net']),0)
        with self.assertRaises(ValueError):
            leader(book)

    def test_open_marks_and_empty_rules(self):
        rows={'2026-06-02':week()}
        out,book,_=daily(rows,'model',('2026-06-01','2026-06-30'),2,{'A':{'2026-06-03':dict(v=1,o=100,c=112)}})
        self.assertEqual(out['open'],1)
        self.assertIsNone(out['meanPct'])
        self.assertGreater(D(out['account']),0)
        self.assertEqual(out['net'],'0')
        self.assertEqual(list(schedule(rows,'model',('2026-06-01','2026-06-05'))),[])
        self.assertEqual(summarize([],[])['turnoverPct'],None)
