import sqlite3
import tempfile
import unittest
from pathlib import Path
from tools.lab_queue.queue_capacity import capture, summarize


class QueueCapacityTest(unittest.TestCase):
    def setUp(self):
        self.job = dict(Kind='minute', Symbols=3, Portfolio=1, Passes=2, Total=8,
                        Done=0, Minutes=15, HasPlan=False, Verify=False,
                        AnyEarlierReceipt=False, DirectionEligible=True)
        self.storage = dict(example32StepBytes=320, headroomBytes=50, byScope={
            'instruments': dict(sampleRows=2, sampleBytes=10),
            'portfolios': dict(sampleRows=1, sampleBytes=30)})

    def test_scope_after_partial_completion(self):
        for done in range(9):
            result = summarize([dict(self.job, Done=done, HasPlan=True)], self.storage)
            remaining = [30 if i%4==3 else 5 for i in range(done,8)]
            self.assertEqual(result['byScopeBytes'], sum(remaining))
            self.assertEqual(result['projectedShortfallBytes'], max(0, sum(remaining)-50))
            self.assertFalse(result['possibleDirectionReuse'])

    def test_verification_neither_cached_nor_stored_twice(self):
        rows = [self.job, dict(self.job, Verify=True),
                dict(self.job, Verify=True, AnyEarlierReceipt=True),
                dict(Kind='unsupported_sources', Missing=['book','trades']),
                dict(Kind='unsupported_sources', Missing=['book']),dict(Kind='invalid_formula')]
        r = summarize(rows,self.storage)
        self.assertEqual(r['total'],6)
        self.assertEqual(r['possibleDirectionReuse'],{'unplanned/calculate/first':1})
        self.assertEqual(r['independentVerification'],dict(remainingScopes=16,
                         jobsWithoutReceipt=1,scopesWithoutReceipt=8))
        self.assertEqual(r['blockedBySource'],{'book':2,'trades':1})
        self.assertEqual(r['byScopeBytes'],270)
        self.assertEqual(r['minuteSteps']['scheduled'],24)
        self.assertEqual(r['projectedShortfallBytes'],220)

    def test_single_stock_and_unknown_data(self):
        row = dict(self.job, Symbols=1, Portfolio=0, Total=0)
        r = summarize([row],{})
        self.assertIsNone(r['projectedShortfallBytes'])
        self.assertIsNone(r['byScopeBytes'])
        self.assertEqual(r['minuteSteps']['instruments'],2)
        self.assertEqual(r['minuteSteps']['portfolios'],0)
        for bad in [dict(Total=1),dict(Passes=1),dict(Done=3),dict(Done=-1),dict(Portfolio=2)]:
            with self.assertRaises(ValueError):
                summarize([dict(row,**bad)],{})

    def test_capture_distinguishes_refresh_and_independent_verification(self):
        with tempfile.TemporaryDirectory() as temp:
            f = Path(temp)/'queue.db'
            con = sqlite3.connect(f)
            con.executescript("""
            CREATE TABLE batch(id,state);
            CREATE TABLE item(batch_id,idea,ordinal,state,done,total);
            CREATE TABLE recheck_attempt(batch_id,idea,id);
            CREATE TABLE recheck(batch_id,idea);
            CREATE TABLE factory_minute_screen(idea);
            INSERT INTO batch VALUES ('q','running');
            INSERT INTO item VALUES ('q','X',1,'queued',0,0),('q','Y',2,'running',3,8),('q','Z',3,'complete',8,8);
            INSERT INTO recheck VALUES ('q','X'),('q','Y');
            INSERT INTO recheck_attempt VALUES ('q','Y','refresh:new');
            INSERT INTO factory_minute_screen VALUES ('Y');
            """)
            con.close()
            batch,rows = capture(f,f)
            self.assertEqual(batch,'q')
            self.assertEqual([(r['Verify'],r['AnyEarlierReceipt']) for r in rows],[(True,False),(False,True)])
