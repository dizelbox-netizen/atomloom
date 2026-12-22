import sqlite3
import tempfile
import unittest
from types import SimpleNamespace
from unittest.mock import patch
from pathlib import Path

from tools.lab_queue.watch_batch import capacity, describe, snapshot


class WatchBatchTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.path = Path(tmp.name) / 'queue.sqlite3'
        self.db = sqlite3.connect(self.path)
        self.addCleanup(self.db.close)
        self.db.executescript("""
            CREATE TABLE batch(id,state,workers,created);
            CREATE TABLE item(batch_id,idea,ordinal,state,stage,done,total);
            CREATE TABLE item_timing(batch_id,idea,started_ms,finished_ms);
            INSERT INTO batch VALUES ('target','running',24,1),('newer','done',1,2);
            INSERT INTO item VALUES ('target','a',4,'running','Считаем SBER · сессии 99 из 440',15,32);
            INSERT INTO item VALUES ('newer','b',5,'complete','',32,32);
        """)

    def test_steps_are_not_outcomes_and_do_not_include_unplanned_jobs(self):
        with self.db:
            self.db.execute("INSERT INTO item VALUES ('target','c',6,'running','',0,0)")
            self.db.execute("INSERT INTO item VALUES ('target','d',7,'queued','',10,64)")
        state = describe(snapshot(self.path))
        self.assertEqual(state['activeSteps'], dict(knownJobs=1, unknownJobs=1, done=15, total=32))
        self.assertEqual(state['outcomes'], 0)
        self.assertEqual(state['total'], 3)
        self.assertNotIn('activeSteps', describe(snapshot(self.path, 'newer')))
        self.assertEqual(describe(None), {'state': 'empty'})

    def test_pause_then_resume_same_batch(self):
        first = snapshot(self.path)
        self.assertEqual(first['batch'], 'target')
        for state in ('paused', 'running', 'done'):
            with self.db:
                self.db.execute("UPDATE batch SET state=? WHERE id='target'", (state,))
            follow = snapshot(self.path, first['batch'])
            self.assertEqual(follow['state'], state)
            self.assertEqual(follow['jobs']['a'][4], 99)
            self.assertEqual(snapshot(self.path)['batch'], 'newer' if state == 'done' else 'target')

    def test_ambiguous_or_missing(self):
        with self.db:
            self.db.execute("UPDATE batch SET state='paused' WHERE id='newer'")
        with self.assertRaises(ValueError):
            snapshot(self.path)
        self.assertEqual(snapshot(self.path, 'target')['workers'], 24)
        with self.assertRaises(LookupError):
            snapshot(self.path, 'absent')

    def test_no_database_creation(self):
        missing = self.path.parent / 'missing'
        with self.assertRaises(sqlite3.OperationalError):
            snapshot(missing)
        self.assertFalse(missing.exists())

    @patch("tools.lab_queue.watch_batch.shutil.disk_usage")
    def test_storage_reports_cost_and_gaps(self, disk):
        disk.return_value = SimpleNamespace(free=40 << 30)
        self.db.executescript("""
            CREATE TABLE factory_minute_screen(trial,sha256,receipt,ticker);
            CREATE TABLE factory_minute_chart(trial,result_sha256,chart);
            CREATE TABLE trial(id,result_sha256,specification);
            CREATE TABLE specification(id,document);
            INSERT INTO factory_minute_screen VALUES ('t','s','abc','SBER'),('t2','s2','abc','');
            INSERT INTO factory_minute_chart VALUES ('t','s','123'),('t2','wrong','bad');
            INSERT INTO trial VALUES ('t','s','spec'),('t2','s2','spec');
            INSERT INTO specification VALUES ('spec','12345');
        """)
        sizes = capacity(self.path, 10**12)
        self.assertEqual(sizes['sampleRows'], 2)
        self.assertEqual(sizes['byScope']['portfolios'],dict(sampleRows=1,sampleBytes=8))
        self.assertEqual(sizes['byScope']['instruments'],dict(sampleRows=1,sampleBytes=11))
        self.assertEqual(sizes['example32StepBytes'], (6+3+10)*16)
        self.assertTrue(sizes['wouldExceedSpaceAtSampleSize'])
        self.assertFalse(capacity(self.path, 0)['wouldExceedSpaceAtSampleSize'])
        self.assertEqual(sizes['headroomBytes'], (32 << 30) - sizes['ledgerBytes'])
        for delta, running, resume in [(-1, False, False), (0, True, False),
                                       (100, True, False), (1 << 30, True, True)]:
            disk.return_value = SimpleNamespace(free=(4 << 30) + delta)
            sizes = capacity(self.path, 1)
            self.assertEqual(sizes['headroomBytes'], max(delta, 0))
            self.assertEqual((sizes['canRun'], sizes['canResume']), (running, resume))


if __name__ == '__main__':
    unittest.main()
