from copy import deepcopy
from decimal import Decimal as D
import unittest
from unittest.mock import patch

from tools.lab_terminal.decision_audit import audit
from tools.lab_terminal.decision_audit.history import PROFIT, selection


class DecisionTest(unittest.TestCase):
    def setUp(self):
        self.pin = dict(idea="I", version="V", trial="T", pin="P", start="2026-01-01", end="2026-06-01")
        self.trial = dict(ticker="A", direction="long", trialID="T", receiptSHA256="P",
                          fromDay="2026-01-01", throughDay="2026-06-01", recordedAt="2026-06-02T17:00:00Z")
        self.study = dict(strategyID=1, strategyRevisionID="I", strategyVersionSHA256="V",
                          minuteAttempts=[self.trial])
        self.time = audit.at("2026-06-03T11:20:59Z")

    def latest(self):
        return audit.latest(self.study, (1, "A"), self.pin, self.time)

    def test_inclusive_window_in_moscow(self):
        self.assertEqual(audit.scope(self.time, 615, 860), "inside")
        self.assertEqual(audit.scope(self.time, 615, 859), "late")
        self.assertEqual(audit.scope(self.time, 861, 900), "early")
        with self.assertRaises(ValueError):
            audit.at("2026-06-03T11:20:59")

    def test_skip_future_same_time_other_stock_short_and_older(self):
        for extra in [dict(recordedAt="2026-06-03T11:21:00Z"), dict(ticker="B"), dict(direction="short"),
                      dict(recordedAt=self.time.isoformat()), dict(recordedAt="2026-06-02T16:00:00Z")]:
            self.study["minuteAttempts"].insert(0, dict(self.trial, **extra, trialID="wrong"))
        self.assertIs(self.latest(), self.trial)

    def test_reject_ambiguity_and_later_unpinned_trial(self):
        for instant in ["2026-06-02T20:00:00+03:00", "2026-06-03T06:00:00Z"]:
            self.study["minuteAttempts"] = [self.trial, dict(self.trial, trialID="wrong", recordedAt=instant)]
            with self.assertRaises(ValueError):
                self.latest()

    def test_reject_version_receipt_and_date_overlap(self):
        for changes in [dict(version="X"), dict(idea="X"), dict(pin="X"), dict(trial="X")]:
            with self.assertRaises(ValueError):
                audit.latest(self.study, (1, "A"), dict(self.pin, **changes), self.time)
        self.trial["throughDay"] = self.pin["end"] = self.time.date().isoformat()
        with self.assertRaises(ValueError):
            self.latest()

    def test_reject_duplicate_cash_flows_and_changed_journal(self):
        a = dict(id="1", cashFlow=dict(Digest="D1"))
        b = dict(id="2", cashFlow=dict(Digest="D2"))
        report = dict(trades=[b, a], summary=dict(count=2, total=-2))
        with patch.object(audit, "cash", return_value=dict(net=D(-1))):
            audit.check_journal([a, b], report)
            for bad in [dict(b, id="1"), dict(b, cashFlow=a["cashFlow"]), dict(b, ticker="A")]:
                with self.assertRaises(ValueError):
                    audit.check_journal([a, bad], report)
            report["summary"]["total"] = -1.99
            with self.assertRaises(ValueError):
                audit.check_journal([a, b], report)

    def test_previous_snapshot_uses_exit_time_and_full_identity(self):
        before = dict(sell="2026-06-03T08:00:00Z", version="V", net=D("-0.1"))
        after = dict(before, sell="2026-06-03T12:00:00Z")
        saved = dict(checked=self.time.isoformat(), rows=[dict(net="-0.1", version="V")])
        audit.verify_previous([before, after], saved)
        with self.assertRaises(ValueError):
            audit.verify_previous([dict(before, version="X")], saved)

    def test_forward_excludes_carry_and_distinguishes_no_observations(self):
        prior = dict(decision="2026-12-20T20:59:59Z", sell="2026-12-21T12:00:00Z")
        self.assertIsNone(audit.forward_sample([prior], audit.FORWARD)["results"])
        current = dict(prior, decision="2026-12-20T21:00:00Z")
        with patch.object(audit, "groups") as groups:
            audit.forward_sample([prior, current], audit.FORWARD)
            groups.assert_called_once_with([current])

    def test_fee_only_and_reversal_are_separate(self):
        rows = [dict(gross=D(x), fees=D("0.5"), net=D(x) - D("0.5")) for x in ["0", "0.2", "-1", "2"]]
        result = audit.summarize(rows)
        self.assertEqual((result["feeOnly"], result["feeReversed"], result["wins"]), (1, 1, 1))
        self.assertEqual(result["net"], D("-0.8"))
        self.assertEqual(result["losses"], D("2.3"))

    def test_selection_cannot_see_second_period(self):
        day = dict(day="2026-01-02", scenarios={c: dict(formula=dict(closed=10)) for c in PROFIT})
        days = [day, dict(day="2026-01-03")]
        arms = {c: dict(first=D(1)) for c in PROFIT}
        self.assertTrue(selection(1, "A", days, arms))
        altered = deepcopy(arms)
        altered[PROFIT[1]]["second"] = -10000
        self.assertTrue(selection(1, "A", days, altered))
        altered[PROFIT[1]]["first"] = D(0)
        self.assertFalse(selection(1, "A", days, altered))
        day["scenarios"][PROFIT[0]]["formula"]["closed"] = 9
        self.assertFalse(selection(1, "A", days, arms))


if __name__ == "__main__":
    unittest.main()
