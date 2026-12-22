"""Offline controls for the registry delta and shared-account gates."""
from decimal import Decimal as D
from pathlib import Path
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[3]))
from tools.lab_queue.compact_receipts.portfolio_screen import coverage, first_gap, flags, newest, summarize


def portfolio():
    r = dict(number=1,complete=True,incompleteEntryDays=0,days=120,capital=100)
    for arm in ('base','stress'):
        for k,v in dict(closed=20,open=0,net=D('8.001'),first=4,second=D('4.001'),exFive=1).items():
            r[arm+'_'+k]=v
    return r


class PortfolioScreenTest(unittest.TestCase):
    def test_latest_utc_even_if_incomplete(self):
        early = dict(time='2026-12-20T12:00:00+03:00',short=False,complete=True)
        last = dict(time='2026-12-20T09:00:01Z',short=False,complete=False)
        short = dict(time='2026-12-20T09:01:01Z',short=True)
        self.assertIs(newest([last,short,early]),last)
        self.assertIsNone(newest([short]))
        with self.assertRaises(ValueError):
            newest([early,dict(last,time='2026-12-20T09:00:00Z')])
        with self.assertRaises(ValueError):
            newest([dict(last,time='2026-12-20T09:00:00')])

    def test_coverage_is_per_session(self):
        r = dict(symbols=['A','B'],days=[dict(unavailableEntries={'A':'warmup','B':'warmup'}),{}],
                 entryCoverage=dict(sessions=1,byTicker=dict(A=1,B=1),warmup=2))
        self.assertEqual(coverage(r),1)
        for invalid in [dict(days=[]),dict(entryCoverage=None),dict(symbols=['B','C']),
                        dict(entryCoverage=dict(r['entryCoverage'],warmup=1))]:
            with self.assertRaises(ValueError):
                coverage(dict(r,**invalid))

    def test_boundary(self):
        self.assertTrue(all(flags(portfolio()).values()))
        for field,value in dict(days=119,base_net=8,stress_net=0,stress_closed=19,base_open=1,
                                base_first=0,stress_second=0,base_exFive=0,incompleteEntryDays=1,
                                complete=False).items():
            r = dict(portfolio(),**{field:value})
            self.assertEqual(summarize([r])['advanced'],[],field)

    def test_no_implied_coverage(self):
        row = portfolio()
        del row['incompleteEntryDays']
        self.assertFalse(flags(row)['coverage'])
        single = summarize([row],portfolio=False)
        self.assertNotIn('coverage',single['marginal'])
        self.assertEqual(single['advanced'],[[1,'']])

    def test_first_missing_mark(self):
        def day(date,**kw):
            return dict(day=date,scenarios={'base':dict(formula=kw)})
        r = dict(days=[day('d1',state='COMPLETE',netRub=0),day('d2',state='OPEN_POSITION',
                        netRub=0,residualShares=1),day('d3',state='MISSING_DATA',reason='late')])
        self.assertEqual(first_gap(r,'base'),('d2','OPEN_POSITION',''))
        r['days'][1]['scenarios']['base']['formula']['markedNetRub']=0
        self.assertEqual(first_gap(r,'base'),('d3','MISSING_DATA','late'))


if __name__ == '__main__':
    unittest.main()
