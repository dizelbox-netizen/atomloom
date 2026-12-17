from hashlib import sha256
from pathlib import Path
import sqlite3
import tempfile
import unittest
from contextlib import closing

from tools.lab_queue.history_risk import assess_current, read_assessment


class HistoryRiskTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        base = Path(tmp.name)
        self.db = base / "backtests.sqlite3"
        self.csv = base / "strategies.csv"
        self.folder = base / "backtest-protocols/queue"
        self.folder.mkdir(parents=True)
        self.title = "RV5-001. Тест"
        with closing(sqlite3.connect(self.db)) as db:
            db.executescript("""
                CREATE TABLE item(batch_id, idea, ordinal, state, title);
                CREATE TABLE recheck_attempt(batch_id, idea, id);
                INSERT INTO recheck_attempt VALUES('b','i','refresh:12');
            """)
            db.execute("INSERT INTO item VALUES('b','i',1,'running',?)", (self.title,))
            db.commit()
        key = sha256(b"b\0i\0refresh:12").hexdigest()
        self.plan = self.folder / (key + ".json")
        self.plan.write_bytes(b"test")
        self.pin = sha256(b"test").hexdigest()
        self.header = "job,ordinal,planSHA256,oldStockLast,oldBookBlocked\n"
        self.row = f"RV5-001,1,{self.pin},12,0\n"
        self.csv.write_text(self.header + self.row)

    def query(self):
        return assess_current(self.db, self.csv, "b")

    def test_match_requires_identical_body_and_attempt(self):
        self.assertEqual(self.query()["ordinals"], {"running": [1]})
        self.plan.write_bytes(b"new plan")
        self.assertFalse(self.query()["activeWarning"])
        self.plan.write_bytes(b"test")
        with closing(sqlite3.connect(self.db)) as db:
            db.execute("UPDATE recheck_attempt SET id='refresh:13'")
            db.commit()
        self.assertEqual(self.query()["counts"], {"unverified": 1})

    def test_ignore_symlinks_and_missing_inputs(self):
        self.plan.unlink()
        self.assertFalse(self.query()["activeWarning"])
        other = self.folder / "other"
        other.write_bytes(b"test")
        self.plan.symlink_to(other)
        self.assertFalse(self.query()["activeWarning"])
        self.csv.write_text(self.header + "RV5-001,1,,,\n")
        self.assertEqual(self.query()["counts"], {"noPlanAtAssessment": 1})

    def test_changed_label_or_finished_job_never_triggers(self):
        self.csv.write_text(self.header + self.row.replace("001", "002", 1))
        self.assertEqual(self.query()["counts"], {"notAssessed": 1})
        self.csv.write_text(self.header + self.row)
        with closing(sqlite3.connect(self.db)) as db:
            for state in ("partial", "complete", "cancelled", "queued"):
                db.execute("UPDATE item SET state=?", (state,))
                db.commit()
                self.assertEqual(self.query()["activeWarning"], state == "queued")
        self.assertEqual(assess_current(self.db, self.csv, "new")["counts"], {})

    def test_counts_inside_period(self):
        self.csv.write_text(self.header + self.row.replace(",12,0", ",0,0"))
        self.assertFalse(self.query()["activeWarning"])
        self.csv.write_text(self.header + self.row.replace(",12,0", ",0,4"))
        self.assertTrue(self.query()["activeWarning"])
        for text in ("", self.row * 2, self.row.replace(self.pin, "bad"),
                     self.row.replace(",12,0", ",-1,0"), self.row.replace(",12,0", ",0,329")):
            self.csv.write_text(self.header + text)
            with self.assertRaises(ValueError):
                read_assessment(self.csv)


if __name__ == "__main__":
    unittest.main()
