import unittest
from tools.lab_queue.window_preflight import index_calendar, inspect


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


if __name__=='__main__':
    unittest.main()
