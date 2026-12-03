from datetime import date, timedelta
import hashlib
import json
import math
from pathlib import Path
import tempfile
import unittest

import pandas as pd

from morning_range import MorningRange
from prospective_range import Candidate, observe
from publication import M15, MSK


class MorningRangeTest(unittest.TestCase):
    def setUp(self):
        self.start = pd.Timestamp("2026-11-26T07:00:00+03:00")
        self.origin = self.start + 4 * M15
        self.now = self.origin + timedelta(minutes=2)
        self.document = {
            "schema": "ai2-morning-range-v1", "scope": "prospective_chart_evaluation",
            "registeredAt": "2026-11-25T10:00:00+03:00", "historyBefore": "2026-11-01T00:00:00+03:00",
            "replaySHA256": "a" * 64, "executionAuthorized": False,
            "slots": {"480": {
                "calibrationWindows": 222,
                "calibrationSessions": [date(2026, 10, i).isoformat() for i in range(1, 21)],
                "tickers": {"ROSN": {
                    "medianVolatility": math.log(101 / 99), "rolling": [-30, 20], "static": [-25, 25],
                }},
            }},
        }
        self.cal = {
            "capturedAt": self.start.isoformat(), "calendarID": "b" * 64,
            "validUntil": (self.origin + timedelta(hours=1)).isoformat(),
            "phases": {"ROSN": {"from": self.start.isoformat(), "until": (self.origin + timedelta(hours=1)).isoformat(),
                               "recordID": "c" * 64}},
        }

    def producer(self):
        candidate = Candidate.__new__(Candidate)
        candidate.morning = MorningRange(json.dumps(self.document).encode())
        candidate.identity = "d" * 64
        candidate.coefficients = {}
        candidate.transfer = None
        candidate.registered = self.start - timedelta(days=2)
        return candidate

    def write_csv(self, path, indices):
        rows = "date,open,high,low,close,volume\n" + "".join(
            f"{(self.start + i * M15).tz_convert(MSK).isoformat()},100,101,99,100,10000\n" for i in indices)
        digest = hashlib.sha256(rows.encode()).hexdigest()
        path.write_text(f"# tradertip-sandbox-iss-m15-v1 sha256={digest}\n{rows}")
        return digest

    def test_morning_range_publishes_once_from_the_completed_broker_window(self):
        candidate = self.producer()
        with tempfile.TemporaryDirectory() as root:
            path = Path(root)
            sha = self.write_csv(path / "ROSN.csv", range(4))
            output = path / "ranges"
            status = observe(candidate, path, output, {"ROSN"}, self.cal, lambda: self.now)
            self.assertEqual(status["published"], 1)
            file = output / candidate.morning.identity / "2026-11-26/ROSN/0800.json"
            row = json.loads(file.read_bytes())
            self.assertEqual((row["scope"], row["rangeMethod"]), ("research_only", "morning_rolling"))
            self.assertEqual(row["sourceBodySHA256"], sha)
            self.assertEqual(pd.Timestamp(row["targetAt"]), self.origin + 2 * M15)
            self.assertEqual(row["anchor"], row["center"])
            self.assertAlmostEqual(row["scaled"][0], 100 * math.exp(-30 / 10000))
            self.assertEqual(row["calibrationBefore"], "2026-11-01T00:00:00+03:00")
            saved = file.read_bytes()
            status = observe(candidate, path, output, {"ROSN"}, self.cal, lambda: self.now + timedelta(seconds=1))
            self.assertEqual(status["alreadyPublished"], 1)
            self.assertEqual(file.read_bytes(), saved)

    def test_morning_range_needs_all_closed_candles_and_an_open_target(self):
        candidate = self.producer()
        with tempfile.TemporaryDirectory() as root:
            path = Path(root)
            csv = path / "ROSN.csv"
            output = path / "ranges"
            self.write_csv(csv, (0, 2, 3))
            status = observe(candidate, path, output, {"ROSN"}, self.cal, lambda: self.now)
            self.assertEqual(status["published"], 0)
            self.write_csv(csv, range(4))
            self.cal["validUntil"] = (self.origin + M15).isoformat()
            status = observe(candidate, path, output, {"ROSN"}, self.cal, lambda: self.now)
            self.assertEqual(status["issues"]["ROSN"], "forecast_range_no_remaining_time")
            self.assertFalse(list(output.glob("*/*/ROSN/*.json")))

    def test_morning_calibration_refuses_execution_and_future_history(self):
        for key, value in (("executionAuthorized", True), ("historyBefore", "2026-12-01T00:00:00+03:00")):
            with self.subTest(key=key), self.assertRaises(ValueError):
                MorningRange(json.dumps({**self.document, key: value}).encode())
        self.document["slots"]["480"]["calibrationSessions"][-1] = "2026-11-01"
        with self.assertRaises(ValueError):
            MorningRange(json.dumps(self.document).encode())
