import unittest
from decimal import Decimal as D
from opening import entry,idea,matches
from paired_entries import compare,episodes,percentage

class OpeningTest(unittest.TestCase):
    def test_prior_close_and_boundary(self):
        for opening,previous,drop in [('613.80','620','.01'),('2.7005','2.75','.018')]:
            self.assertFalse(matches(opening,previous,opening,opening,drop,'gap'))
        self.assertTrue(matches('43.10','43.98',43.10,43.07,'.02','gap'))
        self.assertFalse(matches(98,100,98,99,'.01','gap',False))
        self.assertFalse(matches(98,0,98,99,'.01','bounce'))

    def test_partial_recovery(self):
        self.assertTrue(matches(96,100,96,97,'.02','confirmed'))
        self.assertFalse(matches(96,100,96,96.99,'.02','confirmed'))
        self.assertTrue(matches(96,100,97,96.99,'.02','bounce'))
        self.assertFalse(matches(96,100,97,97,'.02','confirmed'))
        self.assertFalse(matches(96,100,96,100,'.02','bounce'))

    def test_offsets_and_native_fields(self):
        for minutes,bars in [(5,0),(15,2),(30,5)]:
            e=entry(minutes,'confirmed','.015')
            self.assertNotIn('previous.',e)
            self.assertNotIn('session.',e)
            self.assertIn('daily.close',e)
            self.assertIn(f'clock.minute_msk == {minutes}',e)
            if bars:
                self.assertIn(f'lag(bars.open, {bars})',e)
                self.assertIn(f'lag(clock.minute_msk, {bars}) == 5',e)
                self.assertIn(f'lag(bars.volume, {bars}) > 0',e)
            else:self.assertNotIn('lag(',e)
        with self.assertRaises(ValueError):entry(60,'gap','.015')
        with self.assertRaises(ValueError):entry(5,'other','.01')
        with self.assertRaises(ValueError):idea(['A','A'],5,'gap','.01','true','b'*64,{})
        with self.assertRaises(ValueError):idea('SBER',5,'gap','.01','true','b'*64,{})

class MatchedTradeTest(unittest.TestCase):
    @staticmethod
    def case(n=1,**diff):
        return dict(dict(window='earlier',minutes=15,cost='base',symbol='SBER',seed=n,entry='2026-01-05T10:16:00+03:00',
                         confirmed=True,netRub='100',debitRub='5000'),**diff)
    def test_scale_invariance(self):
        self.assertEqual(percentage(-1,100),percentage(-5000,500000))
        with self.assertRaises(ValueError):percentage(1,0)
        with self.assertRaises(ValueError):percentage('nan',10)

    def test_one_vote_at_each_stock_and_time(self):
        rows=[self.case(),self.case(2,netRub='-40',debitRub='2000'),self.case(2,symbol='VTBR',netRub='-50',confirmed=False)]
        events=episodes(rows,'confirmed')
        self.assertEqual(len(events),2)
        self.assertEqual(events[0][-1],0)
        r=compare(rows,'confirmed')
        self.assertEqual(r['differencePP'],1)
        self.assertIsNone(r['interval95PP'])
        with self.assertRaises(ValueError):episodes(rows+[rows[0]],'confirmed')
        with self.assertRaises(ValueError):episodes(rows+[self.case(3,cost='stress')],'confirmed')

    def test_resampling_by_week(self):
        items=[self.case(entry=f'2026-01-{day:02d}T10:16:00+03:00',symbol=s,confirmed=(s=='A'),netRub=(1 if s=='A'else -1),debitRub=100)
               for day in (5,6,12,19)for s in ('A','B')]
        r=compare(items,'confirmed',repetitions=100)
        self.assertEqual(r['weeks'],3)
        self.assertEqual(r['interval95PP'],[2,2])
        self.assertIsNone(compare([self.case()],'confirmed')['differencePP'])

class RankingTest(unittest.TestCase):
    def test_positive_rank_uses_partial_recovery(self):
        from opening import ranked_entry, SCORES
        for score in SCORES:
            rule=ranked_entry('.008',score)
            self.assertTrue(rule.startswith('signal(when('+entry(5,'bounce','.008')+', '))
            self.assertTrue(rule.endswith(', 0))'))
            self.assertIn('bars.close < daily.close',rule)
            self.assertNotIn('lag(',rule)
        with self.assertRaises(KeyError):ranked_entry('.008','unavailable')
