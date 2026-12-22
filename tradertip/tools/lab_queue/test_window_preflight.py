import unittest
from tools.lab_queue.window_preflight import history_budget, index_calendar, inspect


class WindowPreflightTests(unittest.TestCase):
    def setUp(self):
        self.rows = [
            dict(day=d, ticker='ABC', today=n, before=b, throughEntry=e,
                 priorSessions=h, closed=closed)
            for d,n,b,e,h,closed in [('a',3,0,1,0,'false'), ('b',0,3,3,1,'true'),
                                     ('c',3,3,4,2,'false'), ('d',3,3,4,2,'false')]]

    def test_prefix_and_closed_session(self):
        idx=index_calendar(self.rows,2)
        self.assertEqual(inspect(idx,'a',2,4),{'a':['ABC']})
        self.assertEqual(inspect(idx,'b',1,4),{'c':['ABC']})
        self.assertEqual(inspect(idx,'c',2,5),{'c':['ABC'],'d':['ABC']})

    def test_reject_mismatched_history(self):
        for key,bad in [('throughEntry',7),('before',2),('priorSessions',0),('closed','true')]:
            with self.subTest(key=key), self.assertRaises(ValueError):
                index_calendar(self.rows[:2]+[dict(self.rows[2],**{key:bad})],2)
        with self.assertRaises(ValueError):
            index_calendar(self.rows+self.rows[:1],2)

    def test_future_rows_do_not_improve_past_coverage(self):
        idx=index_calendar(self.rows,2)
        self.rows[-1]['today']=5000
        self.assertEqual(inspect(index_calendar(self.rows,2),'a',2,6),inspect(idx,'a',2,6))

    def test_minimum_history_accounts_for_suspensions_and_cutoff(self):
        idx = index_calendar(self.rows, 2)
        self.assertEqual(history_budget(idx, 'b', 4)['minimumSessions'], 2)
        self.assertEqual(history_budget(idx, 'd', 4)['minimumSessions'], 1)
        self.assertEqual(history_budget(idx, 'a', 1)['minimumSessions'], 0)
        short = history_budget(idx, 'b', 4, 1)
        self.assertIsNone(short['minimumSessions'])
        self.assertEqual(short['missingBars'], {'c': {'ABC': 3}})
        self.assertEqual(short['checked'], 2)

    def test_minimum_matches_exhaustive_search_across_tickers(self):
        other = [dict(row, ticker='XYZ', throughEntry=row['before']) for row in self.rows]
        idx = index_calendar(self.rows + other, 2)
        for need in range(2, 11):
            for start in 'abcd':
                for limit in range(1, 4):
                    r = history_budget(idx, start, need, limit)
                    brute = next((n for n in range(1, limit+1) if not inspect(idx,start,n,need)), None)
                    self.assertEqual(r['minimumSessions'], brute)
                    self.assertEqual(set(r['missingBars']), set(inspect(idx,start,limit,need)))

    def test_no_eligible_sessions_and_invalid_parameters(self):
        idx = index_calendar(self.rows[:2],2)
        self.assertIsNone(history_budget(idx, 'b', 10)['minimumSessions'])
        for args in [('x',1,1), ('a',0,2), ('b',1,0)]:
            with self.assertRaises(ValueError):
                history_budget(idx,*args)


if __name__=='__main__':
    unittest.main()
