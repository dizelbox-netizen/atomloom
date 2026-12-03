import hashlib
import json
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest

import pandas as pd

from data_loader import DataLoader
from evening_range import EveningRange
from prospective_range import Unavailable, observe
from publication import M15, MSK


class EveningRangeTest(unittest.TestCase):
    def setUp(self):
        self.origin = pd.Timestamp("2026-11-27 23:30", tz=MSK)
        self.at = self.origin + pd.Timedelta(minutes=2)
        self.target = self.origin + M15
        self.stop = self.target + pd.Timedelta(minutes=5)
        self.calendar = {
            "capturedAt": self.at.isoformat(), "validUntil": self.stop.isoformat(), "calendarID": "a" * 64,
            "phases": {"SBER": {"from": (self.origin - 4 * M15 * 4).isoformat(), "until": self.stop.isoformat(),
                                "recordID": "b" * 64}},
        }
        self.candidate = EveningRange(json.dumps({
            "schema": "tradertip-ai2-m15-evening-prospective-v1", "scope": "prospective_chart_evaluation",
            "executionAuthorized": False, "horizonMinutes": 15, "originFromMSK": "21:00", "targetThroughMSK": "23:45",
            "registeredAt": "2026-11-27T00:36:00+03:00", "earliestOrigin": "2026-11-27T21:00:00+03:00",
            "endExclusive": "2026-12-07T00:00:00+03:00", "evaluationBefore": "2026-11-12T00:00:00+03:00",
            "interval": {"halfLife": 30, "minScale": .0005, "minVolatilityObservations": 20},
            "tickers": {"SBER": {"fixed": [-.02, .02], "scaled": [-1., 1.], "calibrationWindows": 40}},
        }).encode())

    def write_input(self, directory, future):
        rows = ["date,open,high,low,close,volume"]
        for i in range(26):
            clock = self.origin + (i - 25) * M15
            price = future if i == 25 else 100 + (i % 3) * .1
            rows.append(f"{clock.isoformat()},{price},{price},{price},{price},1000")
        body = ("\n".join(rows) + "\n").encode()
        checksum = hashlib.sha256(body).hexdigest()
        path = directory / "SBER.csv"
        path.write_bytes(f"# tradertip-sandbox-iss-m15-v1 sha256={checksum}\n".encode() + body)
        return path

    def test_only_closed_m15_used_and_publication_recovers_after_retry(self):
        with TemporaryDirectory() as root:
            root = Path(root)
            output = root / "evening"
            data = self.write_input(root, 200)
            frame = DataLoader.load_csv(data)
            first = observe(self.candidate, root, output, {"SBER"}, self.calendar, lambda: self.at)
            self.assertEqual(first["published"], 1)
            path = output / self.candidate.identity / "2026-11-27/SBER/2330.json"
            raw = path.read_bytes()
            row = json.loads(raw)
            self.assertEqual(row["rangeMethod"], "evening_m15")
            self.assertEqual(pd.Timestamp(row["targetAt"]), self.target)
            self.assertEqual(row["anchor"], float(frame.close.iloc[-2]))
            revised = DataLoader.load_csv(self.write_input(root, 900))
            revised_row = self.candidate.observation("SBER", revised, self.at, calendar=self.calendar)
            self.assertEqual(revised_row["scaled"], row["scaled"])
            self.assertEqual(revised_row["fixed"], row["fixed"])
            again = observe(self.candidate, root, output, {"SBER"}, self.calendar, lambda: self.at)
            self.assertEqual(again["alreadyPublished"], 1)
            self.assertEqual(path.read_bytes(), raw)

    def test_rejects_closed_target_and_unconfirmed_phase(self):
        with TemporaryDirectory() as root:
            root = Path(root)
            frame = DataLoader.load_csv(self.write_input(root, 200)).iloc[:-1]
            with self.assertRaisesRegex(Unavailable, "closed_candle_too_old"):
                self.candidate.observation("SBER", frame, self.target, calendar=self.calendar)
            output = root / "evening"
            missing = observe(self.candidate, root, output, {"SBER"}, {}, lambda: self.at)
            self.assertEqual(missing["issues"], {"SBER": "forecast_calendar_unavailable"})
            self.calendar["phases"]["SBER"]["until"] = (self.target - pd.Timedelta(minutes=1)).isoformat()
            stopped = observe(self.candidate, root, output, {"SBER"}, self.calendar, lambda: self.at)
            self.assertEqual(stopped["issues"], {"SBER": "forecast_range_no_remaining_time"})
            self.assertEqual(list(output.glob("*/2026-*/*/*.json")), [])


if __name__ == "__main__":
    unittest.main()
