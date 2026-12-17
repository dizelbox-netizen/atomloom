import sqlite3
import tempfile
import unittest
from pathlib import Path

from tools.lab_queue.progress import compare, job_delta, report, snapshot, stage_movement


class QueueProgressTest(unittest.TestCase):
    def test_percent_counts_incomplete_separately(self):
        r = report(dict(observed=0, state="running", workers=48, latest=0, outcomes24h=34, complete24h=5,
                        states=dict(complete=2168, failed=166, partial=383, waiting_data=37,
                                    queued=5070, running=48)))
        self.assertEqual((r["share"], r["outcomes"], r["total"]), ("34,98%", 2754, 7872))
        self.assertEqual(r["states"]["complete"], 2168)

        self.assertEqual(r["nextThreshold"], dict(percent=35, outcomesNeeded=2))

    def test_thresholds_boundaries_and_queue_changes(self):
        for total, done, target in [(7872, 2755, (35, 1)), (7872, 2756, (36, 78)),
                                    (100000, 99999, (100, 1)), (0, 0, None), (1, 1, None)]:
            r = report(dict(observed=0, state="running", workers=1, latest=0, outcomes24h=0, complete24h=0,
                            states=dict(complete=done, running=total-done)))
            self.assertEqual(r["nextThreshold"], None if not target else
                             dict(percent=target[0], outcomesNeeded=target[1]))

    def test_shared_accounts_have_their_own_pace(self):
        def at(t, n, step):
            return dict(batch=1, observed=t,
                        jobs={"a": (1, 10, 31, "Считаем общий счёт", n, 439),
                              "b": (2, 10, step, "Считаем T", 10, 441),
                              "c": (3, 10, 0, "", None, None)})
        a, b = at(0, 317, 1), at(2000, 318, 2)
        rates = stage_movement(a, b)
        self.assertEqual(rates["portfolio"]["sessionsOnSameStep"], 1)
        self.assertEqual(rates["instrument"]["finishedSteps"], 1)
        self.assertEqual(rates["instrument"]["jobsAtStart"], 1)
        self.assertEqual(stage_movement(a, dict(b, batch=2)), {})

    def test_steps_and_restarts_are_not_sessions(self):
        def at(t, jobs):
            return dict(batch=1, observed=t, jobs=dict(enumerate(jobs)))
        x = (1, 10, 3, "SBER", 390, 400)
        a = at(0, [x] * 6)
        b = at(7500, [x, (1, 10, 3, "SBER", 395, 400), (1, 10, 4, "VTBR", 2, 400),
                      (1, 19, 3, "SBER", 130, 400), (1, 10, 3, "", None, None)])
        self.assertEqual(compare(a, b), dict(comparable=True, elapsedMs=7500, newJobs=0, advancedJobs=2,
                         sessionsOnSameStep=5, finishedSteps=1, restartedOrLeft=2, unknown=1, unchanged=1))
        b["batch"] = 2
        self.assertFalse(compare(a, b)["comparable"])

    def test_same_step_does_not_bind_different_symbols_or_verification(self):
        a = (25086, 1, 16, "Только лонг · Считаем GAZP", 404, 440)
        for stage, n in [("Только лонг · Считаем T", 19),
                         ("Только лонг · Сверяем GAZP", 410),
                         ("Лонг и шорт · Считаем GAZP", 405)]:
            self.assertEqual(job_delta(a, (*a[:3],stage,n,440)), ("changedPhase",None))
        self.assertEqual(job_delta(a, (*a[:4],401,440)), ("regressedSessions",None))
        self.assertEqual(job_delta(a, (*a[:4],411,440)), ("sessionsOnSameStep",7))
        self.assertEqual(job_delta(a, (25086,2,*a[2:])), ("restartedOrLeft",None))

    def test_preparation_is_not_a_completed_stock_or_a_backtested_session(self):
        from tools.lab_queue.progress import CHECKED_DATES
        step = CHECKED_DATES.fullmatch("Сверяем минуты с дневными свечами MOEX · проверено дат 7 из 441")
        self.assertIsNotNone(step)
        before = dict(batch=1, observed=5, jobs={"a": (1, 20, 0, step[1], int(step[2]), int(step[3]))})
        after = dict(batch=1, observed=7, jobs={"a": (1, 20, 0, step[1], 10, 441)})
        self.assertEqual(stage_movement(before, after), {
            "preparation": dict(jobsAtStart=1, comparable=True, elapsedMs=2, advancedJobs=1, datesVerified=3)
        })
        after["jobs"]["a"] = (1, 20, 0, "Считаем LKOH", 1, 441)
        self.assertEqual(compare(before, after)["changedPhase"], 1)

    def test_readonly_snapshot(self):
        with tempfile.TemporaryDirectory() as d:
            path = Path(d) / "queue.db"
            with self.assertRaises(sqlite3.OperationalError):
                snapshot(path)
            self.assertFalse(path.exists())
            db = sqlite3.connect(path)
            db.executescript("""
                CREATE TABLE batch (id, state, workers, created);
                CREATE TABLE item (batch_id, idea, ordinal, state, stage, done);
                CREATE TABLE item_timing (batch_id, idea, started_ms, finished_ms);
                INSERT INTO batch VALUES (1, 'running', 1, 1);
                INSERT INTO item VALUES (1, 'one', 10, 'running', 'Этап 2 · Считаем общий счёт · сессии 216 из 328', 31);
                INSERT INTO item VALUES (1, 'two', 11, 'complete', '', 32);
                INSERT INTO item_timing VALUES (1, 'one', 125, NULL);
                INSERT INTO item_timing VALUES (1, 'two', 50, 101);
            """)
            db.close()
            raw = path.read_bytes()
            s = snapshot(path)
            self.assertEqual(s["jobs"]["one"][4:], (216, 328))
            self.assertEqual(s["latest"], 101)
            self.assertEqual(report(s)["share"], "50,00%")
            self.assertEqual(path.read_bytes(), raw)


if __name__ == "__main__":
    unittest.main()
