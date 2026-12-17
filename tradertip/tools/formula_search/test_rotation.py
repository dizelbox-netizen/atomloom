import unittest
from datetime import date, timedelta
from decimal import Decimal as D

from rotation import Daily, observe, select, signals, replay, instructions, unusual


def bar(d,p=100):
    return dict(d=d,c=p,o=p,v=1_000_000)


class TestRotation(unittest.TestCase):
    def test_history_ends_at_decision(self):
        rows=[bar((date(2025,1,1)+timedelta(days=i)).isoformat(),100+i) for i in range(127)]
        result=observe(rows,rows[-1]['d'])
        self.assertEqual(205/100-1,result['impulse'])
        self.assertIsNone(observe(rows[1:],rows[-1]['d']))
        self.assertIsNone(observe(rows,rows[-2]['d']))
        rows[-1]['o']=270
        self.assertIsNone(observe(rows,rows[-1]['d']))

    def test_rounded_threshold_and_ties(self):
        g={f'T{i:02}':dict(up=i<11,liquid=5,score=2,impulse=1) for i in reversed(range(20))}
        picks=select(g)
        self.assertEqual(picks['breadth'],sorted(g)[:10])
        g['T10']['up']=False
        self.assertEqual(select(g)['breadth'],[])
        self.assertEqual(select(g)['trend'],picks['trend'])
        self.assertTrue(all(not x for x in select(dict(list(g.items())[:9])).values()))

    def test_future_prices_cannot_change_past_choices(self):
        d=date(2025,1,1)
        data={}
        for t in range(25):
            seq={}
            for i in range(260):
                day=(d+timedelta(days=i)).isoformat()
                seq[day]=bar(day,100+t+i*.05)
            data[str(t)]=seq
        full=signals(data,data.keys())[1]
        cut='2025-08-15'
        before=signals({t:{d:b for d,b in seq.items() if d<=cut} for t,seq in data.items()},data.keys())[1]
        self.assertEqual({k:v for k,v in full.items() if k<=cut},before)
        self.assertTrue(before[max(before)]['all']['choices']['trend'])

    def test_hold_without_repurchase_and_next_open(self):
        dates=['2026-01-12','2026-01-13','2026-02-10','2026-02-11','2026-02-24']
        c={d:{'A':bar(d)} for d in dates}
        s={d:{'core':{'choices':{'trend':['A']}}} for d in (dates[0],dates[2])}
        orders=instructions(s,dates,'core','trend')
        self.assertEqual(sorted(orders),[dates[1],dates[3],dates[4]])
        row,trades=replay(c,s,'core','trend',(dates[0],dates[-1]),1,Daily(c))
        self.assertEqual((1,1,0),(row['closed'],row['kept'],row['open']))
        self.assertEqual(trades[0]['quantity'],499)
        self.assertEqual(row['extraCost'],D('119.76'))
        self.assertEqual(row['net'],-row['extraCost'])
        self.assertTrue(row['jumps'])

    def test_missing_entry_never_backfilled(self):
        c={'2026-02-10':{'A':bar('2026-02-10')},'2026-02-11':{},'2026-02-24':{'A':bar('2026-02-24')}}
        s={'2026-02-10':{'core':{'choices':{'liquid':['A']}}}}
        result,trades=replay(c,s,'core','liquid',(min(c),max(c)),1,Daily(c))
        self.assertEqual((result['skipped'],trades),(1,[]))

    def test_pending_sale_and_late_fill_do_not_free_early_slot(self):
        class Late(Daily):
            def sell(self,d,t,cost,available,carried):
                for q,p,f,_ in super().sell(d,t,cost,available,carried):
                    yield q,p,f,False
        tickers=list('ABCDEFGHIJK')
        ds=['2026-01-12','2026-01-13','2026-02-10','2026-02-11','2026-02-24']
        c={d:{t:bar(d) for t in tickers} for d in ds}
        s={ds[i]:{'core':{'choices':{'trend':ts}}} for i,ts in ((0,tickers[:10]),(2,tickers[1:]))}
        result,ledger=replay(c,s,'core','trend',(min(c),max(c)),1,Late(c))
        self.assertEqual(result['skipped'],1)
        self.assertNotIn('K',[tr['ticker'] for tr in ledger])
        self.assertEqual(len(ledger),10)

    def test_gap_and_jump_boundaries(self):
        self.assertFalse(unusual(bar('2026-01-01'),bar('2026-01-11',119.999)))
        self.assertTrue(unusual(bar('2026-01-01'),bar('2026-01-11',80)))
        self.assertTrue(unusual(bar('2026-01-01'),bar('2026-01-12')))


if __name__=='__main__':
    unittest.main()
